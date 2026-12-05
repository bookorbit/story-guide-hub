package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bookorbit/story-guide-hub/internal/blobs"
	"github.com/bookorbit/story-guide-hub/internal/config"
	"github.com/bookorbit/story-guide-hub/internal/hub"
	"github.com/bookorbit/story-guide-hub/internal/store"
)

const host = "hub.test"

// fakeGitHub plays GitHub: it remembers which challenge each code was issued for and only gives
// a token to whoever proves the verifier.
type fakeGitHub struct {
	mu       sync.Mutex
	codes    map[string]codeGrant
	tokens   map[string]store.GitHubAccount
	revoked  []string
	server   *httptest.Server
	clientID string
}

type codeGrant struct {
	challenge string
	account   store.GitHubAccount
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	f := &fakeGitHub{codes: map[string]codeGrant{}, tokens: map[string]store.GitHubAccount{}, clientID: "client-1"}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /login/oauth/access_token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		f.mu.Lock()
		defer f.mu.Unlock()
		grant, ok := f.codes[r.PostForm.Get("code")]
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || r.PostForm.Get("client_secret") != "secret-1" || base64.RawURLEncoding.EncodeToString(sum[:]) != grant.challenge {
			json.NewEncoder(w).Encode(map[string]string{"error": "bad_verification_code"})
			return
		}
		delete(f.codes, r.PostForm.Get("code"))
		token := "gho_" + r.PostForm.Get("code")
		f.tokens[token] = grant.account
		json.NewEncoder(w).Encode(map[string]string{"access_token": token})
	})
	mux.HandleFunc("GET /user", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		account, ok := f.tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		f.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"id": account.ID, "login": account.Login, "avatar_url": "https://avatars.githubusercontent.com/u/1?v=4", "created_at": account.CreatedAt.Format(time.RFC3339)})
	})
	mux.HandleFunc("DELETE /applications/{id}/token", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.revoked = append(f.revoked, body["access_token"])
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)
	return f
}

// fakeTurnstile passes tokens written "ok:<action>" for that action and refuses everything else.
func newFakeTurnstile(t *testing.T) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		token := r.PostForm.Get("response")
		action, ok := strings.CutPrefix(token, "ok:")
		if r.PostForm.Get("secret") != "turnstile-secret" || !ok {
			json.NewEncoder(w).Encode(map[string]any{"success": false, "error-codes": []string{"invalid-input-response"}})
			return
		}
		action, _, _ = strings.Cut(action, "#")
		json.NewEncoder(w).Encode(map[string]any{"success": true, "hostname": host, "action": action, "challenge_ts": time.Now().UTC().Format(time.RFC3339)})
	}))
	t.Cleanup(s.Close)
	return s
}

type site struct {
	t       *testing.T
	server  *Server
	handler http.Handler
	store   *store.Store
	github  *fakeGitHub
	cookies map[string]string
	ip      string
	tokens  int
}

