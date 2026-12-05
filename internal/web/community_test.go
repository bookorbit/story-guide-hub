package web

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bookorbit/story-guide-hub/internal/store"
)

func TestCommunityShowsOnlyPublicGuides(t *testing.T) {
	s := newSite(t, nil)
	read := func() communityView {
		t.Helper()
		rec := newVisitor(s).get("/stats")
		expect(t, rec, http.StatusOK, `"page":"community"`)
		var page struct{ Data communityView }
		if err := json.Unmarshal([]byte(told(rec.Body.String())), &page); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(told(rec.Body.String()), "Doctor of Medicine") {
			t.Fatal("the page exposes guide content")
		}
		return page.Data
	}
	if got := read(); got.Counts.Guides != 0 || len(got.Contributors) != 0 {
		t.Fatalf("empty catalog: %+v", got)
	}
	s.signIn("alice", 400*24*time.Hour)
	publicID := s.publish(t)
	ctx := context.Background()
	guide, err := s.store.GuideByPublicID(ctx, publicID)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(); len(got.Untested) != 1 || got.Untested[0].ID != publicID || len(got.Confirmed) != 0 {
		t.Fatalf("first confirmation suggestions: %+v", got)
	}
	bob := newVisitor(s)
	bob.signIn("bob", 400*24*time.Hour)
	user, err := s.store.UserByLogin(ctx, "bob")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.store.Confirm(ctx, guide.ID, user.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.store.AddDownloads(ctx, map[int64]int64{guide.ID: 3}); err != nil {
		t.Fatal(err)
	}
	got := read()
	if got.Counts != (countsView{Books: 1, Guides: 1}) || got.Publishers != 1 ||
		got.Confirmations != 1 || got.Downloads != 3 || len(got.Untested) != 0 {
		t.Fatalf("catalog totals: %+v", got)
	}
	if len(got.Confirmed) != 1 || got.Confirmed[0].ID != publicID || got.Confirmed[0].Rank != 1 ||
		got.Confirmed[0].Count != 1 || len(got.Downloaded) != 1 || got.Downloaded[0].Count != 3 {
		t.Fatalf("guide rankings: %+v", got)
	}
	if len(got.Contributors) != 1 || got.Contributors[0] != (communityContributorView{Login: "alice", Guides: 1, Confirmations: 1}) {
		t.Fatalf("contributor counts: %+v", got.Contributors)
	}
	if err := s.store.Hide(ctx, publicID, "moderation review"); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.Counts.Guides != 0 || got.Publishers != 0 || got.Downloads != 0 ||
		got.Confirmations != 0 || len(got.Confirmed)+len(got.Downloaded)+len(got.Untested)+len(got.Contributors) != 0 {
		t.Fatalf("hidden guide in public stats: %+v", got)
	}
}

func TestCommunityRanksShareTies(t *testing.T) {
	ranks := communityRanks([]store.CommunityGuide{{Count: 8}, {Count: 8}, {Count: 3}, {Count: 2}, {Count: 2}})
	for i, want := range []int{1, 1, 3, 4, 4} {
		if got := ranks[i].Rank; got != want {
			t.Errorf("rank %d = %d, want %d", i, got, want)
		}
	}
}
