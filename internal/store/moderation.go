package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"time"
)

// ErrNotAllowed is an action on a guide that is not in a state for it.
var ErrNotAllowed = errors.New("not allowed")

// Confirm says a guide worked for somebody, or takes that back. It answers the guide's count.
func (s *Store) Confirm(ctx context.Context, guideID, userID int64, on bool) (int64, error) {
	var count int64
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var owner int64
		var status string
		if err := tx.QueryRowContext(ctx, `SELECT user_id, status FROM guides WHERE id = ?`, guideID).Scan(&owner, &status); err != nil {
			return err
		}
		if owner == userID || Status(status) != Active {
			return ErrNotAllowed
		}
		query, step := `INSERT OR IGNORE INTO confirmations (guide_id, user_id, created_at) VALUES (?, ?, ?)`, 1
		args := []any{guideID, userID, s.stamp()}
		if !on {
			query, step, args = `DELETE FROM confirmations WHERE guide_id = ? AND user_id = ?`, -1, args[:2]
		}
		result, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		if changed, _ := result.RowsAffected(); changed == 1 {
			if _, err := tx.ExecContext(ctx, `UPDATE guides SET confirmations = confirmations + ? WHERE id = ?`, step, guideID); err != nil {
				return err
			}
		}
		return tx.QueryRowContext(ctx, `SELECT confirmations FROM guides WHERE id = ?`, guideID).Scan(&count)
	})
	return count, err
}

// Report records why somebody thinks a guide is wrong, once per person. Enough open reports from
// different people hide an active guide until a moderator looks at it.
func (s *Store) Report(ctx context.Context, guideID, userID int64, reason string, hideAt int) (hidden bool, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var owner int64
		var status string
		if err := tx.QueryRowContext(ctx, `SELECT user_id, status FROM guides WHERE id = ?`, guideID).Scan(&owner, &status); err != nil {
			return err
		}
		if owner == userID || !Status(status).Live() {
			return ErrNotAllowed
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO reports (guide_id, user_id, reason, created_at) VALUES (?, ?, ?, ?)`,
			guideID, userID, reason, s.stamp()); err != nil {
			return err
		}
		var open int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM reports WHERE guide_id = ? AND resolved_at IS NULL`, guideID).Scan(&open); err != nil {
			return err
		}
		if Status(status) == Active && open >= hideAt {
			hidden = true
			return setStatus(ctx, tx, guideID, Hidden, "reports", s.stamp())
		}
		return nil
	})
	return hidden, err
}

// RemoveOwn takes somebody's own guide down and answers the file to delete. A guide taken down
// after reports cannot come back by being removed and sent again.
func (s *Store) RemoveOwn(ctx context.Context, guideID, userID int64) (string, error) {
	var file string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var owner int64
		var status, reason string
		if err := tx.QueryRowContext(ctx, `SELECT user_id, status, status_reason, file_hash FROM guides WHERE id = ?`, guideID).Scan(&owner, &status, &reason, &file); err != nil {
			return err
		}
		if owner != userID || !Status(status).Live() {
			return ErrNotAllowed
		}
		if Status(status) == Hidden {
			if err := tombstone(ctx, tx, guideID, "removed while hidden: "+reason, s.stamp()); err != nil {
				return err
			}
			return setStatus(ctx, tx, guideID, Deleted, "removed by its publisher while hidden", s.stamp())
		}
		return setStatus(ctx, tx, guideID, Removed, "", s.stamp())
	})
	return file, err
}

