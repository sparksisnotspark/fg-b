// Package store implements the single-user SQLite data layer and legacy
// multi-tenant database migration.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"

	"fg-b/internal/apitypes"
	fgcfg "fg-b/internal/config"
)

// ErrNotFound is returned when a record no longer exists.
var ErrNotFound = errors.New("not found")

// Backend is the single-user data layer used by the desktop app.
type Backend interface {
	Me(ctx context.Context) (apitypes.User, error)
	UpdateSettings(ctx context.Context, ysMode, ysAPIKey, ysPath, profilesDir string) (apitypes.User, error)
	UpdateLaunchConfig(ctx context.Context, cfg apitypes.LaunchConfig) (apitypes.User, error)

	ListGroups(ctx context.Context) ([]apitypes.Group, error)
	CreateGroup(ctx context.Context, g apitypes.Group) (apitypes.Group, error)
	UpdateGroup(ctx context.Context, id int64, g apitypes.Group) (apitypes.Group, error)
	DeleteGroup(ctx context.Context, id int64) error

	ListAccounts(ctx context.Context) ([]apitypes.Account, error)
	CreateAccount(ctx context.Context, a apitypes.Account) (apitypes.Account, error)
	UpdateAccount(ctx context.Context, id int64, a apitypes.Account) (apitypes.Account, error)
	DeleteAccount(ctx context.Context, id int64) error

	ListProxies(ctx context.Context) ([]apitypes.Proxy, error)
	CreateProxy(ctx context.Context, p apitypes.Proxy) (apitypes.Proxy, error)
	UpdateProxy(ctx context.Context, id int64, p apitypes.Proxy) (apitypes.Proxy, error)
	DeleteProxy(ctx context.Context, id int64) error

	ListEnvironments(ctx context.Context) ([]apitypes.Environment, error)
	UpsertEnvironment(ctx context.Context, e apitypes.Environment) (apitypes.Environment, error)
	UpdateEnvironmentState(ctx context.Context, id int64, status int, lastIP string) (apitypes.Environment, error)
	UpdateEnvironmentConfig(ctx context.Context, id int64, e apitypes.Environment) (apitypes.Environment, error)
	DeleteEnvironment(ctx context.Context, id int64) error
}

// LocalStore stores all desktop data in a single-user SQLite database.
type LocalStore struct {
	db *sql.DB
}

// DBPath returns the path of the single-user local database.
func DBPath() (string, error) {
	return fgcfg.DBPath()
}

const localSchema = `
CREATE TABLE IF NOT EXISTS settings (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	email TEXT NOT NULL DEFAULT 'local@fg-b.local',
	tenant_name TEXT NOT NULL DEFAULT '本地模式',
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
CREATE TABLE IF NOT EXISTS proxies (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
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
CREATE TABLE IF NOT EXISTS groups (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	sort INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS accounts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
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
CREATE TABLE IF NOT EXISTS environments (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	mode TEXT NOT NULL DEFAULT 'api',
	browser_id INTEGER NOT NULL UNIQUE,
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
	updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS environment_accounts (
	environment_id INTEGER NOT NULL REFERENCES environments(id) ON DELETE CASCADE,
	account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	PRIMARY KEY (environment_id, account_id)
);
CREATE INDEX IF NOT EXISTS idx_env_accounts_account ON environment_accounts(account_id);
CREATE INDEX IF NOT EXISTS idx_env_group ON environments(group_id);
CREATE INDEX IF NOT EXISTS idx_env_proxy ON environments(proxy_id);
`