func newSite(t *testing.T, change func(*config.Config)) *site {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	bl, _ := blobs.Open(filepath.Join(dir, "guides"))
	gh := newFakeGitHub(t)
	turnstile := newFakeTurnstile(t)
	env := map[string]string{
		"HUB_PUBLIC_URL": "https://" + host, "HUB_GITHUB_CLIENT_ID": gh.clientID, "HUB_GITHUB_CLIENT_SECRET": "secret-1",
		"HUB_TURNSTILE_SITE_KEY": "site-key", "HUB_TURNSTILE_SECRET": "turnstile-secret", "HUB_MIN_FREE_DISK_BYTES": "0",
		"HUB_TRUSTED_PROXIES": "172.16.0.0/12",
	}
	cfg, err := config.Load(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	cfg.GitHubOAuthURL, cfg.GitHubAPIURL = gh.server.URL, gh.server.URL
	if change != nil {
		change(cfg)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	service := hub.New(st, bl, hub.Config{Languages: cfg.Languages, MaxGuidesPerBook: cfg.MaxGuidesPerBook, MaxStorageBytes: cfg.MaxStorageBytes, ReportsToHide: cfg.ReportsToHide}, log)
	server, err := New(Deps{
		Config: cfg, Store: st, Hub: service, Log: log,
		Captcha: NewTurnstile("turnstile-secret", turnstile.URL, host, false),
		GitHub:  NewGitHub(gh.clientID, "secret-1", gh.server.URL, gh.server.URL),
		Secret:  bytes.Repeat([]byte{7}, 32),
	})
	if err != nil {
		t.Fatal(err)
	}
	return &site{t: t, server: server, handler: server.Handler(), store: st, github: gh, cookies: map[string]string{}, ip: "203.0.113.5"}
}

// captcha is a token that passes once for an action.
func (s *site) captcha(action string) string {
	s.tokens++
	return fmt.Sprintf("ok:%s#%d", action, s.tokens)
}

func (s *site) do(method, target string, body io.Reader, contentType string, headers map[string]string) *httptest.ResponseRecorder {
	s.t.Helper()
	req := httptest.NewRequest(method, "https://"+host+target, body)
	req.RemoteAddr = s.ip + ":40000"
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if method == http.MethodPost {
		req.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	for k, v := range headers {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	for name, value := range s.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		if c.MaxAge < 0 {
			delete(s.cookies, c.Name)
		} else {
			s.cookies[c.Name] = c.Value
		}
	}
	return rec
}

func (s *site) get(target string) *httptest.ResponseRecorder {
	return s.do(http.MethodGet, target, nil, "", nil)
}

func (s *site) post(target string, form url.Values) *httptest.ResponseRecorder {
	return s.do(http.MethodPost, target, strings.NewReader(form.Encode()), "application/x-www-form-urlencoded", nil)
}

func expect(t *testing.T, rec *httptest.ResponseRecorder, status int, contains ...string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d, want %d: %s", rec.Code, status, clipBody(rec.Body.String()))
	}
	seen := rec.Body.String() + told(rec.Body.String())
	for _, text := range contains {
		if !strings.Contains(seen, text) {
			t.Fatalf("body lacks %q: %s", text, clipBody(rec.Body.String()))
		}
	}
}

var pagePattern = regexp.MustCompile(`data-page="([^"]*)"`)

// told is what a page's script is given to draw, as JSON; a response that is no page gives nothing.
func told(body string) string {
	if match := pagePattern.FindStringSubmatch(body); match != nil {
		return html.UnescapeString(match[1])
	}
	return ""
}

func clipBody(body string) string {
	if page := told(body); page != "" {
		body = page
	}
	if len(body) > 1500 {
		return body[:1500]
	}
	return body
}

var csrfPattern = regexp.MustCompile(`"csrf":"([0-9a-f]+)"`)

func (s *site) csrf(page string) string {
	s.t.Helper()
	match := csrfPattern.FindStringSubmatch(told(s.get(page).Body.String()))
	if match == nil {
		s.t.Fatalf("no CSRF token on %s", page)
	}
	return match[1]
}

func (s *site) signIn(login string, age time.Duration) *httptest.ResponseRecorder {
	s.t.Helper()
	rec := s.post("/auth/github", url.Values{"return": {"/upload"}, "cf-turnstile-response": {s.captcha("signin")}})
	if rec.Code != http.StatusSeeOther {
		s.t.Fatalf("start: %d %s", rec.Code, clipBody(rec.Body.String()))
	}
	location, _ := url.Parse(rec.Header().Get("Location"))
	q := location.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("client_id") != "client-1" || q.Get("redirect_uri") != "https://"+host+"/auth/github/callback" {
		s.t.Fatalf("authorize URL %s", location)
	}
	code := "code-" + login
	s.github.mu.Lock()
	s.github.codes[code] = codeGrant{challenge: q.Get("code_challenge"), account: store.GitHubAccount{ID: githubID(login), Login: login, CreatedAt: time.Now().Add(-age)}}
	s.github.mu.Unlock()
	return s.get("/auth/github/callback?" + url.Values{"code": {code}, "state": {q.Get("state")}}.Encode())
}

func githubID(login string) int64 { return int64(len(login)*1000 + int(login[0])) }

func sampleFile(t *testing.T) []byte {
	data, err := os.ReadFile("../guidefile/testdata/a-study-in-scarlet-v1.storyguide")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func (s *site) upload(csrf, captcha string, file []byte) *httptest.ResponseRecorder {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	w.WriteField("csrf", csrf)
	w.WriteField("cf-turnstile-response", captcha)
	part, _ := w.CreateFormFile("file", "guide.storyguide")
	part.Write(file)
	w.Close()
	return s.do(http.MethodPost, "/upload", &body, w.FormDataContentType(), nil)
}

var publishedID = regexp.MustCompile(`"guide":\{"id":"([a-z0-9]{10})"`)

func (s *site) publish(t *testing.T) string {
	t.Helper()
	rec := s.upload(s.csrf("/upload"), s.captcha("upload"), sampleFile(t))
	expect(t, rec, http.StatusOK, "Published")
	return publishedID.FindStringSubmatch(told(rec.Body.String()))[1]
}

func TestPagesAreLockedDown(t *testing.T) {
	s := newSite(t, nil)
	rec := s.get("/")
	expect(t, rec, http.StatusOK, `"page":"home"`, `<div id="app"`, `<link rel="icon" href="/static/bookorbit-emerald.png?v=`)
	csp := rec.Header().Get("Content-Security-Policy")
	for _, part := range []string{"default-src 'none'", "script-src 'self' https://challenges.cloudflare.com", "font-src 'self'", "frame-ancestors 'none'", "form-action 'self' " + s.github.server.URL} {
		if !strings.Contains(csp, part) {
			t.Errorf("CSP lacks %q: %s", part, csp)
		}
	}
	for header, want := range map[string]string{"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY", "Strict-Transport-Security": "max-age=63072000; includeSubDomains"} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q", header, got)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "https://evil.test/", nil)
	other := httptest.NewRecorder()
	s.handler.ServeHTTP(other, req)
	if other.Code != http.StatusMisdirectedRequest {
		t.Fatalf("other host: %d", other.Code)
	}
	icon := s.get("/static/bookorbit-emerald.png")
	expect(t, icon, http.StatusOK)
	if got := icon.Header().Get("Content-Type"); got != "image/png" {
		t.Errorf("icon Content-Type = %q", got)
	}
	expect(t, s.get("/static/"), http.StatusNotFound)
	expect(t, s.get("/static/..%2ftemplates%2fpage.html"), http.StatusNotFound)
	expect(t, s.get("/healthz"), http.StatusOK, "ok")
}

func TestBookOrbitFrameHasNoSessionData(t *testing.T) {
	s := newSite(t, nil)
	s.signIn("ann", 400*24*time.Hour)
	expect(t, s.get("/bookorbit/frame"), http.StatusForbidden)
	frame := s.do(http.MethodGet, "/bookorbit/frame", nil, "", map[string]string{
		"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "iframe",
	})
	expect(t, frame, http.StatusOK, `"page":"bookorbit-frame"`, `"captcha":"upload"`)
	if frame.Header().Get("X-Frame-Options") != "" || !strings.Contains(frame.Header().Get("Content-Security-Policy"), "frame-ancestors http: https:") {
		t.Fatalf("frame headers = %v", frame.Header())
	}
	for _, field := range []string{`"user":`, `"csrf":`} {
		if strings.Contains(told(frame.Body.String()), field) {
			t.Errorf("frame exposes %s", field)
		}
	}
	upload := s.get("/upload")
	expect(t, upload, http.StatusOK, `"captcha":"upload"`, `"csrf":`)
	if upload.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("upload frame policy = %v", upload.Header())
	}
}

func TestBookOrbitConnectionPublishesWithProofAndHumanCheck(t *testing.T) {
	s := newSite(t, nil)
	decode := func(rec *httptest.ResponseRecorder) bookOrbitResultView {
		t.Helper()
		var page struct{ Data bookOrbitResultView }
		if err := json.Unmarshal([]byte(told(rec.Body.String())), &page); err != nil {
			t.Fatal(err)
		}
		return page.Data
	}
	start := s.post("/bookorbit/start", url.Values{"origin": {"https://books.example"}})
	expect(t, start, http.StatusOK)
	pair := decode(start)
	if pair.Pair == "" || pair.Proof == "" {
		t.Fatal("missing pairing details")
	}
	redeem := url.Values{"pair": {pair.Pair}, "proof": {pair.Proof}}
	connect := "/bookorbit/connect?pair=" + pair.Pair
	expect(t, s.get(connect), http.StatusSeeOther)
	expect(t, s.post("/bookorbit/redeem", redeem), http.StatusAccepted)
	s.signIn("ann", 400*24*time.Hour)
	expect(t, s.get(connect), http.StatusOK, `"page":"bookorbit-connect"`)
	csrf := s.csrf(connect)
	expect(t, s.post("/bookorbit/connect", url.Values{"csrf": {csrf}, "pair": {pair.Pair}}), http.StatusOK, `"connected":true`)
	expect(t, s.post("/bookorbit/redeem", url.Values{"pair": {pair.Pair}, "proof": {"wrong"}}), http.StatusGone)
	approved := s.post("/bookorbit/redeem", redeem)
	expect(t, approved, http.StatusOK, `"login":"ann"`)
	grant := decode(approved).Grant
	if grant == "" {
		t.Fatal("missing grant")
	}
	expect(t, s.post("/bookorbit/redeem", redeem), http.StatusGone)

	publish := func(site, token, captcha string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		w.WriteField("cf-turnstile-response", captcha)
		part, _ := w.CreateFormFile("file", "guide.storyguide")
		part.Write(sampleFile(t))
		w.Close()
		return s.do(http.MethodPost, "/bookorbit/publish", &body, w.FormDataContentType(), map[string]string{
			"Authorization": "Bearer " + token, "Sec-Fetch-Site": site,
		})
	}
	expect(t, publish("cross-site", grant, s.captcha("upload")), http.StatusForbidden)
	expect(t, publish("same-origin", "invalid", s.captcha("upload")), http.StatusUnauthorized)
	expect(t, publish("same-origin", grant, s.captcha("guide")), http.StatusForbidden, "human check")
	published := publish("same-origin", grant, s.captcha("upload"))
	expect(t, published, http.StatusOK, `"outcome":"published"`, `"public":true`)
	id := publishedID.FindStringSubmatch(told(published.Body.String()))[1]
	status := func() *httptest.ResponseRecorder {
		body := strings.NewReader(url.Values{"guide": {id}}.Encode())
		return s.do(http.MethodPost, "/bookorbit/status", body, "application/x-www-form-urlencoded", map[string]string{
			"Authorization": "Bearer " + grant,
		})
	}
	expect(t, status(), http.StatusOK, `"state":"public"`)
	expect(t, s.post("/auth/logout", url.Values{"csrf": {csrf}}), http.StatusSeeOther)
	expect(t, status(), http.StatusUnauthorized, `"state":"disconnected"`)
}

func TestSignInWithGitHub(t *testing.T) {
	s := newSite(t, nil)
	expect(t, s.get("/signin"), http.StatusOK, "challenges.cloudflare.com/turnstile", `"captcha":"signin"`, `"siteKey":"site-key"`)
	expect(t, s.post("/auth/github", url.Values{"cf-turnstile-response": {"forged"}}), http.StatusForbidden, "human check")
	expect(t, s.post("/auth/github", url.Values{"cf-turnstile-response": {s.captcha("upload")}}), http.StatusForbidden)

	rec := s.post("/auth/github", url.Values{"cf-turnstile-response": {s.captcha("signin")}})
	location, _ := url.Parse(rec.Header().Get("Location"))
	expect(t, s.get("/auth/github/callback?code=x&state=wrong-"+location.Query().Get("state")), http.StatusBadRequest)

	rec = s.signIn("ann", 400*24*time.Hour)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/upload" {
		t.Fatalf("callback: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	var session *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "__Host-session" {
			session = c
		}
	}
	if session == nil || !session.HttpOnly || !session.Secure || session.SameSite != http.SameSiteLaxMode || session.Path != "/" {
		t.Fatalf("session cookie %+v", session)
	}
	expect(t, s.get("/upload"), http.StatusOK, `"csrf":"`, `"captcha":"upload"`, `"user":{"login":"ann"`)
	time.Sleep(100 * time.Millisecond)
	s.github.mu.Lock()
	revoked := len(s.github.revoked)
	s.github.mu.Unlock()
	if revoked != 1 {
		t.Fatalf("%d tokens given back", revoked)
	}

	csrf := s.csrf("/me")
	forged := "0" + csrf[1:]
	if csrf[0] == '0' {
		forged = "1" + csrf[1:]
	}
	expect(t, s.post("/auth/logout", url.Values{"csrf": {forged}}), http.StatusForbidden)
	expect(t, s.post("/auth/logout", url.Values{"csrf": {csrf}}), http.StatusSeeOther)
	expect(t, s.get("/me"), http.StatusSeeOther)
}

func TestNewAccountsWaitUnlessExempt(t *testing.T) {
	s := newSite(t, nil)
	expect(t, s.signIn("newbie", 5*24*time.Hour), http.StatusForbidden, "too new", "25 days")
	s.store.Exempt(context.Background(), githubID("newbie"))
	expect(t, s.signIn("newbie", 5*24*time.Hour), http.StatusSeeOther)
}

func TestBannedAccountsCannotSignIn(t *testing.T) {
	s := newSite(t, nil)
	s.signIn("ann", 400*24*time.Hour)
	user, _ := s.store.UserByLogin(context.Background(), "ann")
	s.store.SetBanned(context.Background(), user.ID, true, "spam")
	expect(t, s.get("/me"), http.StatusSeeOther)
	expect(t, s.signIn("ann", 400*24*time.Hour), http.StatusForbidden, "cannot sign in")
}

func TestPublishDownloadConfirmReport(t *testing.T) {
	// One account sends more uploads here than an hour normally allows.
	s := newSite(t, func(c *config.Config) { c.Limits.UploadsPerUserHour = 20 })
	signedOut := s.get("/upload")
	expect(t, signedOut, http.StatusOK, `"page":"upload"`)
	if page := told(signedOut.Body.String()); strings.Contains(page, `"user"`) || strings.Contains(page, `"csrf"`) {
		t.Fatalf("signed out: %s", page)
	}
	s.signIn("ann", 400*24*time.Hour)
	csrf := s.csrf("/upload")
	expect(t, s.upload("bad", s.captcha("upload"), sampleFile(t)), http.StatusForbidden, "expired")
	expect(t, s.upload(csrf, s.captcha("guide"), sampleFile(t)), http.StatusForbidden, "human check")
	token := s.captcha("upload")
	rec := s.upload(csrf, token, sampleFile(t))
	expect(t, rec, http.StatusOK, "Published", `"outcome":"published"`, `"public":true`, `"fixesRemoved":2`)
	expect(t, s.upload(csrf, token, sampleFile(t)), http.StatusForbidden, "human check")
	expect(t, s.upload(csrf, s.captcha("upload"), []byte("hello")), http.StatusUnprocessableEntity, "not a .storyguide file")
	expect(t, s.upload(csrf, s.captcha("upload"), bytes.Repeat([]byte("x"), 3<<20)), http.StatusRequestEntityTooLarge)
	id := publishedID.FindStringSubmatch(told(rec.Body.String()))[1]

	page := s.get("/guides/" + id)
	expect(t, page, http.StatusOK, "A Study in Scarlet", "Arthur Conan Doyle", `"own":true`, `"captcha":"guide"`, `{"name":"careful-model","role":"careful"}`, "fast-model")
	if strings.Contains(page.Body.String()+told(page.Body.String()), "Doctor of Medicine") {
		t.Fatal("the page shows what is in the guide")
	}
	expect(t, s.get("/guides/"+id+"/download"), http.StatusSeeOther)
	expect(t, s.post("/guides/"+id+"/download", url.Values{"cf-turnstile-response": {"forged"}}), http.StatusForbidden)
	download := s.post("/guides/"+id+"/download", url.Values{"cf-turnstile-response": {s.captcha("guide")}})
	expect(t, download, http.StatusOK)
	if download.Header().Get("Content-Type") != "application/gzip" || !strings.HasPrefix(download.Header().Get("Content-Disposition"), `attachment; filename="a-study-in-scarlet-`+id) {
		t.Fatalf("headers %v", download.Header())
	}
	if sum := sha256.Sum256(download.Body.Bytes()); fmt.Sprintf("%x", sum) != download.Header().Get("X-Content-SHA256") {
		t.Fatal("the file does not match its hash")
	}
	s.post("/guides/"+id+"/download", url.Values{"cf-turnstile-response": {s.captcha("guide")}})
	if err := s.server.FlushDownloads(context.Background()); err != nil {
		t.Fatal(err)
	}
	g, _ := s.store.GuideByPublicID(context.Background(), id)
	if g.Downloads != 1 {
		t.Fatalf("%d downloads counted", g.Downloads)
	}

	csrf = s.csrf("/guides/" + id)
	expect(t, s.post("/guides/"+id+"/confirm", url.Values{"csrf": {csrf}, "cf-turnstile-response": {s.captcha("guide")}, "on": {"1"}}), http.StatusForbidden, "own guide")

	bob := newVisitor(s)
	bob.signIn("bob", 400*24*time.Hour)
	csrf = bob.csrf("/guides/" + id)
	expect(t, bob.post("/guides/"+id+"/confirm", url.Values{"csrf": {csrf}, "on": {"1"}}), http.StatusForbidden, "human check")
	expect(t, bob.post("/guides/"+id+"/confirm", url.Values{"csrf": {csrf}, "cf-turnstile-response": {bob.captcha("guide")}, "on": {"1"}}), http.StatusSeeOther)
	expect(t, bob.get("/guides/"+id+"?notice=confirmed"), http.StatusOK, `"confirmations":1`, `"confirmed":true`, "Your confirmation helps")
	expect(t, bob.post("/guides/"+id+"/report", url.Values{"csrf": {csrf}, "cf-turnstile-response": {bob.captcha("guide")}, "reason": {"<script>"}}), http.StatusBadRequest)
	expect(t, bob.post("/guides/"+id+"/report", url.Values{"csrf": {csrf}, "cf-turnstile-response": {bob.captcha("guide")}, "reason": {"spoilers"}}), http.StatusSeeOther)
	expect(t, bob.get("/guides/"+id), http.StatusOK, `"reported":true`)
	expect(t, bob.post("/guides/"+id+"/remove", url.Values{"csrf": {csrf}}), http.StatusForbidden)

	expect(t, s.get("/search?q=scarlet"), http.StatusOK, `"title":"A Study in Scarlet"`, `{"name":"careful-model","role":"careful"}`)
	hostile := s.get("/search?q=%22%3E%3Cscript%3Ealert(1)%3C%2Fscript%3E").Body.String()
	var echoed struct{ Data struct{ Query string } }
	if err := json.Unmarshal([]byte(told(hostile)), &echoed); err != nil || echoed.Data.Query != `"><script>alert(1)</script>` {
		t.Fatalf("query %q, %v", echoed.Data.Query, err)
	}
	if strings.Contains(hostile, "<script>alert(1)") {
		t.Fatal("the search words reached the page as markup")
	}
	expect(t, s.get("/books/"+g.BookPublicID), http.StatusOK, `"publisher":"ann"`, "careful-model", `{"name":"fast-model","role":"fast"}`)

	csrf = s.csrf("/guides/" + id)
	expect(t, s.post("/guides/"+id+"/remove", url.Values{"csrf": {csrf}}), http.StatusSeeOther)
	expect(t, s.get("/guides/"+id), http.StatusGone)
}

func TestPagesAreToldOnlyWhatTheyShow(t *testing.T) {
	s := newSite(t, nil)
	s.signIn("ann", 400*24*time.Hour)
	id := s.publish(t)
	g, err := s.store.GuideByPublicID(context.Background(), id)
	if err != nil || g.ContentHash == "" || g.FileHash == "" {
		t.Fatalf("guide %v: %v", g, err)
	}
	for _, target := range []string{"/", "/search?q=scarlet", "/books/" + g.BookPublicID, "/guides/" + id, "/upload", "/me", "/about"} {
		page := told(s.get(target).Body.String())
		if page == "" {
			t.Fatalf("%s is no page", target)
		}
		for _, hidden := range []string{g.ContentHash, g.FileHash, `"ID"`, `"UserID"`, `"GitHubID"`, `"StatusReason"`, `"StrikesToBlock"`, "Doctor of Medicine"} {
			if strings.Contains(page, hidden) {
				t.Errorf("%s is told %q", target, hidden)
			}
		}
	}
}

func newVisitor(s *site) *site {
	other := *s
	other.cookies = map[string]string{}
	other.ip = "198.51.100.7"
	return &other
}

func TestHeldGuidesAreForTheirPublisherOnly(t *testing.T) {
	s := newSite(t, nil)
	s.signIn("ann", 400*24*time.Hour)
	id := s.publish(t)
	if err := s.store.Hide(context.Background(), id, "moderator"); err != nil {
		t.Fatal(err)
	}
	expect(t, s.get("/guides/"+id), http.StatusOK, `"status":"hidden"`, `"heldBecause":"a moderator is looking at it"`)
	visitor := newVisitor(s)
	expect(t, visitor.get("/guides/"+id), http.StatusNotFound)
	expect(t, visitor.post("/guides/"+id+"/download", url.Values{"cf-turnstile-response": {visitor.captcha("guide")}}), http.StatusNotFound)
}

func TestFormsFromOtherSitesAreRefused(t *testing.T) {
	s := newSite(t, nil)
	for _, headers := range []map[string]string{
		{"Sec-Fetch-Site": "cross-site"},
		{"Sec-Fetch-Site": "", "Origin": "https://evil.test"},
		{"Sec-Fetch-Site": "", "Referer": "https://evil.test/page"},
		{"Sec-Fetch-Site": ""},
	} {
		rec := s.do(http.MethodPost, "/auth/github", strings.NewReader("cf-turnstile-response=ok%3Asignin"), "application/x-www-form-urlencoded", headers)
		expect(t, rec, http.StatusForbidden, "not sent from this site")
	}
	rec := s.do(http.MethodPost, "/auth/github", strings.NewReader("cf-turnstile-response=ok%3Asignin%23x"), "application/x-www-form-urlencoded", map[string]string{"Sec-Fetch-Site": "", "Origin": "https://" + host})
	expect(t, rec, http.StatusSeeOther)
}

func TestLimitsAndBlocks(t *testing.T) {
	s := newSite(t, func(c *config.Config) {
		c.Limits.PagesPerIPMinute = 5
		c.Limits.StrikesToBlock = 3
	})
	for i := 0; i < 5; i++ {
		expect(t, s.get("/about"), http.StatusOK)
	}
	rec := s.get("/about")
	expect(t, rec, http.StatusTooManyRequests, "too often")
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}
	expect(t, newVisitor(s).get("/about"), http.StatusOK)
	for i := 0; i < 4; i++ {
		s.get("/about")
	}
	expect(t, s.get("/healthz"), http.StatusTooManyRequests, "Try again later")
}

