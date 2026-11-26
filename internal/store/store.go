package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Account is a tenant that owns one TCP listen port and a mountpoint list.
type Account struct {
	ID        int64
	Name      string
	Port      int
	UpdatedAt time.Time
}

// Mountpoint is a stored STR entry with per-stream credentials.
type Mountpoint struct {
	ID            int64
	AccountID     int64
	Mountpoint    string
	STRLine       string
	Up            bool
	Username      string
	Password      string
	LastCheckedAt time.Time
	HasLastCheck  bool
}

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create db dir: %w", err)
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS accounts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE COLLATE NOCASE,
	port INTEGER NOT NULL UNIQUE,
	updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS mountpoints (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	mountpoint TEXT NOT NULL COLLATE NOCASE,
	str_line TEXT NOT NULL,
	up INTEGER NOT NULL DEFAULT 1,
	username TEXT NOT NULL DEFAULT '',
	password TEXT NOT NULL DEFAULT '',
	last_checked_at TEXT NOT NULL DEFAULT '',
	UNIQUE(account_id, mountpoint)
);
`)
	if err != nil {
		return err
	}
	// Upgrade older schemas that still have account-level credentials.
	_ = s.ensureColumn("accounts", "updated_at", "TEXT NOT NULL DEFAULT ''")
	_ = s.ensureColumn("mountpoints", "username", "TEXT NOT NULL DEFAULT ''")
	_ = s.ensureColumn("mountpoints", "password", "TEXT NOT NULL DEFAULT ''")
	_ = s.ensureColumn("mountpoints", "last_checked_at", "TEXT NOT NULL DEFAULT ''")

	_, err = s.db.Exec(`
CREATE TABLE IF NOT EXISTS account_members (
	account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	email TEXT NOT NULL COLLATE NOCASE,
	created_at TEXT NOT NULL,
	PRIMARY KEY (account_id, email)
);
CREATE INDEX IF NOT EXISTS idx_account_members_email ON account_members(email);
CREATE TABLE IF NOT EXISTS login_tokens (
	token TEXT PRIMARY KEY,
	email TEXT NOT NULL COLLATE NOCASE,
	expires_at TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
	id TEXT PRIMARY KEY,
	email TEXT NOT NULL COLLATE NOCASE,
	expires_at TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sessions_email ON sessions(email);
`)
	return err
}

func (s *Store) ensureColumn(table, column, decl string) error {
	rows, err := s.db.Query(fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		if strings.EqualFold(name, column) {
			return nil
		}
	}
	_, err = s.db.Exec(fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s`, table, column, decl))
	return err
}

func (s *Store) ListAccounts(ctx context.Context) ([]Account, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, name, port, updated_at FROM accounts ORDER BY port`)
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

func (s *Store) GetAccount(ctx context.Context, id int64) (Account, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, name, port, updated_at FROM accounts WHERE id = ?`, id)
	return scanAccount(row)
}

