package store

import (
	"context"
	"time"
)

// AuditEntry is one admin-console / UI action record.
type AuditEntry struct {
	ID        int64
	At        time.Time
	Email     string
	Action    string
	Detail    string
	AccountID int64
	Remote    string
}

func (s *Store) ensureAuditTable() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS audit_log (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	at TEXT NOT NULL,
	email TEXT NOT NULL COLLATE NOCASE,
	action TEXT NOT NULL,
	detail TEXT NOT NULL DEFAULT '',
	account_id INTEGER NOT NULL DEFAULT 0,
	remote TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_audit_log_at ON audit_log(at);
CREATE INDEX IF NOT EXISTS idx_audit_log_email ON audit_log(email);
`)
	return err
}

// AppendAudit records an admin UI action.
func (s *Store) AppendAudit(ctx context.Context, email, action, detail string, accountID int64, remote string) error {
	emailNorm, err := NormalizeEmail(email)
	if err != nil {
		emailNorm = email
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO audit_log (at, email, action, detail, account_id, remote)
VALUES (?, ?, ?, ?, ?, ?)`,
		time.Now().UTC().Format(time.RFC3339),
		emailNorm,
		action,
		detail,
		accountID,
		remote,
	)
	return err
}

// ListAuditRecent returns the newest audit entries (limit capped at 500).
func (s *Store) ListAuditRecent(ctx context.Context, limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, at, email, action, detail, account_id, remote
FROM audit_log
ORDER BY id DESC
LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		var at string
		if err := rows.Scan(&e.ID, &at, &e.Email, &e.Action, &e.Detail, &e.AccountID, &e.Remote); err != nil {
			return nil, err
		}
		if t, err := time.Parse(time.RFC3339, at); err == nil {
			e.At = t
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
