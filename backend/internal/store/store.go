// Package store reads and writes the database and the files volume. Every query uses parameters.
//
// The database pool has a single connection (see package db): inside a transaction only the
// transaction is used, and rows are always closed before the next query.
package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	ErrNotFound = errors.New("not found")
	ErrExists   = errors.New("already exists")
	ErrConflict = errors.New("conflict")
)

// Store is the app's data access.
type Store struct {
	DB       *sql.DB
	FilesDir string
	Now      func() time.Time
}

func New(db *sql.DB, filesDir string, now func() time.Time) *Store {
	return &Store{DB: db, FilesDir: filesDir, Now: now}
}

func (s *Store) now() int64 { return s.Now().Unix() }

// FilePath is where a stored file lives: FILES_DIR/<first two chars>/<stored name>.
func (s *Store) FilePath(stored string) string {
	return filepath.Join(s.FilesDir, stored[:2], stored)
}

// removeFiles deletes stored files from disk (after their rows are gone). Missing files are fine.
func (s *Store) removeFiles(stored []string) {
	for _, name := range stored {
		if len(name) >= 2 {
			os.Remove(s.FilePath(name))
		}
	}
}

// placeholders returns "?,?,?" for n values.
func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func int64Args(ids []int64) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}

// recomputeTopic refreshes a topic's counters after messages or files changed.
func recomputeTopic(tx *sql.Tx, topicID, now int64) error {
	_, err := tx.Exec(`UPDATE topics SET
			message_count = (SELECT COUNT(*) FROM messages WHERE topic_id = topics.id),
			bytes_used = (SELECT COALESCE(SUM(size), 0) FROM files WHERE topic_id = topics.id),
			version = version + 1
		WHERE id = ?`, topicID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`UPDATE topics SET empty_since = CASE
			WHEN message_count = 0 THEN COALESCE(empty_since, ?) ELSE NULL END
		WHERE id = ?`, now, topicID)
	return err
}

// Stats is the admin overview's numbers.
type Stats struct {
	Topics      int64 `json:"topics"`
	EmptyTopics int64 `json:"empty_topics"`
	Messages    int64 `json:"messages"`
	Files       int64 `json:"files"`
	FileBytes   int64 `json:"file_bytes"`
	Blocks      int64 `json:"blocks"`
	RateHits24h int64 `json:"rate_limit_hits_24h"`
	Blocks24h   int64 `json:"blocks_24h"`
}

func (s *Store) Stats() (Stats, error) {
	var st Stats
	now := s.now()
	err := s.DB.QueryRow(`SELECT
		(SELECT COUNT(*) FROM topics),
		(SELECT COUNT(*) FROM topics WHERE empty_since IS NOT NULL),
		(SELECT COUNT(*) FROM messages),
		(SELECT COUNT(*) FROM files),
		(SELECT COALESCE(SUM(size), 0) FROM files),
		(SELECT COUNT(*) FROM blocks WHERE expires_at IS NULL OR expires_at > ?),
		(SELECT COUNT(*) FROM activity WHERE kind = 'rate_limit' AND at > ?),
		(SELECT COUNT(*) FROM activity WHERE kind = 'block' AND at > ?)`,
		now, now-86400, now-86400).Scan(&st.Topics, &st.EmptyTopics, &st.Messages, &st.Files, &st.FileBytes,
		&st.Blocks, &st.RateHits24h, &st.Blocks24h)
	return st, err
}

// TotalFileBytes is the size of all stored files.
func (s *Store) TotalFileBytes() (int64, error) {
	var n int64
	err := s.DB.QueryRow(`SELECT COALESCE(SUM(size), 0) FROM files`).Scan(&n)
	return n, err
}