func tombstone(ctx context.Context, tx *sql.Tx, guideID int64, reason, now string) error {
	_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO tombstones (content_hash, book_id, lines_sig, lines_count, reason, created_at)
		SELECT content_hash, book_id, lines_sig, lines_count, ?, ? FROM guides WHERE id = ?`, reason, now, guideID)
	return err
}

func (s *Store) guideID(ctx context.Context, tx *sql.Tx, publicID string) (int64, Status, string, error) {
	var id int64
	var status, file string
	err := tx.QueryRowContext(ctx, `SELECT id, status, file_hash FROM guides WHERE public_id = ?`, publicID).Scan(&id, &status, &file)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", "", ErrNotFound
	}
	return id, Status(status), file, err
}

// Approve makes a held or hidden guide active, returning the file of any guide it replaces.
func (s *Store) Approve(ctx context.Context, publicID string) (string, error) {
	var stale string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		id, status, _, err := s.guideID(ctx, tx, publicID)
		if err != nil {
			return err
		}
		if !status.Live() {
			return fmt.Errorf("%w: the guide is %s", ErrNotAllowed, status)
		}
		now := s.stamp()
		var priorID int64
		err = tx.QueryRowContext(ctx, `SELECT g.id, g.file_hash FROM pending_replacements p
			JOIN guides g ON g.id = p.prior_id WHERE p.guide_id = ? AND g.status IN `+liveStatuses, id).Scan(&priorID, &stale)
		switch {
		case err == nil:
			if err := setStatus(ctx, tx, priorID, Replaced, "replaced by "+publicID, now); err != nil {
				return err
			}
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE reports SET resolved_at = ? WHERE guide_id = ? AND resolved_at IS NULL`, now, id); err != nil {
			return err
		}
		return setStatus(ctx, tx, id, Active, "", now)
	})
	return stale, err
}

func (s *Store) Hide(ctx context.Context, publicID, reason string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		id, status, _, err := s.guideID(ctx, tx, publicID)
		if err != nil {
			return err
		}
		if !status.Live() {
			return fmt.Errorf("%w: the guide is %s", ErrNotAllowed, status)
		}
		return setStatus(ctx, tx, id, Hidden, reason, s.stamp())
	})
}

// Delete takes a guide down for good and keeps its fingerprints, so neither it nor a copy of it
// can be sent again. It answers the file to delete.
func (s *Store) Delete(ctx context.Context, publicID, reason string) (string, error) {
	var file string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		id, status, hash, err := s.guideID(ctx, tx, publicID)
		if err != nil {
			return err
		}
		if !status.Live() {
			return fmt.Errorf("%w: the guide is %s", ErrNotAllowed, status)
		}
		file = hash
		if err := tombstone(ctx, tx, id, reason, s.stamp()); err != nil {
			return err
		}
		return setStatus(ctx, tx, id, Deleted, reason, s.stamp())
	})
	return file, err
}

// DismissReports closes a guide's reports, and brings it back when reports hid it.
func (s *Store) DismissReports(ctx context.Context, publicID string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		id, status, _, err := s.guideID(ctx, tx, publicID)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE reports SET resolved_at = ? WHERE guide_id = ? AND resolved_at IS NULL`, s.stamp(), id); err != nil {
			return err
		}
		var reason string
		if err := tx.QueryRowContext(ctx, `SELECT status_reason FROM guides WHERE id = ?`, id).Scan(&reason); err != nil {
			return err
		}
		if status == Removed {
			_, err := tx.ExecContext(ctx, `DELETE FROM sketch WHERE guide_id = ?`, id)
			return err
		}
		if status == Hidden && reason == "reports" {
			var pending bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pending_replacements WHERE guide_id = ?)`, id).Scan(&pending); err != nil {
				return err
			}
			if !pending {
				return setStatus(ctx, tx, id, Active, "", s.stamp())
			}
		}
		return nil
	})
}

// LiveGuidesOfUser are the public ids of somebody's guides that still have a file.
func (s *Store) LiveGuidesOfUser(ctx context.Context, userID int64, limit int) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT public_id FROM guides WHERE user_id = ? AND status IN `+liveStatuses+` ORDER BY id LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

type ReportSummary struct {
	Guide   Guide
	Open    int
	Reasons map[string]int
}

// The queue keeps reports from withdrawn and superseded guides available until they are resolved.
const reportQueueStatuses = `('active', 'held', 'hidden', 'removed', 'replaced')`

// OpenReports are guides with unresolved reports, the most reported first.
func (s *Store) OpenReports(ctx context.Context, limit int) ([]ReportSummary, error) {
	if limit < 1 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `WITH ranked AS (
		SELECT r.guide_id, COUNT(*) AS open FROM reports r JOIN guides g ON g.id = r.guide_id
		WHERE r.resolved_at IS NULL AND g.status IN `+reportQueueStatuses+`
		GROUP BY r.guide_id ORDER BY open DESC, r.guide_id LIMIT ?
	), reasons AS (
		SELECT r.guide_id, r.reason, COUNT(*) AS n FROM reports r JOIN ranked ON ranked.guide_id = r.guide_id
		WHERE r.resolved_at IS NULL GROUP BY r.guide_id, r.reason
	), summaries AS (
		SELECT guide_id, json_group_object(reason, n) AS counts FROM reasons GROUP BY guide_id
	)
	SELECT `+guideColumns+`, ranked.open, summaries.counts`+guideFrom+`
	JOIN ranked ON ranked.guide_id = g.id JOIN summaries ON summaries.guide_id = g.id
	ORDER BY ranked.open DESC, g.id`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReportSummary
	for rows.Next() {
		var summary ReportSummary
		var reasons string
		g, err := scanGuide(rows, &summary.Open, &reasons)
		if err != nil {
			return nil, err
		}
		summary.Guide = *g
		if err := json.Unmarshal([]byte(reasons), &summary.Reasons); err != nil {
			return nil, err
		}
		out = append(out, summary)
	}
	return out, rows.Err()
}