func (s *Store) GetAccountByPort(ctx context.Context, port int) (Account, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, name, port, updated_at FROM accounts WHERE port = ?`, port)
	return scanAccount(row)
}

type accountScanner interface {
	Scan(dest ...any) error
}

func scanAccount(row accountScanner) (Account, error) {
	var a Account
	var updated string
	err := row.Scan(&a.ID, &a.Name, &a.Port, &updated)
	if err != nil {
		return Account{}, err
	}
	if t, err := time.Parse(time.RFC3339, updated); err == nil {
		a.UpdatedAt = t
	}
	return a, nil
}

// NextAccountPort returns the lowest free NTRIP port at or above firstPort,
// never returning reservedPort (configuration port).
func (s *Store) NextAccountPort(ctx context.Context, firstPort, reservedPort int) (int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT port FROM accounts`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	used := make(map[int]struct{})
	for rows.Next() {
		var p int
		if err := rows.Scan(&p); err != nil {
			return 0, err
		}
		used[p] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for p := firstPort; p <= 65535; p++ {
		if p == reservedPort {
			continue
		}
		if _, ok := used[p]; ok {
			continue
		}
		return p, nil
	}
	return 0, fmt.Errorf("no free account ports available from %d", firstPort)
}

// CreateAccount creates an account and auto-assigns the next free port from firstPort.
func (s *Store) CreateAccount(ctx context.Context, name string, firstPort, reservedPort int) (Account, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Account{}, fmt.Errorf("account name required")
	}
	port, err := s.NextAccountPort(ctx, firstPort, reservedPort)
	if err != nil {
		return Account{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.ExecContext(ctx, `
INSERT INTO accounts (name, port, updated_at) VALUES (?, ?, ?)`, name, port, now)
	if err != nil {
		return Account{}, err
	}
	id, _ := res.LastInsertId()
	return s.GetAccount(ctx, id)
}

func (s *Store) UpdateAccountName(ctx context.Context, id int64, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("account name required")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.ExecContext(ctx, `UPDATE accounts SET name = ?, updated_at = ? WHERE id = ?`, name, now, id)
	return err
}

func (s *Store) DeleteAccount(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM accounts WHERE id = ?`, id)
	return err
}

const mountpointSelect = `
SELECT id, account_id, mountpoint, str_line, up, username, password, last_checked_at
FROM mountpoints`

func scanMountpoint(row accountScanner) (Mountpoint, error) {
	var m Mountpoint
	var up int
	var checked string
	err := row.Scan(&m.ID, &m.AccountID, &m.Mountpoint, &m.STRLine, &up, &m.Username, &m.Password, &checked)
	if err != nil {
		return Mountpoint{}, err
	}
	m.Up = up != 0
	if checked != "" {
		if t, err := time.Parse(time.RFC3339, checked); err == nil {
			m.LastCheckedAt = t
			m.HasLastCheck = true
		}
	}
	return m, nil
}

func (s *Store) ListMountpoints(ctx context.Context, accountID int64) ([]Mountpoint, error) {
	rows, err := s.db.QueryContext(ctx, mountpointSelect+`
 WHERE account_id = ? ORDER BY mountpoint COLLATE NOCASE`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Mountpoint
	for rows.Next() {
		m, err := scanMountpoint(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) ListUpMountpoints(ctx context.Context, accountID int64) ([]Mountpoint, error) {
	rows, err := s.db.QueryContext(ctx, mountpointSelect+`
 WHERE account_id = ? AND up = 1 ORDER BY mountpoint COLLATE NOCASE`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Mountpoint
	for rows.Next() {
		m, err := scanMountpoint(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) GetMountpoint(ctx context.Context, id int64) (Mountpoint, error) {
	row := s.db.QueryRowContext(ctx, mountpointSelect+` WHERE id = ?`, id)
	return scanMountpoint(row)
}

// UpsertMountpoints inserts or updates STR entries for an account, keeping
// credentials on each stream. Existing mountpoints for other credentials are kept.
func (s *Store) UpsertMountpoints(ctx context.Context, accountID int64, lines []Mountpoint) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := time.Now().UTC().Format(time.RFC3339)
	for _, m := range lines {
		mp := strings.TrimSpace(m.Mountpoint)
		line := strings.TrimSpace(m.STRLine)
		if mp == "" || line == "" {
			continue
		}
		up := 1
		if !m.Up {
			up = 0
		}
		checked := now
		if m.HasLastCheck && !m.LastCheckedAt.IsZero() {
			checked = m.LastCheckedAt.UTC().Format(time.RFC3339)
		}
		// Empty credentials on conflict keep any previously saved username/password
		// (e.g. failed retries must never wipe stored stream credentials).
		_, err := tx.ExecContext(ctx, `
INSERT INTO mountpoints (account_id, mountpoint, str_line, up, username, password, last_checked_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(account_id, mountpoint) DO UPDATE SET
	str_line = excluded.str_line,
	up = excluded.up,
	last_checked_at = excluded.last_checked_at,
	username = CASE
		WHEN excluded.username != '' OR excluded.password != '' THEN excluded.username
		ELSE mountpoints.username
	END,
	password = CASE
		WHEN excluded.username != '' OR excluded.password != '' THEN excluded.password
		ELSE mountpoints.password
	END
`, accountID, mp, line, up, m.Username, m.Password, checked)
		if err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE accounts SET updated_at = ? WHERE id = ?`, now, accountID); err != nil {
		return err
	}
	return tx.Commit()
}

// SetMountpointStatus updates up/down and last check time for one mountpoint.
func (s *Store) SetMountpointStatus(ctx context.Context, id int64, up bool, checkedAt time.Time) error {
	v := 0
	if up {
		v = 1
	}
	checked := checkedAt.UTC().Format(time.RFC3339)
	_, err := s.db.ExecContext(ctx, `
UPDATE mountpoints SET up = ?, last_checked_at = ? WHERE id = ?`, v, checked, id)
	return err
}

func (s *Store) DeleteMountpoint(ctx context.Context, accountID, mountpointID int64) error {
	res, err := s.db.ExecContext(ctx, `
DELETE FROM mountpoints WHERE id = ? AND account_id = ?`, mountpointID, accountID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("mountpoint not found")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, _ = s.db.ExecContext(ctx, `UPDATE accounts SET updated_at = ? WHERE id = ?`, now, accountID)
	return nil
}
