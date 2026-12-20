package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// File is one row of files.
type File struct {
	ID           string `json:"id"`
	TopicID      int64  `json:"-"`
	MessageID    *int64 `json:"-"`
	OriginalName string `json:"name"`
	StoredName   string `json:"-"`
	Size         int64  `json:"size"`
	MIME         string `json:"mime"`
	IsImage      bool   `json:"is_image"`
	Width        int    `json:"width,omitempty"`
	Height       int    `json:"height,omitempty"`
	Encrypted    bool   `json:"encrypted"`
	CreatedAt    int64  `json:"created_at"`
	ExpiresAt    int64  `json:"expires_at"`
	IP           string `json:"-"`
}

const fileCols = `id, topic_id, message_id, original_name, stored_name, size, mime, is_image, width, height,
	encrypted, created_at, expires_at, ip`

func scanFile(row interface{ Scan(...any) error }) (*File, error) {
	var f File
	var msg sql.NullInt64
	err := row.Scan(&f.ID, &f.TopicID, &msg, &f.OriginalName, &f.StoredName, &f.Size, &f.MIME, &f.IsImage,
		&f.Width, &f.Height, &f.Encrypted, &f.CreatedAt, &f.ExpiresAt, &f.IP)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if msg.Valid {
		f.MessageID = &msg.Int64
	}
	return &f, nil
}

// AddFile records an uploaded file (already moved into place) and adds its size to the topic.
func (s *Store) AddFile(f *File) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO files (id, topic_id, message_id, original_name, stored_name, size, mime, is_image,
		width, height, encrypted, created_at, expires_at, ip) VALUES (?, ?, NULL, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, f.TopicID, f.OriginalName, f.StoredName, f.Size, f.MIME, f.IsImage, f.Width, f.Height, f.Encrypted,
		f.CreatedAt, f.ExpiresAt, f.IP); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE topics SET bytes_used = bytes_used + ?, last_activity_at = ? WHERE id = ?`,
		f.Size, f.CreatedAt, f.TopicID); err != nil {
		return err
	}
	return tx.Commit()
}

// GetFile finds a file of a topic.
func (s *Store) GetFile(topicID int64, id string) (*File, error) {
	return scanFile(s.DB.QueryRow(`SELECT `+fileCols+` FROM files WHERE topic_id = ? AND id = ?`, topicID, id))
}

// DeleteFiles removes files by id (rows and disk) and refreshes their topics.
func (s *Store) DeleteFiles(ids []string) (topics []int64, err error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	stored, err := collectStrings(tx, `SELECT stored_name FROM files WHERE id IN (`+placeholders(len(ids))+`)`, args...)
	if err != nil {
		return nil, err
	}
	topics, err = collectInts(tx, `SELECT DISTINCT topic_id FROM files WHERE id IN (`+placeholders(len(ids))+`)`, args...)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM files WHERE id IN (`+placeholders(len(ids))+`)`, args...); err != nil {
		return nil, err
	}
	now := s.now()
	for _, t := range topics {
		if err := recomputeTopic(tx, t, now); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.removeFiles(stored)
	return topics, nil
}

// ExpiredFileIDs lists files past their deadline: uploads never posted, and leftovers.
func (s *Store) ExpiredFileIDs(limit int) ([]string, error) {
	return collectStrings(s.DB, `SELECT id FROM files WHERE expires_at <= ? LIMIT ?`, s.now(), limit)
}

// FileFilter selects files for the admin list.
type FileFilter struct {
	Query  string // part of the file or topic name
	Sort   string // "size", "created", "expires", "name"
	Limit  int
	Offset int
}

// AdminFile is a file with its topic name.
type AdminFile struct {
	File
	Topic  string `json:"topic"`
	Posted bool   `json:"posted"`
	IP     string `json:"ip"`
}

// ListFiles returns one page of all files and the total matching.
func (s *Store) ListFiles(f FileFilter) ([]AdminFile, int64, error) {
	cond := ""
	var args []any
	if f.Query != "" {
		cond = ` WHERE (files.original_name LIKE ? ESCAPE '\' OR topics.name LIKE ? ESCAPE '\')`
		q := "%" + likeEscape(strings.ToLower(f.Query)) + "%"
		args = append(args, q, q)
	}
	order := map[string]string{"size": "files.size DESC", "created": "files.created_at DESC",
		"expires": "files.expires_at ASC", "name": "files.original_name ASC"}[f.Sort]
	if order == "" {
		order = "files.created_at DESC"
	}
	from := ` FROM files JOIN topics ON topics.id = files.topic_id`
	var total int64
	if err := s.DB.QueryRow(`SELECT COUNT(*)`+from+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	cols := `files.id, files.topic_id, files.message_id, files.original_name, files.stored_name, files.size, files.mime,
		files.is_image, files.width, files.height, files.encrypted, files.created_at, files.expires_at, files.ip`
	rows, err := s.DB.Query(`SELECT `+cols+`, topics.name`+from+cond+` ORDER BY `+order+` LIMIT ? OFFSET ?`,
		append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []AdminFile
	for rows.Next() {
		var af AdminFile
		var msg sql.NullInt64
		if err := rows.Scan(&af.ID, &af.TopicID, &msg, &af.OriginalName, &af.StoredName, &af.Size, &af.MIME, &af.IsImage,
			&af.Width, &af.Height, &af.Encrypted, &af.CreatedAt, &af.ExpiresAt, &af.File.IP, &af.Topic); err != nil {
			return nil, 0, err
		}
		af.Posted = msg.Valid
		af.IP = af.File.IP
		out = append(out, af)
	}
	return out, total, rows.Err()
}

// SweepDisk deletes files in FILES_DIR that no row points to and that are older than minAge
// (left behind by a crash mid-upload, or by deleting rows without the disk file). It also clears
// old temporary uploads. Returns how many were removed.
func (s *Store) SweepDisk(minAge time.Duration) (int, error) {
	known := map[string]bool{}
	names, err := collectStrings(s.DB, `SELECT stored_name FROM files`)
	if err != nil {
		return 0, err
	}
	for _, n := range names {
		known[n] = true
	}
	cutoff := s.Now().Add(-minAge)
	removed := 0
	err = filepath.WalkDir(s.FilesDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if known[d.Name()] {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.ModTime().After(cutoff) {
			return nil
		}
		if os.Remove(path) == nil {
			removed++
		}
		return nil
	})
	return removed, err
}