// OpenReportsOn counts, by reason, the reports of one guide nobody has looked at.
func (s *Store) OpenReportsOn(ctx context.Context, guideID int64) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT reason, COUNT(*) FROM reports WHERE guide_id = ? AND resolved_at IS NULL GROUP BY reason`, guideID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	reasons := map[string]int{}
	for rows.Next() {
		var reason string
		var n int
		if err := rows.Scan(&reason, &n); err != nil {
			return nil, err
		}
		reasons[reason] = n
	}
	return reasons, rows.Err()
}

type IPBan struct {
	Prefix    netip.Prefix
	Reason    string
	CreatedAt time.Time
	ExpiresAt *time.Time
}

func (s *Store) BanIP(ctx context.Context, prefix netip.Prefix, reason string, until *time.Time) error {
	var expires any
	if until != nil {
		expires = formatTime(*until)
	}
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO ip_bans (cidr, reason, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		prefix.Masked().String(), reason, s.stamp(), expires)
	return err
}

func (s *Store) UnbanIP(ctx context.Context, prefix netip.Prefix) (bool, error) {
	result, err := s.db.ExecContext(ctx, `DELETE FROM ip_bans WHERE cidr = ?`, prefix.Masked().String())
	if err != nil {
		return false, err
	}
	n, _ := result.RowsAffected()
	return n > 0, nil
}

// IPBans are the bans in force.
func (s *Store) IPBans(ctx context.Context) ([]IPBan, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT cidr, reason, created_at, expires_at FROM ip_bans WHERE expires_at IS NULL OR expires_at > ?`, s.stamp())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var bans []IPBan
	for rows.Next() {
		var cidr, reason, created string
		var expires sql.NullString
		if err := rows.Scan(&cidr, &reason, &created, &expires); err != nil {
			return nil, err
		}
		prefix, err := netip.ParsePrefix(cidr)
		if err != nil {
			continue
		}
		bans = append(bans, IPBan{Prefix: prefix, Reason: reason, CreatedAt: parseTime(created), ExpiresAt: nullTime(expires)})
	}
	return bans, rows.Err()
}

type Stats struct {
	Users       int64
	Banned      int64
	Books       int64
	ByStatus    map[Status]int64
	StoredBytes int64
	OpenReports int64
	Tombstones  int64
}

func (s *Store) Stats(ctx context.Context) (Stats, error) {
	st := Stats{ByStatus: map[Status]int64{}}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(banned_at) FROM users`).Scan(&st.Users, &st.Banned); err != nil {
		return st, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM guides GROUP BY status`)
	if err != nil {
		return st, err
	}
	for rows.Next() {
		var status string
		var n int64
		if err := rows.Scan(&status, &n); err != nil {
			rows.Close()
			return st, err
		}
		st.ByStatus[Status(status)] = n
	}
	rows.Close()
	queries := []struct {
		query string
		into  *int64
	}{
		{`SELECT COUNT(DISTINCT book_id) FROM guides WHERE status = 'active'`, &st.Books},
		{`SELECT COALESCE(SUM(bytes), 0) FROM guides WHERE status IN ` + liveStatuses, &st.StoredBytes},
		{`SELECT COUNT(DISTINCT r.guide_id) FROM reports r JOIN guides g ON g.id = r.guide_id WHERE r.resolved_at IS NULL AND g.status IN ` + reportQueueStatuses, &st.OpenReports},
		{`SELECT COUNT(*) FROM tombstones`, &st.Tombstones},
	}
	for _, q := range queries {
		if err := s.db.QueryRowContext(ctx, q.query).Scan(q.into); err != nil {
			return st, err
		}
	}
	return st, nil
}
