package hub

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bookorbit/story-guide-hub/internal/blobs"
	"github.com/bookorbit/story-guide-hub/internal/guidefile"
	"github.com/bookorbit/story-guide-hub/internal/store"
)

type env struct {
	t     *testing.T
	ctx   context.Context
	store *store.Store
	blobs *blobs.Store
	hub   *Service
	dir   string
	users map[string]*store.User
}

func newEnv(t *testing.T, change func(*Config)) *env {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	bl, err := blobs.Open(filepath.Join(dir, "guides"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{Languages: []string{"en", "es"}, MaxGuidesPerBook: 10, MaxStorageBytes: 1 << 30, MinFreeDiskBytes: 0, ReportsToHide: 3}
	if change != nil {
		change(&cfg)
	}
	return &env{t: t, ctx: context.Background(), store: st, blobs: bl, hub: New(st, bl, cfg, slog.New(slog.NewTextHandler(io.Discard, nil))), dir: dir, users: map[string]*store.User{}}
}

func (e *env) user(login string) *store.User {
	if u, ok := e.users[login]; ok {
		return u
	}
	u, err := e.store.SignIn(e.ctx, store.GitHubAccount{ID: int64(len(e.users) + 1), Login: login, CreatedAt: time.Now().AddDate(-1, 0, 0)})
	if err != nil {
		e.t.Fatal(err)
	}
	e.users[login] = u
	return u
}

func sample(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile("../guidefile/testdata/a-study-in-scarlet-v1.storyguide")
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := gzip.NewReader(bytes.NewReader(data))
	decoder := json.NewDecoder(zr)
	decoder.UseNumber()
	var m map[string]any
	if err := decoder.Decode(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func packed(t *testing.T, m map[string]any) []byte {
	t.Helper()
	data, _ := json.Marshal(m)
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	zw.Write(data)
	zw.Close()
	return out.Bytes()
}

func entities(m map[string]any) []any {
	return m["guide"].(map[string]any)["entities"].([]any)
}

// rewritten is another guide for the same text: every sentence different, as two builds are.
func rewritten(t *testing.T, seed string) []byte {
	m := sample(t)
	n := 0
	rewrite := func(value any) {
		list, _ := value.([]any)
		for _, l := range list {
			n++
			l.(map[string]any)["text"] = fmt.Sprintf("%s%d says %s%d of %s%d", seed, n, seed, n+1, seed, n+2)
		}
	}
	for _, e := range entities(m) {
		entity := e.(map[string]any)
		rewrite(entity["lines"])
		rewrite(entity["profiles"])
	}
	rewrite(m["guide"].(map[string]any)["summaries"])
	return packed(t, m)
}

// edited is the sample with a few lines changed, as somebody passing a copy off as theirs would.
func edited(t *testing.T, lines int) []byte {
	m := sample(t)
	changed := 0
	for _, e := range entities(m) {
		if list := e.(map[string]any)["lines"].([]any); len(list) > 0 && changed < lines {
			list[0].(map[string]any)["text"] = fmt.Sprintf("Changed by hand %d", changed)
			changed++
		}
	}
	m["book"].(map[string]any)["title"] = "A Study in Scarlet (my edition)"
	return packed(t, m)
}

// otherText gives a file the fingerprint of another text: every sketch hash moved a little, which
// still fits its landmarks and is as likely for its length.
func otherText(t *testing.T, m map[string]any) {
	text := m["text"].(map[string]any)
	sketch, err := base64.StdEncoding.DecodeString(text["sketch"].(string))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(sketch); i += 6 {
		var v uint64
		for _, b := range sketch[i : i+6] {
			v = v<<8 | uint64(b)
		}
		v -= uint64(i/6 + 1)
		for j := 5; j >= 0; j-- {
			sketch[i+j] = byte(v)
			v >>= 8
		}
	}
	text["sketch"] = base64.StdEncoding.EncodeToString(sketch)
}

// rewriteAll gives every sentence of a file new words.
func rewriteAll(m map[string]any, seed string) {
	n := 0
	rewrite := func(value any) {
		list, _ := value.([]any)
		for _, l := range list {
			n++
			l.(map[string]any)["text"] = fmt.Sprintf("%s %d", seed, n)
		}
	}
	for _, e := range entities(m) {
		entity := e.(map[string]any)
		rewrite(entity["lines"])
		rewrite(entity["profiles"])
	}
	rewrite(m["guide"].(map[string]any)["summaries"])
}

func original(t *testing.T) []byte {
	data, err := os.ReadFile("../guidefile/testdata/a-study-in-scarlet-v1.storyguide")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func (e *env) publish(login string, file []byte) (*Result, *Refusal) {
	e.t.Helper()
	result, err := e.hub.Publish(e.ctx, e.user(login), file)
	var refusal *Refusal
	if errors.As(err, &refusal) {
		return nil, refusal
	}
	if err != nil {
		e.t.Fatal(err)
	}
	return result, nil
}

func (e *env) published(login string, file []byte) *Result {
	e.t.Helper()
	result, refusal := e.publish(login, file)
	if refusal != nil {
		e.t.Fatalf("refused: %v", refusal)
	}
	return result
}

func (e *env) refused(login string, file []byte, reason string) *Refusal {
	e.t.Helper()
	_, refusal := e.publish(login, file)
	if refusal == nil || refusal.Reason != reason {
		e.t.Fatalf("want %s, got %v", reason, refusal)
	}
	return refusal
}

func TestPublishesAndServesOnlyItsOwnCopy(t *testing.T) {
	e := newEnv(t, nil)
	r := e.published("ann", original(t))
	if r.Outcome != Published || r.Guide.Status != store.Active || r.FixesRemoved != 2 {
		t.Fatalf("result %+v", r)
	}
	g := r.Guide
	if g.Title != "A Study in Scarlet" || g.People != 72 || g.Summaries != 14 || g.ISBNs[0] != "9780140439083" || g.SeriesIndex != "1" {
		t.Fatalf("guide %+v", g)
	}
	path, _ := e.hub.FilePath(g)
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(stored, original(t)) || blobs.Hash(stored) != g.FileHash {
		t.Fatal("the hub serves the uploaded bytes, or a file that does not match its hash")
	}
	back, err := guidefile.Read(stored, guidefile.Options{Languages: []string{"en"}})
	if err != nil || back.FixesRemoved != 0 {
		t.Fatalf("stored file: %v", err)
	}
}

func TestTheSameGuideAgain(t *testing.T) {
	e := newEnv(t, nil)
	first := e.published("ann", original(t))
	again := e.published("ann", original(t))
	if again.Outcome != Unchanged || again.Guide.PublicID != first.Guide.PublicID {
		t.Fatalf("again %+v", again)
	}
	m := sample(t)
	m["exportedOn"] = "2027-03-01"
	m["fixes"] = []any{}
	refusal := e.refused("bob", packed(t, m), Duplicate)
	if refusal.Existing != first.Guide.PublicID {
		t.Fatalf("existing %q", refusal.Existing)
	}
}

func TestCopiesWithAFewLinesChangedAreRefused(t *testing.T) {
	e := newEnv(t, nil)
	first := e.published("ann", original(t))
	refusal := e.refused("bob", edited(t, 5), Copy)
	if refusal.Existing != first.Guide.PublicID {
		t.Fatalf("existing %q", refusal.Existing)
	}
}

func TestAnotherGuideForTheSameBookJoinsIt(t *testing.T) {
	e := newEnv(t, nil)
	first := e.published("ann", original(t))
	second := e.published("bob", rewritten(t, "bob"))
	if second.Guide.BookID != first.Guide.BookID {
		t.Fatal("a guide for the same text went to another book")
	}
	book, guides, err := e.store.BookByPublicID(e.ctx, first.Guide.BookPublicID)
	if err != nil || book.Guides != 2 || len(guides) != 2 {
		t.Fatalf("book %+v %v", book, err)
	}
}

func TestPublishingAgainForABookReplacesYourGuide(t *testing.T) {
	e := newEnv(t, nil)
	first := e.published("ann", original(t))
	firstPath, _ := e.hub.FilePath(first.Guide)
	second := e.published("ann", edited(t, 5))
	if second.Replaced != first.Guide.PublicID {
		t.Fatalf("replaced %q", second.Replaced)
	}
	old, _ := e.store.GuideByPublicID(e.ctx, first.Guide.PublicID)
	if old.Status != store.Replaced {
		t.Fatalf("old status %s", old.Status)
	}
	if _, err := os.Stat(firstPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the replaced file was kept")
	}
	if _, guides, _ := e.store.BookByPublicID(e.ctx, second.Guide.BookPublicID); len(guides) != 1 {
		t.Fatalf("%d guides for the book", len(guides))
	}
}

func TestABookHasAtMostSoManyGuides(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.MaxGuidesPerBook = 2 })
	e.published("ann", original(t))
	e.published("bob", rewritten(t, "bob"))
	e.refused("cat", rewritten(t, "cat"), BookFull)
	e.published("ann", rewritten(t, "ann"))
}

func TestGuidesWithLinksWaitForAModerator(t *testing.T) {
	e := newEnv(t, nil)
	m := sample(t)
	entities(m)[0].(map[string]any)["lines"].([]any)[0].(map[string]any)["text"] = "Buy it at https://example.com/deal"
	r := e.published("ann", packed(t, m))
	if r.Outcome != Held || r.Guide.Status != store.Held || r.Guide.StatusReason != "links" {
		t.Fatalf("result %+v", r)
	}
	if books, _, _ := e.store.Search(e.ctx, store.SearchQuery{Text: "scarlet"}); len(books) != 0 {
		t.Fatal("a held guide can be found")
	}
	if err := e.hub.Approve(e.ctx, r.Guide.PublicID); err != nil {
		t.Fatal(err)
	}
	if books, _, _ := e.store.Search(e.ctx, store.SearchQuery{Text: "scarlet"}); len(books) != 1 {
		t.Fatal("an approved guide cannot be found")
	}
}

func TestDeletedGuidesAndTheirCopiesCannotComeBack(t *testing.T) {
	e := newEnv(t, nil)
	first := e.published("ann", original(t))
	if err := e.hub.Delete(e.ctx, first.Guide.PublicID, "spam"); err != nil {
		t.Fatal(err)
	}
	e.refused("ann", original(t), Removed)
	e.refused("bob", original(t), Removed)
	e.refused("bob", edited(t, 5), Removed)
	e.published("bob", rewritten(t, "bob"))
}

func TestReportsHideAGuideAndItsPublisherWaits(t *testing.T) {
	e := newEnv(t, nil)
	g := e.published("ann", original(t)).Guide
	if _, err := e.store.Report(e.ctx, g.ID, e.user("ann").ID, "spam", 3); !errors.Is(err, store.ErrNotAllowed) {
		t.Fatalf("own report: %v", err)
	}
	for i, who := range []string{"bob", "bob", "cat", "dan"} {
		hidden, err := e.store.Report(e.ctx, g.ID, e.user(who).ID, "wrong-book", 3)
		if err != nil {
			t.Fatal(err)
		}
		if hidden != (i == 3) {
			t.Fatalf("report %d hidden %v", i, hidden)
		}
	}
	e.refused("ann", edited(t, 5), UnderReview)
	if err := e.store.DismissReports(e.ctx, g.PublicID); err != nil {
		t.Fatal(err)
	}
	back, _ := e.store.GuideByPublicID(e.ctx, g.PublicID)
	if back.Status != store.Active {
		t.Fatalf("status %s", back.Status)
	}
}

func TestRemovingAHiddenGuideDoesNotLetItBack(t *testing.T) {
	e := newEnv(t, nil)
	g := e.published("ann", original(t)).Guide
	for _, who := range []string{"bob", "cat", "dan"} {
		e.store.Report(e.ctx, g.ID, e.user(who).ID, "spam", 3)
	}
	hidden, _ := e.store.GuideByPublicID(e.ctx, g.PublicID)
	if err := e.hub.RemoveOwn(e.ctx, e.user("ann"), hidden); err != nil {
		t.Fatal(err)
	}
	e.refused("ann", original(t), Removed)
}

func TestNoRoomNoUpload(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.MaxStorageBytes = 1000 })
	e.refused("ann", original(t), StorageFull)
	e = newEnv(t, func(c *Config) { c.MinFreeDiskBytes = 1 << 62 })
	e.refused("ann", original(t), StorageFull)
}

func TestFileProblemsAreRefusals(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.Languages = []string{"es"} })
	refusal := e.refused("ann", original(t), string(guidefile.Language))
	if refusal.Detail != "en" {
		t.Fatalf("detail %q", refusal.Detail)
	}
	e.refused("ann", []byte("not a guide"), string(guidefile.NotAGuide))
}

