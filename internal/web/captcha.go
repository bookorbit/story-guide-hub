package web

import (
	"container/list"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var (
	ErrCaptchaMissing     = errors.New("captcha missing")
	ErrCaptchaFailed      = errors.New("captcha failed")
	ErrCaptchaUnavailable = errors.New("captcha unavailable")
)

// Verifier checks a CAPTCHA token for one action, from one address.
type Verifier interface {
	Verify(ctx context.Context, token, action, ip string) error
}

const (
	captchaTokenMax = 2048
	captchaMaxAge   = 5 * time.Minute
)

// Turnstile checks tokens of Cloudflare Turnstile with Cloudflare. A token counts once, for the
// action and the site it was made for, within five minutes. Cloudflare only notices a token used
// twice after a few seconds, so tokens seen here are refused again here too.
type Turnstile struct {
	secret  string
	url     string
	host    string
	lenient bool
	client  *http.Client
	seen    *recent
	now     func() time.Time
}

// NewTurnstile checks tokens for host. lenient leaves out the host, action and replay checks, for
// local development: the stand-in knows no host or action, and Cloudflare's test keys hand out the
// same token every time.
func NewTurnstile(secret, verifyURL, host string, lenient bool) *Turnstile {
	return &Turnstile{
		secret:  secret,
		url:     verifyURL,
		host:    host,
		lenient: lenient,
		client:  &http.Client{Timeout: 5 * time.Second, CheckRedirect: noRedirects},
		seen:    newRecent(20_000, captchaMaxAge),
		now:     time.Now,
	}
}

func noRedirects(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

type siteverify struct {
	Success     bool     `json:"success"`
	ChallengeTS string   `json:"challenge_ts"`
	Hostname    string   `json:"hostname"`
	Action      string   `json:"action"`
	ErrorCodes  []string `json:"error-codes"`
}

func uuid() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func (t *Turnstile) Verify(ctx context.Context, token, action, ip string) error {
	if token == "" || len(token) > captchaTokenMax {
		return ErrCaptchaMissing
	}
	sum := sha256.Sum256([]byte(token))
	key := string(sum[:])
	if !t.seen.add(key, t.now()) && !t.lenient {
		return ErrCaptchaFailed
	}
	form := url.Values{"secret": {t.secret}, "response": {token}, "idempotency_key": {uuid()}}
	if ip != "" {
		form.Set("remoteip", ip)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.url, strings.NewReader(form.Encode()))
	if err != nil {
		return ErrCaptchaUnavailable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := t.client.Do(req)
	if err != nil {
		return ErrCaptchaUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ErrCaptchaUnavailable
	}
	var result siteverify
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result); err != nil {
		return ErrCaptchaUnavailable
	}
	if !result.Success {
		for _, code := range result.ErrorCodes {
			if code == "internal-error" {
				return ErrCaptchaUnavailable
			}
		}
		return ErrCaptchaFailed
	}
	if !t.lenient && (!strings.EqualFold(result.Hostname, t.host) || result.Action != action) {
		return ErrCaptchaFailed
	}
	if at, err := time.Parse(time.RFC3339, result.ChallengeTS); err == nil && t.now().Sub(at) > captchaMaxAge {
		return ErrCaptchaFailed
	} else if err != nil && !t.lenient {
		return ErrCaptchaFailed
	}
	return nil
}

// recent remembers keys for a while, the oldest forgotten first when full.
type recent struct {
	mu    sync.Mutex
	max   int
	ttl   time.Duration
	items map[string]*list.Element
	order *list.List
}

type recentItem struct {
	key string
	at  time.Time
}

func newRecent(max int, ttl time.Duration) *recent {
	return &recent{max: max, ttl: ttl, items: map[string]*list.Element{}, order: list.New()}
}

// add remembers a key and says whether it was new.
func (c *recent) add(key string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for c.order.Len() > 0 {
		oldest := c.order.Back().Value.(*recentItem)
		if now.Sub(oldest.at) <= c.ttl && c.order.Len() < c.max {
			break
		}
		c.order.Remove(c.order.Back())
		delete(c.items, oldest.key)
	}
	if _, ok := c.items[key]; ok {
		return false
	}
	c.items[key] = c.order.PushFront(&recentItem{key: key, at: now})
	return true
}

// captcha checks the token a form sent for an action, and answers the request itself when it
// fails. A failed check is a strike against the address.
func (s *Server) captchaPassed(w http.ResponseWriter, r *http.Request, token, action string) bool {
	err := s.captcha.Verify(r.Context(), token, action, visitOf(r).ip.String())
	switch {
	case err == nil:
		return true
	case errors.Is(err, ErrCaptchaUnavailable):
		s.log.Warn("[captcha.verify] [fail] - verification unavailable", "action", action, "errorClass", "unavailable", "error", "siteverify did not answer")
		w.Header().Set("Retry-After", "30")
		s.fail(w, r, http.StatusServiceUnavailable, "The human check cannot be verified right now. Try again in a minute.")
	default:
		s.strike(r, "captcha")
		s.fail(w, r, http.StatusForbidden, "The human check did not pass. Reload the page, complete the check and try again. It needs JavaScript.")
	}
	return false
}