func TestOnlyTrustedProxiesSayWhoIsAsking(t *testing.T) {
	s := newSite(t, func(c *config.Config) { c.Limits.PagesPerIPMinute = 1 })
	s.ip = "172.18.0.2"
	from := func(real string) *httptest.ResponseRecorder {
		return s.do(http.MethodGet, "/about", nil, "", map[string]string{"X-Real-IP": real})
	}
	expect(t, from("203.0.113.10"), http.StatusOK)
	expect(t, from("203.0.113.11"), http.StatusOK)
	expect(t, from("203.0.113.10"), http.StatusTooManyRequests)

	s.ip = "198.51.100.20"
	expect(t, from("203.0.113.12"), http.StatusOK)
	expect(t, from("203.0.113.13"), http.StatusTooManyRequests)
}

func TestBannedAddresses(t *testing.T) {
	s := newSite(t, nil)
	ctx := context.Background()
	if err := s.store.BanIP(ctx, netip.MustParsePrefix("203.0.113.0/24"), "abuse", nil); err != nil {
		t.Fatal(err)
	}
	server, err := New(Deps{
		Config: s.server.cfg, Store: s.store, Hub: s.server.hub, Log: s.server.log,
		Captcha: s.server.captcha, GitHub: s.server.github, Secret: bytes.Repeat([]byte{7}, 32),
	})
	if err != nil {
		t.Fatal(err)
	}
	s.handler = server.Handler()
	// Persisted bans apply before the background loop starts.
	expect(t, s.get("/"), http.StatusForbidden)
	expect(t, newVisitor(s).get("/"), http.StatusOK)
}

