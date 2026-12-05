// Package limits counts what each address and person does, in a bounded amount of memory.
package limits

import (
	"container/list"
	"math"
	"sync"
	"time"
)

// Rule allows Limit actions per Per, refilled evenly, with a burst of Limit.
type Rule struct {
	Name  string
	Limit int
	Per   time.Duration
}

type bucket struct {
	key    string
	tokens float64
	last   time.Time
}

// Limiter keeps token buckets for the most recently seen keys. When it is full the least recently
// used bucket goes, which can only ever let somebody idle do more, never less.
type Limiter struct {
	mu    sync.Mutex
	max   int
	items map[string]*list.Element
	order *list.List
	now   func() time.Time
}

func New(max int) *Limiter {
	return &Limiter{max: max, items: map[string]*list.Element{}, order: list.New(), now: time.Now}
}

// SetClock is for tests.
func (l *Limiter) SetClock(now func() time.Time) { l.now = now }

func (l *Limiter) get(key string, rule Rule, now time.Time) *bucket {
	if el, ok := l.items[key]; ok {
		l.order.MoveToFront(el)
		b := el.Value.(*bucket)
		rate := float64(rule.Limit) / rule.Per.Seconds()
		b.tokens = math.Min(float64(rule.Limit), b.tokens+now.Sub(b.last).Seconds()*rate)
		b.last = now
		return b
	}
	b := &bucket{key: key, tokens: float64(rule.Limit), last: now}
	l.items[key] = l.order.PushFront(b)
	for l.order.Len() > l.max {
		oldest := l.order.Back()
		l.order.Remove(oldest)
		delete(l.items, oldest.Value.(*bucket).key)
	}
	return b
}

// Allow takes one action from every rule for this key, or none when any rule is used up. It says
// how long to wait when it refuses.
func (l *Limiter) Allow(key string, rules ...Rule) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	buckets := make([]*bucket, len(rules))
	var wait time.Duration
	for i, rule := range rules {
		b := l.get(rule.Name+"|"+key, rule, now)
		buckets[i] = b
		if b.tokens < 1 {
			rate := float64(rule.Limit) / rule.Per.Seconds()
			if w := time.Duration((1 - b.tokens) / rate * float64(time.Second)); w > wait {
				wait = w
			}
		}
	}
	if wait > 0 {
		return false, wait
	}
	for _, b := range buckets {
		b.tokens--
	}
	return true, 0
}

// Penalty blocks an address for a while after too many strikes: limits hit, failed CAPTCHAs,
// forged requests.
type Penalty struct {
	strikes *Limiter
	rule    Rule
	block   time.Duration
	mu      sync.Mutex
	blocked map[string]time.Time
	max     int
}

func NewPenalty(strikes int, window, block time.Duration, max int) *Penalty {
	return &Penalty{
		strikes: New(max),
		rule:    Rule{Name: "strike", Limit: strikes, Per: window},
		block:   block,
		blocked: map[string]time.Time{},
		max:     max,
	}
}

func (p *Penalty) SetClock(now func() time.Time) { p.strikes.SetClock(now) }

// Strike counts one against a key, and says whether that blocked it.
func (p *Penalty) Strike(key string) bool {
	if ok, _ := p.strikes.Allow(key, p.rule); ok {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.strikes.now()
	if len(p.blocked) >= p.max {
		for k, until := range p.blocked {
			if until.Before(now) {
				delete(p.blocked, k)
			}
		}
	}
	if len(p.blocked) < p.max {
		p.blocked[key] = now.Add(p.block)
	}
	return true
}

// Blocked says until when a key is blocked.
func (p *Penalty) Blocked(key string) (time.Time, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	until, ok := p.blocked[key]
	if !ok {
		return time.Time{}, false
	}
	if until.Before(p.strikes.now()) {
		delete(p.blocked, key)
		return time.Time{}, false
	}
	return until, true
}
