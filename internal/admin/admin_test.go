package admin

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bookorbit/story-guide-hub/internal/blobs"
	"github.com/bookorbit/story-guide-hub/internal/hub"
	"github.com/bookorbit/story-guide-hub/internal/store"
)

func TestModeration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	bl, _ := blobs.Open(filepath.Join(dir, "guides"))
	user, _ := st.SignIn(ctx, store.GitHubAccount{ID: 1, Login: "Ann", CreatedAt: time.Now().AddDate(-1, 0, 0)})
	file, _ := os.ReadFile("../guidefile/testdata/a-study-in-scarlet-v1.storyguide")
	service := hub.New(st, bl, hub.Config{Languages: []string{"en"}, MaxGuidesPerBook: 10, MaxStorageBytes: 1 << 30}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	result, err := service.Publish(ctx, user, file)
	if err != nil {
		t.Fatal(err)
	}
	id := result.Guide.PublicID

	var out bytes.Buffer
	tool := New(st, bl, &out)
	run := func(args ...string) string {
		t.Helper()
		out.Reset()
		if err := tool.Run(ctx, args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out.String()
	}
	if got := run("hide", id, "looks", "wrong"); !strings.Contains(got, "hid "+id) {
		t.Fatal(got)
	}
	if got := run("pending"); !strings.Contains(got, "looks wrong") {
		t.Fatal(got)
	}
	run("approve", id)
	if g, _ := st.GuideByPublicID(ctx, id); g.Status != store.Active {
		t.Fatalf("status %s", g.Status)
	}
	if got := run("ban", "ann", "-purge", "spam"); !strings.Contains(got, "deleted 1 guides") {
		t.Fatal(got)
	}
	if g, _ := st.GuideByPublicID(ctx, id); g.Status != store.Deleted {
		t.Fatalf("status %s", g.Status)
	}
	if u, _ := st.UserByLogin(ctx, "ann"); !u.Banned {
		t.Fatal("not banned")
	}
	run("ban-ip", "203.0.113.9", "-days", "1")
	if got := run("bans"); !strings.Contains(got, "203.0.113.9/32") {
		t.Fatal(got)
	}
	if got := run("stats"); !strings.Contains(got, "guides deleted") || !strings.Contains(got, "1 banned") {
		t.Fatal(got)
	}
	if err := tool.Run(ctx, []string{"delete"}); err != ErrUsage {
		t.Fatalf("missing guide: %v", err)
	}
}