func TestSearch(t *testing.T) {
	e := newEnv(t, nil)
	e.published("ann", original(t))
	m := sample(t)
	otherText(t, m)
	rewriteAll(m, "Línea")
	m["book"] = map[string]any{"title": "Ensayo sobre la ceguera", "authors": []any{"José Saramago"}, "isbns": []any{}, "series": nil, "language": "es", "words": json.Number("43288"), "letters": json.Number("201844")}
	e.published("bob", packed(t, m))
	cases := map[string]int{"stud scar": 1, "DOYLE": 1, "sherlock": 1, "0140439080": 1, "978-0-14-043908-3": 1, "jose": 1, "saramago ceguera": 1, "nothing like this": 0, `"; DROP TABLE guides; --`: 0}
	for query, want := range cases {
		books, _, err := e.store.Search(e.ctx, store.SearchQuery{Text: query})
		if err != nil || len(books) != want {
			t.Errorf("%q: %d books, %v", query, len(books), err)
		}
	}
	if books, _, _ := e.store.Search(e.ctx, store.SearchQuery{Language: "es"}); len(books) != 1 || books[0].Lead.Language != "es" {
		t.Errorf("language filter: %+v", books)
	}
	if books, more, _ := e.store.Search(e.ctx, store.SearchQuery{Limit: 1}); len(books) != 1 || !more {
		t.Errorf("paging: %d %v", len(books), more)
	}
}