// dbQuerier is satisfied by both *sql.DB and *sql.Tx.
type dbQuerier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// NewLocalStore opens (and migrates when needed) the local SQLite database.
func NewLocalStore(path string) (*LocalStore, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := migrateLegacyLocalDB(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate local db: %w", err)
	}
	if _, err := db.Exec(localSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO settings(id, created_at) VALUES(1, ?)`, nowUTC()); err != nil {
		db.Close()
		return nil, fmt.Errorf("init settings: %w", err)
	}
	return &LocalStore{db: db}, nil
}

func (s *LocalStore) Close() error { return s.db.Close() }

func nowUTC() string { return time.Now().UTC().Format(time.RFC3339) }

func tableExists(db *sql.DB, name string) bool {
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n); err != nil {
		return false
	}
	return n > 0
}

func columnExists(db *sql.DB, table, column string) bool {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			return false
		}
		if name == column {
			return true
		}
	}
	return false
}

// migrateLegacyLocalDB converts the old embedded multi-tenant local.db into
// the single-user schema, keeping the local account's data.
func migrateLegacyLocalDB(db *sql.DB) error {
	if !tableExists(db, "users") || !tableExists(db, "groups") || !columnExists(db, "groups", "user_id") {
		return nil
	}
	if _, err := db.Exec(`PRAGMA foreign_keys=OFF`); err != nil {
		return err
	}
	defer func() { _, _ = db.Exec(`PRAGMA foreign_keys=ON`) }()

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var userID int64
	if err := tx.QueryRow(`SELECT id FROM users WHERE email = ?`, "local@fg-b.local").Scan(&userID); err != nil {
		if err := tx.QueryRow(`SELECT id FROM users ORDER BY id LIMIT 1`).Scan(&userID); err != nil {
			return nil // no user to migrate; drop nothing and let schema recreate
		}
	}
	var email, tenantName, ysMode, ysAPIKey, ysPath, profilesDir, launchProxyMode, launchStartURL, createdAt string
	var launchEnabled, launchProxyID, launchDisableImages int
	if err := tx.QueryRow(`SELECT email, tenant_name, ys_mode, ys_api_key, ys_path, profiles_dir,
		launch_enabled, launch_proxy_mode, launch_proxy_id, launch_disable_images, launch_start_url, created_at
		FROM users WHERE id = ?`, userID).Scan(&email, &tenantName, &ysMode, &ysAPIKey, &ysPath, &profilesDir,
		&launchEnabled, &launchProxyMode, &launchProxyID, &launchDisableImages, &launchStartURL, &createdAt); err != nil {
		return err
	}

	tables := []string{"environment_accounts", "environments", "accounts", "groups", "proxies", "sessions", "users"}
	for _, t := range tables {
		if tableExistsDB(tx, t) {
			if _, err := tx.Exec(`ALTER TABLE ` + t + ` RENAME TO legacy_` + t); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(localSchema); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO settings(id, email, tenant_name, ys_mode, ys_api_key, ys_path, profiles_dir,
		launch_enabled, launch_proxy_mode, launch_proxy_id, launch_disable_images, launch_start_url, created_at)
		VALUES(1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		email, tenantName, ysMode, ysAPIKey, ysPath, profilesDir,
		launchEnabled, launchProxyMode, launchProxyID, launchDisableImages, launchStartURL, createdAt); err != nil {
		return err
	}
	copies := []string{
		`INSERT INTO groups(id, name, sort, created_at, updated_at)
			SELECT id, name, sort, created_at, updated_at FROM legacy_groups WHERE user_id = ?`,
		`INSERT INTO proxies(id, name, type, host, port, username, password, remark, created_at, updated_at)
			SELECT id, name, type, host, port, username, password, remark, created_at, updated_at FROM legacy_proxies WHERE user_id = ?`,
		`INSERT INTO accounts(id, account_type, username, password, email, phone, platform_uid, homepage_url,
			two_fa_secret, recovery_email, remark, created_at, updated_at)
			SELECT id, account_type, username, password, email, phone, platform_uid, homepage_url,
			two_fa_secret, recovery_email, remark, created_at, updated_at FROM legacy_accounts WHERE user_id = ?`,
		`INSERT INTO environments(id, mode, browser_id, profile_id, profile_name, group_id, group_name, proxy_id,
			browser_version, platform_version, os_name, os_version, tabs, status, last_ip, profile_dir, fpseed,
			timezone, lang, accept_lang, extra_args, created_at, updated_at)
			SELECT id, mode, browser_id, profile_id, profile_name, group_id, group_name, proxy_id,
			browser_version, platform_version, os_name, os_version, tabs, status, last_ip, profile_dir, fpseed,
			timezone, lang, accept_lang, extra_args, created_at, updated_at FROM legacy_environments WHERE user_id = ?`,
		`INSERT OR IGNORE INTO environment_accounts(environment_id, account_id)
			SELECT environment_id, account_id FROM legacy_environment_accounts WHERE user_id = ?`,
	}
	for _, q := range copies {
		if _, err := tx.Exec(q, userID); err != nil {
			return err
		}
	}
	for _, t := range tables {
		if tableExistsDB(tx, "legacy_"+t) {
			if _, err := tx.Exec(`DROP TABLE legacy_` + t); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func tableExistsDB(tx *sql.Tx, name string) bool {
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n); err != nil {
		return false
	}
	return n > 0
}

// --- settings ---

func (s *LocalStore) Me(ctx context.Context) (apitypes.User, error) {
	var u apitypes.User
	var mode, proxyMode, startURL string
	var launchEnabled, launchDisableImages int
	var launchProxyID int64
	err := s.db.QueryRowContext(ctx, `SELECT email, tenant_name, ys_mode, ys_api_key, ys_path, profiles_dir,
		launch_enabled, launch_proxy_mode, launch_proxy_id, launch_disable_images, launch_start_url, created_at
		FROM settings WHERE id = 1`).Scan(&u.Email, &u.TenantName, &mode, &u.YSApiKey, &u.YSPath, &u.ProfilesDir,
		&launchEnabled, &proxyMode, &launchProxyID, &launchDisableImages, &startURL, &u.CreatedAt)
	if err != nil {
		return apitypes.User{}, err
	}
	u.ID = 1
	u.YSMode = mode
	if u.YSMode == "" {
		u.YSMode = "cli"
	}
	u.LaunchConfig = apitypes.LaunchConfig{
		Enabled:       launchEnabled == 1,
		ProxyMode:     proxyMode,
		ProxyID:       launchProxyID,
		DisableImages: launchDisableImages == 1,
		StartURL:      startURL,
	}
	return u, nil
}

func (s *LocalStore) UpdateSettings(ctx context.Context, ysMode, ysAPIKey, ysPath, profilesDir string) (apitypes.User, error) {
	if ysMode == "" {
		ysMode = "cli"
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE settings SET ys_mode = ?, ys_api_key = ?, ys_path = ?, profiles_dir = ? WHERE id = 1`,
		ysMode, ysAPIKey, ysPath, profilesDir); err != nil {
		return apitypes.User{}, err
	}
	return s.Me(ctx)
}

