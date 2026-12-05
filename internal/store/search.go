package store

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/bookorbit/story-guide-hub/internal/isbn"
)

const (
	SortRelevance = "relevance"
	SortConfirmed = "confirmed"
	SortNewest    = "newest"

	searchTokensMax  = 8
	searchTokenRunes = 40
	// Pages past this are not shown: nobody reads them, and each costs more than the one before.
	SearchOffsetMax = 1000
)

type SearchQuery struct {
	Text     string
	Language string
	Sort     string
	Offset   int
	Limit    int
}

var tokenPattern = regexp.MustCompile(`[\p{L}\p{N}]+`)

// matchQuery turns what somebody typed into an FTS5 query of quoted prefixes, so no character of
// theirs is ever read as query syntax.
func matchQuery(text string) string {
	var parts []string
	for _, token := range tokenPattern.FindAllString(strings.ToLower(text), -1) {
		if utf8.RuneCountInString(token) < 2 {
			continue
		}
		if utf8.RuneCountInString(token) > searchTokenRunes {
			token = string([]rune(token)[:searchTokenRunes])
		}
		parts = append(parts, `"`+token+`"*`)
		if len(parts) == searchTokensMax {
			break
		}
	}
	return strings.Join(parts, " ")
}

// Search finds books by their title, authors or series, or by ISBN, among active guides. It says
// whether there are more after this page.
func (s *Store) Search(ctx context.Context, q SearchQuery) ([]Book, bool, error) {
	if q.Limit <= 0 || q.Limit > 50 {
		q.Limit = 20
	}
	if q.Offset < 0 || q.Offset > SearchOffsetMax {
		return nil, false, nil
	}
	var args []any
	language := ""
	if q.Language != "" {
		language = ` AND g.language = ?`
	}
	var query string
	if code, ok := isbn.Normalize(strings.TrimSpace(q.Text)); ok {
		order := `SUM(g.confirmations) DESC, MAX(g.created_at) DESC`
		if q.Sort == SortNewest {
			order = `MAX(g.created_at) DESC`
		}
		query = `SELECT g.book_id FROM isbns i JOIN guides g ON g.id = i.guide_id
			WHERE i.isbn = ? AND g.status = 'active'` + language + ` GROUP BY g.book_id ORDER BY ` + order
		args = append(args, code)
	} else if match := matchQuery(q.Text); match != "" {
		// bm25 cannot be used inside an aggregate, so each guide is ranked first and books after.
		order := `MIN(rank), SUM(confirmations) DESC`
		switch q.Sort {
		case SortConfirmed:
			order = `SUM(confirmations) DESC, MIN(rank)`
		case SortNewest:
			order = `MAX(created_at) DESC`
		}
		query = `WITH ranked AS MATERIALIZED (
				SELECT g.book_id, g.confirmations, g.created_at, bm25(guides_fts, 10.0, 5.0, 3.0) AS rank
				FROM guides_fts JOIN guides g ON g.id = guides_fts.rowid
				WHERE guides_fts MATCH ? AND g.status = 'active'` + language + `
			) SELECT book_id FROM ranked GROUP BY book_id ORDER BY ` + order
		args = append(args, match)
	} else if strings.TrimSpace(q.Text) != "" {
		return nil, false, nil
	} else {
		order := `MAX(g.created_at) DESC`
		if q.Sort == SortConfirmed {
			order = `SUM(g.confirmations) DESC, MAX(g.created_at) DESC`
		}
		query = `SELECT g.book_id FROM guides g WHERE g.status = 'active'` + language + ` GROUP BY g.book_id ORDER BY ` + order
	}
	if q.Language != "" {
		args = append(args, q.Language)
	}
	args = append(args, q.Limit+1, q.Offset)
	rows, err := s.db.QueryContext(ctx, query+`, book_id ASC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, false, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, false, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	more := len(ids) > q.Limit
	if more {
		ids = ids[:q.Limit]
	}
	books, err := s.books(ctx, ids, q.Language)
	return books, more, err
}

// Counts are for the front page.
type Counts struct {
	Books  int64
	Guides int64
}

func (s *Store) Counts(ctx context.Context) (Counts, error) {
	var c Counts
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT book_id), COUNT(*) FROM guides WHERE status = 'active'`).Scan(&c.Books, &c.Guides)
	return c, err
}
