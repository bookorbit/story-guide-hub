package web

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bookorbit/story-guide-hub/internal/config"
	"github.com/bookorbit/story-guide-hub/internal/hub"
	"github.com/bookorbit/story-guide-hub/internal/limits"
	"github.com/bookorbit/story-guide-hub/internal/store"
)

//go:embed templates/*.html
var templateFiles embed.FS

//go:embed static
var staticFiles embed.FS

// inFlightMax is how many requests are served at once; more are turned away rather than queued.
const inFlightMax = 256

type Deps struct {
	Config  *config.Config
	Store   *store.Store
	Hub     *hub.Service
	Log     *slog.Logger
	Captcha Verifier
	GitHub  *GitHub
	// Secret is the hub's own key, from which every signing key is derived.
	Secret []byte
}

type Server struct {
	cfg           *config.Config
	store         *store.Store
	hub           *hub.Service
	log           *slog.Logger
	captcha       Verifier
	github        *GitHub
	csrfKey       []byte
	oauthKey      []byte
	bookOrbit     *bookOrbitConnections
	limiter       *limits.Limiter
	penalty       *limits.Penalty
	checks        chan struct{}
	inFlight      chan struct{}
	downloads     *downloadCounter
	downloadFlush sync.Mutex
	bans          atomic.Pointer[[]netip.Prefix]
	shell         *template.Template
	static        fs.FS
	version       string
	now           func() time.Time
}

func derive(secret []byte, label string) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(label))
	return mac.Sum(nil)
}

func New(d Deps) (*Server, error) {
	if len(d.Secret) < 32 {
		return nil, fmt.Errorf("the hub secret is too short")
	}
	l := d.Config.Limits
	s := &Server{
		cfg:       d.Config,
		store:     d.Store,
		hub:       d.Hub,
		log:       d.Log,
		captcha:   d.Captcha,
		github:    d.GitHub,
		csrfKey:   derive(d.Secret, "csrf"),
		oauthKey:  derive(d.Secret, "oauth"),
		bookOrbit: newBookOrbitConnections(),
		limiter:   limits.New(100_000),
		penalty:   limits.NewPenalty(l.StrikesToBlock, l.StrikeWindow, l.BlockFor, 20_000),
		checks:    make(chan struct{}, d.Config.CheckConcurrency),
		inFlight:  make(chan struct{}, inFlightMax),
		downloads: newDownloadCounter(50_000),
		now:       time.Now,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.reloadBans(ctx); err != nil {
		return nil, fmt.Errorf("load address bans: %w", err)
	}
	static, err := fs.Sub(staticFiles, "static")
	if err != nil {
		return nil, err
	}
	s.static = static
	if _, err := fs.Stat(static, "app.js"); err != nil {
		s.log.Warn("[web.start] [fail] - the pages' script is not built; run npm run build in ui")
	}
	if s.version, err = staticVersion(static); err != nil {
		return nil, err
	}
	if s.shell, err = loadShell(s.version); err != nil {
		return nil, err
	}
	return s, nil
}

// Handler is every route of the site behind the checks that apply to all of them.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.Handle("GET /static/", http.StripPrefix("/static/", s.staticHandler()))
	mux.HandleFunc("GET /robots.txt", s.robots)

	mux.HandleFunc("GET /{$}", s.page(s.home))
	mux.HandleFunc("GET /search", s.page(s.search))
	mux.HandleFunc("GET /stats", s.page(s.community))
	mux.HandleFunc("GET /books/{id}", s.page(s.book))
	mux.HandleFunc("GET /guides/{id}", s.page(s.guide))
	mux.HandleFunc("GET /guides/{id}/download", s.page(s.downloadPage))
	mux.HandleFunc("GET /upload", s.page(s.uploadPage))
	mux.HandleFunc("GET /bookorbit/frame", s.checkedPage(s.bookOrbitFrame, true))
	mux.HandleFunc("GET /bookorbit/connect", s.page(s.bookOrbitConnect))
	mux.HandleFunc("GET /me", s.page(s.mine))
	mux.HandleFunc("GET /about", s.page(s.about))
	mux.HandleFunc("GET /signin", s.page(s.signInPage))
	mux.HandleFunc("GET /auth/github/callback", s.page(s.signInCallback))
	mux.HandleFunc("GET /admin", s.page(s.adminPage))

	mux.HandleFunc("POST /auth/github", s.post(s.signInStart))
	mux.HandleFunc("POST /auth/logout", s.post(s.signOut))
	mux.HandleFunc("POST /upload", s.post(s.upload))
	mux.HandleFunc("POST /bookorbit/connect", s.post(s.bookOrbitApprove))
	mux.HandleFunc("POST /bookorbit/start", s.post(s.bookOrbitStart))
	mux.HandleFunc("POST /bookorbit/redeem", s.post(s.bookOrbitRedeem))
	mux.HandleFunc("POST /bookorbit/publish", s.post(s.bookOrbitPublish))
	mux.HandleFunc("POST /bookorbit/status", s.post(s.bookOrbitStatus))
	mux.HandleFunc("POST /guides/{id}/download", s.post(s.download))
	mux.HandleFunc("POST /guides/{id}/confirm", s.post(s.confirm))
	mux.HandleFunc("POST /guides/{id}/report", s.post(s.report))
	mux.HandleFunc("POST /guides/{id}/remove", s.post(s.remove))
	mux.HandleFunc("POST /admin/guides/{id}/{action}", s.post(s.moderate))
	mux.HandleFunc("POST /admin/unban", s.post(s.unban))

	var h http.Handler = mux
	h = s.guard(h)
	h = s.hostOnly(h)
	h = s.limitInFlight(h)
	h = s.securityHeaders(h)
	h = s.logRequests(h)
	h = s.recoverPanics(h)
	return h
}

