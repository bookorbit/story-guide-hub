package web

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/bookorbit/story-guide-hub/internal/limits"
	"github.com/bookorbit/story-guide-hub/internal/store"
)

type ctxKey struct{}

// visit is what the hub knows about the request in hand.
type visit struct {
	ip    netip.Addr
	ipKey string
	user  *store.User
	token string
	route string
}

func visitOf(r *http.Request) *visit {
	if v, ok := r.Context().Value(ctxKey{}).(*visit); ok {
		return v
	}
	return &visit{}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (w *statusRecorder) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusRecorder) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (s *Server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				if recovered == http.ErrAbortHandler {
					panic(recovered)
				}
				s.log.Error("[http.request] [fail] - panic", "method", r.Method, "errorClass", "panic", "error", fmt.Sprint(recovered))
				http.Error(w, "Something went wrong.", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// logRequests logs no addresses: the hub keeps those in memory only.
func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		v := &visit{}
		next.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), ctxKey{}, v)))
		if r.URL.Path == "/healthz" || strings.HasPrefix(r.URL.Path, "/static/") {
			return
		}
		route := v.route
		if route == "" {
			route = "unmatched"
		}
		level := s.log.Info
		if rec.status >= 500 {
			level = s.log.Error
		}
		level("[http.request] [end] - request served", "route", route, "status", rec.status, "durationMs", time.Since(started).Milliseconds())
	})
}

// securityHeaders lock pages down: nothing loads or runs but the hub's own files and the CAPTCHA.
func (s *Server) securityHeaders(next http.Handler) http.Handler {
	oauth, _ := url.Parse(s.cfg.GitHubOAuthURL)
	formTargets := "'self'"
	if oauth != nil && oauth.Host != "" {
		formTargets += " " + oauth.Scheme + "://" + oauth.Host
	}
	csp := strings.Join([]string{
		"default-src 'none'",
		"script-src 'self' https://challenges.cloudflare.com",
		"frame-src https://challenges.cloudflare.com",
		"connect-src 'self' https://challenges.cloudflare.com",
		"style-src 'self'",
		"font-src 'self'",
		"img-src 'self' data: https://avatars.githubusercontent.com",
		"form-action " + formTargets,
		"base-uri 'none'",
		"frame-ancestors 'none'",
	}, "; ")
	if s.cfg.Secure() {
		csp += "; upgrade-insecure-requests"
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=(), interest-cohort=()")
		if s.cfg.Secure() {
			h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// limitInFlight turns requests away when too many are being served, before they take memory.
func (s *Server) limitInFlight(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case s.inFlight <- struct{}{}:
			defer func() { <-s.inFlight }()
			next.ServeHTTP(w, r)
		default:
			w.Header().Set("Retry-After", "5")
			http.Error(w, "The hub is busy. Try again in a few seconds.", http.StatusServiceUnavailable)
		}
	})
}

// hostOnly answers to the hub's own name alone, so it cannot be reached or cached under another.
func (s *Server) hostOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" && !strings.EqualFold(r.Host, s.cfg.Host()) {
			http.Error(w, "Unknown host.", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// clientIP is the address of whoever sent the request. Only a trusted proxy may say who that is.
func (s *Server) clientIP(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	remote, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	remote = remote.Unmap()
	if !s.trusted(remote) {
		return remote
	}
	if real, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get("X-Real-IP"))); err == nil {
		return real.Unmap()
	}
	hops := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		if hop = hop.Unmap(); !s.trusted(hop) {
			return hop
		}
	}
	return remote
}

