package web

import (
	"container/list"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/bookorbit/story-guide-hub/internal/store"
)

const bookOrbitGrant = "bookorbit:publish:"

var guidePublicID = regexp.MustCompile(`^[a-z0-9]{10}$`)

type bookOrbitPair struct {
	id, proof, grant, login, origin string
	expires                         time.Time
}

type bookOrbitConnections struct {
	mu    sync.Mutex
	pairs map[string]*list.Element
	order list.List
}

func newBookOrbitConnections() *bookOrbitConnections {
	return &bookOrbitConnections{pairs: make(map[string]*list.Element)}
}

func (c *bookOrbitConnections) forget(el *list.Element) {
	delete(c.pairs, el.Value.(*bookOrbitPair).id)
	c.order.Remove(el)
}

// lookup is used under the lock. Expired and redeemed codes have no further effect.
func (c *bookOrbitConnections) lookup(id string, now time.Time) *list.Element {
	el := c.pairs[id]
	if el != nil {
		if !now.Before(el.Value.(*bookOrbitPair).expires) {
			c.forget(el)
			return nil
		}
		c.order.MoveToFront(el)
	}
	return el
}

func (s *Server) bookOrbitFrame(w http.ResponseWriter, _ *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", strings.Replace(h.Get("Content-Security-Policy"), "frame-ancestors 'none'", "frame-ancestors http: https:", 1))
	h.Del("X-Frame-Options")
	h.Set("Referrer-Policy", "no-referrer")
	s.writePage(w, http.StatusOK, pageData{
		Page: "bookorbit-frame", Title: "Story Guide Hub human check", Captcha: "upload", SiteKey: s.cfg.TurnstileSiteKey,
	})
}

func (s *Server) bookOrbitStart(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, visitOf(r).ipKey, s.rule("bookorbit-start", 15, time.Hour)) || !s.readSmallForm(w, r) {
		return
	}
	origin := r.PostForm.Get("origin")
	u, err := url.Parse(origin)
	if err != nil || len(origin) > 300 || (u.Scheme != "https" && u.Scheme != "http") ||
		u.Hostname() == "" || origin != u.Scheme+"://"+u.Host {
		s.bookOrbitReply(w, http.StatusBadRequest, bookOrbitResultView{})
		return
	}
	c := s.bookOrbit
	pair := bookOrbitPair{id: randomText(18), proof: randomText(32), origin: origin, expires: s.now().Add(10 * time.Minute)}
	c.mu.Lock()
	if c.order.Len() >= 512 {
		c.forget(c.order.Back())
	}
	c.pairs[pair.id] = c.order.PushFront(&pair)
	view := bookOrbitResultView{Pair: pair.id, Proof: pair.proof}
	c.mu.Unlock()
	s.bookOrbitReply(w, http.StatusOK, view)
}

func (s *Server) bookOrbitConnect(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("pair")
	c := s.bookOrbit
	c.mu.Lock()
	el := c.lookup(id, s.now())
	var origin string
	if el != nil {
		origin = el.Value.(*bookOrbitPair).origin
	}
	c.mu.Unlock()
	if origin == "" {
		s.fail(w, r, http.StatusGone, "This connection has expired. Start again in BookOrbit.")
		return
	}
	if visitOf(r).user == nil {
		back := "/bookorbit/connect?pair=" + url.QueryEscape(id)
		http.Redirect(w, r, "/signin?return="+url.QueryEscape(back), http.StatusSeeOther)
		return
	}
	s.render(w, r, http.StatusOK, "bookorbit-connect", pageData{Title: "Connect BookOrbit", Data: bookOrbitConnectView{Pair: id, Origin: origin}})
}

func (s *Server) bookOrbitApprove(w http.ResponseWriter, r *http.Request) {
	if !s.readSmallForm(w, r) || !s.signedIn(w, r, r.PostForm.Get("csrf")) {
		return
	}
	v := visitOf(r)
	digest := sha256.Sum256([]byte(v.token))
	grant := s.sign(append([]byte(bookOrbitGrant), digest[:]...))

	c := s.bookOrbit
	c.mu.Lock()
	el := c.lookup(r.PostForm.Get("pair"), s.now())
	approved := false
	if el != nil {
		pair := el.Value.(*bookOrbitPair)
		if pair.grant == "" {
			pair.grant, pair.login = grant, v.user.Login
			approved = true
		}
	}
	c.mu.Unlock()
	if !approved {
		s.fail(w, r, http.StatusGone, "This connection was used or has expired. Return to BookOrbit.")
		return
	}
	s.render(w, r, http.StatusOK, "bookorbit-connect", pageData{Title: "BookOrbit connected", Data: bookOrbitConnectView{Connected: true}})
}

func (s *Server) bookOrbitRedeem(w http.ResponseWriter, r *http.Request) {
	if !s.readSmallForm(w, r) {
		return
	}
	c := s.bookOrbit
	c.mu.Lock()
	el := c.lookup(r.PostForm.Get("pair"), s.now())
	var view bookOrbitResultView
	status := http.StatusGone
	if el != nil {
		pair := el.Value.(*bookOrbitPair)
		if hmac.Equal([]byte(pair.proof), []byte(r.PostForm.Get("proof"))) {
			status = http.StatusAccepted
			if pair.grant != "" {
				view.Grant, view.Login = pair.grant, pair.login
				status = http.StatusOK
				c.forget(el)
			}
		}
	}
	c.mu.Unlock()
	s.bookOrbitReply(w, status, view)
}

func (s *Server) bookOrbitUser(w http.ResponseWriter, r *http.Request) *store.User {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if ok && len(token) <= 200 {
		payload, authentic := s.unsign(token)
		grant, tagged := strings.CutPrefix(string(payload), bookOrbitGrant)
		if authentic && tagged && len(grant) == sha256.Size {
			user, err := s.store.SessionUserByHash(r.Context(), []byte(grant))
			if err == nil {
				return user
			}
			if !errors.Is(err, store.ErrNotFound) {
				s.serverError(w, r, err)
				return nil
			}
		}
	}
	s.bookOrbitReply(w, http.StatusUnauthorized, bookOrbitResultView{State: "disconnected"})
	return nil
}

func (s *Server) bookOrbitPublish(w http.ResponseWriter, r *http.Request) {
	user := s.bookOrbitUser(w, r)
	if user == nil {
		return
	}
	visitOf(r).user = user
	s.publishUpload(w, r, false)
}

func (s *Server) bookOrbitStatus(w http.ResponseWriter, r *http.Request) {
	user := s.bookOrbitUser(w, r)
	if user == nil || !s.readSmallForm(w, r) {
		return
	}
	id := r.PostForm.Get("guide")
	if !guidePublicID.MatchString(id) {
		s.bookOrbitReply(w, http.StatusBadRequest, bookOrbitResultView{})
		return
	}
	g, err := s.store.GuideByPublicID(r.Context(), id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.serverError(w, r, err)
		return
	}
	state := "gone"
	if err == nil && g.UserID == user.ID {
		switch g.Status {
		case store.Active:
			state = "public"
		case store.Held, store.Hidden:
			state = "held"
		}
	}
	s.bookOrbitReply(w, http.StatusOK, bookOrbitResultView{State: state})
}

func (s *Server) bookOrbitReply(w http.ResponseWriter, status int, data bookOrbitResultView) {
	s.writePage(w, status, pageData{Page: "bookorbit-result", Data: data})
}