func TestReturnPaths(t *testing.T) {
	cases := map[string]string{
		"/upload": "/upload", "/guides/abc?x=1": "/guides/abc?x=1", "//evil.test": "/", "https://evil.test": "/",
		"/\\evil.test": "/", "": "/", "upload": "/", "/a\r\nSet-Cookie: x": "/",
	}
	for in, want := range cases {
		if got := returnPath(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestOtherSitesCannotGetAVisitorBlocked(t *testing.T) {
	s := newSite(t, func(c *config.Config) {
		c.Limits.PagesPerIPMinute = 2
		c.Limits.PostsPerIPMinute = 2
		c.Limits.StrikesToBlock = 2
	})
	embedded := map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Dest": "image"}
	for i := 0; i < 20; i++ {
		expect(t, s.do(http.MethodGet, "/about", nil, "", embedded), http.StatusForbidden)
		s.do(http.MethodPost, "/auth/github", strings.NewReader(""), "application/x-www-form-urlencoded", map[string]string{"Sec-Fetch-Site": "cross-site"})
	}
	linked := map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}
	for i := 0; i < 10; i++ {
		s.do(http.MethodGet, "/about", nil, "", linked)
	}
	expect(t, s.do(http.MethodGet, "/about", nil, "", map[string]string{"Sec-Fetch-Site": "none", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}), http.StatusTooManyRequests, "too often")
	if _, blocked := s.server.penalty.Blocked(s.ip); blocked {
		t.Fatal("another site got the visitor blocked")
	}
}

func TestOneSignInPerHourAllowsOneCompleteSignIn(t *testing.T) {
	s := newSite(t, func(c *config.Config) {
		c.Limits.SignInsPerIPHour = 1
	})
	expect(t, s.signIn("ann", grown), http.StatusSeeOther)
	expect(t, s.post("/auth/github", url.Values{"cf-turnstile-response": {s.captcha("signin")}}), http.StatusTooManyRequests)
}

func TestDownloadFlushRetriesFailedWrite(t *testing.T) {
	s := newSite(t, nil)
	s.signIn("ann", grown)
	ctx := context.Background()
	id := s.publish(t)
	g, err := s.store.GuideByPublicID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	s.server.downloads.count(g.ID, "192.0.2.10", "2026-01-01")
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.server.FlushDownloads(canceled); err == nil {
		t.Fatal("expected the canceled flush to fail")
	}
	s.server.downloads.count(g.ID, "192.0.2.11", "2026-01-01")
	for range 2 {
		if err := s.server.FlushDownloads(ctx); err != nil {
			t.Fatal(err)
		}
	}
	g, err = s.store.GuideByPublicID(ctx, id)
	if err != nil || g.Downloads != 2 {
		t.Fatalf("expected two recorded downloads: %+v, %v", g, err)
	}
}