func TestConfirmations(t *testing.T) {
	e := newEnv(t, nil)
	g := e.published("ann", original(t)).Guide
	if _, err := e.store.Confirm(e.ctx, g.ID, e.user("ann").ID, true); !errors.Is(err, store.ErrNotAllowed) {
		t.Fatalf("own: %v", err)
	}
	for _, step := range []struct {
		who  string
		on   bool
		want int64
	}{{"bob", true, 1}, {"bob", true, 1}, {"cat", true, 2}, {"bob", false, 1}, {"bob", false, 1}} {
		got, err := e.store.Confirm(e.ctx, g.ID, e.user(step.who).ID, step.on)
		if err != nil || got != step.want {
			t.Fatalf("%+v: %d %v", step, got, err)
		}
	}
}

func TestAForgedFingerprintDoesNotHideACopy(t *testing.T) {
	e := newEnv(t, nil)
	first := e.published("ann", original(t))
	m := sample(t)
	otherText(t, m)
	refusal := e.refused("bob", packed(t, m), Copy)
	if refusal.Existing != first.Guide.PublicID {
		t.Fatalf("existing %q", refusal.Existing)
	}
	e.refused("ann", packed(t, m), Duplicate)
	if err := e.hub.Delete(e.ctx, first.Guide.PublicID, "spam"); err != nil {
		t.Fatal(err)
	}
	e.refused("cat", packed(t, m), Removed)
}

