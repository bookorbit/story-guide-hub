package web

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

const oauthCookieTTL = 10 * time.Minute

// oauthState travels in a signed cookie between starting a sign-in and GitHub sending the person
// back, so the hub keeps nothing for sign-ins that are never finished.
type oauthState struct {
	State    string `json:"s"`
	Verifier string `json:"v"`
	Return   string `json:"r"`
	Expires  int64  `json:"e"`
}

func randomText(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Server) sign(payload []byte) string {
	mac := hmac.New(sha256.New, s.oauthKey)
	mac.Write(payload)
	return base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *Server) unsign(value string) ([]byte, bool) {
	data, sig, ok := strings.Cut(value, ".")
	if !ok {
		return nil, false
	}
	payload, err1 := base64.RawURLEncoding.DecodeString(data)
	got, err2 := base64.RawURLEncoding.DecodeString(sig)
	if err1 != nil || err2 != nil {
		return nil, false
	}
	mac := hmac.New(sha256.New, s.oauthKey)
	mac.Write(payload)
	return payload, hmac.Equal(got, mac.Sum(nil))
}

func (s *Server) callbackURL() string {
	return s.cfg.PublicURL.String() + "/auth/github/callback"
}

func (s *Server) signInPage(w http.ResponseWriter, r *http.Request) {
	if visitOf(r).user != nil {
		http.Redirect(w, r, returnPath(r.URL.Query().Get("return")), http.StatusSeeOther)
		return
	}
	s.render(w, r, http.StatusOK, "signin", pageData{
		Title:   "Sign in",
		Captcha: "signin",
		Data:    signInView{Return: returnPath(r.URL.Query().Get("return")), MinAgeDays: int(s.cfg.MinAccountAge.Hours() / 24)},
	})
}

// signInStart sends somebody who passed the human check to GitHub.
func (s *Server) signInStart(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "The form could not be read.")
		return
	}
	if !s.allow(w, r, visitOf(r).ipKey, s.rule("signin", s.cfg.Limits.SignInsPerIPHour, time.Hour)) {
		return
	}
	if !s.captchaPassed(w, r, r.PostForm.Get("cf-turnstile-response"), "signin") {
		return
	}
	state := oauthState{State: randomText(32), Verifier: randomText(48), Return: returnPath(r.PostForm.Get("return")), Expires: s.now().Add(oauthCookieTTL).Unix()}
	payload, _ := json.Marshal(state)
	s.setCookie(w, "oauth", s.sign(payload), oauthCookieTTL)
	sum := sha256.Sum256([]byte(state.Verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	http.Redirect(w, r, s.github.AuthorizeURL(state.State, challenge, s.callbackURL()), http.StatusSeeOther)
}

// signInCallback is where GitHub sends somebody back. Only the browser that started the sign-in
// has the cookie whose state and verifier finish it.
func (s *Server) signInCallback(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, visitOf(r).ipKey, s.rule("signin-callback", s.cfg.Limits.SignInsPerIPHour, time.Hour)) {
		return
	}
	cookie := s.cookie(r, "oauth")
	s.clearCookie(w, "oauth")
	q := r.URL.Query()
	if q.Get("error") != "" {
		s.fail(w, r, http.StatusBadRequest, "Sign-in was cancelled on GitHub.")
		return
	}
	payload, ok := s.unsign(cookie)
	var state oauthState
	if !ok || json.Unmarshal(payload, &state) != nil || s.now().Unix() > state.Expires ||
		!hmac.Equal([]byte(state.State), []byte(q.Get("state"))) || q.Get("code") == "" || len(q.Get("code")) > 200 {
		s.strike(r, "oauth-state")
		s.fail(w, r, http.StatusBadRequest, "This sign-in link is not valid any more. Start again.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	token, err := s.github.Exchange(ctx, q.Get("code"), state.Verifier, s.callbackURL())
	if err != nil {
		s.githubFailed(w, r, "exchange", err)
		return
	}
	account, err := s.github.User(ctx, token)
	go func() {
		revokeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.github.Revoke(revokeCtx, token); err != nil {
			s.log.Warn("[github.revoke] [fail] - could not give a token back", "errorClass", fmt.Sprintf("%T", err), "error", err.Error())
		}
	}()
	if err != nil {
		s.githubFailed(w, r, "user", err)
		return
	}
	if existing, err := s.store.UserByGitHubID(r.Context(), account.ID); err == nil && existing.Banned {
		s.fail(w, r, http.StatusForbidden, "This account cannot sign in to the hub.")
		return
	}
	if age := s.now().Sub(account.CreatedAt); age < s.cfg.MinAccountAge {
		exempt, err := s.store.IsExempt(r.Context(), account.ID)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		if !exempt {
			days := int(math.Ceil((s.cfg.MinAccountAge - age).Hours() / 24))
			s.fail(w, r, http.StatusForbidden, fmt.Sprintf("Your GitHub account is too new to publish. Accounts must be %d days old; try again in %d days.",
				int(s.cfg.MinAccountAge.Hours()/24), days))
			return
		}
	}
	user, err := s.store.SignIn(r.Context(), account)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	session, err := s.store.NewSession(r.Context(), user.ID, s.cfg.SessionTTL)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.setCookie(w, "session", session, s.cfg.SessionTTL)
	s.log.Info("[user.signin] [end] - signed in", "user", user.ID)
	http.Redirect(w, r, returnPath(state.Return), http.StatusSeeOther)
}

func (s *Server) githubFailed(w http.ResponseWriter, r *http.Request, step string, err error) {
	s.log.Warn("[user.signin] [fail] - GitHub sign-in failed", "step", step, "errorClass", fmt.Sprintf("%T", errors.Unwrap(err)), "error", err.Error())
	s.fail(w, r, http.StatusBadGateway, "GitHub did not confirm the sign-in. Start again.")
}

func (s *Server) signOut(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "The form could not be read.")
		return
	}
	if !s.signedIn(w, r, r.PostForm.Get("csrf")) {
		return
	}
	if err := s.store.EndSession(r.Context(), visitOf(r).token); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.clearCookie(w, "session")
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
