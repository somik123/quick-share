package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// Message is one row of messages, with its files.
type Message struct {
	ID         int64  `json:"id"`
	TopicID    int64  `json:"-"`
	Body       string `json:"body"`
	Encrypted  bool   `json:"encrypted"`
	AuthorName string `json:"author_name"`
	AvatarSeed string `json:"avatar_seed"`
	CreatedAt  int64  `json:"created_at"`
	ExpiresAt  int64  `json:"expires_at"`
	IP         string `json:"ip,omitempty"` // only filled for the admin
	Files      []File `json:"files"`
}

const messageCols = `id, topic_id, body, encrypted, author_name, avatar_seed, created_at, expires_at, ip`

func scanMessage(row interface{ Scan(...any) error }) (*Message, error) {
	var m Message
	err := row.Scan(&m.ID, &m.TopicID, &m.Body, &m.Encrypted, &m.AuthorName, &m.AvatarSeed, &m.CreatedAt,
		&m.ExpiresAt, &m.IP)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &m, err
}

// MessagePage selects messages: newer than After, or older than Before, or (both 0) the newest.
type MessagePage struct {
	After, Before int64
	Limit         int
}

// ListMessages returns messages oldest first, and whether there are more in the direction asked
// (older ones for the newest/Before pages, newer ones for After).
func (s *Store) ListMessages(topicID int64, p MessagePage) ([]Message, bool, error) {
	now := s.now()
	var rows *sql.Rows
	var err error
	switch {
	case p.After > 0:
		rows, err = s.DB.Query(`SELECT `+messageCols+` FROM messages WHERE topic_id = ? AND id > ? AND expires_at > ?
			ORDER BY id ASC LIMIT ?`, topicID, p.After, now, p.Limit+1)
	case p.Before > 0:
		rows, err = s.DB.Query(`SELECT `+messageCols+` FROM messages WHERE topic_id = ? AND id < ? AND expires_at > ?
			ORDER BY id DESC LIMIT ?`, topicID, p.Before, now, p.Limit+1)
	default:
		rows, err = s.DB.Query(`SELECT `+messageCols+` FROM messages WHERE topic_id = ? AND expires_at > ?
			ORDER BY id DESC LIMIT ?`, topicID, now, p.Limit+1)
	}
	if err != nil {
		return nil, false, err
	}
	var list []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			rows.Close()
			return nil, false, err
		}
		list = append(list, *m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	more := len(list) > p.Limit
	if more {
		list = list[:p.Limit]
	}
	if p.After == 0 { // fetched newest first: put back in time order
		for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
			list[i], list[j] = list[j], list[i]
		}
	}
	if err := s.attachFiles(list); err != nil {
		return nil, false, err
	}
	return list, more, nil
}

// attachFiles fills in each message's files with one query.
func (s *Store) attachFiles(list []Message) error {
	if len(list) == 0 {
		return nil
	}
	ids := make([]int64, len(list))
	index := map[int64]int{}
	for i, m := range list {
		ids[i] = m.ID
		index[m.ID] = i
		list[i].Files = []File{}
	}
	rows, err := s.DB.Query(`SELECT `+fileCols+` FROM files WHERE message_id IN (`+placeholders(len(ids))+`)
		ORDER BY created_at, id`, int64Args(ids)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return err
		}
		if f.MessageID != nil {
			i := index[*f.MessageID]
			list[i].Files = append(list[i].Files, *f)
		}
	}
	return rows.Err()
}

// LatestMessageID is the newest message id in a topic (0 when empty).
func (s *Store) LatestMessageID(topicID int64) (int64, error) {
	var id sql.NullInt64
	err := s.DB.QueryRow(`SELECT MAX(id) FROM messages WHERE topic_id = ?`, topicID).Scan(&id)
	return id.Int64, err
}

// GetMessage returns a message of a topic and its delete-token hash.
func (s *Store) GetMessage(topicID, id int64) (*Message, string, error) {
	var hash string
	m, err := scanMessage(s.DB.QueryRow(`SELECT `+messageCols+` FROM messages WHERE topic_id = ? AND id = ?`, topicID, id))
	if err != nil {
		return nil, "", err
	}
	err = s.DB.QueryRow(`SELECT delete_token_hash FROM messages WHERE id = ?`, id).Scan(&hash)
	return m, hash, err
}

