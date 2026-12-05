package web

import (
	"testing"

	"github.com/bookorbit/story-guide-hub/internal/store"
)

func TestModelsOf(t *testing.T) {
	cases := []struct {
		careful, fast string
		want          []model
	}{
		{"opus", "haiku", []model{{"opus", "careful"}, {"haiku", "fast"}}},
		{"opus", "opus", []model{{"opus", "careful and fast"}}},
		{"", "haiku", []model{{"haiku", "fast"}}},
		{"", "", nil},
	}
	for _, c := range cases {
		got := modelsOf(store.Guide{ModelCareful: c.careful, ModelFast: c.fast})
		if len(got) != len(c.want) {
			t.Fatalf("%v: %v", c, got)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("%v: %v", c, got)
			}
		}
	}
}

func TestStaticContentType(t *testing.T) {
	if got := staticContentType(".woff2"); got != "font/woff2" {
		t.Fatalf(".woff2 = %q, want font/woff2", got)
	}
	if got := staticContentType(".woff"); got != "font/woff" {
		t.Fatalf(".woff = %q, want font/woff", got)
	}
}
