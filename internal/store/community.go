package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

const communityContributorsLimit = 25

type Community struct {
	Counts
	Publishers    int64
	Downloads     int64
	Confirmations int64
	Confirmed     []CommunityGuide
	Downloaded    []CommunityGuide
	Untested      []CommunityGuide
	Contributors  []CommunityContributor
}

type CommunityGuide struct {
	PublicID string
	Title    string
	Authors  []string
	Count    int64
}

type CommunityContributor struct {
	Login         string
	Guides        int64
	Confirmations int64
}

// Community reads the public counts and bounded lists from one snapshot.
func (s *Store) Community(ctx context.Context) (Community, error) {
	var c Community
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return c, err
	}
	defer tx.Rollback()

	err = tx.QueryRowContext(ctx, `SELECT COUNT(DISTINCT book_id), COUNT(*), COUNT(DISTINCT user_id),
		COALESCE(SUM(downloads), 0), COALESCE(SUM(confirmations), 0)
		FROM guides WHERE status = 'active'`).
		Scan(&c.Books, &c.Guides, &c.Publishers, &c.Downloads, &c.Confirmations)
	if err != nil {
		return c, err
	}
	c.Confirmed, err = communityGuides(ctx, tx, `SELECT public_id, title, authors, confirmations FROM guides
		WHERE status = 'active' AND confirmations > 0 ORDER BY confirmations DESC, title COLLATE NOCASE, id LIMIT 10`)
	if err != nil {
		return c, err
	}
	c.Downloaded, err = communityGuides(ctx, tx, `SELECT public_id, title, authors, downloads FROM guides
		WHERE status = 'active' AND downloads > 0 ORDER BY downloads DESC, title COLLATE NOCASE, id LIMIT 10`)
	if err != nil {
		return c, err
	}
	c.Untested, err = communityGuides(ctx, tx, `SELECT public_id, title, authors, confirmations FROM guides
		WHERE status = 'active' AND confirmations = 0 ORDER BY created_at DESC, id DESC LIMIT 3`)
	if err != nil {
		return c, err
	}
	c.Contributors, err = communityContributors(ctx, tx)
	if err != nil {
		return c, err
	}
	return c, tx.Commit()
}

func communityGuides(ctx context.Context, tx *sql.Tx, query string) ([]CommunityGuide, error) {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var guides []CommunityGuide
	for rows.Next() {
		var guide CommunityGuide
		var authors string
		if err := rows.Scan(&guide.PublicID, &guide.Title, &authors, &guide.Count); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(authors), &guide.Authors); err != nil {
			return nil, err
		}
		guides = append(guides, guide)
	}
	return guides, rows.Err()
}

func communityContributors(ctx context.Context, tx *sql.Tx) ([]CommunityContributor, error) {
	rows, err := tx.QueryContext(ctx, `SELECT u.login, COUNT(*), SUM(g.confirmations)
		FROM guides g JOIN users u ON u.id = g.user_id WHERE g.status = 'active'
		GROUP BY u.id ORDER BY COUNT(*) DESC, u.login COLLATE NOCASE, u.id LIMIT ?`,
		communityContributorsLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var contributors []CommunityContributor
	for rows.Next() {
		var contributor CommunityContributor
		if err := rows.Scan(&contributor.Login, &contributor.Guides, &contributor.Confirmations); err != nil {
			return nil, err
		}
		contributors = append(contributors, contributor)
	}
	return contributors, rows.Err()
}