// GetMessageByID is for the admin, who works across topics.
func (s *Store) GetMessageByID(id int64) (*Message, error) {
	return scanMessage(s.DB.QueryRow(`SELECT `+messageCols+` FROM messages WHERE id = ?`, id))
}

// CreateMessage stores m and attaches the uploaded files fileIDs (which must belong to the topic and
// not be attached yet). The files take the message's expiry.
func (s *Store) CreateMessage(m *Message, deleteTokenHash string, fileIDs []string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if len(fileIDs) > 0 {
		args := []any{m.TopicID}
		for _, id := range fileIDs {
			args = append(args, id)
		}
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM files WHERE topic_id = ? AND message_id IS NULL AND id IN (`+
			placeholders(len(fileIDs))+`)`, args...).Scan(&n); err != nil {
			return err
		}
		if n != len(fileIDs) {
			return fmt.Errorf("%w: a file is missing, already used or in another topic", ErrConflict)
		}
	}
	res, err := tx.Exec(`INSERT INTO messages (topic_id, body, encrypted, author_name, avatar_seed, created_at, expires_at,
		ip, delete_token_hash) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, m.TopicID, m.Body, m.Encrypted, m.AuthorName,
		m.AvatarSeed, m.CreatedAt, m.ExpiresAt, m.IP, deleteTokenHash)
	if err != nil {
		return err
	}
	if m.ID, err = res.LastInsertId(); err != nil {
		return err
	}
	for _, id := range fileIDs {
		if _, err := tx.Exec(`UPDATE files SET message_id = ?, expires_at = ? WHERE id = ?`, m.ID, m.ExpiresAt, id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE topics SET last_activity_at = ? WHERE id = ?`, m.CreatedAt, m.TopicID); err != nil {
		return err
	}
	if err := recomputeTopic(tx, m.TopicID, s.now()); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	list := []Message{*m}
	if err := s.attachFiles(list); err != nil {
		return err
	}
	m.Files = list[0].Files
	return nil
}

// DeleteMessages removes messages and their files (rows and disk). It returns the ids removed,
// grouped by topic.
func (s *Store) DeleteMessages(ids []int64) (map[int64][]int64, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	byTopic, err := s.groupByTopic(tx, ids)
	if err != nil {
		return nil, err
	}
	stored, err := collectStrings(tx, `SELECT stored_name FROM files WHERE message_id IN (`+placeholders(len(ids))+`)`,
		int64Args(ids)...)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM files WHERE message_id IN (`+placeholders(len(ids))+`)`, int64Args(ids)...); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM messages WHERE id IN (`+placeholders(len(ids))+`)`, int64Args(ids)...); err != nil {
		return nil, err
	}
	now := s.now()
	for topicID := range byTopic {
		if err := recomputeTopic(tx, topicID, now); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.removeFiles(stored)
	return byTopic, nil
}

func (s *Store) groupByTopic(tx *sql.Tx, ids []int64) (map[int64][]int64, error) {
	rows, err := tx.Query(`SELECT id, topic_id FROM messages WHERE id IN (`+placeholders(len(ids))+`)`, int64Args(ids)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]int64{}
	for rows.Next() {
		var id, topic int64
		if err := rows.Scan(&id, &topic); err != nil {
			return nil, err
		}
		out[topic] = append(out[topic], id)
	}
	return out, rows.Err()
}

// ExpiredMessageIDs lists messages whose time is up.
func (s *Store) ExpiredMessageIDs(limit int) ([]int64, error) {
	return collectInts(s.DB, `SELECT id FROM messages WHERE expires_at <= ? LIMIT ?`, s.now(), limit)
}

// ListAllMessages is the admin's view of a topic: every message, with IPs.
func (s *Store) ListAllMessages(topicID int64) ([]Message, error) {
	rows, err := s.DB.Query(`SELECT `+messageCols+` FROM messages WHERE topic_id = ? ORDER BY id`, topicID)
	if err != nil {
		return nil, err
	}
	var list []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, *m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return list, s.attachFiles(list)
}