func TestAnotherTextIsAnotherBook(t *testing.T) {
	e := newEnv(t, nil)
	first := e.published("ann", original(t))
	m := sample(t)
	otherText(t, m)
	rewriteAll(m, "bob")
	second := e.published("bob", packed(t, m))
	if second.Guide.BookID == first.Guide.BookID {
		t.Fatal("two texts share a book")
	}
	if second.Outcome != Published {
		t.Fatalf("outcome %s %v", second.Outcome, second.Reasons)
	}
}

func TestAWordChangedInEveryLineIsStillACopy(t *testing.T) {
	e := newEnv(t, nil)
	first := e.published("ann", original(t))
	m := sample(t)
	for _, ent := range entities(m) {
		for _, l := range ent.(map[string]any)["lines"].([]any) {
			line := l.(map[string]any)
			words := strings.Fields(line["text"].(string))
			words[0] = "Changed"
			line["text"] = strings.Join(words, " ")
		}
	}
	otherText(t, m)
	if refusal := e.refused("bob", packed(t, m), Copy); refusal.Existing != first.Guide.PublicID {
		t.Fatalf("existing %q", refusal.Existing)
	}
}

func TestReportsFollowAReplacement(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.ReportsToHide = 2 })
	first := e.published("ann", original(t))
	if _, err := e.store.Report(e.ctx, first.Guide.ID, e.user("bob").ID, "spam", 2); err != nil {
		t.Fatal(err)
	}
	second := e.published("ann", edited(t, 5))
	reports, _ := e.store.OpenReports(e.ctx, 10)
	if len(reports) != 1 || reports[0].Guide.PublicID != second.Guide.PublicID {
		t.Fatalf("reports %+v", reports)
	}
	if hidden, _ := e.store.Report(e.ctx, second.Guide.ID, e.user("cat").ID, "spam", 2); !hidden {
		t.Fatal("two reports across a replacement did not hide it")
	}
	e.refused("ann", rewritten(t, "ann"), UnderReview)
}