// HTTPServer has timeouts for every phase, so slow clients cannot hold connections open.
func (s *Server) HTTPServer() *http.Server {
	return &http.Server{
		Addr:              s.cfg.Addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          slog.NewLogLogger(s.log.Handler(), slog.LevelWarn),
	}
}

// Run does the hub's background work until ctx ends: counting downloads, reading bans and
// forgetting old sessions.
func (s *Server) Run(ctx context.Context) {
	flush := time.NewTicker(time.Minute)
	bans := time.NewTicker(30 * time.Second)
	prune := time.NewTicker(time.Hour)
	defer flush.Stop()
	defer bans.Stop()
	defer prune.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-flush.C:
			if err := s.FlushDownloads(ctx); err != nil {
				s.log.Error("[download.flush] [fail] - could not save download counts", "errorClass", fmt.Sprintf("%T", err), "error", err.Error())
			}
		case <-bans.C:
			if err := s.reloadBans(ctx); err != nil {
				s.log.Error("[ip_ban.reload] [fail] - could not read bans", "errorClass", fmt.Sprintf("%T", err), "error", err.Error())
			}
		case <-prune.C:
			if _, err := s.store.PruneSessions(ctx); err != nil {
				s.log.Error("[session.prune] [fail] - could not prune sessions", "errorClass", fmt.Sprintf("%T", err), "error", err.Error())
			}
		}
	}
}

func (s *Server) reloadBans(ctx context.Context) error {
	bans, err := s.store.IPBans(ctx)
	if err != nil {
		return err
	}
	prefixes := make([]netip.Prefix, len(bans))
	for i, ban := range bans {
		prefixes[i] = ban.Prefix
	}
	s.bans.Store(&prefixes)
	return nil
}

// FlushDownloads saves a snapshot of the pending counts. Only a committed batch is cleared.
func (s *Server) FlushDownloads(ctx context.Context) error {
	s.downloadFlush.Lock()
	defer s.downloadFlush.Unlock()
	counts := s.downloads.snapshot()
	if err := s.store.AddDownloads(ctx, counts); err != nil {
		return fmt.Errorf("save download counts for %d guides: %w", len(counts), err)
	}
	s.downloads.saved(counts)
	return nil
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte("ok\n"))
}

func (s *Server) robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Write([]byte("User-agent: *\nDisallow: /auth/\nDisallow: /upload\nDisallow: /bookorbit/\nDisallow: /me\nDisallow: /signin\nDisallow: /search\n"))
}
