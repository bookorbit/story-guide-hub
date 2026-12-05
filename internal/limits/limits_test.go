package limits

import (
	"fmt"
	"testing"
	"time"
)

func TestAllowRefillsEvenly(t *testing.T) {
	now := time.Unix(0, 0)
	l := New(100)
	l.SetClock(func() time.Time { return now })
	rule := Rule{Name: "r", Limit: 3, Per: time.Minute}
	for i := 0; i < 3; i++ {
		if ok, _ := l.Allow("a", rule); !ok {
			t.Fatalf("action %d refused", i)
		}
	}
	ok, wait := l.Allow("a", rule)
	if ok || wait <= 0 || wait > 20*time.Second {
		t.Fatalf("fourth: %v %v", ok, wait)
	}
	if ok, _ := l.Allow("b", rule); !ok {
		t.Fatal("another key shares the limit")
	}
	now = now.Add(20 * time.Second)
	if ok, _ := l.Allow("a", rule); !ok {
		t.Fatal("no refill")
	}
}

func TestARefusedActionTakesNothing(t *testing.T) {
	l := New(100)
	minute := Rule{Name: "m", Limit: 5, Per: time.Minute}
	day := Rule{Name: "d", Limit: 1, Per: 24 * time.Hour}
	l.Allow("a", minute, day)
	for i := 0; i < 10; i++ {
		l.Allow("a", minute, day)
	}
	if ok, _ := l.Allow("a", minute); !ok {
		t.Fatal("refused actions used up another rule")
	}
}

func TestMemoryIsBounded(t *testing.T) {
	l := New(10)
	rule := Rule{Name: "r", Limit: 1, Per: time.Hour}
	for i := 0; i < 1000; i++ {
		l.Allow(fmt.Sprint(i), rule)
	}
	if len(l.items) != 10 || l.order.Len() != 10 {
		t.Fatalf("%d buckets kept", len(l.items))
	}
}

func TestPenaltyBlocksForAWhile(t *testing.T) {
	now := time.Unix(0, 0)
	p := NewPenalty(3, time.Minute, time.Hour, 100)
	p.SetClock(func() time.Time { return now })
	for i := 0; i < 3; i++ {
		if p.Strike("a") {
			t.Fatalf("blocked after %d strikes", i+1)
		}
	}
	if !p.Strike("a") {
		t.Fatal("not blocked")
	}
	if _, blocked := p.Blocked("a"); !blocked {
		t.Fatal("not blocked")
	}
	if _, blocked := p.Blocked("b"); blocked {
		t.Fatal("another key blocked")
	}
	now = now.Add(61 * time.Minute)
	if _, blocked := p.Blocked("a"); blocked {
		t.Fatal("still blocked")
	}
}