func (s *Server) trusted(addr netip.Addr) bool {
	for _, prefix := range s.cfg.TrustedProxies {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// ipKey groups an IPv6 address by its /64, which one household or server usually holds whole.
func ipKey(addr netip.Addr) string {
	if !addr.IsValid() {
		return "unknown"
	}
	if addr.Is6() {
		prefix, _ := addr.Prefix(64)
		return prefix.String()
	}
	return addr.String()
}

// guard turns away banned and blocked addresses before anything else is done for them.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := s.clientIP(r)
		v := visitOf(r)
		v.ip, v.ipKey = ip, ipKey(ip)
		for _, prefix := range *s.bans.Load() {
			if ip.IsValid() && prefix.Contains(ip) {
				http.Error(w, "Access from this address is blocked.", http.StatusForbidden)
				return
			}
		}
		if until, blocked := s.penalty.Blocked(v.ipKey); blocked {
			w.Header().Set("Retry-After", fmt.Sprint(int(time.Until(until).Seconds())+1))
			http.Error(w, "Too many failed or excessive requests from this address. Try again later.", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// strike counts something bad against an address, and logs it when that blocks the address.
func (s *Server) strike(r *http.Request, why string) {
	v := visitOf(r)
	if s.penalty.Strike(v.ipKey) {
		s.log.Warn("[ip.block] [end] - address blocked for a while", "ip", v.ipKey, "reason", why, "minutes", int(s.cfg.Limits.BlockFor.Minutes()))
	}
}

// ownRequest is a request the browser says somebody made on the hub itself, or one from a client
// that says nothing. Only those count as strikes: another site can make a visitor's browser send
// requests, and must not get the visitor blocked by it.
func ownRequest(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
		return true
	}
	return false
}

// allow applies limits, and answers 429 when one is used up, with a strike for the visitor's own
// requests.
func (s *Server) allow(w http.ResponseWriter, r *http.Request, key string, rules ...limits.Rule) bool {
	ok, wait := s.limiter.Allow(key, rules...)
	if ok {
		return true
	}
	if ownRequest(r) {
		s.strike(r, "limit")
	}
	seconds := int(wait.Seconds()) + 1
	w.Header().Set("Retry-After", fmt.Sprint(seconds))
	s.fail(w, r, http.StatusTooManyRequests, fmt.Sprintf("You have done this too often. Try again in %s.", waitText(wait)))
	return false
}

func waitText(wait time.Duration) string {
	switch {
	case wait < time.Minute:
		return fmt.Sprintf("%d seconds", int(wait.Seconds())+1)
	case wait < time.Hour:
		return fmt.Sprintf("%d minutes", int(wait.Minutes())+1)
	default:
		return fmt.Sprintf("%d hours", int(wait.Hours())+1)
	}
}

func (s *Server) rule(name string, limit int, per time.Duration) limits.Rule {
	return limits.Rule{Name: name, Limit: limit, Per: per}
}

// page wraps a page: limited per address, with whoever is signed in.
func (s *Server) page(h http.HandlerFunc) http.HandlerFunc {
	return s.checkedPage(h, false)
}

func (s *Server) checkedPage(h http.HandlerFunc, bookOrbitFrame bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		visitOf(r).route = r.Pattern
		mode, dest := r.Header.Get("Sec-Fetch-Mode"), r.Header.Get("Sec-Fetch-Dest")
		if bookOrbitFrame && (mode != "navigate" || dest != "iframe") {
			http.Error(w, "This page opens inside BookOrbit.", http.StatusForbidden)
			return
		}
		if !bookOrbitFrame && !ownRequest(r) && (mode != "navigate" || dest != "document") {
			// Another site loading a page as an image, script or frame: answered without counting.
			http.Error(w, "Pages of the hub cannot be embedded.", http.StatusForbidden)
			return
		}
		if !s.allow(w, r, visitOf(r).ipKey, s.rule("page", s.cfg.Limits.PagesPerIPMinute, time.Minute)) {
			return
		}
		if !bookOrbitFrame {
			s.loadUser(r)
		}
		h(w, r)
	}
}

// post wraps a form: sent from one of the hub's own pages, limited per address.
func (s *Server) post(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		visitOf(r).route = r.Pattern
		if !s.sameOrigin(r) {
			if r.Header.Get("Sec-Fetch-Site") == "" {
				s.strike(r, "cross-site")
			}
			s.fail(w, r, http.StatusForbidden, "This form was not sent from this site.")
			return
		}
		if !s.allow(w, r, visitOf(r).ipKey, s.rule("post", s.cfg.Limits.PostsPerIPMinute, time.Minute)) {
			return
		}
		s.loadUser(r)
		h(w, r)
	}
}

// sameOrigin is a request the browser says came from the hub's own pages.
func (s *Server) sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin"
	}
	origin := s.cfg.PublicURL.Scheme + "://" + s.cfg.PublicURL.Host
	if o := r.Header.Get("Origin"); o != "" {
		return o == origin
	}
	if ref, err := url.Parse(r.Header.Get("Referer")); err == nil && ref.Host != "" {
		return ref.Scheme+"://"+ref.Host == origin
	}
	return false
}
