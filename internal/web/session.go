package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// cookieName gets the __Host- prefix over HTTPS: the browser then refuses to let any other site
// or subdomain set or read it.
func (s *Server) cookieName(name string) string {
	if s.cfg.Secure() {
		return "__Host-" + name
	}
	return name
}

func (s *Server) setCookie(w http.ResponseWriter, name, value string, maxAge time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookieName(name),
		Value:    value,
		Path:     "/",
		MaxAge:   int(maxAge.Seconds()),
		HttpOnly: true,
		Secure:   s.cfg.Secure(),
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(name), Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.cfg.Secure(), SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) cookie(r *http.Request, name string) string {
	c, err := r.Cookie(s.cookieName(name))
	if err != nil {
		return ""
	}
	return c.Value
}

// loadUser finds who is signed in, if anybody.
func (s *Server) loadUser(r *http.Request) {
	v := visitOf(r)
	token := s.cookie(r, "session")
	if token == "" {
		return
	}
	user, err := s.store.SessionUser(r.Context(), token)
	if err != nil {
		return
	}
	v.user, v.token = user, token
}

// csrfToken ties a form to the session it was shown in.
func (s *Server) csrfToken(r *http.Request) string {
	v := visitOf(r)
	if v.token == "" {
		return ""
	}
	mac := hmac.New(sha256.New, s.csrfKey)
	mac.Write([]byte(v.token))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) validCSRF(r *http.Request, sent string) bool {
	want := s.csrfToken(r)
	return want != "" && hmac.Equal([]byte(want), []byte(sent))
}

// signedIn is the user of a form that needs one, after its CSRF token. It answers the request
// itself when there is none or the token is wrong.
func (s *Server) signedIn(w http.ResponseWriter, r *http.Request, csrf string) bool {
	v := visitOf(r)
	if v.user == nil {
		s.fail(w, r, http.StatusUnauthorized, "Sign in first.")
		return false
	}
	if !s.validCSRF(r, csrf) {
		s.strike(r, "csrf")
		s.fail(w, r, http.StatusForbidden, "This form has expired. Go back, reload the page and try again.")
		return false
	}
	return true
}

// returnPath is a path on this site to go back to, or "/".
func returnPath(value string) string {
	if len(value) == 0 || len(value) > 300 || value[0] != '/' || strings.HasPrefix(value, "//") || strings.ContainsAny(value, "\\\r\n\t") {
		return "/"
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "/"
	}
	return u.RequestURI()
}
