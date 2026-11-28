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
	ID             int64
	Name           string
	Port           int
	UpdatedAt      time.Time
	LastAccessAt   time.Time
	HasLastAccess  bool
	SinglePassword bool   // use one 3rd-party username/password for clients
	OnlineOnly     bool   // local sourcetable lists only online monitored bases
	Username       string // legacy column; kept in sync with Name
	Password       string // 3rd-party password when SinglePassword is set
}

// AccountSummary is an admin-console row for one account.
type AccountSummary struct {
	Account
	BasesLoaded  int    // total stored mountpoints
	BasesActive  int    // mountpoints currently up
	PrimaryEmail string // earliest account member
}

// ThirdPartyUsername is the NTRIP username clients must use in single-password mode (org name).
func (a Account) ThirdPartyUsername() string {
	return a.Name
}

// SinglePasswordConfigured reports whether single-password mode is on and
// the account password is stored (required for the auth gate).
func (a Account) SinglePasswordConfigured() bool {
	return a.SinglePassword && a.Name != "" && a.Password != ""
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
	// Upgrade older schemas.
	_ = s.ensureColumn("accounts", "updated_at", "TEXT NOT NULL DEFAULT ''")
	_ = s.ensureColumn("accounts", "single_password", "INTEGER NOT NULL DEFAULT 0")
	_ = s.ensureColumn("accounts", "online_only", "INTEGER NOT NULL DEFAULT 0")
	_ = s.ensureColumn("accounts", "username", "TEXT NOT NULL DEFAULT ''")
	_ = s.ensureColumn("accounts", "password", "TEXT NOT NULL DEFAULT ''")
	_ = s.ensureColumn("accounts", "last_access_at", "TEXT NOT NULL DEFAULT ''")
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
	if err != nil {
		return err
	}
	if err := s.ensureAuditTable(); err != nil {
		return err
	}
	return s.ensureConnectionLogTable()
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

const accountSelect = `
SELECT id, name, port, updated_at, last_access_at, single_password, online_only, username, password
FROM accounts`

func (s *Store) ListAccounts(ctx context.Context) ([]Account, error) {
	rows, err := s.db.QueryContext(ctx, accountSelect+` ORDER BY port`)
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
	row := s.db.QueryRowContext(ctx, accountSelect+` WHERE id = ?`, id)
	return scanAccount(row)
}

func (s *Store) GetAccountByPort(ctx context.Context, port int) (Account, error) {
	row := s.db.QueryRowContext(ctx, accountSelect+` WHERE port = ?`, port)
	return scanAccount(row)
}

type accountScanner interface {
	Scan(dest ...any) error
}

func scanAccount(row accountScanner) (Account, error) {
	var a Account
	var updated, lastAccess string
	var singlePassword, onlineOnly int
	err := row.Scan(&a.ID, &a.Name, &a.Port, &updated, &lastAccess, &singlePassword, &onlineOnly, &a.Username, &a.Password)
	if err != nil {
		return Account{}, err
	}
	a.SinglePassword = singlePassword != 0
	a.OnlineOnly = onlineOnly != 0
	if t, err := time.Parse(time.RFC3339, updated); err == nil {
		a.UpdatedAt = t
	}
	if lastAccess != "" {
		if t, err := time.Parse(time.RFC3339, lastAccess); err == nil {
			a.LastAccessAt = t
			a.HasLastAccess = true
		}
	}
	return a, nil
}

// PortPoolStats reports how many ports in [firstPort, lastPort] are in use.
// reservedPort (e.g. config UI) is excluded from capacity when it falls in range.
func (s *Store) PortPoolStats(ctx context.Context, firstPort, lastPort, reservedPort int) (used, capacity int, exhausted bool, err error) {
	if lastPort < firstPort {
		return 0, 0, true, fmt.Errorf("invalid port pool %d-%d", firstPort, lastPort)
	}
	capacity = lastPort - firstPort + 1
	if reservedPort >= firstPort && reservedPort <= lastPort {
		capacity--
	}
	rows, err := s.db.QueryContext(ctx, `SELECT port FROM accounts`)
	if err != nil {
		return 0, 0, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var p int
		if err := rows.Scan(&p); err != nil {
			return 0, 0, false, err
		}
		if p >= firstPort && p <= lastPort && p != reservedPort {
			used++
		}
	}
	if err := rows.Err(); err != nil {
		return 0, 0, false, err
	}
	return used, capacity, used >= capacity, nil
}

// NextAccountPort returns the lowest free NTRIP port in [firstPort, lastPort],
// never returning reservedPort (configuration port).
func (s *Store) NextAccountPort(ctx context.Context, firstPort, lastPort, reservedPort int) (int, error) {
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
	for p := firstPort; p <= lastPort; p++ {
		if p == reservedPort {
			continue
		}
		if _, ok := used[p]; ok {
			continue
		}
		return p, nil
	}
	return 0, fmt.Errorf("no free account ports left in %d–%d (firewall pool exhausted)", firstPort, lastPort)
}

// CreateAccount creates an account and auto-assigns the next free port from firstPort.
func (s *Store) CreateAccount(ctx context.Context, name string, firstPort, lastPort, reservedPort int) (Account, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Account{}, fmt.Errorf("org name required")
	}
	port, err := s.NextAccountPort(ctx, firstPort, lastPort, reservedPort)
	if err != nil {
		return Account{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.ExecContext(ctx, `
INSERT INTO accounts (name, port, updated_at, username) VALUES (?, ?, ?, ?)`, name, port, now, name)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Account{}, fmt.Errorf("org name already in use")
		}
		return Account{}, err
	}
	id, _ := res.LastInsertId()
	return s.GetAccount(ctx, id)
}

