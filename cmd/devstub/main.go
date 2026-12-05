// Command devstub stands in for GitHub and for Turnstile's check, so the hub can be run and clicked
// through on a laptop. It is for local development only: it listens on 127.0.0.1, signs everybody
// in as whoever they ask to be, and passes every human check. The hub only accepts it with
// HUB_DEV=1, which itself only works on localhost.
package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type grant struct {
	challenge string
	login     string
	ageDays   int
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8090", "where to listen")
	flag.Parse()
	var mu sync.Mutex
	codes := map[string]grant{}
	tokens := map[string]grant{}
	next := 0

	mux := http.NewServeMux()
	mux.HandleFunc("GET /login/oauth/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><title>Dev sign-in</title><body style="font-family:sans-serif;max-width:30rem;margin:3rem auto">
<h1>Dev stand-in for GitHub</h1><form method="post" action="/login/oauth/authorize">
<input type="hidden" name="q" value="%s">
<p><label>Login <input name="login" value="dev-reader"></label></p>
<p><label>Account age in days <input name="age" value="365" type="number"></label></p>
<p><button>Authorize</button> <button name="deny" value="1">Cancel</button></p></form>`, html.EscapeString(q.Encode()))
	})
	mux.HandleFunc("POST /login/oauth/authorize", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		q, _ := url.ParseQuery(r.PostForm.Get("q"))
		back, _ := url.Parse(q.Get("redirect_uri"))
		answer := url.Values{"state": {q.Get("state")}}
		if r.PostForm.Get("deny") != "" {
			answer.Set("error", "access_denied")
		} else {
			age, _ := strconv.Atoi(r.PostForm.Get("age"))
			mu.Lock()
			next++
			code := fmt.Sprintf("dev-code-%d", next)
			codes[code] = grant{challenge: q.Get("code_challenge"), login: r.PostForm.Get("login"), ageDays: age}
			mu.Unlock()
			answer.Set("code", code)
		}
		back.RawQuery = answer.Encode()
		http.Redirect(w, r, back.String(), http.StatusFound)
	})
	mux.HandleFunc("POST /login/oauth/access_token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		mu.Lock()
		defer mu.Unlock()
		g, ok := codes[r.PostForm.Get("code")]
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
			json.NewEncoder(w).Encode(map[string]string{"error": "bad_verification_code"})
			return
		}
		delete(codes, r.PostForm.Get("code"))
		token := "dev-token-" + r.PostForm.Get("code")
		tokens[token] = g
		json.NewEncoder(w).Encode(map[string]string{"access_token": token})
	})
	mux.HandleFunc("GET /user", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		g, ok := tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		id := int64(0)
		for _, c := range g.login {
			id = id*31 + int64(c)
		}
		json.NewEncoder(w).Encode(map[string]any{
			"id": id&0xffffffff + 1, "login": g.login, "avatar_url": "",
			"created_at": time.Now().AddDate(0, 0, -g.ageDays).UTC().Format(time.RFC3339),
		})
	})
	mux.HandleFunc("DELETE /applications/{id}/token", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /turnstile/v0/siteverify", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		json.NewEncoder(w).Encode(map[string]any{"success": r.PostForm.Get("response") != "", "hostname": "localhost", "challenge_ts": time.Now().UTC().Format(time.RFC3339)})
	})
	log.Printf("dev stand-in for GitHub and Turnstile on http://%s", *addr)
	log.Fatal(http.ListenAndServe(*addr, mux))
}