func TestFilesInUseAreKept(t *testing.T) {
	e := newEnv(t, nil)
	g := e.published("ann", original(t)).Guide
	path, _ := e.hub.FilePath(g)
	e.hub.removeFile(g.FileHash)
	if _, err := os.Stat(path); err != nil {
		t.Fatal("a file a live guide points at was deleted")
	}
}

func TestReplacementFitsNetStorageQuota(t *testing.T) {
	e := newEnv(t, nil)
	old := e.published("ann", original(t)).Guide
	replacement := rewritten(t, "replacement")
	g, err := guidefile.Read(replacement, guidefile.Options{Languages: e.hub.cfg.Languages})
	if err != nil {
		t.Fatal(err)
	}
	file, err := g.File()
	if err != nil {
		t.Fatal(err)
	}
	e.hub.cfg.MaxStorageBytes = max(old.Bytes, int64(len(file)))
	if result := e.published("ann", replacement); result.Replaced != old.PublicID {
		t.Fatalf("replacement did not retire %s: %+v", old.PublicID, result)
	}
}

func TestHeldReplacementPreservesPublicGuideUntilApproval(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.MaxGuidesPerBook = 1 })
	old := e.published("ann", original(t)).Guide
	oldPath, err := e.hub.FilePath(old)
	if err != nil {
		t.Fatal(err)
	}
	m := sample(t)
	m["book"].(map[string]any)["title"] = "A Study in Scarlet www.example.org"
	for _, day := range []string{"2026-01-01", "2026-01-02"} {
		// Change the guide body metadata so the second held version replaces the first.
		m["guide"].(map[string]any)["builtOn"] = day
		held := e.published("ann", packed(t, m)).Guide
		if held.Status != store.Held || held.BookID != old.BookID {
			t.Fatalf("expected a held guide on the same book: %+v", held)
		}
		_, guides, err := e.store.BookByPublicID(e.ctx, old.BookPublicID)
		if err != nil || len(guides) != 1 || guides[0].ID != old.ID {
			t.Fatalf("public guide while a replacement is held: %+v, %v", guides, err)
		}
		if _, err := os.Stat(oldPath); err != nil {
			t.Fatal(err)
		}
		if day == "2026-01-01" {
			if err := e.hub.Delete(e.ctx, held.PublicID, "denied"); err != nil {
				t.Fatal(err)
			}
			// Use a distinct guide for the second review.
			rewriteAll(m, "new review")
			continue
		}
		if err := e.hub.Approve(e.ctx, held.PublicID); err != nil {
			t.Fatal(err)
		}
		_, guides, err = e.store.BookByPublicID(e.ctx, old.BookPublicID)
		if err != nil || len(guides) != 1 || guides[0].ID != held.ID {
			t.Fatalf("public guide after approval: %+v, %v", guides, err)
		}
		if _, err := os.Stat(oldPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("retired file still present: %v", err)
		}
	}
}

