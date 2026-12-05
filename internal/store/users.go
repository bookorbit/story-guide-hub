package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"time"
)

type User struct {
	ID              int64
	GitHubID        int64
	Login           string
	AvatarURL       string
	GitHubCreatedAt time.Time
	CreatedAt       time.Time
	Banned          bool
	BanReason       string
}

// GitHubAccount is what GitHub says about whoever signed in.
type GitHubAccount struct {
	ID        int64
	Login     string
	AvatarURL string
	CreatedAt time.Time
}

const userColumns = `id, github_id, login, avatar_url, github_created_at, created_at, banned_at, ban_reason`

func scanUser(row interface{ Scan(...any) error }) (*User, error) {
	var u User
	var githubCreated, created string
	var banned sql.NullString
	if err := row.Scan(&u.ID, &u.GitHubID, &u.Login, &u.AvatarURL, &githubCreated, &created, &banned, &u.BanReason); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	u.GitHubCreatedAt, u.CreatedAt, u.Banned = parseTime(githubCreated), parseTime(created), banned.Valid
	return &u, nil
}

// SignIn records an account GitHub vouched for, keeping its login and picture current. A login
// can move to another account on GitHub; the id never does.
func (s *Store) SignIn(ctx context.Context, account GitHubAccount) (*User, error) {
	now := s.stamp()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO users (github_id, login, avatar_url, github_created_at, created_at, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (github_id) DO UPDATE SET login = excluded.login, avatar_url = excluded.avatar_url,
			github_created_at = excluded.github_created_at, last_seen_at = excluded.last_seen_at`,
		account.ID, account.Login, account.AvatarURL, formatTime(account.CreatedAt), now, now)
	if err != nil {
		return nil, err
	}
	return scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE github_id = ?`, account.ID))
}

// ErrAmbiguous is a login more than one account has had: GitHub lets logins change hands.
var ErrAmbiguous = errors.New("more than one account has had this login")

// UserByLogin is the one account known by a login. Two accounts can have had the same one, as
// somebody can rename an account and hand its old login to another; then it refuses to guess.
func (s *Store) UserByLogin(ctx context.Context, login string) (*User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+userColumns+` FROM users WHERE login = ? COLLATE NOCASE LIMIT 2`, strings.TrimPrefix(login, "@"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []*User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		found = append(found, u)
	}
	switch {
	case len(found) == 0:
		return nil, ErrNotFound
	case len(found) > 1:
		return nil, ErrAmbiguous
	}
	return found[0], rows.Err()
}

// UserOfGuide is whoever published a guide.
func (s *Store) UserOfGuide(ctx context.Context, publicID string) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT `+prefixed("u.", userColumns)+` FROM guides g JOIN users u ON u.id = g.user_id WHERE g.public_id = ?`, publicID))
}

func (s *Store) UserByGitHubID(ctx context.Context, id int64) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE github_id = ?`, id))
}

// Exempt lets an account younger than the minimum age sign in. It goes by GitHub's id for the
// account, which never changes hands as a login can.
func (s *Store) Exempt(ctx context.Context, githubID int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO exemptions (github_id, created_at) VALUES (?, ?)`, githubID, s.stamp())
	return err
}

func (s *Store) IsExempt(ctx context.Context, githubID int64) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM exemptions WHERE github_id = ?`, githubID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) SetBanned(ctx context.Context, userID int64, banned bool, reason string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if !banned {
			_, err := tx.ExecContext(ctx, `UPDATE users SET banned_at = NULL, ban_reason = '' WHERE id = ?`, userID)
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET banned_at = ?, ban_reason = ? WHERE id = ?`, s.stamp(), reason, userID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
		return err
	})
}

// BannedUsers are the banned accounts, the latest ban first.
func (s *Store) BannedUsers(ctx context.Context, limit int) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+userColumns+` FROM users WHERE banned_at IS NOT NULL ORDER BY banned_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var users []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, *u)
	}
	return users, rows.Err()
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// NewSession signs somebody in. Only a hash of the token is kept, so a copy of the database signs
// nobody in.
func (s *Store) NewSession(ctx context.Context, userID int64, ttl time.Duration) (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	now := s.now()
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		hashToken(token), userID, formatTime(now), formatTime(now.Add(ttl)))
	return token, err
}

// SessionUser is who a session belongs to, while it lasts and they are not banned.
func (s *Store) SessionUser(ctx context.Context, token string) (*User, error) {
	if token == "" || len(token) > 100 {
		return nil, ErrNotFound
	}
	return s.SessionUserByHash(ctx, hashToken(token))
}

// SessionUserByHash is also used by signed BookOrbit grants, which carry no cookie credential.
func (s *Store) SessionUserByHash(ctx context.Context, hash []byte) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `
		SELECT `+prefixed("u.", userColumns)+` FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_at > ? AND u.banned_at IS NULL`, hash, s.stamp()))
}

func (s *Store) EndSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

func (s *Store) PruneSessions(ctx context.Context) (int64, error) {
	result, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, s.stamp())
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func prefixed(prefix, columns string) string {
	parts := strings.Split(columns, ",")
	for i, part := range parts {
		parts[i] = prefix + strings.TrimSpace(part)
	}
	return strings.Join(parts, ", ")
}

func (s *Store) tx(ctx context.Context, work func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := work(tx); err != nil {
		return err
	}
	return tx.Commit()
}
