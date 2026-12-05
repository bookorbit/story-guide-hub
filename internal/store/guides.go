package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type Status string

const (
	Active Status = "active"
	// Held: waiting for a moderator before anyone can find it.
	Held Status = "held"
	// Hidden: taken down after reports or by a moderator, until somebody looks at it.
	Hidden   Status = "hidden"
	Replaced Status = "replaced"
	Removed  Status = "removed"
	Deleted  Status = "deleted"
)

// Live guides keep their file and count against their book and the storage budget.
func (s Status) Live() bool { return s == Active || s == Held || s == Hidden }

var liveStatuses = `('active', 'held', 'hidden')`

type Guide struct {
	ID              int64
	PublicID        string
	BookID          int64
	BookPublicID    string
	UserID          int64
	Publisher       string
	PublisherAvatar string
	Status          Status
	StatusReason    string
	ContentHash     string
	FileHash        string
	Title           string
	Authors         []string
	SeriesName      string
	SeriesIndex     string
	ISBNs           []string
	Language        string
	Words           int64
	Letters         int64
	Pipeline        string
	BuiltOn         string
	ModelFast       string
	ModelCareful    string
	Coverage        float64
	People          int
	Places          int
	Groups          int
	Terms           int
	Ties            int
	Summaries       int
	Chapters        int
	Bytes           int64
	AppVersion      string
	CreatedAt       time.Time
	Downloads       int64
	Confirmations   int64
}

const guideColumns = `g.id, g.public_id, g.book_id, b.public_id, g.user_id, u.login, u.avatar_url, g.status, g.status_reason,
	g.content_hash, g.file_hash, g.title, g.authors, g.series_name, g.series_index, g.isbns, g.language, g.words, g.letters,
	g.pipeline, g.built_on, g.model_fast, g.model_careful, g.coverage, g.people, g.places, g.groups_count, g.terms, g.ties,
	g.summaries, g.chapters, g.bytes, g.app_version, g.created_at, g.downloads, g.confirmations`

const guideFrom = ` FROM guides g JOIN books b ON b.id = g.book_id JOIN users u ON u.id = g.user_id `

