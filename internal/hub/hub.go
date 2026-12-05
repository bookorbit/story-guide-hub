// Package hub decides what happens to a guide somebody sends: whether it is taken, held for a
// moderator, the same as one already here, or refused, and which book it belongs to.
package hub

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/bookorbit/story-guide-hub/internal/blobs"
	"github.com/bookorbit/story-guide-hub/internal/guidefile"
	"github.com/bookorbit/story-guide-hub/internal/isbn"
	"github.com/bookorbit/story-guide-hub/internal/store"
)

type Config struct {
	Languages        []string
	MaxGuidesPerBook int
	MaxStorageBytes  int64
	MinFreeDiskBytes int64
	ReportsToHide    int
}

const (
	// Two guides are for the same text when they share at least half of the smaller sketch.
	sameBookShare = 0.5
	// Runs of three words two guides share before one counts as a copy of the other. Changing a
	// word in every line still leaves about half; guides that models wrote apart share few beyond
	// names.
	copySimilarity = 0.4
	// Fewer different runs than this say too little to call one guide a copy of another.
	copyLinesMin = 50
	sketchPeers  = 50
	linePeers    = 200
)

// Refusal reasons of the hub, beside those of the file itself.
const (
	Duplicate       = "duplicate"
	Copy            = "copy"
	Removed         = "removed"
	UnderReview     = "under-review"
	BookFull        = "book-full"
	StorageFull     = "storage-full"
	PublisherBanned = "publisher-banned"
)

// Refusal is why a guide was not taken. Existing is the guide it is the same as, when there is one.
type Refusal struct {
	Reason   string
	Message  string
	Detail   string
	Existing string
}

func (r *Refusal) Error() string { return r.Reason + ": " + r.Message }

type Outcome string

const (
	Published Outcome = "published"
	Held      Outcome = "held"
	Unchanged Outcome = "unchanged"
)

type Result struct {
	Outcome Outcome
	Guide   *store.Guide
	// Replaced is the publisher's earlier guide for the same book, which this one took the place of.
	Replaced string
	// Reasons it is held for a moderator.
	Reasons      []string
	FixesRemoved int
	UnusedSpots  int
	Dropped      int
}

type Service struct {
	store *store.Store
	blobs *blobs.Store
	cfg   Config
	log   *slog.Logger
	// One publish decides at a time: they are rare, and each reads what the last one wrote.
	mu sync.Mutex
}

func New(st *store.Store, bl *blobs.Store, cfg Config, log *slog.Logger) *Service {
	return &Service{store: st, blobs: bl, cfg: cfg, log: log}
}

func similar(a guidefile.Signature, aLines int, b []byte, bLines int) bool {
	other, ok := guidefile.SignatureFrom(b)
	return ok && aLines >= copyLinesMin && bLines >= copyLinesMin && a.Similarity(other) >= copySimilarity
}

func sameBook(overlap, a, b int) bool {
	need := int(math.Ceil(sameBookShare * float64(min(a, b))))
	return overlap >= max(need, 1)
}

func normalISBNs(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, value := range values {
		if code, ok := isbn.Normalize(value); ok && !seen[code] {
			seen[code] = true
			out = append(out, code)
		}
	}
	return out
}

// Publish checks a file from somebody and keeps it, or says why not.
func (s *Service) Publish(ctx context.Context, user *store.User, data []byte) (*Result, error) {
	started := time.Now()
	result, err := s.publish(ctx, user, data)
	var fileErr *guidefile.Error
	if errors.As(err, &fileErr) {
		err = &Refusal{Reason: string(fileErr.Reason), Message: fileErr.Message, Detail: fileErr.Detail}
	}
	duration := time.Since(started).Milliseconds()
	var refusal *Refusal
	switch {
	case errors.As(err, &refusal):
		s.log.Info("[guide.publish] [end] - guide refused", "user", user.ID, "bytes", len(data), "durationMs", duration, "reason", refusal.Reason, "detail", refusal.Message)
	case err != nil:
		s.log.Error("[guide.publish] [fail] - publish failed", "user", user.ID, "bytes", len(data), "durationMs", duration, "errorClass", fmt.Sprintf("%T", err), "error", err.Error())
	default:
		s.log.Info("[guide.publish] [end] - guide taken", "user", user.ID, "guide", result.Guide.PublicID, "durationMs", duration, "outcome", result.Outcome, "replaced", result.Replaced, "reasons", strings.Join(result.Reasons, ","))
	}
	return result, err
}

