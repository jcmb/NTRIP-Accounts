package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/mail"
	"strings"
	"time"
)

const (
	loginTokenTTL = 15 * time.Minute
	sessionTTL    = 14 * 24 * time.Hour
)

// NormalizeEmail lowercases and validates an email address.
func NormalizeEmail(email string) (string, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return "", fmt.Errorf("email required")
	}
	addr, err := mail.ParseAddress(email)
	if err != nil {
		return "", fmt.Errorf("invalid email address")
	}
	return strings.ToLower(strings.TrimSpace(addr.Address)), nil
}

func randomToken(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// CreateLoginToken stores a one-time magic-link token for email.
func (s *Store) CreateLoginToken(ctx context.Context, email string) (token string, expires time.Time, err error) {
	email, err = NormalizeEmail(email)
	if err != nil {
		return "", time.Time{}, err
	}
	token, err = randomToken(32)
	if err != nil {
		return "", time.Time{}, err
	}
	now := time.Now().UTC()
	expires = now.Add(loginTokenTTL)
	_, err = s.db.ExecContext(ctx, `
INSERT INTO login_tokens (token, email, expires_at, created_at) VALUES (?, ?, ?, ?)`,
		token, email, expires.Format(time.RFC3339), now.Format(time.RFC3339))
	if err != nil {
		return "", time.Time{}, err
	}
	return token, expires, nil
}

// ConsumeLoginToken validates and deletes a magic-link token, returning the email.
func (s *Store) ConsumeLoginToken(ctx context.Context, token string) (string, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "", fmt.Errorf("invalid or expired login link")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	var email, expiresStr string
	err = tx.QueryRowContext(ctx, `
SELECT email, expires_at FROM login_tokens WHERE token = ?`, token).Scan(&email, &expiresStr)
	if err == sql.ErrNoRows {
		return "", fmt.Errorf("invalid or expired login link")
	}
	if err != nil {
		return "", err
	}
	expires, err := time.Parse(time.RFC3339, expiresStr)
	if err != nil || time.Now().UTC().After(expires) {
		_, _ = tx.ExecContext(ctx, `DELETE FROM login_tokens WHERE token = ?`, token)
		_ = tx.Commit()
		return "", fmt.Errorf("invalid or expired login link")
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM login_tokens WHERE token = ?`, token); err != nil {
		return "", err
	}
	// Drop any other outstanding tokens for this email.
	_, _ = tx.ExecContext(ctx, `DELETE FROM login_tokens WHERE email = ?`, email)
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return email, nil
}

// CreateSession starts an authenticated browser session for email.
func (s *Store) CreateSession(ctx context.Context, email string) (sessionID string, expires time.Time, err error) {
	email, err = NormalizeEmail(email)
	if err != nil {
		return "", time.Time{}, err
	}
	sessionID, err = randomToken(32)
	if err != nil {
		return "", time.Time{}, err
	}
	now := time.Now().UTC()
	expires = now.Add(sessionTTL)
	_, err = s.db.ExecContext(ctx, `
INSERT INTO sessions (id, email, expires_at, created_at) VALUES (?, ?, ?, ?)`,
		sessionID, email, expires.Format(time.RFC3339), now.Format(time.RFC3339))
	return sessionID, expires, err
}

// SessionEmail returns the email for a valid session id.
func (s *Store) SessionEmail(ctx context.Context, sessionID string) (string, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return "", fmt.Errorf("not logged in")
	}
	var email, expiresStr string
	err := s.db.QueryRowContext(ctx, `
SELECT email, expires_at FROM sessions WHERE id = ?`, sessionID).Scan(&email, &expiresStr)
	if err == sql.ErrNoRows {
		return "", fmt.Errorf("not logged in")
	}
	if err != nil {
		return "", err
	}
	expires, err := time.Parse(time.RFC3339, expiresStr)
	if err != nil || time.Now().UTC().After(expires) {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, sessionID)
		return "", fmt.Errorf("session expired")
	}
	return email, nil
}

func (s *Store) DeleteSession(ctx context.Context, sessionID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, sessionID)
	return err
}

func (s *Store) IsAccountMember(ctx context.Context, accountID int64, email string) (bool, error) {
	email, err := NormalizeEmail(email)
	if err != nil {
		return false, err
	}
	var n int
	err = s.db.QueryRowContext(ctx, `
SELECT COUNT(1) FROM account_members WHERE account_id = ? AND email = ?`, accountID, email).Scan(&n)
	return n > 0, err
}

// PrimaryAccountEmail returns the earliest member (by created_at) for the account.
func (s *Store) PrimaryAccountEmail(ctx context.Context, accountID int64) (string, error) {
	var email string
	err := s.db.QueryRowContext(ctx, `
SELECT email FROM account_members WHERE account_id = ?
ORDER BY created_at ASC, email COLLATE NOCASE ASC LIMIT 1`, accountID).Scan(&email)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return email, err
}

func (s *Store) ListAccountMembers(ctx context.Context, accountID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT email FROM account_members WHERE account_id = ? ORDER BY email COLLATE NOCASE`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var email string
		if err := rows.Scan(&email); err != nil {
			return nil, err
		}
		out = append(out, email)
	}
	return out, rows.Err()
}

func (s *Store) CountAccountMembers(ctx context.Context, accountID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `
SELECT COUNT(1) FROM account_members WHERE account_id = ?`, accountID).Scan(&n)
	return n, err
}

