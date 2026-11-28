package store

import (
	"context"
	"time"
)

const (
	connectionLogKeepPerAccount = 500
	connectionLogListDefault    = 100
)

// ConnectionLogEntry is one NTRIP client event for an account.
type ConnectionLogEntry struct {
	ID         int64
	AccountID  int64
	At         time.Time
	Remote     string
	Event      string
	Mountpoint string
	Path       string
	Username   string
	HasAuth    bool
	Detail     string
}

func (s *Store) ensureConnectionLogTable() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS connection_log (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	at TEXT NOT NULL,
	remote TEXT NOT NULL DEFAULT '',
	event TEXT NOT NULL,
	mountpoint TEXT NOT NULL DEFAULT '',
	path TEXT NOT NULL DEFAULT '',
	username TEXT NOT NULL DEFAULT '',
	has_auth INTEGER NOT NULL DEFAULT 0,
	detail TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_connection_log_account_at ON connection_log(account_id, id DESC);
`)
	return err
}

// AppendConnectionLog records an NTRIP client event and trims old rows for the account.
func (s *Store) AppendConnectionLog(ctx context.Context, accountID int64, remote, event, mountpoint, path, username string, hasAuth bool, detail string) error {
	auth := 0
	if hasAuth {
		auth = 1
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO connection_log (account_id, at, remote, event, mountpoint, path, username, has_auth, detail)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		accountID,
		time.Now().UTC().Format(time.RFC3339),
		remote,
		event,
		mountpoint,
		path,
		username,
		auth,
		detail,
	)
	if err != nil {
		return err
	}
	// Keep the newest N rows per account.
	_, err = s.db.ExecContext(ctx, `
DELETE FROM connection_log
WHERE account_id = ?
  AND id NOT IN (
    SELECT id FROM connection_log
    WHERE account_id = ?
    ORDER BY id DESC
    LIMIT ?
  )`, accountID, accountID, connectionLogKeepPerAccount)
	return err
}

// ListConnectionLog returns newest connection events for an account.
func (s *Store) ListConnectionLog(ctx context.Context, accountID int64, limit int) ([]ConnectionLogEntry, error) {
	if limit <= 0 || limit > connectionLogKeepPerAccount {
		limit = connectionLogListDefault
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, account_id, at, remote, event, mountpoint, path, username, has_auth, detail
FROM connection_log
WHERE account_id = ?
ORDER BY id DESC
LIMIT ?`, accountID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ConnectionLogEntry
	for rows.Next() {
		var e ConnectionLogEntry
		var at string
		var auth int
		if err := rows.Scan(&e.ID, &e.AccountID, &at, &e.Remote, &e.Event, &e.Mountpoint, &e.Path, &e.Username, &auth, &e.Detail); err != nil {
			return nil, err
		}
		e.HasAuth = auth != 0
		if t, err := time.Parse(time.RFC3339, at); err == nil {
			e.At = t
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