func (s *Service) publish(ctx context.Context, user *store.User, data []byte) (*Result, error) {
	g, err := guidefile.Read(data, guidefile.Options{Languages: s.cfg.Languages})
	if err != nil {
		return nil, err
	}
	file, err := g.File()
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	content := g.ContentHash()
	sig, lines := g.Lines()
	reasons := g.Check().Reasons()
	facts := g.Facts()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result := &Result{FixesRemoved: g.FixesRemoved, UnusedSpots: g.UnusedSpots, Dropped: g.Dropped}

	s.mu.Lock()
	defer s.mu.Unlock()
	var publicID, fileHash string
	var stale []string
	err = s.store.Publish(ctx, func(tx *store.Tx) error {
		if allowed, err := tx.PublisherAllowed(user.ID); err != nil || !allowed {
			return firstErr(err, &Refusal{Reason: PublisherBanned, Message: "the publisher cannot publish guides"})
		}
		if gone, err := tx.Tombstoned(content); err != nil || gone {
			return firstErr(err, &Refusal{Reason: Removed, Message: "a moderator removed this guide"})
		}
		if live, err := tx.LiveByContent(content); err == nil {
			if live.UserID != user.ID {
				return &Refusal{Reason: Duplicate, Message: "the same guide is already here", Existing: live.PublicID}
			}
			result.Outcome, publicID = Unchanged, live.PublicID
			return nil
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		// Copies are looked for among all guides, not only those of the book the sketch points at:
		// the sketch is the one part of a file the hub cannot hold against the text.
		var bands []int64
		var ownCopies []store.Peer
		if lines >= copyLinesMin {
			bands = sig.Bands()
			candidates, err := tx.LineMatches(bands, linePeers)
			if err != nil {
				return err
			}
			for _, p := range candidates {
				if !similar(sig, lines, p.LinesSig, p.LinesCount) {
					continue
				}
				switch {
				case p.Status == store.Deleted:
					return &Refusal{Reason: Removed, Message: "a moderator removed a guide this one copies"}
				case p.UserID != user.ID:
					return &Refusal{Reason: Copy, Message: "this guide copies one that is already here", Existing: p.PublicID}
				}
				ownCopies = append(ownCopies, p)
			}
		}
		matches, err := tx.SketchMatches(g.Sketch, sketchPeers)
		if err != nil {
			return err
		}
		var bookID int64
		best := 0
		for _, m := range matches {
			if sameBook(m.Overlap, len(g.Sketch), m.SketchSize) && m.Overlap > best {
				bookID, best = m.BookID, m.Overlap
			}
		}
		if bookID == 0 {
			if bookID, err = tx.WithdrawnBook(content, user.ID); err != nil {
				return err
			}
		}
		for _, p := range ownCopies {
			if p.Status == store.Hidden {
				return &Refusal{Reason: UnderReview, Message: "your copy of this guide is waiting for a moderator", Existing: p.PublicID}
			}
			if p.BookID != bookID {
				return &Refusal{Reason: Duplicate, Message: "you published this guide already, for another copy of the book", Existing: p.PublicID}
			}
		}
		var replace []store.Peer
		var priorID, replacedBytes int64
		status, statusReason := store.Active, ""
		if len(reasons) > 0 {
			status, statusReason = store.Held, strings.Join(reasons, ",")
		}
		if bookID != 0 {
			peers, err := tx.LiveOfBook(bookID)
			if err != nil {
				return err
			}
			others := map[int64]bool{}
			for _, p := range peers {
				if p.UserID != user.ID {
					others[p.UserID] = true
					continue
				}
				if p.Status == store.Hidden {
					return &Refusal{Reason: UnderReview, Message: "your guide for this book is waiting for a moderator", Existing: p.PublicID}
				}
				if status == store.Held && p.Status == store.Active {
					priorID = p.ID
					continue
				}
				replace = append(replace, p)
				replacedBytes += p.Bytes
			}
			if len(others) >= s.cfg.MaxGuidesPerBook && len(replace) == 0 && priorID == 0 {
				return &Refusal{Reason: BookFull, Message: fmt.Sprintf("the book has %d guides already", len(others)), Detail: fmt.Sprint(s.cfg.MaxGuidesPerBook)}
			}
		} else if bookID, err = tx.NewBook(); err != nil {
			return err
		}

		if err := s.roomFor(tx, int64(len(file)), replacedBytes); err != nil {
			return err
		}
		if fileHash, err = s.blobs.Put(file); err != nil {
			return err
		}
		n := store.NewGuide{
			BookID: bookID, UserID: user.ID, Status: status, StatusReason: statusReason, ContentHash: content, FileHash: fileHash,
			LinesSig: sig.Bytes(), LinesCount: lines, Sketch: g.Sketch, Bands: bands, Title: g.Book.Title, Authors: g.Book.Authors,
			ISBNs: normalISBNs(g.Book.ISBNs), Language: g.Book.Language, Words: g.Book.Words, Letters: g.Book.Letters,
			Pipeline: g.Pipeline, BuiltOn: g.BuiltOn, ModelFast: g.Models.Fast, ModelCareful: g.Models.Careful, Coverage: g.Coverage,
			People: facts.People, Places: facts.Places, Groups: facts.Groups, Terms: facts.Terms, Ties: facts.Ties,
			Summaries: facts.Summaries, Chapters: len(g.Chapters), Bytes: int64(len(file)),
		}
		if n.Title == "" {
			n.Title = "Untitled book"
		}
		if g.Book.Series != nil {
			n.SeriesName = g.Book.Series.Name
			if g.Book.Series.Index != nil {
				n.SeriesIndex = *g.Book.Series.Index
			}
		}
		if g.App != nil {
			n.AppVersion = g.App.Version
		}
		newID, newPublicID, err := tx.InsertGuide(n)
		if err != nil {
			return err
		}
		publicID = newPublicID
		for _, p := range replace {
			if err := tx.SetStatus(p.ID, store.Replaced, "replaced by "+publicID); err != nil {
				return err
			}
			stale = append(stale, p.FileHash)
			result.Replaced = p.PublicID
		}
		if priorID != 0 {
			if err := tx.StageReplacement(newID, priorID); err != nil {
				return err
			}
		}
		hidden, err := tx.CarryReports(newID, user.ID, bookID, content, s.cfg.ReportsToHide)
		if err != nil {
			return err
		}
		result.Outcome, result.Reasons = Published, reasons
		if status == store.Held || hidden {
			result.Outcome = Held
		}
		return nil
	})
	if err != nil {
		if fileHash != "" {
			s.removeFile(fileHash)
		}
		return nil, err
	}
	for _, hash := range stale {
		if hash != fileHash {
			s.removeFile(hash)
		}
	}
	if result.Guide, err = s.store.GuideByPublicID(ctx, publicID); err != nil {
		return nil, err
	}
	return result, nil
}

func firstErr(err error, otherwise error) error {
	if err != nil {
		return err
	}
	return otherwise
}

// roomFor refuses a file that would take the hub past its storage budget or fill the disk.
func (s *Service) roomFor(tx *store.Tx, size, replacedBytes int64) error {
	stored, err := tx.StoredBytes()
	if err != nil {
		return err
	}
	if stored-replacedBytes+size > s.cfg.MaxStorageBytes {
		return &Refusal{Reason: StorageFull, Message: "the hub has no room for more guides"}
	}
	if free := s.blobs.FreeBytes(); free >= 0 && free-size < s.cfg.MinFreeDiskBytes {
		return &Refusal{Reason: StorageFull, Message: "the disk is nearly full"}
	}
	return nil
}

// removeFile deletes a file that no live guide points at any more. Callers hold s.mu, so no
// publish of the same file can come between the check and the delete.
func (s *Service) removeFile(hash string) {
	if used, err := s.store.FileInUse(context.Background(), hash); err != nil || used {
		return
	}
	if err := s.blobs.Remove(hash); err != nil {
		s.log.Error("[guide.file_remove] [fail] - could not remove a file", "file", hash, "errorClass", fmt.Sprintf("%T", err), "error", err.Error())
	}
}

// RemoveOwn takes down somebody's own guide.
func (s *Service) RemoveOwn(ctx context.Context, user *store.User, guide *store.Guide) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	file, err := s.store.RemoveOwn(ctx, guide.ID, user.ID)
	if err != nil {
		return err
	}
	s.removeFile(file)
	s.log.Info("[guide.remove] [end] - guide removed by its publisher", "user", user.ID, "guide", guide.PublicID)
	return nil
}