func (s *Store) UpdateAccountName(ctx context.Context, id int64, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("org name required")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.ExecContext(ctx, `UPDATE accounts SET name = ?, username = ?, updated_at = ? WHERE id = ?`, name, name, now, id)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return fmt.Errorf("org name already in use")
		}
		return err
	}
	return nil
}

// UpdateAccountSettings updates org name and 3rd-party password options.
// The 3rd-party username is always the org name (unique across the system).
func (s *Store) UpdateAccountSettings(ctx context.Context, id int64, name string, singlePassword, onlineOnly bool, password string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("org name required")
	}
	sp, oo := 0, 0
	if singlePassword {
		sp = 1
	}
	if onlineOnly {
		oo = 1
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.ExecContext(ctx, `
UPDATE accounts SET name = ?, single_password = ?, online_only = ?, username = ?, password = ?, updated_at = ?
WHERE id = ?`, name, sp, oo, name, password, now, id)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return fmt.Errorf("org name already in use")
		}
		return err
	}
	return nil
}

func (s *Store) DeleteAccount(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM accounts WHERE id = ?`, id)
	return err
}

// TouchAccountAccess records the last NTRIP client access time for an account.
func (s *Store) TouchAccountAccess(ctx context.Context, id int64, at time.Time) error {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
UPDATE accounts SET last_access_at = ? WHERE id = ?`, at.UTC().Format(time.RFC3339), id)
	return err
}

// ListAccountSummaries returns all accounts with mountpoint counts and primary email.
func (s *Store) ListAccountSummaries(ctx context.Context) ([]AccountSummary, error) {
	accounts, err := s.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AccountSummary, 0, len(accounts))
	for _, a := range accounts {
		mps, err := s.ListMountpoints(ctx, a.ID)
		if err != nil {
			return nil, err
		}
		active := 0
		for _, m := range mps {
			if m.Up {
				active++
			}
		}
		primary, err := s.PrimaryAccountEmail(ctx, a.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, AccountSummary{
			Account:      a,
			BasesLoaded:  len(mps),
			BasesActive:  active,
			PrimaryEmail: primary,
		})
	}
	return out, nil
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

// GetMountpointByName returns a mountpoint for an account by mountpoint name (case-insensitive).
func (s *Store) GetMountpointByName(ctx context.Context, accountID int64, name string) (Mountpoint, error) {
	row := s.db.QueryRowContext(ctx, mountpointSelect+`
 WHERE account_id = ? AND mountpoint = ? COLLATE NOCASE`, accountID, strings.TrimSpace(name))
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
