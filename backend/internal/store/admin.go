package store

import (
	"database/sql"
	"errors"
)

// AdminSession is a logged-in admin browser. Only the token's hash is stored.
type AdminSession struct {
	TokenHash  string
	CreatedAt  int64
	LastSeenAt int64
	ExpiresAt  int64
	IP         string
	UserAgent  string
}

func (s *Store) CreateAdminSession(a AdminSession) error {
	_, err := s.DB.Exec(`INSERT INTO admin_sessions (token_hash, created_at, last_seen_at, expires_at, ip, user_agent)
		VALUES (?, ?, ?, ?, ?, ?)`, a.TokenHash, a.CreatedAt, a.LastSeenAt, a.ExpiresAt, a.IP, a.UserAgent)
	return err
}

// GetAdminSession returns a session that hasn't expired.
func (s *Store) GetAdminSession(tokenHash string) (*AdminSession, error) {
	var a AdminSession
	err := s.DB.QueryRow(`SELECT token_hash, created_at, last_seen_at, expires_at, ip, user_agent FROM admin_sessions
		WHERE token_hash = ? AND expires_at > ?`, tokenHash, s.now()).
		Scan(&a.TokenHash, &a.CreatedAt, &a.LastSeenAt, &a.ExpiresAt, &a.IP, &a.UserAgent)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &a, err
}

// ExtendAdminSession moves the expiry forward (sliding session).
func (s *Store) ExtendAdminSession(tokenHash string, lastSeen, expires int64) error {
	_, err := s.DB.Exec(`UPDATE admin_sessions SET last_seen_at = ?, expires_at = ? WHERE token_hash = ?`,
		lastSeen, expires, tokenHash)
	return err
}

func (s *Store) DeleteAdminSession(tokenHash string) error {
	_, err := s.DB.Exec(`DELETE FROM admin_sessions WHERE token_hash = ?`, tokenHash)
	return err
}

// Housekeeping removes expired admin sessions, old activity lines, and automatic blocks that ended
// more than 30 days ago (so their doubling starts over).
func (s *Store) Housekeeping() error {
	now := s.now()
	if _, err := s.DB.Exec(`DELETE FROM admin_sessions WHERE expires_at <= ?`, now); err != nil {
		return err
	}
	if _, err := s.DB.Exec(`DELETE FROM activity WHERE at < ?`, now-30*86400); err != nil {
		return err
	}
	_, err := s.DB.Exec(`DELETE FROM blocks WHERE auto = 1 AND expires_at IS NOT NULL AND expires_at < ?`, now-30*86400)
	return err
}

// Block is a row of blocks, for the admin.
type Block struct {
	ID         int64  `json:"id"`
	CIDR       string `json:"cidr"`
	Reason     string `json:"reason"`
	Auto       bool   `json:"auto"`
	CreatedAt  int64  `json:"created_at"`
	ExpiresAt  *int64 `json:"expires_at"`
	BlockCount int64  `json:"block_count"`
	Hits       int64  `json:"hits"`
	Active     bool   `json:"active"`
}

func (s *Store) ListBlocks() ([]Block, error) {
	now := s.now()
	rows, err := s.DB.Query(`SELECT id, cidr, reason, auto, created_at, expires_at, block_count, hits FROM blocks
		ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Block{}
	for rows.Next() {
		var b Block
		var exp sql.NullInt64
		if err := rows.Scan(&b.ID, &b.CIDR, &b.Reason, &b.Auto, &b.CreatedAt, &exp, &b.BlockCount, &b.Hits); err != nil {
			return nil, err
		}
		if exp.Valid {
			b.ExpiresAt = &exp.Int64
		}
		b.Active = !exp.Valid || exp.Int64 > now
		out = append(out, b)
	}
	return out, rows.Err()
}

// AllowEntry is a row of allowlist.
type AllowEntry struct {
	ID        int64  `json:"id"`
	CIDR      string `json:"cidr"`
	Note      string `json:"note"`
	CreatedAt int64  `json:"created_at"`
}

func (s *Store) ListAllowlist() ([]AllowEntry, error) {
	rows, err := s.DB.Query(`SELECT id, cidr, note, created_at FROM allowlist ORDER BY cidr`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AllowEntry{}
	for rows.Next() {
		var a AllowEntry
		if err := rows.Scan(&a.ID, &a.CIDR, &a.Note, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ActivityEntry is a row of activity.
type ActivityEntry struct {
	ID     int64  `json:"id"`
	At     int64  `json:"at"`
	Kind   string `json:"kind"`
	IP     string `json:"ip"`
	Detail string `json:"detail"`
}

// ListActivity returns the newest lines, optionally of one kind.
func (s *Store) ListActivity(kind string, limit int) ([]ActivityEntry, error) {
	q := `SELECT id, at, kind, ip, detail FROM activity`
	args := []any{}
	if kind != "" {
		q += ` WHERE kind = ?`
		args = append(args, kind)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	rows, err := s.DB.Query(q, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ActivityEntry{}
	for rows.Next() {
		var a ActivityEntry
		if err := rows.Scan(&a.ID, &a.At, &a.Kind, &a.IP, &a.Detail); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