// Approve makes a guide public and purges the file of the version it replaced.
func (s *Service) Approve(ctx context.Context, publicID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	file, err := s.store.Approve(ctx, publicID)
	if err == nil && file != "" {
		s.removeFile(file)
	}
	return err
}

// Delete takes a guide down for good, for a moderator.
func (s *Service) Delete(ctx context.Context, publicID, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	file, err := s.store.Delete(ctx, publicID, reason)
	if err != nil {
		return err
	}
	s.removeFile(file)
	return nil
}

// Ban stops an account from signing in, for a moderator. With purge its guides are deleted too.
// It answers how many were deleted.
func (s *Service) Ban(ctx context.Context, user *store.User, reason string, purge bool) (int, error) {
	if err := s.store.SetBanned(ctx, user.ID, true, reason); err != nil {
		return 0, err
	}
	if !purge {
		return 0, nil
	}
	const purgeBatch = 100
	deleted := 0
	for {
		guides, err := s.store.LiveGuidesOfUser(ctx, user.ID, purgeBatch)
		if err != nil || len(guides) == 0 {
			return deleted, err
		}
		for _, id := range guides {
			switch err := s.Delete(ctx, id, "publisher banned: "+reason); {
			case err == nil:
				deleted++
			case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrNotAllowed):
				// Another moderation action already took this guide down.
			default:
				return deleted, err
			}
		}
	}
}

// FilePath is where a guide's file is kept.
func (s *Service) FilePath(guide *store.Guide) (string, error) {
	return s.blobs.Path(guide.FileHash)
}
