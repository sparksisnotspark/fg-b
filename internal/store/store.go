// Package store persists tenants, sessions, proxies and environment metadata
// in SQLite. Every method is scoped by user ID so tenants never see each
// other's data.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound   = errors.New("not found")
	ErrEmailTaken = errors.New("email already registered")
)

type User struct {
	ID                  int64  `json:"id"`
	Email               string `json:"email"`
	PasswordHash        string `json:"-"`
	TenantName          string `json:"tenantName"`
	YSMode              string `json:"ysMode"`
	YSApiKey            string `json:"ysApiKey"`
	YSPath              string `json:"ysPath"`
	ProfilesDir         string `json:"profilesDir"`
	LaunchEnabled       bool   `json:"launchEnabled"`
	LaunchProxyMode     string `json:"launchProxyMode"`
	LaunchProxyID       int64  `json:"launchProxyId"`
	LaunchDisableImages bool   `json:"launchDisableImages"`
	LaunchStartURL      string `json:"launchStartUrl"`
	CreatedAt           string `json:"createdAt"`
}

type Proxy struct {
	ID        int64  `json:"id"`
	UserID    int64  `json:"-"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Username  string `json:"username"`
	Password  string `json:"password"`
	Remark    string `json:"remark"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

type Group struct {
	ID          int64  `json:"id"`
	UserID      int64  `json:"-"`
	Name        string `json:"name"`
	Sort        int    `json:"sort"`
	WindowCount int    `json:"windowCount"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

type Account struct {
	ID            int64  `json:"id"`
	UserID        int64  `json:"-"`
	AccountType   string `json:"accountType"`
	Username      string `json:"username"`
	Password      string `json:"password"`
	Email         string `json:"email"`
	Phone         string `json:"phone"`
	PlatformUID   string `json:"platformUid"`
	HomepageURL   string `json:"homepageUrl"`
	TwoFASecret   string `json:"twoFaSecret"`
	RecoveryEmail string `json:"recoveryEmail"`
	Remark        string `json:"remark"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

type Environment struct {
	ID              int64   `json:"id"`
	UserID          int64   `json:"-"`
	Mode            string  `json:"mode"`
	BrowserID       int64   `json:"browserId"`
	ProfileID       string  `json:"profileId"`
	ProfileName     string  `json:"profileName"`
	GroupID         int64   `json:"groupId"`
	GroupName       string  `json:"groupName"`
	ProxyID         *int64  `json:"proxyId"`
	ProxyName       string  `json:"proxyName"`
	AccountIDs      []int64 `json:"accountIds"`
	BrowserVersion  string  `json:"browserVersion"`
	PlatformVersion string  `json:"platformVersion"`
	OSName          int     `json:"osName"`
	OSVersion       int     `json:"osVersion"`
	Tabs            string  `json:"tabs"`
	Status          int     `json:"status"`
	LastIP          string  `json:"lastIp"`
	ProfileDir      string  `json:"profileDir"`
	FPSeed          string  `json:"fpseed"`
	Timezone        string  `json:"timezone"`
	Lang            string  `json:"lang"`
	AcceptLang      string  `json:"acceptLang"`
	ExtraArgs       string  `json:"extraArgs"`
	CreatedAt       string  `json:"createdAt"`
	UpdatedAt       string  `json:"updatedAt"`
}

type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	email TEXT NOT NULL UNIQUE COLLATE NOCASE,
	password_hash TEXT NOT NULL,
	tenant_name TEXT NOT NULL,
	ys_mode TEXT NOT NULL DEFAULT 'cli',
	ys_api_key TEXT NOT NULL DEFAULT '',
	ys_path TEXT NOT NULL DEFAULT '',
	profiles_dir TEXT NOT NULL DEFAULT '',
	launch_enabled INTEGER NOT NULL DEFAULT 0,
	launch_proxy_mode TEXT NOT NULL DEFAULT 'off',
	launch_proxy_id INTEGER NOT NULL DEFAULT 0,
	launch_disable_images INTEGER NOT NULL DEFAULT 0,
	launch_start_url TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
	token_hash TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS proxies (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	type TEXT NOT NULL,
	host TEXT NOT NULL,
	port INTEGER NOT NULL,
	username TEXT NOT NULL DEFAULT '',
	password TEXT NOT NULL DEFAULT '',
	remark TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_proxies_user ON proxies(user_id);
CREATE TABLE IF NOT EXISTS groups (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	sort INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_groups_user ON groups(user_id);
CREATE TABLE IF NOT EXISTS accounts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	account_type TEXT NOT NULL,
	username TEXT NOT NULL DEFAULT '',
	password TEXT NOT NULL DEFAULT '',
	email TEXT NOT NULL DEFAULT '',
	phone TEXT NOT NULL DEFAULT '',
	platform_uid TEXT NOT NULL DEFAULT '',
	homepage_url TEXT NOT NULL DEFAULT '',
	two_fa_secret TEXT NOT NULL DEFAULT '',
	recovery_email TEXT NOT NULL DEFAULT '',
	remark TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_accounts_user ON accounts(user_id);
CREATE TABLE IF NOT EXISTS environments (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	mode TEXT NOT NULL DEFAULT 'api',
	browser_id INTEGER NOT NULL,
	profile_id TEXT NOT NULL DEFAULT '',
	profile_name TEXT NOT NULL DEFAULT '',
	group_id INTEGER NOT NULL DEFAULT 0,
	group_name TEXT NOT NULL DEFAULT '',
	proxy_id INTEGER,
	browser_version TEXT NOT NULL DEFAULT '',
	platform_version TEXT NOT NULL DEFAULT '',
	os_name INTEGER NOT NULL DEFAULT 0,
	os_version INTEGER NOT NULL DEFAULT 0,
	tabs TEXT NOT NULL DEFAULT '',
	status INTEGER NOT NULL DEFAULT 0,
	last_ip TEXT NOT NULL DEFAULT '',
	profile_dir TEXT NOT NULL DEFAULT '',
	fpseed TEXT NOT NULL DEFAULT '',
	timezone TEXT NOT NULL DEFAULT '',
	lang TEXT NOT NULL DEFAULT '',
	accept_lang TEXT NOT NULL DEFAULT '',
	extra_args TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(user_id, browser_id)
);
CREATE INDEX IF NOT EXISTS idx_envs_user ON environments(user_id);
CREATE TABLE IF NOT EXISTS environment_accounts (
	environment_id INTEGER NOT NULL REFERENCES environments(id) ON DELETE CASCADE,
	account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	PRIMARY KEY (environment_id, account_id)
);
CREATE INDEX IF NOT EXISTS idx_env_accounts_user ON environment_accounts(user_id);
CREATE INDEX IF NOT EXISTS idx_env_accounts_account ON environment_accounts(account_id);
`

// Open opens (creating if needed) the SQLite database at path. Use ":memory:"
// for tests; the pool is limited to one connection so in-memory databases keep
// their schema.
func Open(path string) (*Store, error) {
	dsn := path
	if path == ":memory:" {
		dsn = "file::memory:?cache=shared"
	} else {
		dsn = "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if err := ensureColumns(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate columns: %w", err)
	}
	if err := migrateLegacyAccountBindings(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate account bindings: %w", err)
	}
	return &Store{db: db}, nil
}

// migrateLegacyAccountBindings moves the short-lived single account_id
// column into environment_accounts once, then clears it so a later unbind
// cannot be resurrected on the next startup.
func migrateLegacyAccountBindings(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(environments)`)
	if err != nil {
		return err
	}
	has := false
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		if name == "account_id" {
			has = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if !has {
		return nil
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO environment_accounts(environment_id, account_id, user_id)
		SELECT e.id, e.account_id, e.user_id FROM environments e
		JOIN accounts a ON a.id = e.account_id AND a.user_id = e.user_id
		WHERE e.account_id <> 0`); err != nil {
		return err
	}
	_, err = db.Exec(`UPDATE environments SET account_id = 0 WHERE account_id <> 0`)
	return err
}

// ensureColumns adds columns introduced after the first schema version so
// existing databases keep working without manual migration.
func ensureColumns(db *sql.DB) error {
	cols := []struct{ table, column, ddl string }{
		{"users", "ys_mode", `ALTER TABLE users ADD COLUMN ys_mode TEXT NOT NULL DEFAULT 'cli'`},
		{"users", "profiles_dir", `ALTER TABLE users ADD COLUMN profiles_dir TEXT NOT NULL DEFAULT ''`},
		{"users", "launch_enabled", `ALTER TABLE users ADD COLUMN launch_enabled INTEGER NOT NULL DEFAULT 0`},
		{"users", "launch_proxy_mode", `ALTER TABLE users ADD COLUMN launch_proxy_mode TEXT NOT NULL DEFAULT 'off'`},
		{"users", "launch_proxy_id", `ALTER TABLE users ADD COLUMN launch_proxy_id INTEGER NOT NULL DEFAULT 0`},
		{"users", "launch_disable_images", `ALTER TABLE users ADD COLUMN launch_disable_images INTEGER NOT NULL DEFAULT 0`},
		{"users", "launch_start_url", `ALTER TABLE users ADD COLUMN launch_start_url TEXT NOT NULL DEFAULT ''`},
		{"environments", "mode", `ALTER TABLE environments ADD COLUMN mode TEXT NOT NULL DEFAULT 'api'`},
		{"environments", "profile_dir", `ALTER TABLE environments ADD COLUMN profile_dir TEXT NOT NULL DEFAULT ''`},
		{"environments", "fpseed", `ALTER TABLE environments ADD COLUMN fpseed TEXT NOT NULL DEFAULT ''`},
		{"environments", "timezone", `ALTER TABLE environments ADD COLUMN timezone TEXT NOT NULL DEFAULT ''`},
		{"environments", "lang", `ALTER TABLE environments ADD COLUMN lang TEXT NOT NULL DEFAULT ''`},
		{"environments", "accept_lang", `ALTER TABLE environments ADD COLUMN accept_lang TEXT NOT NULL DEFAULT ''`},
		{"environments", "extra_args", `ALTER TABLE environments ADD COLUMN extra_args TEXT NOT NULL DEFAULT ''`},
		{"environments", "platform_version", `ALTER TABLE environments ADD COLUMN platform_version TEXT NOT NULL DEFAULT ''`},
	}
	for _, c := range cols {
		rows, err := db.Query(`PRAGMA table_info(` + c.table + `)`)
		if err != nil {
			return err
		}
		found := false
		for rows.Next() {
			var cid int
			var name, typ string
			var notNull, pk int
			var dflt sql.NullString
			if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
				rows.Close()
				return err
			}
			if name == c.column {
				found = true
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if found {
			continue
		}
		if _, err := db.Exec(c.ddl); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Close() error { return s.db.Close() }

func now() string { return time.Now().UTC().Format(time.RFC3339) }

func (s *Store) CreateUser(email, passwordHash, tenantName string) (User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	ts := now()
	res, err := s.db.Exec(
		`INSERT INTO users(email, password_hash, tenant_name, created_at) VALUES(?, ?, ?, ?)`,
		email, passwordHash, tenantName, ts,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return User{}, ErrEmailTaken
		}
		return User{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return User{}, err
	}
	return User{ID: id, Email: email, TenantName: tenantName, YSMode: "cli", CreatedAt: ts}, nil
}

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.TenantName, &u.YSMode, &u.YSApiKey, &u.YSPath, &u.ProfilesDir,
		&u.LaunchEnabled, &u.LaunchProxyMode, &u.LaunchProxyID, &u.LaunchDisableImages, &u.LaunchStartURL, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

const userCols = `id, email, password_hash, tenant_name, ys_mode, ys_api_key, ys_path, profiles_dir,
	launch_enabled, launch_proxy_mode, launch_proxy_id, launch_disable_images, launch_start_url, created_at`

func (s *Store) UserByEmail(email string) (User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	return scanUser(s.db.QueryRow(`SELECT `+userCols+` FROM users WHERE email = ?`, email))
}

func (s *Store) UserByID(id int64) (User, error) {
	return scanUser(s.db.QueryRow(`SELECT `+userCols+` FROM users WHERE id = ?`, id))
}

func (s *Store) UpdateUserSettings(id int64, ysMode, ysApiKey, ysPath, profilesDir string) (User, error) {
	res, err := s.db.Exec(`UPDATE users SET ys_mode = ?, ys_api_key = ?, ys_path = ?, profiles_dir = ? WHERE id = ?`,
		ysMode, ysApiKey, ysPath, profilesDir, id)
	if err != nil {
		return User{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return User{}, ErrNotFound
	}
	return s.UserByID(id)
}

func (s *Store) UpdateUserLaunchConfig(id int64, enabled bool, proxyMode string, proxyID int64, disableImages bool, startURL string) (User, error) {
	res, err := s.db.Exec(`UPDATE users SET launch_enabled = ?, launch_proxy_mode = ?, launch_proxy_id = ?,
		launch_disable_images = ?, launch_start_url = ? WHERE id = ?`,
		enabled, proxyMode, proxyID, disableImages, startURL, id)
	if err != nil {
		return User{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return User{}, ErrNotFound
	}
	return s.UserByID(id)
}

func (s *Store) CreateSession(tokenHash string, userID int64, expiresAt time.Time) error {
	_, err := s.db.Exec(`INSERT INTO sessions(token_hash, user_id, expires_at) VALUES(?, ?, ?)`,
		tokenHash, userID, expiresAt.Unix())
	return err
}

func (s *Store) UserBySession(tokenHash string, now time.Time) (User, error) {
	row := s.db.QueryRow(`SELECT u.id, u.email, u.password_hash, u.tenant_name, u.ys_mode, u.ys_api_key, u.ys_path, u.profiles_dir,
		u.launch_enabled, u.launch_proxy_mode, u.launch_proxy_id, u.launch_disable_images, u.launch_start_url, u.created_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_at > ?`, tokenHash, now.Unix())
	return scanUser(row)
}

func (s *Store) DeleteSession(tokenHash string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (s *Store) CreateProxy(userID int64, p Proxy) (Proxy, error) {
	ts := now()
	res, err := s.db.Exec(`INSERT INTO proxies(user_id, name, type, host, port, username, password, remark, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		userID, p.Name, p.Type, p.Host, p.Port, p.Username, p.Password, p.Remark, ts, ts)
	if err != nil {
		return Proxy{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Proxy{}, err
	}
	p.ID, p.UserID, p.CreatedAt, p.UpdatedAt = id, userID, ts, ts
	return p, nil
}

func (s *Store) ListProxies(userID int64) ([]Proxy, error) {
	rows, err := s.db.Query(`SELECT id, name, type, host, port, username, password, remark, created_at, updated_at
		FROM proxies WHERE user_id = ? ORDER BY id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Proxy{}
	for rows.Next() {
		var p Proxy
		if err := rows.Scan(&p.ID, &p.Name, &p.Type, &p.Host, &p.Port, &p.Username, &p.Password, &p.Remark, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		p.UserID = userID
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) UpdateProxy(userID, id int64, p Proxy) (Proxy, error) {
	ts := now()
	res, err := s.db.Exec(`UPDATE proxies SET name = ?, type = ?, host = ?, port = ?, username = ?, password = ?, remark = ?, updated_at = ?
		WHERE id = ? AND user_id = ?`,
		p.Name, p.Type, p.Host, p.Port, p.Username, p.Password, p.Remark, ts, id, userID)
	if err != nil {
		return Proxy{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Proxy{}, ErrNotFound
	}
	p.ID, p.UserID, p.UpdatedAt = id, userID, ts
	return p, nil
}

func (s *Store) ProxyExists(userID, id int64) (bool, error) {
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM proxies WHERE id = ? AND user_id = ?`, id, userID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) AccountExists(userID, id int64) (bool, error) {
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM accounts WHERE id = ? AND user_id = ?`, id, userID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) DeleteProxy(userID, id int64) error {
	res, err := s.db.Exec(`DELETE FROM proxies WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, err = s.db.Exec(`UPDATE environments SET proxy_id = NULL WHERE user_id = ? AND proxy_id = ?`, userID, id)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE users SET launch_proxy_id = 0, launch_proxy_mode = 'off' WHERE id = ? AND launch_proxy_id = ?`, userID, id)
	return err
}

const groupSelect = `SELECT g.id, g.name, g.sort, g.created_at, g.updated_at,
	(SELECT COUNT(*) FROM environments e WHERE e.user_id = g.user_id AND e.group_id = g.id AND e.mode = 'cli')
	FROM groups g`

func scanGroup(row interface{ Scan(...any) error }, userID int64) (Group, error) {
	var g Group
	err := row.Scan(&g.ID, &g.Name, &g.Sort, &g.CreatedAt, &g.UpdatedAt, &g.WindowCount)
	if errors.Is(err, sql.ErrNoRows) {
		return Group{}, ErrNotFound
	}
	if err != nil {
		return Group{}, err
	}
	g.UserID = userID
	return g, nil
}

func (s *Store) ListGroups(userID int64) ([]Group, error) {
	rows, err := s.db.Query(groupSelect+` WHERE g.user_id = ? ORDER BY g.sort ASC, g.id ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Group{}
	for rows.Next() {
		g, err := scanGroup(rows, userID)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) GroupByID(userID, id int64) (Group, error) {
	return scanGroup(s.db.QueryRow(groupSelect+` WHERE g.user_id = ? AND g.id = ?`, userID, id), userID)
}

func (s *Store) CreateGroup(userID int64, g Group) (Group, error) {
	ts := now()
	res, err := s.db.Exec(`INSERT INTO groups(user_id, name, sort, created_at, updated_at) VALUES(?, ?, ?, ?, ?)`,
		userID, g.Name, g.Sort, ts, ts)
	if err != nil {
		return Group{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Group{}, err
	}
	return s.GroupByID(userID, id)
}

// UpdateGroup renames/sorts a group and keeps the denormalized group_name of
// its CLI environments in sync.
func (s *Store) UpdateGroup(userID, id int64, g Group) (Group, error) {
	ts := now()
	tx, err := s.db.Begin()
	if err != nil {
		return Group{}, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE groups SET name = ?, sort = ?, updated_at = ? WHERE id = ? AND user_id = ?`,
		g.Name, g.Sort, ts, id, userID)
	if err != nil {
		return Group{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Group{}, ErrNotFound
	}
	if _, err := tx.Exec(`UPDATE environments SET group_name = ?, updated_at = ? WHERE user_id = ? AND group_id = ? AND mode = 'cli'`,
		g.Name, ts, userID, id); err != nil {
		return Group{}, err
	}
	if err := tx.Commit(); err != nil {
		return Group{}, err
	}
	return s.GroupByID(userID, id)
}

// --- accounts ---

const accountCols = `id, account_type, username, password, email, phone, platform_uid,
	homepage_url, two_fa_secret, recovery_email, remark, created_at, updated_at`

func scanAccount(row interface{ Scan(...any) error }, userID int64) (Account, error) {
	var a Account
	err := row.Scan(&a.ID, &a.AccountType, &a.Username, &a.Password, &a.Email, &a.Phone,
		&a.PlatformUID, &a.HomepageURL, &a.TwoFASecret, &a.RecoveryEmail, &a.Remark, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	if err != nil {
		return Account{}, err
	}
	a.UserID = userID
	return a, nil
}

func (s *Store) ListAccounts(userID int64) ([]Account, error) {
	rows, err := s.db.Query(`SELECT `+accountCols+` FROM accounts WHERE user_id = ? ORDER BY id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Account{}
	for rows.Next() {
		a, err := scanAccount(rows, userID)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) AccountByID(userID, id int64) (Account, error) {
	return scanAccount(s.db.QueryRow(`SELECT `+accountCols+` FROM accounts WHERE id = ? AND user_id = ?`, id, userID), userID)
}

func (s *Store) CreateAccount(userID int64, a Account) (Account, error) {
	ts := now()
	res, err := s.db.Exec(`INSERT INTO accounts(user_id, account_type, username, password, email, phone,
		platform_uid, homepage_url, two_fa_secret, recovery_email, remark, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		userID, a.AccountType, a.Username, a.Password, a.Email, a.Phone,
		a.PlatformUID, a.HomepageURL, a.TwoFASecret, a.RecoveryEmail, a.Remark, ts, ts)
	if err != nil {
		return Account{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Account{}, err
	}
	return s.AccountByID(userID, id)
}

func (s *Store) UpdateAccount(userID, id int64, a Account) (Account, error) {
	ts := now()
	res, err := s.db.Exec(`UPDATE accounts SET account_type = ?, username = ?, password = ?, email = ?, phone = ?,
		platform_uid = ?, homepage_url = ?, two_fa_secret = ?, recovery_email = ?, remark = ?, updated_at = ?
		WHERE id = ? AND user_id = ?`,
		a.AccountType, a.Username, a.Password, a.Email, a.Phone,
		a.PlatformUID, a.HomepageURL, a.TwoFASecret, a.RecoveryEmail, a.Remark, ts, id, userID)
	if err != nil {
		return Account{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Account{}, ErrNotFound
	}
	return s.AccountByID(userID, id)
}

func (s *Store) DeleteAccount(userID, id int64) error {
	if _, err := s.db.Exec(`DELETE FROM environment_accounts WHERE user_id = ? AND account_id = ?`, userID, id); err != nil {
		return err
	}
	res, err := s.db.Exec(`DELETE FROM accounts WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteGroup removes a group and leaves its environments ungrouped.
func (s *Store) DeleteGroup(userID, id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`DELETE FROM groups WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(`UPDATE environments SET group_id = 0, group_name = '', updated_at = ? WHERE user_id = ? AND group_id = ? AND mode = 'cli'`,
		now(), userID, id); err != nil {
		return err
	}
	return tx.Commit()
}

const envSelect = `SELECT e.id, e.mode, e.browser_id, e.profile_id, e.profile_name, e.group_id, e.group_name,
	e.proxy_id, COALESCE(p.name, ''), e.browser_version, e.platform_version, e.os_name, e.os_version, e.tabs, e.status, e.last_ip,
	e.profile_dir, e.fpseed, e.timezone, e.lang, e.accept_lang, e.extra_args,
	e.created_at, e.updated_at
	FROM environments e LEFT JOIN proxies p ON p.id = e.proxy_id AND p.user_id = e.user_id`

func scanEnvironment(row interface{ Scan(...any) error }, userID int64) (Environment, error) {
	var e Environment
	var proxyID sql.NullInt64
	err := row.Scan(&e.ID, &e.Mode, &e.BrowserID, &e.ProfileID, &e.ProfileName, &e.GroupID, &e.GroupName,
		&proxyID, &e.ProxyName, &e.BrowserVersion, &e.PlatformVersion, &e.OSName, &e.OSVersion, &e.Tabs, &e.Status, &e.LastIP,
		&e.ProfileDir, &e.FPSeed, &e.Timezone, &e.Lang, &e.AcceptLang, &e.ExtraArgs,
		&e.CreatedAt, &e.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Environment{}, ErrNotFound
	}
	if err != nil {
		return Environment{}, err
	}
	if proxyID.Valid {
		v := proxyID.Int64
		e.ProxyID = &v
	}
	e.UserID = userID
	return e, nil
}

func (s *Store) ListEnvironments(userID int64) ([]Environment, error) {
	rows, err := s.db.Query(envSelect+` WHERE e.user_id = ? ORDER BY e.id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Environment{}
	for rows.Next() {
		e, err := scanEnvironment(rows, userID)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.attachAccountsToEnvironments(userID, out); err != nil {
		return nil, err
	}
	return out, nil
}

// attachAccountsToEnvironments loads the bound account IDs for every
// environment of a tenant in one query.
func (s *Store) attachAccountsToEnvironments(userID int64, envs []Environment) error {
	if len(envs) == 0 {
		return nil
	}
	byID := make(map[int64][]int64, len(envs))
	rows, err := s.db.Query(`SELECT ea.environment_id, ea.account_id
		FROM environment_accounts ea JOIN environments e ON e.id = ea.environment_id
		WHERE e.user_id = ? ORDER BY ea.account_id`, userID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var envID, accountID int64
		if err := rows.Scan(&envID, &accountID); err != nil {
			return err
		}
		byID[envID] = append(byID[envID], accountID)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range envs {
		ids := byID[envs[i].ID]
		if ids == nil {
			ids = []int64{}
		}
		envs[i].AccountIDs = ids
	}
	return nil
}

func (s *Store) environmentAccountIDs(userID, envID int64) ([]int64, error) {
	rows, err := s.db.Query(`SELECT account_id FROM environment_accounts
		WHERE user_id = ? AND environment_id = ? ORDER BY account_id`, userID, envID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) attachEnvironmentAccounts(userID int64, e Environment) (Environment, error) {
	ids, err := s.environmentAccountIDs(userID, e.ID)
	if err != nil {
		return Environment{}, err
	}
	e.AccountIDs = ids
	return e, nil
}

// replaceEnvironmentAccounts replaces an environment's bindings with ids.
// Only accounts owned by the same tenant are linked.
func (s *Store) replaceEnvironmentAccounts(userID, envID int64, ids []int64) error {
	if _, err := s.db.Exec(`DELETE FROM environment_accounts WHERE user_id = ? AND environment_id = ?`, userID, envID); err != nil {
		return err
	}
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		if _, err := s.db.Exec(`INSERT OR IGNORE INTO environment_accounts(environment_id, account_id, user_id)
			SELECT ?, a.id, ? FROM accounts a WHERE a.id = ? AND a.user_id = ?`, envID, userID, id, userID); err != nil {
			return err
		}
	}
	return nil
}

// UpsertEnvironment records an environment owned by the tenant: API-mode rows
// are mirrored from YSBrowser, CLI-mode rows hold local profile launch info.
// A nil ProxyID keeps an existing binding on conflict.
func (s *Store) UpsertEnvironment(userID int64, e Environment) (Environment, error) {
	ts := now()
	if e.Mode == "" {
		e.Mode = "api"
	}
	_, err := s.db.Exec(`INSERT INTO environments(user_id, mode, browser_id, profile_id, profile_name, group_id, group_name,
		proxy_id, browser_version, platform_version, os_name, os_version, tabs, status, last_ip,
		profile_dir, fpseed, timezone, lang, accept_lang, extra_args, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, browser_id) DO UPDATE SET
			mode = excluded.mode,
			profile_id = excluded.profile_id,
			profile_name = excluded.profile_name,
			group_id = excluded.group_id,
			group_name = excluded.group_name,
			proxy_id = COALESCE(excluded.proxy_id, environments.proxy_id),
			browser_version = excluded.browser_version,
			platform_version = excluded.platform_version,
			os_name = excluded.os_name,
			os_version = excluded.os_version,
			tabs = excluded.tabs,
			status = excluded.status,
			last_ip = excluded.last_ip,
			profile_dir = excluded.profile_dir,
			fpseed = excluded.fpseed,
			timezone = excluded.timezone,
			lang = excluded.lang,
			accept_lang = excluded.accept_lang,
			extra_args = excluded.extra_args,
			updated_at = excluded.updated_at`,
		userID, e.Mode, e.BrowserID, e.ProfileID, e.ProfileName, e.GroupID, e.GroupName,
		e.ProxyID, e.BrowserVersion, e.PlatformVersion, e.OSName, e.OSVersion, e.Tabs, e.Status, e.LastIP,
		e.ProfileDir, e.FPSeed, e.Timezone, e.Lang, e.AcceptLang, e.ExtraArgs, ts, ts)
	if err != nil {
		return Environment{}, err
	}
	saved, err := scanEnvironment(s.db.QueryRow(envSelect+` WHERE e.user_id = ? AND e.browser_id = ?`, userID, e.BrowserID), userID)
	if err != nil {
		return Environment{}, err
	}
	if e.AccountIDs != nil {
		if err := s.replaceEnvironmentAccounts(userID, saved.ID, e.AccountIDs); err != nil {
			return Environment{}, err
		}
	}
	return s.attachEnvironmentAccounts(userID, saved)
}

// UpdateEnvironmentConfig edits user-managed fields of a CLI-mode environment.
// Profile identity, directory, running status and last exit IP are preserved.
func (s *Store) UpdateEnvironmentConfig(userID, id int64, e Environment) (Environment, error) {
	ts := now()
	res, err := s.db.Exec(`UPDATE environments SET
		profile_name = ?, group_id = ?, group_name = ?, proxy_id = ?, browser_version = ?, platform_version = ?, tabs = ?, fpseed = ?, timezone = ?, lang = ?, accept_lang = ?, extra_args = ?, updated_at = ?
		WHERE id = ? AND user_id = ? AND mode = 'cli'`,
		e.ProfileName, e.GroupID, e.GroupName, e.ProxyID, e.BrowserVersion, e.PlatformVersion, e.Tabs, e.FPSeed, e.Timezone, e.Lang, e.AcceptLang, e.ExtraArgs, ts, id, userID)
	if err != nil {
		return Environment{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Environment{}, ErrNotFound
	}
	if e.AccountIDs != nil {
		if err := s.replaceEnvironmentAccounts(userID, id, e.AccountIDs); err != nil {
			return Environment{}, err
		}
	}
	saved, err := scanEnvironment(s.db.QueryRow(envSelect+` WHERE e.user_id = ? AND e.id = ?`, userID, id), userID)
	if err != nil {
		return Environment{}, err
	}
	return s.attachEnvironmentAccounts(userID, saved)
}

func (s *Store) UpdateEnvironmentState(userID, id int64, status int, lastIP string) (Environment, error) {
	ts := now()
	res, err := s.db.Exec(`UPDATE environments SET status = ?, last_ip = ?, updated_at = ? WHERE id = ? AND user_id = ?`,
		status, lastIP, ts, id, userID)
	if err != nil {
		return Environment{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Environment{}, ErrNotFound
	}
	saved, err := scanEnvironment(s.db.QueryRow(envSelect+` WHERE e.user_id = ? AND e.id = ?`, userID, id), userID)
	if err != nil {
		return Environment{}, err
	}
	return s.attachEnvironmentAccounts(userID, saved)
}

func (s *Store) DeleteEnvironment(userID, id int64) error {
	if _, err := s.db.Exec(`DELETE FROM environment_accounts WHERE user_id = ? AND environment_id = ?`, userID, id); err != nil {
		return err
	}
	res, err := s.db.Exec(`DELETE FROM environments WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
