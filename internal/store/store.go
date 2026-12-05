// Package store keeps everything the hub knows in one SQLite database: people, their sessions,
// books, guides and their fingerprints, the search index, confirmations, reports and bans.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")

type Store struct {
	db  *sql.DB
	now func() time.Time
}

const schema = `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY,
	github_id INTEGER NOT NULL UNIQUE,
	login TEXT NOT NULL,
	avatar_url TEXT NOT NULL DEFAULT '',
	github_created_at TEXT NOT NULL,
	created_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL,
	banned_at TEXT,
	ban_reason TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS users_login ON users(login COLLATE NOCASE);

CREATE TABLE IF NOT EXISTS exemptions (
	github_id INTEGER PRIMARY KEY,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
	token_hash BLOB PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS sessions_user ON sessions(user_id);

CREATE TABLE IF NOT EXISTS books (
	id INTEGER PRIMARY KEY,
	public_id TEXT NOT NULL UNIQUE,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS guides (
	id INTEGER PRIMARY KEY,
	public_id TEXT NOT NULL UNIQUE,
	book_id INTEGER NOT NULL REFERENCES books(id),
	user_id INTEGER NOT NULL REFERENCES users(id),
	status TEXT NOT NULL,
	status_reason TEXT NOT NULL DEFAULT '',
	content_hash TEXT NOT NULL,
	file_hash TEXT NOT NULL,
	lines_sig BLOB NOT NULL,
	lines_count INTEGER NOT NULL,
	sketch_size INTEGER NOT NULL,
	title TEXT NOT NULL,
	authors TEXT NOT NULL,
	series_name TEXT NOT NULL DEFAULT '',
	series_index TEXT NOT NULL DEFAULT '',
	isbns TEXT NOT NULL DEFAULT '',
	language TEXT NOT NULL,
	words INTEGER NOT NULL,
	letters INTEGER NOT NULL,
	pipeline TEXT NOT NULL,
	built_on TEXT NOT NULL,
	model_fast TEXT NOT NULL DEFAULT '',
	model_careful TEXT NOT NULL DEFAULT '',
	coverage REAL NOT NULL,
	people INTEGER NOT NULL,
	places INTEGER NOT NULL,
	groups_count INTEGER NOT NULL,
	terms INTEGER NOT NULL,
	ties INTEGER NOT NULL,
	summaries INTEGER NOT NULL,
	chapters INTEGER NOT NULL,
	bytes INTEGER NOT NULL,
	app_version TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	downloads INTEGER NOT NULL DEFAULT 0,
	confirmations INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX IF NOT EXISTS guides_live_content ON guides(content_hash) WHERE status IN ('active', 'held', 'hidden');
CREATE INDEX IF NOT EXISTS guides_book ON guides(book_id, status);
CREATE INDEX IF NOT EXISTS guides_user ON guides(user_id, status);
CREATE INDEX IF NOT EXISTS guides_status_created ON guides(status, created_at);

CREATE TABLE IF NOT EXISTS pending_replacements (
	guide_id INTEGER PRIMARY KEY REFERENCES guides(id),
	prior_id INTEGER NOT NULL REFERENCES guides(id)
);

CREATE TABLE IF NOT EXISTS sketch (
	hash INTEGER NOT NULL,
	guide_id INTEGER NOT NULL REFERENCES guides(id) ON DELETE CASCADE,
	PRIMARY KEY (hash, guide_id)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS sketch_guide ON sketch(guide_id);

CREATE TABLE IF NOT EXISTS bands (
	band INTEGER NOT NULL,
	guide_id INTEGER NOT NULL REFERENCES guides(id) ON DELETE CASCADE,
	PRIMARY KEY (band, guide_id)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS bands_guide ON bands(guide_id);

CREATE TABLE IF NOT EXISTS isbns (
	isbn TEXT NOT NULL,
	guide_id INTEGER NOT NULL REFERENCES guides(id) ON DELETE CASCADE,
	PRIMARY KEY (isbn, guide_id)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS isbns_guide ON isbns(guide_id);

CREATE VIRTUAL TABLE IF NOT EXISTS guides_fts USING fts5(title, authors, series, tokenize = 'unicode61 remove_diacritics 2');

CREATE TABLE IF NOT EXISTS confirmations (
	guide_id INTEGER NOT NULL REFERENCES guides(id) ON DELETE CASCADE,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	created_at TEXT NOT NULL,
	PRIMARY KEY (guide_id, user_id)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS confirmations_user ON confirmations(user_id, created_at);

CREATE TABLE IF NOT EXISTS reports (
	guide_id INTEGER NOT NULL REFERENCES guides(id) ON DELETE CASCADE,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	reason TEXT NOT NULL,
	created_at TEXT NOT NULL,
	resolved_at TEXT,
	PRIMARY KEY (guide_id, user_id)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS reports_open ON reports(resolved_at, guide_id);

CREATE TABLE IF NOT EXISTS tombstones (
	content_hash TEXT PRIMARY KEY,
	book_id INTEGER,
	lines_sig BLOB NOT NULL,
	lines_count INTEGER NOT NULL,
	reason TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS tombstones_book ON tombstones(book_id);

CREATE TABLE IF NOT EXISTS ip_bans (
	cidr TEXT PRIMARY KEY,
	reason TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	expires_at TEXT
);
`

// Open opens or creates the database. Writes take the lock when they begin, so two never wait on
// each other halfway through.
func Open(path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	return &Store{db: db, now: time.Now}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// SetClock is for tests.
func (s *Store) SetClock(now func() time.Time) { s.now = now }

func (s *Store) stamp() string { return formatTime(s.now()) }

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseTime(value string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, value)
	return t
}

func nullTime(value sql.NullString) *time.Time {
	if !value.Valid {
		return nil
	}
	t := parseTime(value.String)
	return &t
}

// Backup writes a consistent copy of the database to a new file.
func (s *Store) Backup(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, "VACUUM INTO ?", path)
	return err
}

// Ping is for health checks.
func (s *Store) Ping(ctx context.Context) error {
	var one int
	return s.db.QueryRowContext(ctx, "SELECT 1").Scan(&one)
}

const idAlphabet = "23456789abcdefghjkmnpqrstuvwxyz"

// newPublicID is an id that cannot be guessed from the ones before it, so pages cannot be walked.
func newPublicID() string {
	var raw [10]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic(err)
	}
	var b strings.Builder
	for _, v := range raw {
		b.WriteByte(idAlphabet[int(v)%len(idAlphabet)])
	}
	return b.String()
}

func placeholders(n int) string {
	if n == 0 {
		return "NULL"
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}