func (s *LocalStore) UpdateLaunchConfig(ctx context.Context, cfg apitypes.LaunchConfig) (apitypes.User, error) {
	if _, err := s.db.ExecContext(ctx, `UPDATE settings SET launch_enabled = ?, launch_proxy_mode = ?, launch_proxy_id = ?,
		launch_disable_images = ?, launch_start_url = ? WHERE id = 1`,
		boolInt(cfg.Enabled), cfg.ProxyMode, cfg.ProxyID, boolInt(cfg.DisableImages), cfg.StartURL); err != nil {
		return apitypes.User{}, err
	}
	return s.Me(ctx)
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// --- groups ---

const localGroupSelect = `SELECT g.id, g.name, g.sort, g.created_at, g.updated_at,
	(SELECT COUNT(*) FROM environments e WHERE e.group_id = g.id AND e.mode = 'cli')
	FROM groups g`

func scanLocalGroup(row interface{ Scan(...any) error }) (apitypes.Group, error) {
	var g apitypes.Group
	err := row.Scan(&g.ID, &g.Name, &g.Sort, &g.CreatedAt, &g.UpdatedAt, &g.WindowCount)
	if errors.Is(err, sql.ErrNoRows) {
		return apitypes.Group{}, ErrNotFound
	}
	return g, err
}

func (s *LocalStore) localGroupByID(ctx context.Context, q dbQuerier, id int64) (apitypes.Group, error) {
	return scanLocalGroup(q.QueryRowContext(ctx, localGroupSelect+` WHERE g.id = ?`, id))
}

func (s *LocalStore) ListGroups(ctx context.Context) ([]apitypes.Group, error) {
	rows, err := s.db.QueryContext(ctx, localGroupSelect+` ORDER BY g.sort ASC, g.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []apitypes.Group{}
	for rows.Next() {
		g, err := scanLocalGroup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *LocalStore) CreateGroup(ctx context.Context, g apitypes.Group) (apitypes.Group, error) {
	ts := nowUTC()
	res, err := s.db.ExecContext(ctx, `INSERT INTO groups(name, sort, created_at, updated_at) VALUES(?, ?, ?, ?)`,
		g.Name, g.Sort, ts, ts)
	if err != nil {
		return apitypes.Group{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return apitypes.Group{}, err
	}
	return s.localGroupByID(ctx, s.db, id)
}

func (s *LocalStore) UpdateGroup(ctx context.Context, id int64, g apitypes.Group) (apitypes.Group, error) {
	ts := nowUTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return apitypes.Group{}, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE groups SET name = ?, sort = ?, updated_at = ? WHERE id = ?`, g.Name, g.Sort, ts, id)
	if err != nil {
		return apitypes.Group{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apitypes.Group{}, ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE environments SET group_name = ?, updated_at = ? WHERE group_id = ? AND mode = 'cli'`,
		g.Name, ts, id); err != nil {
		return apitypes.Group{}, err
	}
	out, err := s.localGroupByID(ctx, tx, id)
	if err != nil {
		return apitypes.Group{}, err
	}
	if err := tx.Commit(); err != nil {
		return apitypes.Group{}, err
	}
	return out, nil
}

func (s *LocalStore) DeleteGroup(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM groups WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE environments SET group_id = 0, group_name = '', updated_at = ? WHERE group_id = ? AND mode = 'cli'`,
		nowUTC(), id); err != nil {
		return err
	}
	return tx.Commit()
}

// --- proxies ---

const localProxyCols = `id, name, type, host, port, username, password, remark, created_at, updated_at`

func scanLocalProxy(row interface{ Scan(...any) error }) (apitypes.Proxy, error) {
	var p apitypes.Proxy
	err := row.Scan(&p.ID, &p.Name, &p.Type, &p.Host, &p.Port, &p.Username, &p.Password, &p.Remark, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return apitypes.Proxy{}, ErrNotFound
	}
	return p, err
}

func (s *LocalStore) localProxyByID(ctx context.Context, q dbQuerier, id int64) (apitypes.Proxy, error) {
	return scanLocalProxy(q.QueryRowContext(ctx, `SELECT `+localProxyCols+` FROM proxies WHERE id = ?`, id))
}

func (s *LocalStore) ListProxies(ctx context.Context) ([]apitypes.Proxy, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+localProxyCols+` FROM proxies ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []apitypes.Proxy{}
	for rows.Next() {
		p, err := scanLocalProxy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *LocalStore) CreateProxy(ctx context.Context, p apitypes.Proxy) (apitypes.Proxy, error) {
	ts := nowUTC()
	res, err := s.db.ExecContext(ctx, `INSERT INTO proxies(name, type, host, port, username, password, remark, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Name, p.Type, p.Host, p.Port, p.Username, p.Password, p.Remark, ts, ts)
	if err != nil {
		return apitypes.Proxy{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return apitypes.Proxy{}, err
	}
	return s.localProxyByID(ctx, s.db, id)
}

func (s *LocalStore) UpdateProxy(ctx context.Context, id int64, p apitypes.Proxy) (apitypes.Proxy, error) {
	ts := nowUTC()
	res, err := s.db.ExecContext(ctx, `UPDATE proxies SET name = ?, type = ?, host = ?, port = ?, username = ?, password = ?, remark = ?, updated_at = ?
		WHERE id = ?`,
		p.Name, p.Type, p.Host, p.Port, p.Username, p.Password, p.Remark, ts, id)
	if err != nil {
		return apitypes.Proxy{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apitypes.Proxy{}, ErrNotFound
	}
	return s.localProxyByID(ctx, s.db, id)
}

func (s *LocalStore) DeleteProxy(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM proxies WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE environments SET proxy_id = NULL WHERE proxy_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE settings SET launch_proxy_id = 0, launch_proxy_mode = 'off' WHERE launch_proxy_id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// --- accounts ---

const localAccountCols = `id, account_type, username, password, email, phone, platform_uid,
	homepage_url, two_fa_secret, recovery_email, remark, created_at, updated_at`

func scanLocalAccount(row interface{ Scan(...any) error }) (apitypes.Account, error) {
	var a apitypes.Account
	err := row.Scan(&a.ID, &a.AccountType, &a.Username, &a.Password, &a.Email, &a.Phone,
		&a.PlatformUID, &a.HomepageURL, &a.TwoFASecret, &a.RecoveryEmail, &a.Remark, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return apitypes.Account{}, ErrNotFound
	}
	return a, err
}

func (s *LocalStore) localAccountByID(ctx context.Context, q dbQuerier, id int64) (apitypes.Account, error) {
	return scanLocalAccount(q.QueryRowContext(ctx, `SELECT `+localAccountCols+` FROM accounts WHERE id = ?`, id))
}

func (s *LocalStore) ListAccounts(ctx context.Context) ([]apitypes.Account, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+localAccountCols+` FROM accounts ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []apitypes.Account{}
	for rows.Next() {
		a, err := scanLocalAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *LocalStore) CreateAccount(ctx context.Context, a apitypes.Account) (apitypes.Account, error) {
	ts := nowUTC()
	res, err := s.db.ExecContext(ctx, `INSERT INTO accounts(account_type, username, password, email, phone,
		platform_uid, homepage_url, two_fa_secret, recovery_email, remark, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.AccountType, a.Username, a.Password, a.Email, a.Phone,
		a.PlatformUID, a.HomepageURL, a.TwoFASecret, a.RecoveryEmail, a.Remark, ts, ts)
	if err != nil {
		return apitypes.Account{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return apitypes.Account{}, err
	}
	return s.localAccountByID(ctx, s.db, id)
}

func (s *LocalStore) UpdateAccount(ctx context.Context, id int64, a apitypes.Account) (apitypes.Account, error) {
	ts := nowUTC()
	res, err := s.db.ExecContext(ctx, `UPDATE accounts SET account_type = ?, username = ?, password = ?, email = ?, phone = ?,
		platform_uid = ?, homepage_url = ?, two_fa_secret = ?, recovery_email = ?, remark = ?, updated_at = ?
		WHERE id = ?`,
		a.AccountType, a.Username, a.Password, a.Email, a.Phone,
		a.PlatformUID, a.HomepageURL, a.TwoFASecret, a.RecoveryEmail, a.Remark, ts, id)
	if err != nil {
		return apitypes.Account{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apitypes.Account{}, ErrNotFound
	}
	return s.localAccountByID(ctx, s.db, id)
}

func (s *LocalStore) DeleteAccount(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM environment_accounts WHERE account_id = ?`, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM accounts WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// --- environments ---

const localEnvSelect = `SELECT e.id, e.mode, e.browser_id, e.profile_id, e.profile_name, e.group_id, e.group_name,
	e.proxy_id, COALESCE(p.name, ''), e.browser_version, e.platform_version, e.os_name, e.os_version, e.tabs, e.status, e.last_ip,
	e.profile_dir, e.fpseed, e.timezone, e.lang, e.accept_lang, e.extra_args, e.created_at, e.updated_at
	FROM environments e LEFT JOIN proxies p ON p.id = e.proxy_id`

func scanLocalEnvironment(row interface{ Scan(...any) error }) (apitypes.Environment, error) {
	var e apitypes.Environment
	var proxyID sql.NullInt64
	err := row.Scan(&e.ID, &e.Mode, &e.BrowserID, &e.ProfileID, &e.ProfileName, &e.GroupID, &e.GroupName,
		&proxyID, &e.ProxyName, &e.BrowserVersion, &e.PlatformVersion, &e.OSName, &e.OSVersion, &e.Tabs, &e.Status, &e.LastIP,
		&e.ProfileDir, &e.FPSeed, &e.Timezone, &e.Lang, &e.AcceptLang, &e.ExtraArgs, &e.CreatedAt, &e.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return apitypes.Environment{}, ErrNotFound
	}
	if err != nil {
		return apitypes.Environment{}, err
	}
	if proxyID.Valid {
		v := proxyID.Int64
		e.ProxyID = &v
	}
	return e, nil
}

func (s *LocalStore) attachAccounts(ctx context.Context, envs []apitypes.Environment) error {
	if len(envs) == 0 {
		return nil
	}
	byID := make(map[int64][]int64, len(envs))
	rows, err := s.db.QueryContext(ctx, `SELECT environment_id, account_id FROM environment_accounts ORDER BY account_id`)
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

func (s *LocalStore) localEnvByID(ctx context.Context, q dbQuerier, id int64) (apitypes.Environment, error) {
	e, err := scanLocalEnvironment(q.QueryRowContext(ctx, localEnvSelect+` WHERE e.id = ?`, id))
	if err != nil {
		return apitypes.Environment{}, err
	}
	ids := []int64{}
	rows, err := q.QueryContext(ctx, `SELECT account_id FROM environment_accounts WHERE environment_id = ? ORDER BY account_id`, id)
	if err != nil {
		return apitypes.Environment{}, err
	}
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return apitypes.Environment{}, err
		}
		ids = append(ids, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return apitypes.Environment{}, err
	}
	e.AccountIDs = ids
	return e, nil
}

func (s *LocalStore) ListEnvironments(ctx context.Context) ([]apitypes.Environment, error) {
	rows, err := s.db.QueryContext(ctx, localEnvSelect+` ORDER BY e.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []apitypes.Environment{}
	for rows.Next() {
		e, err := scanLocalEnvironment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.attachAccounts(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *LocalStore) replaceEnvAccounts(ctx context.Context, q dbQuerier, envID int64, ids []int64) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM environment_accounts WHERE environment_id = ?`, envID); err != nil {
		return err
	}
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		if _, err := q.ExecContext(ctx, `INSERT OR IGNORE INTO environment_accounts(environment_id, account_id)
			SELECT ?, id FROM accounts WHERE id = ?`, envID, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *LocalStore) UpsertEnvironment(ctx context.Context, e apitypes.Environment) (apitypes.Environment, error) {
	ts := nowUTC()
	if e.Mode == "" {
		e.Mode = "api"
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return apitypes.Environment{}, err
	}
	defer tx.Rollback()
	var savedID int64
	err = tx.QueryRowContext(ctx, `INSERT INTO environments(mode, browser_id, profile_id, profile_name, group_id, group_name,
		proxy_id, browser_version, platform_version, os_name, os_version, tabs, status, last_ip,
		profile_dir, fpseed, timezone, lang, accept_lang, extra_args, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(browser_id) DO UPDATE SET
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
			updated_at = excluded.updated_at
		RETURNING id`,
		e.Mode, e.BrowserID, e.ProfileID, e.ProfileName, e.GroupID, e.GroupName,
		e.ProxyID, e.BrowserVersion, e.PlatformVersion, e.OSName, e.OSVersion, e.Tabs, e.Status, e.LastIP,
		e.ProfileDir, e.FPSeed, e.Timezone, e.Lang, e.AcceptLang, e.ExtraArgs, ts, ts).Scan(&savedID)
	if err != nil {
		return apitypes.Environment{}, err
	}
	if e.AccountIDs != nil {
		if err := s.replaceEnvAccounts(ctx, tx, savedID, e.AccountIDs); err != nil {
			return apitypes.Environment{}, err
		}
	}
	saved, err := s.localEnvByID(ctx, tx, savedID)
	if err != nil {
		return apitypes.Environment{}, err
	}
	if err := tx.Commit(); err != nil {
		return apitypes.Environment{}, err
	}
	return saved, nil
}

func (s *LocalStore) UpdateEnvironmentState(ctx context.Context, id int64, status int, lastIP string) (apitypes.Environment, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE environments SET status = ?, last_ip = ?, updated_at = ? WHERE id = ?`,
		status, lastIP, nowUTC(), id)
	if err != nil {
		return apitypes.Environment{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apitypes.Environment{}, ErrNotFound
	}
	return s.localEnvByID(ctx, s.db, id)
}

func (s *LocalStore) UpdateEnvironmentConfig(ctx context.Context, id int64, e apitypes.Environment) (apitypes.Environment, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return apitypes.Environment{}, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE environments SET
		profile_name = ?, group_id = ?, group_name = ?, proxy_id = ?, browser_version = ?, platform_version = ?, tabs = ?, fpseed = ?, timezone = ?, lang = ?, accept_lang = ?, extra_args = ?, updated_at = ?
		WHERE id = ? AND mode = 'cli'`,
		e.ProfileName, e.GroupID, e.GroupName, e.ProxyID, e.BrowserVersion, e.PlatformVersion, e.Tabs, e.FPSeed, e.Timezone, e.Lang, e.AcceptLang, e.ExtraArgs, nowUTC(), id)
	if err != nil {
		return apitypes.Environment{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apitypes.Environment{}, ErrNotFound
	}
	if e.AccountIDs != nil {
		if err := s.replaceEnvAccounts(ctx, tx, id, e.AccountIDs); err != nil {
			return apitypes.Environment{}, err
		}
	}
	saved, err := s.localEnvByID(ctx, tx, id)
	if err != nil {
		return apitypes.Environment{}, err
	}
	if err := tx.Commit(); err != nil {
		return apitypes.Environment{}, err
	}
	return saved, nil
}

func (s *LocalStore) DeleteEnvironment(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM environment_accounts WHERE environment_id = ?`, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM environments WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// Ensure LocalStore satisfies Backend at compile time.
var _ Backend = (*LocalStore)(nil)
