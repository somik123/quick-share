package store

import (
	"database/sql"
	"errors"
	"strings"
)

// AdminAccount is the one admin login. The password is stored as an argon2id hash.
type AdminAccount struct {
	Username     string
	PasswordHash string
	TOTPSecret   string // "" = no second factor
	CreatedAt    int64
	UpdatedAt    int64
}

// GetAdminAccount returns the admin account, or ErrNotFound when none has been set up.
func (s *Store) GetAdminAccount() (*AdminAccount, error) {
	var a AdminAccount
	err := s.DB.QueryRow(`SELECT username, password_hash, totp_secret, created_at, updated_at FROM admin_account
		WHERE id = 1`).Scan(&a.Username, &a.PasswordHash, &a.TOTPSecret, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// CreateAdminAccount stores the admin account; ErrExists when there already is one.
func (s *Store) CreateAdminAccount(a AdminAccount) error {
	now := s.now()
	_, err := s.DB.Exec(`INSERT INTO admin_account (id, username, password_hash, totp_secret, created_at, updated_at)
		VALUES (1, ?, ?, ?, ?, ?)`, a.Username, a.PasswordHash, a.TOTPSecret, now, now)
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrExists
	}
	return err
}

// SetAdminPassword replaces the password hash and logs out every admin session except keepToken.
func (s *Store) SetAdminPassword(hash, keepTokenHash string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE admin_account SET password_hash = ?, updated_at = ? WHERE id = 1`, hash, s.now())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(`DELETE FROM admin_sessions WHERE token_hash <> ?`, keepTokenHash); err != nil {
		return err
	}
	return tx.Commit()
}

// SetAdminTOTP sets ("" = removes) the second-factor secret.
func (s *Store) SetAdminTOTP(secret string) error {
	res, err := s.DB.Exec(`UPDATE admin_account SET totp_secret = ?, updated_at = ? WHERE id = 1`, secret, s.now())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteAdminAccount removes the admin account and every admin session (ADMIN_RESET). Topics,
// messages, files and settings stay. It reports whether there was an account.
func (s *Store) DeleteAdminAccount() (bool, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`DELETE FROM admin_account`)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if _, err := tx.Exec(`DELETE FROM admin_sessions`); err != nil {
		return false, err
	}
	return n > 0, tx.Commit()
}

// Settings returns the values saved on the Settings page, by name.
func (s *Store) Settings() (map[string]string, error) {
	rows, err := s.DB.Query(`SELECT name, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, value string
		if err := rows.Scan(&name, &value); err != nil {
			return nil, err
		}
		out[name] = value
	}
	return out, rows.Err()
}

// ReplaceSettings makes the saved settings exactly values (one transaction).
func (s *Store) ReplaceSettings(values map[string]string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM settings`); err != nil {
		return err
	}
	now := s.now()
	for name, value := range values {
		if _, err := tx.Exec(`INSERT INTO settings (name, value, updated_at) VALUES (?, ?, ?)`, name, value, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}
