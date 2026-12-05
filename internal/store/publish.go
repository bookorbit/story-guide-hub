package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// Tx is one publish: everything it reads and writes is decided at once.
type Tx struct {
	ctx context.Context
	tx  *sql.Tx
	now string
}

func (s *Store) Publish(ctx context.Context, work func(*Tx) error) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		return work(&Tx{ctx: ctx, tx: tx, now: s.stamp()})
	})
}

// Peer is a live guide that a new one is compared with.
type Peer struct {
	ID           int64
	PublicID     string
	BookID       int64
	UserID       int64
	Status       Status
	StatusReason string
	FileHash     string
	Bytes        int64
	SketchSize   int
	LinesSig     []byte
	LinesCount   int
	// Overlap is how many sketch hashes it shares with the new one.
	Overlap int
}

func (t *Tx) Tombstoned(contentHash string) (bool, error) {
	var one int
	err := t.tx.QueryRowContext(t.ctx, `SELECT 1 FROM tombstones WHERE content_hash = ?`, contentHash).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (t *Tx) LiveByContent(contentHash string) (*Guide, error) {
	return scanGuide(t.tx.QueryRowContext(t.ctx, `SELECT `+guideColumns+guideFrom+`WHERE g.content_hash = ? AND g.status IN `+liveStatuses, contentHash))
}

const peerColumns = `g.id, g.public_id, g.book_id, g.user_id, g.status, g.status_reason, g.file_hash, g.bytes, g.sketch_size, g.lines_sig, g.lines_count`

func (t *Tx) peers(query string, args ...any) ([]Peer, error) {
	rows, err := t.tx.QueryContext(t.ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var peers []Peer
	for rows.Next() {
		var p Peer
		var status string
		if err := rows.Scan(&p.ID, &p.PublicID, &p.BookID, &p.UserID, &status, &p.StatusReason, &p.FileHash, &p.Bytes, &p.SketchSize, &p.LinesSig, &p.LinesCount, &p.Overlap); err != nil {
			return nil, err
		}
		p.Status = Status(status)
		peers = append(peers, p)
	}
	return peers, rows.Err()
}

// SketchMatches finds the best text matches. Withdrawn guides with open reports keep the
// book association, so the reports follow the publisher's next version.
func (t *Tx) SketchMatches(hashes []uint64, limit int) ([]Peer, error) {
	if len(hashes) == 0 {
		return nil, nil
	}
	args := make([]any, 0, len(hashes)+1)
	for _, h := range hashes {
		args = append(args, int64(h))
	}
	args = append(args, limit)
	return t.peers(`SELECT `+peerColumns+`, m.overlap FROM
		(SELECT guide_id, COUNT(*) AS overlap FROM sketch WHERE hash IN (`+placeholders(len(hashes))+`) GROUP BY guide_id) m
		JOIN guides g ON g.id = m.guide_id
		WHERE g.status IN ('active', 'held', 'hidden', 'deleted')
			OR (g.status = 'removed' AND EXISTS
				(SELECT 1 FROM reports WHERE guide_id = g.id AND resolved_at IS NULL))
		ORDER BY m.overlap DESC, g.status = 'removed', g.id LIMIT ?`, args...)
}

// WithdrawnBook recovers the book of an exact re-upload even for older withdrawals whose
// sketches were discarded.
func (t *Tx) WithdrawnBook(content string, userID int64) (int64, error) {
	var id int64
	err := t.tx.QueryRowContext(t.ctx, `SELECT g.book_id FROM guides g WHERE g.user_id = ?
		AND g.content_hash = ? AND g.status = 'removed' AND EXISTS
			(SELECT 1 FROM reports WHERE guide_id = g.id AND resolved_at IS NULL)
		ORDER BY g.id DESC LIMIT 1`, userID, content).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func (t *Tx) PublisherAllowed(userID int64) (bool, error) {
	var allowed bool
	err := t.tx.QueryRowContext(t.ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id = ? AND banned_at IS NULL)`, userID).Scan(&allowed)
	return allowed, err
}

func (t *Tx) StoredBytes() (int64, error) {
	var total int64
	err := t.tx.QueryRowContext(t.ctx, `SELECT COALESCE(SUM(bytes), 0) FROM guides WHERE status IN `+liveStatuses).Scan(&total)
	return total, err
}

func (t *Tx) StageReplacement(guideID, priorID int64) error {
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO pending_replacements (guide_id, prior_id) VALUES (?, ?)`, guideID, priorID)
	return err
}

// LineMatches are the live and deleted guides that share a band of their lines signature with these,
// the most first. Overlap is the number of bands shared.
func (t *Tx) LineMatches(bands []int64, limit int) ([]Peer, error) {
	if len(bands) == 0 {
		return nil, nil
	}
	args := make([]any, 0, len(bands)+1)
	for _, band := range bands {
		args = append(args, band)
	}
	args = append(args, limit)
	return t.peers(`SELECT `+peerColumns+`, m.shared FROM
		(SELECT guide_id, COUNT(*) AS shared FROM bands WHERE band IN (`+placeholders(len(bands))+`) GROUP BY guide_id ORDER BY shared DESC LIMIT ?) m
		JOIN guides g ON g.id = m.guide_id WHERE g.status IN ('active', 'held', 'hidden', 'deleted')`, args...)
}

func (t *Tx) LiveOfBook(bookID int64) ([]Peer, error) {
	return t.peers(`SELECT `+peerColumns+`, 0 FROM guides g WHERE g.book_id = ? AND g.status IN `+liveStatuses, bookID)
}

func (t *Tx) NewBook() (int64, error) {
	for attempt := 0; ; attempt++ {
		result, err := t.tx.ExecContext(t.ctx, `INSERT INTO books (public_id, created_at) VALUES (?, ?)`, newPublicID(), t.now)
		if err != nil && attempt < 3 && strings.Contains(err.Error(), "UNIQUE") {
			continue
		}
		if err != nil {
			return 0, err
		}
		return result.LastInsertId()
	}
}

// NewGuide is a guide that passed every check, with its place decided.
type NewGuide struct {
	BookID       int64
	UserID       int64
	Status       Status
	StatusReason string
	ContentHash  string
	FileHash     string
	LinesSig     []byte
	LinesCount   int
	Sketch       []uint64
	// Bands index the lines signature; empty when the guide has too few lines to compare.
	Bands        []int64
	Title        string
	Authors      []string
	SeriesName   string
	SeriesIndex  string
	ISBNs        []string
	Language     string
	Words        int64
	Letters      int64
	Pipeline     string
	BuiltOn      string
	ModelFast    string
	ModelCareful string
	Coverage     float64
	People       int
	Places       int
	Groups       int
	Terms        int
	Ties         int
	Summaries    int
	Chapters     int
	Bytes        int64
	AppVersion   string
}

func (t *Tx) InsertGuide(n NewGuide) (int64, string, error) {
	authors, _ := json.Marshal(n.Authors)
	var id int64
	var publicID string
	for attempt := 0; ; attempt++ {
		publicID = newPublicID()
		result, err := t.tx.ExecContext(t.ctx, `INSERT INTO guides (public_id, book_id, user_id, status, status_reason, content_hash,
			file_hash, lines_sig, lines_count, sketch_size, title, authors, series_name, series_index, isbns, language, words, letters,
			pipeline, built_on, model_fast, model_careful, coverage, people, places, groups_count, terms, ties, summaries, chapters,
			bytes, app_version, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			publicID, n.BookID, n.UserID, string(n.Status), n.StatusReason, n.ContentHash, n.FileHash, n.LinesSig, n.LinesCount,
			len(n.Sketch), n.Title, string(authors), n.SeriesName, n.SeriesIndex, strings.Join(n.ISBNs, ","), n.Language, n.Words,
			n.Letters, n.Pipeline, n.BuiltOn, n.ModelFast, n.ModelCareful, n.Coverage, n.People, n.Places, n.Groups, n.Terms, n.Ties,
			n.Summaries, n.Chapters, n.Bytes, n.AppVersion, t.now, t.now)
		if err != nil && attempt < 3 && strings.Contains(err.Error(), "guides.public_id") {
			continue
		}
		if err != nil {
			return 0, "", err
		}
		if id, err = result.LastInsertId(); err != nil {
			return 0, "", err
		}
		break
	}
	for _, h := range n.Sketch {
		if _, err := t.tx.ExecContext(t.ctx, `INSERT OR IGNORE INTO sketch (hash, guide_id) VALUES (?, ?)`, int64(h), id); err != nil {
			return 0, "", err
		}
	}
	for _, band := range n.Bands {
		if _, err := t.tx.ExecContext(t.ctx, `INSERT OR IGNORE INTO bands (band, guide_id) VALUES (?, ?)`, band, id); err != nil {
			return 0, "", err
		}
	}
	for _, code := range n.ISBNs {
		if _, err := t.tx.ExecContext(t.ctx, `INSERT OR IGNORE INTO isbns (isbn, guide_id) VALUES (?, ?)`, code, id); err != nil {
			return 0, "", err
		}
	}
	return id, publicID, setStatus(t.ctx, t.tx, id, n.Status, n.StatusReason, t.now)
}

// CarryReports moves unresolved reports from earlier versions by this publisher. The target has
// at most one report per reporter even when more than one of the older versions was reported.
func (t *Tx) CarryReports(to, userID, bookID int64, content string, hideAt int) (bool, error) {
	earlier := `SELECT id FROM guides WHERE user_id = ? AND (book_id = ? OR content_hash = ?)
		AND status IN ('removed', 'replaced')`
	if _, err := t.tx.ExecContext(t.ctx, `INSERT OR IGNORE INTO reports (guide_id, user_id, reason, created_at)
		SELECT ?, user_id, reason, created_at FROM reports WHERE resolved_at IS NULL AND guide_id IN (`+earlier+`)
		ORDER BY created_at DESC, guide_id DESC`, to, userID, bookID, content); err != nil {
		return false, err
	}
	if _, err := t.tx.ExecContext(t.ctx, `DELETE FROM sketch WHERE guide_id IN (`+earlier+`)
		AND EXISTS (SELECT 1 FROM reports WHERE guide_id = sketch.guide_id AND resolved_at IS NULL)`, userID, bookID, content); err != nil {
		return false, err
	}
	if _, err := t.tx.ExecContext(t.ctx, `DELETE FROM reports WHERE resolved_at IS NULL AND guide_id IN (`+earlier+`)`, userID, bookID, content); err != nil {
		return false, err
	}
	var open int
	var status Status
	if err := t.tx.QueryRowContext(t.ctx, `SELECT (SELECT COUNT(*) FROM reports WHERE guide_id = ? AND resolved_at IS NULL), status FROM guides WHERE id = ?`, to, to).Scan(&open, &status); err != nil {
		return false, err
	}
	if status == Active && open >= hideAt {
		return true, t.SetStatus(to, Hidden, "reports")
	}
	return false, nil
}

func (t *Tx) SetStatus(guideID int64, status Status, reason string) error {
	return setStatus(t.ctx, t.tx, guideID, status, reason, t.now)
}
