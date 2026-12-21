package store

import (
	"database/sql"
	"errors"
	"strings"

	"github.com/mattn/go-sqlite3"
)

// Topic is one row of topics.
type Topic struct {
	ID              int64  `json:"-"`
	Name            string `json:"name"`
	PasswordHash    string `json:"-"`
	PasswordVersion int64  `json:"-"`
	CreatedAt       int64  `json:"created_at"`
	LastActivityAt  int64  `json:"last_activity_at"`
	CreatedByIP     string `json:"created_by_ip"`
	EmptySince      *int64 `json:"empty_since"`
	MessageCount    int64  `json:"message_count"`
	BytesUsed       int64  `json:"bytes_used"`
	Version         int64  `json:"-"`
	FileCount       int64  `json:"file_count"`
}

// Protected tells whether the topic has a password.
func (t *Topic) Protected() bool { return t.PasswordHash != "" }

const topicCols = `id, name, password_hash, password_version, created_at, last_activity_at, created_by_ip,
	empty_since, message_count, bytes_used, version, (SELECT COUNT(*) FROM files WHERE files.topic_id = topics.id)`

func scanTopic(row interface{ Scan(...any) error }) (*Topic, error) {
	var t Topic
	var empty sql.NullInt64
	err := row.Scan(&t.ID, &t.Name, &t.PasswordHash, &t.PasswordVersion, &t.CreatedAt, &t.LastActivityAt,
		&t.CreatedByIP, &empty, &t.MessageCount, &t.BytesUsed, &t.Version, &t.FileCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if empty.Valid {
		t.EmptySince = &empty.Int64
	}
	return &t, nil
}

// GetTopic finds a topic by its (lower-case) name.
func (s *Store) GetTopic(name string) (*Topic, error) {
	return scanTopic(s.DB.QueryRow(`SELECT `+topicCols+` FROM topics WHERE name = ?`, name))
}

// GetTopicByID finds a topic by id.
func (s *Store) GetTopicByID(id int64) (*Topic, error) {
	return scanTopic(s.DB.QueryRow(`SELECT `+topicCols+` FROM topics WHERE id = ?`, id))
}

// CreateTopic adds a topic. passwordHash "" makes an open topic. ErrExists when the name is taken.
func (s *Store) CreateTopic(name, passwordHash, ip string) (*Topic, error) {
	now := s.now()
	_, err := s.DB.Exec(`INSERT INTO topics (name, password_hash, created_at, last_activity_at, created_by_ip, empty_since)
		VALUES (?, ?, ?, ?, ?, ?)`, name, passwordHash, now, now, ip, now)
	var se sqlite3.Error
	if errors.As(err, &se) && se.ExtendedCode == sqlite3.ErrConstraintUnique {
		return nil, ErrExists
	}
	if err != nil {
		return nil, err
	}
	return s.GetTopic(name)
}

// SetTopicPassword changes or removes ("") a topic's password. Everyone's access cookie for the
// topic stops working (password_version changes).
func (s *Store) SetTopicPassword(id int64, passwordHash string) error {
	res, err := s.DB.Exec(`UPDATE topics SET password_hash = ?, password_version = password_version + 1,
		version = version + 1 WHERE id = ?`, passwordHash, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// TouchTopic records activity on a topic.
func (s *Store) TouchTopic(id int64) {
	s.DB.Exec(`UPDATE topics SET last_activity_at = ? WHERE id = ?`, s.now(), id)
}

// DeleteTopic removes a topic with all its messages and files (also from disk).
func (s *Store) DeleteTopic(id int64) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stored, err := collectStrings(tx, `SELECT stored_name FROM files WHERE topic_id = ?`, id)
	if err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM topics WHERE id = ?`, id) // messages and files rows cascade
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.removeFiles(stored)
	return nil
}

// TopicFilter selects topics for the admin list.
type TopicFilter struct {
	Show   string // "", "empty", "open", "protected"
	Sort   string // "name", "created", "activity", "size", "messages"
	Query  string // part of the name
	Limit  int
	Offset int
}

// ListTopics returns one page of topics and the total number matching.
func (s *Store) ListTopics(f TopicFilter) ([]Topic, int64, error) {
	var where []string
	var args []any
	switch f.Show {
	case "empty":
		where = append(where, "empty_since IS NOT NULL")
	case "open":
		where = append(where, "password_hash = ''")
	case "protected":
		where = append(where, "password_hash != ''")
	}
	if f.Query != "" {
		where = append(where, "name LIKE ? ESCAPE '\\'")
		args = append(args, "%"+likeEscape(strings.ToLower(f.Query))+"%")
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	order := map[string]string{
		"name": "name ASC", "created": "created_at DESC", "activity": "last_activity_at DESC",
		"size": "bytes_used DESC", "messages": "message_count DESC", "empty": "empty_since ASC",
	}[f.Sort]
	if order == "" {
		order = "last_activity_at DESC"
	}
	var total int64
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM topics`+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.DB.Query(`SELECT `+topicCols+` FROM topics`+cond+` ORDER BY `+order+`, id LIMIT ? OFFSET ?`,
		append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Topic
	for rows.Next() {
		t, err := scanTopic(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *t)
	}
	return out, total, rows.Err()
}

// DeleteEmptyTopics removes topics that have been empty since before cutoff and hold no files.
func (s *Store) DeleteEmptyTopics(cutoff int64) (int64, error) {
	res, err := s.DB.Exec(`DELETE FROM topics WHERE empty_since IS NOT NULL AND empty_since < ?
		AND NOT EXISTS (SELECT 1 FROM files WHERE files.topic_id = topics.id)`, cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func collectStrings(q interface {
	Query(string, ...any) (*sql.Rows, error)
}, query string, args ...any) ([]string, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func collectInts(q interface {
	Query(string, ...any) (*sql.Rows, error)
}, query string, args ...any) ([]int64, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