func scanGuide(row interface{ Scan(...any) error }, extra ...any) (*Guide, error) {
	var g Guide
	var authors, isbns, created, status string
	fields := []any{&g.ID, &g.PublicID, &g.BookID, &g.BookPublicID, &g.UserID, &g.Publisher, &g.PublisherAvatar, &status, &g.StatusReason,
		&g.ContentHash, &g.FileHash, &g.Title, &authors, &g.SeriesName, &g.SeriesIndex, &isbns, &g.Language, &g.Words, &g.Letters,
		&g.Pipeline, &g.BuiltOn, &g.ModelFast, &g.ModelCareful, &g.Coverage, &g.People, &g.Places, &g.Groups, &g.Terms, &g.Ties,
		&g.Summaries, &g.Chapters, &g.Bytes, &g.AppVersion, &created, &g.Downloads, &g.Confirmations}
	if err := row.Scan(append(fields, extra...)...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	g.Status, g.CreatedAt = Status(status), parseTime(created)
	json.Unmarshal([]byte(authors), &g.Authors)
	if isbns != "" {
		g.ISBNs = strings.Split(isbns, ",")
	}
	return &g, nil
}

func scanGuides(rows *sql.Rows, err error) ([]Guide, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var guides []Guide
	for rows.Next() {
		g, err := scanGuide(rows)
		if err != nil {
			return nil, err
		}
		guides = append(guides, *g)
	}
	return guides, rows.Err()
}

func (s *Store) GuideByPublicID(ctx context.Context, publicID string) (*Guide, error) {
	return scanGuide(s.db.QueryRowContext(ctx, `SELECT `+guideColumns+guideFrom+`WHERE g.public_id = ?`, publicID))
}

// Book is a text, as told by the fingerprints of the guides made for it.
type Book struct {
	ID       int64
	PublicID string
	// Lead is the guide whose details stand for the book: the most confirmed one.
	Lead          Guide
	Guides        int
	Confirmations int64
	Downloads     int64
	LastPublished time.Time
}

func (s *Store) BookByPublicID(ctx context.Context, publicID string) (*Book, []Guide, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM books WHERE public_id = ?`, publicID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	guides, err := scanGuides(s.db.QueryContext(ctx, `SELECT `+guideColumns+guideFrom+`
		WHERE g.book_id = ? AND g.status = 'active' ORDER BY g.confirmations DESC, g.downloads DESC, g.created_at ASC, g.id`, id))
	if err != nil {
		return nil, nil, err
	}
	if len(guides) == 0 {
		return nil, nil, ErrNotFound
	}
	book := Book{ID: id, PublicID: publicID, Lead: guides[0]}
	for _, g := range guides {
		book.add(g)
	}
	return &book, guides, nil
}

func (b *Book) add(g Guide) {
	b.Guides++
	b.Confirmations += g.Confirmations
	b.Downloads += g.Downloads
	if g.CreatedAt.After(b.LastPublished) {
		b.LastPublished = g.CreatedAt
	}
}

// books summarizes the active guides in the requested language, in the given book order.
func (s *Store) books(ctx context.Context, ids []int64, language string) ([]Book, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := make([]any, 0, len(ids)+1)
	for _, id := range ids {
		args = append(args, id)
	}
	filter := ""
	if language != "" {
		filter = " AND g.language = ?"
		args = append(args, language)
	}
	guides, err := scanGuides(s.db.QueryContext(ctx, `SELECT `+guideColumns+guideFrom+`
		WHERE g.status = 'active' AND g.book_id IN (`+placeholders(len(ids))+`)`+filter+`
		ORDER BY g.book_id, g.confirmations DESC, g.downloads DESC, g.created_at ASC, g.id`, args...))
	if err != nil {
		return nil, err
	}
	byID := map[int64]*Book{}
	for _, g := range guides {
		book := byID[g.BookID]
		if book == nil {
			book = &Book{ID: g.BookID, PublicID: g.BookPublicID, Lead: g}
			byID[g.BookID] = book
		}
		book.add(g)
	}
	out := make([]Book, 0, len(ids))
	for _, id := range ids {
		if book := byID[id]; book != nil {
			out = append(out, *book)
		}
	}
	return out, nil
}

// GuidesOfUser are somebody's own guides that still have a file, newest first.
func (s *Store) GuidesOfUser(ctx context.Context, userID int64, limit int) ([]Guide, error) {
	return scanGuides(s.db.QueryContext(ctx, `SELECT `+guideColumns+guideFrom+`
		WHERE g.user_id = ? AND g.status IN `+liveStatuses+` ORDER BY g.created_at DESC LIMIT ?`, userID, limit))
}

// GuidesWithStatus are for moderators, oldest first, so nothing waits forever.
func (s *Store) GuidesWithStatus(ctx context.Context, status Status, limit int) ([]Guide, error) {
	return scanGuides(s.db.QueryContext(ctx, `SELECT `+guideColumns+guideFrom+`
		WHERE g.status = ? ORDER BY g.created_at ASC LIMIT ?`, string(status), limit))
}

// Marks says which of these guides somebody confirmed and which they reported.
func (s *Store) Marks(ctx context.Context, userID int64, guideIDs []int64) (confirmed, reported map[int64]bool, err error) {
	confirmed, reported = map[int64]bool{}, map[int64]bool{}
	if len(guideIDs) == 0 {
		return confirmed, reported, nil
	}
	args := []any{userID}
	for _, id := range guideIDs {
		args = append(args, id)
	}
	for table, into := range map[string]map[int64]bool{"confirmations": confirmed, "reports": reported} {
		rows, err := s.db.QueryContext(ctx, `SELECT guide_id FROM `+table+` WHERE user_id = ? AND guide_id IN (`+placeholders(len(guideIDs))+`)`, args...)
		if err != nil {
			return nil, nil, err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, nil, err
			}
			into[id] = true
		}
		rows.Close()
	}
	return confirmed, reported, nil
}

// FileInUse says whether a live guide still points at a file.
func (s *Store) FileInUse(ctx context.Context, fileHash string) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM guides WHERE file_hash = ? AND status IN `+liveStatuses+` LIMIT 1`, fileHash).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// AddDownloads adds counted downloads, many at a time.
func (s *Store) AddDownloads(ctx context.Context, counts map[int64]int64) error {
	if len(counts) == 0 {
		return nil
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		for id, n := range counts {
			if _, err := tx.ExecContext(ctx, `UPDATE guides SET downloads = downloads + ? WHERE id = ?`, n, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// setStatus moves a guide on, keeping the search index, fingerprints and ISBNs in step: only active
// guides can be found. A deleted guide keeps its fingerprints, so a copy of it is still found.
func setStatus(ctx context.Context, tx *sql.Tx, guideID int64, status Status, reason, now string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE guides SET status = ?, status_reason = ?, updated_at = ? WHERE id = ?`,
		string(status), reason, now, guideID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM guides_fts WHERE rowid = ?`, guideID); err != nil {
		return err
	}
	if status == Active || !status.Live() {
		if _, err := tx.ExecContext(ctx, `DELETE FROM pending_replacements WHERE guide_id = ?`, guideID); err != nil {
			return err
		}
	}
	if status == Active {
		_, err := tx.ExecContext(ctx, `INSERT INTO guides_fts (rowid, title, authors, series)
			SELECT id, title, (SELECT group_concat(value, ' ') FROM json_each(authors)), series_name FROM guides WHERE id = ?`, guideID)
		return err
	}
	if !status.Live() {
		tables := []string{"isbns", "sketch", "bands"}
		switch status {
		case Deleted:
			tables = tables[:1]
		case Removed:
			var reported bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM reports WHERE guide_id = ? AND resolved_at IS NULL)`, guideID).Scan(&reported); err != nil {
				return err
			}
			if reported {
				tables = []string{"isbns", "bands"}
			}
		}
		for _, table := range tables {
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE guide_id = ?`, guideID); err != nil {
				return err
			}
		}
	}
	return nil
}