func (s *Store) AddAccountMember(ctx context.Context, accountID int64, email string) error {
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = s.db.ExecContext(ctx, `
INSERT OR IGNORE INTO account_members (account_id, email, created_at) VALUES (?, ?, ?)`,
		accountID, email, now)
	return err
}

// RemoveAccountMember removes a member. Fails if it would leave the account with zero members.
func (s *Store) RemoveAccountMember(ctx context.Context, accountID int64, email string) error {
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var n int
	if err := tx.QueryRowContext(ctx, `
SELECT COUNT(1) FROM account_members WHERE account_id = ?`, accountID).Scan(&n); err != nil {
		return err
	}
	if n <= 1 {
		return fmt.Errorf("cannot remove the last user from an account")
	}
	res, err := tx.ExecContext(ctx, `
DELETE FROM account_members WHERE account_id = ? AND email = ?`, accountID, email)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return fmt.Errorf("user is not a member of this account")
	}
	return tx.Commit()
}

// ListAccountsForEmail returns accounts the email may access.
func (s *Store) ListAccountsForEmail(ctx context.Context, email string) ([]Account, error) {
	email, err := NormalizeEmail(email)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT a.id, a.name, a.port, a.updated_at, a.last_access_at, a.single_password, a.online_only, a.username, a.password
FROM accounts a
INNER JOIN account_members m ON m.account_id = a.id
WHERE m.email = ?
ORDER BY a.port`, email)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Account
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// CreateAccountWithOwner creates an account and adds ownerEmail as the first member.
func (s *Store) CreateAccountWithOwner(ctx context.Context, name, ownerEmail string, firstPort, lastPort, reservedPort int) (Account, error) {
	ownerEmail, err := NormalizeEmail(ownerEmail)
	if err != nil {
		return Account{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return Account{}, fmt.Errorf("org name required")
	}
	port, err := s.NextAccountPort(ctx, firstPort, lastPort, reservedPort)
	if err != nil {
		return Account{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Account{}, err
	}
	defer tx.Rollback()

	now := time.Now().UTC().Format(time.RFC3339)
	res, err := tx.ExecContext(ctx, `
INSERT INTO accounts (name, port, updated_at, username) VALUES (?, ?, ?, ?)`, name, port, now, name)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Account{}, fmt.Errorf("org name already in use")
		}
		return Account{}, err
	}
	id, _ := res.LastInsertId()
	if _, err := tx.ExecContext(ctx, `
INSERT INTO account_members (account_id, email, created_at) VALUES (?, ?, ?)`, id, ownerEmail, now); err != nil {
		return Account{}, err
	}
	if err := tx.Commit(); err != nil {
		return Account{}, err
	}
	return s.GetAccount(ctx, id)
}

// BootstrapOrphanAccounts adds email as a member of every account that currently has no members.
func (s *Store) BootstrapOrphanAccounts(ctx context.Context, email string) (int, error) {
	email, err := NormalizeEmail(email)
	if err != nil {
		return 0, err
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT a.id FROM accounts a
WHERE NOT EXISTS (SELECT 1 FROM account_members m WHERE m.account_id = a.id)`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, id := range ids {
		if _, err := s.db.ExecContext(ctx, `
INSERT OR IGNORE INTO account_members (account_id, email, created_at) VALUES (?, ?, ?)`,
			id, email, now); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}