func TestReportQueueKeepsWithdrawnGuideAndCarriesReport(t *testing.T) {
	e := newEnv(t, nil)
	first := e.published("ann", original(t)).Guide
	if _, err := e.store.Report(e.ctx, first.ID, e.user("reader").ID, "wrong-book", 3); err != nil {
		t.Fatal(err)
	}
	if err := e.hub.RemoveOwn(e.ctx, e.user("ann"), first); err != nil {
		t.Fatal(err)
	}
	check := func(guideID int64) {
		t.Helper()
		queue, err := e.store.OpenReports(e.ctx, 1)
		if err != nil || len(queue) != 1 || queue[0].Guide.ID != guideID || queue[0].Reasons["wrong-book"] != 1 {
			t.Fatalf("expected one unresolved report on guide %d: %+v, %v", guideID, queue, err)
		}
	}
	check(first.ID)
	peer := e.published("bob", rewritten(t, "different publication")).Guide
	second := e.published("ann", rewritten(t, "another version")).Guide
	if peer.BookID != first.BookID || second.BookID != first.BookID {
		t.Fatal("withdrawal lost the book association")
	}
	check(second.ID)
}

func TestPurgeAndPublishUseCurrentAccountState(t *testing.T) {
	e := newEnv(t, nil)
	user := e.user("ann")
	old := e.published("ann", original(t)).Guide
	if n, err := e.hub.Ban(e.ctx, user, "moderated", true); err != nil || n != 1 {
		t.Fatalf("purged %d guides: %v", n, err)
	}
	g, err := e.store.GuideByPublicID(e.ctx, old.PublicID)
	if err != nil || g.Status != store.Deleted {
		t.Fatalf("original guide was not deleted: %+v, %v", g, err)
	}
	e.refused("ann", rewritten(t, "replacement"), PublisherBanned)
}

func TestSearchLanguageIsReflectedInBookCard(t *testing.T) {
	e := newEnv(t, nil)
	first := e.published("ann", original(t)).Guide
	if _, err := e.store.Confirm(e.ctx, first.ID, e.user("reader").ID, true); err != nil {
		t.Fatal(err)
	}
	m := sample(t)
	rewriteAll(m, "material nuevo")
	m["book"].(map[string]any)["language"] = "es"
	m["book"].(map[string]any)["title"] = "Estudio en escarlata"
	spanish := e.published("bob", packed(t, m)).Guide
	books, _, err := e.store.Search(e.ctx, store.SearchQuery{Language: "es"})
	if err != nil || len(books) != 1 || books[0].Lead.ID != spanish.ID || books[0].Guides != 1 {
		t.Fatalf("unexpected Spanish result: %+v, %v", books, err)
	}
}

func TestSearchISBNUsesSelectedOrder(t *testing.T) {
	e := newEnv(t, nil)
	old := e.published("ann", original(t)).Guide
	if _, err := e.store.Confirm(e.ctx, old.ID, e.user("reader").ID, true); err != nil {
		t.Fatal(err)
	}
	e.store.SetClock(func() time.Time { return time.Now().Add(time.Hour) })
	m := sample(t)
	otherText(t, m)
	rewriteAll(m, "another edition")
	newest := e.published("bob", packed(t, m)).Guide
	for _, tc := range []struct {
		sort string
		id   int64
	}{{store.SortNewest, newest.ID}, {store.SortConfirmed, old.ID}} {
		books, more, err := e.store.Search(e.ctx, store.SearchQuery{Text: old.ISBNs[0], Sort: tc.sort, Limit: 1})
		if err != nil || len(books) != 1 || !more || books[0].Lead.ID != tc.id {
			t.Fatalf("%s did not rank guide %d first: %+v, %v", tc.sort, tc.id, books, err)
		}
	}
}
