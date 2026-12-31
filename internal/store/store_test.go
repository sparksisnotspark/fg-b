package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"fg-b/internal/apitypes"
)

// TestLegacyLocalDBMigration verifies an old embedded multi-tenant local.db is
// converted to the single-user schema without losing the local account's data.
func TestLegacyLocalDBMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "local.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	legacySchema := `
CREATE TABLE users (
	id INTEGER PRIMARY KEY AUTOINCREMENT, email TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL,
	tenant_name TEXT NOT NULL, ys_mode TEXT NOT NULL DEFAULT 'cli', ys_api_key TEXT NOT NULL DEFAULT '',
	ys_path TEXT NOT NULL DEFAULT '', profiles_dir TEXT NOT NULL DEFAULT '', launch_enabled INTEGER NOT NULL DEFAULT 0,
	launch_proxy_mode TEXT NOT NULL DEFAULT 'off', launch_proxy_id INTEGER NOT NULL DEFAULT 0,
	launch_disable_images INTEGER NOT NULL DEFAULT 0, launch_start_url TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL
);
CREATE TABLE sessions (token_hash TEXT PRIMARY KEY, user_id INTEGER NOT NULL, expires_at INTEGER NOT NULL);
CREATE TABLE proxies (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL, name TEXT NOT NULL, type TEXT NOT NULL,
	host TEXT NOT NULL, port INTEGER NOT NULL, username TEXT NOT NULL DEFAULT '', password TEXT NOT NULL DEFAULT '',
	remark TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE groups (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL, name TEXT NOT NULL,
	sort INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE accounts (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL, account_type TEXT NOT NULL,
	username TEXT NOT NULL DEFAULT '', password TEXT NOT NULL DEFAULT '', email TEXT NOT NULL DEFAULT '',
	phone TEXT NOT NULL DEFAULT '', platform_uid TEXT NOT NULL DEFAULT '', homepage_url TEXT NOT NULL DEFAULT '',
	two_fa_secret TEXT NOT NULL DEFAULT '', recovery_email TEXT NOT NULL DEFAULT '', remark TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE environments (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL, mode TEXT NOT NULL DEFAULT 'api',
	browser_id INTEGER NOT NULL, profile_id TEXT NOT NULL DEFAULT '', profile_name TEXT NOT NULL DEFAULT '',
	group_id INTEGER NOT NULL DEFAULT 0, group_name TEXT NOT NULL DEFAULT '', proxy_id INTEGER,
	browser_version TEXT NOT NULL DEFAULT '', platform_version TEXT NOT NULL DEFAULT '', os_name INTEGER NOT NULL DEFAULT 0,
	os_version INTEGER NOT NULL DEFAULT 0, tabs TEXT NOT NULL DEFAULT '', status INTEGER NOT NULL DEFAULT 0,
	last_ip TEXT NOT NULL DEFAULT '', profile_dir TEXT NOT NULL DEFAULT '', fpseed TEXT NOT NULL DEFAULT '',
	timezone TEXT NOT NULL DEFAULT '', lang TEXT NOT NULL DEFAULT '', accept_lang TEXT NOT NULL DEFAULT '',
	extra_args TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE environment_accounts (environment_id INTEGER NOT NULL, account_id INTEGER NOT NULL, user_id INTEGER NOT NULL,
	PRIMARY KEY (environment_id, account_id));
INSERT INTO users(id, email, password_hash, tenant_name, ys_path, created_at)
	VALUES(1, 'local@fg-b.local', 'x', '本地模式', 'C:\YSbrowser\YSbrowser.exe', '2026-01-01T00:00:00Z');
INSERT INTO sessions(token_hash, user_id, expires_at) VALUES('old-session', 1, 9999999999);
INSERT INTO proxies(id, user_id, name, type, host, port, created_at, updated_at)
	VALUES(3, 1, 'US-1', 'http', 'us.proxy.test', 8080, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');
INSERT INTO groups(id, user_id, name, sort, created_at, updated_at)
	VALUES(5, 1, 'shop', 1, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');
INSERT INTO accounts(id, user_id, account_type, username, created_at, updated_at)
	VALUES(7, 1, 'Twitter', 'alice', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');
INSERT INTO environments(id, user_id, mode, browser_id, profile_name, group_id, group_name, proxy_id, created_at, updated_at)
	VALUES(9, 1, 'cli', 1700000000001, 'shop-01', 5, 'shop', 3, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');
INSERT INTO environment_accounts(environment_id, account_id, user_id) VALUES(9, 7, 1);
`
	if _, err := db.Exec(legacySchema); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := NewLocalStore(path)
	if err != nil {
		t.Fatalf("open legacy local db: %v", err)
	}
	defer st.Close()
	ctx := context.Background()

	u, err := st.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if u.YSPath != `C:\YSbrowser\YSbrowser.exe` || u.TenantName != "本地模式" {
		t.Fatalf("migrated settings = %+v", u)
	}
	groups, err := st.ListGroups(ctx)
	if err != nil || len(groups) != 1 || groups[0].ID != 5 || groups[0].WindowCount != 1 {
		t.Fatalf("groups = %+v err=%v", groups, err)
	}
	proxies, err := st.ListProxies(ctx)
	if err != nil || len(proxies) != 1 || proxies[0].ID != 3 || proxies[0].Name != "US-1" {
		t.Fatalf("proxies = %+v err=%v", proxies, err)
	}
	accounts, err := st.ListAccounts(ctx)
	if err != nil || len(accounts) != 1 || accounts[0].ID != 7 {
		t.Fatalf("accounts = %+v err=%v", accounts, err)
	}
	envs, err := st.ListEnvironments(ctx)
	if err != nil || len(envs) != 1 || envs[0].ID != 9 || envs[0].ProxyID == nil || *envs[0].ProxyID != 3 ||
		len(envs[0].AccountIDs) != 1 || envs[0].AccountIDs[0] != 7 {
		t.Fatalf("environments = %+v err=%v", envs, err)
	}

	// Legacy tables are gone and a second open is a no-op.
	if tableExists(st.db, "users") || tableExists(st.db, "sessions") || tableExists(st.db, "legacy_users") {
		t.Fatalf("legacy tables still present")
	}
	// CRUD works on the migrated database.
	created, err := st.CreateProxy(ctx, apitypes.Proxy{Name: "JP-1", Type: "socks5", Host: "jp.proxy.test", Port: 1080})
	if err != nil || created.ID == 0 {
		t.Fatalf("create proxy after migration = %+v err=%v", created, err)
	}
}

func TestStoreTransactionsAndContextCancellation(t *testing.T) {
	st, err := NewLocalStore(filepath.Join(t.TempDir(), "local.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	p1, err := st.CreateProxy(ctx, apitypes.Proxy{Name: "p1", Type: "socks5", Host: "127.0.0.1", Port: 1080})
	if err != nil {
		t.Fatal(err)
	}
	p2, err := st.CreateProxy(ctx, apitypes.Proxy{Name: "p2", Type: "http", Host: "127.0.0.1", Port: 8080})
	if err != nil {
		t.Fatal(err)
	}
	a1, err := st.CreateAccount(ctx, apitypes.Account{AccountType: "Twitter", Username: "u1"})
	if err != nil {
		t.Fatal(err)
	}
	a2, err := st.CreateAccount(ctx, apitypes.Account{AccountType: "Twitter", Username: "u2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateLaunchConfig(ctx, apitypes.LaunchConfig{Enabled: true, ProxyMode: "proxy", ProxyID: p1.ID}); err != nil {
		t.Fatal(err)
	}

	env, err := st.UpsertEnvironment(ctx, apitypes.Environment{
		Mode: "cli", BrowserID: 5001, ProfileName: "first", ProxyID: &p1.ID, AccountIDs: []int64{a1.ID},
	})
	if err != nil || len(env.AccountIDs) != 1 || env.AccountIDs[0] != a1.ID {
		t.Fatalf("initial upsert = %+v err=%v", env, err)
	}
	// Conflict path of UpsertEnvironment keeps the same row ID and updates accounts.
	env2, err := st.UpsertEnvironment(ctx, apitypes.Environment{
		Mode: "cli", BrowserID: 5001, ProfileName: "second", ProxyID: &p1.ID, AccountIDs: []int64{a2.ID},
	})
	if err != nil || env2.ID != env.ID || env2.ProfileName != "second" || len(env2.AccountIDs) != 1 || env2.AccountIDs[0] != a2.ID {
		t.Fatalf("conflict upsert = %+v err=%v", env2, err)
	}

	// Canceled context must abort writes without partial state changes.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := st.UpdateEnvironmentConfig(canceled, env.ID, apitypes.Environment{ProfileName: "bad", AccountIDs: []int64{a1.ID}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled UpdateEnvironmentConfig err = %v, want context.Canceled", err)
	}
	if _, err := st.UpsertEnvironment(canceled, apitypes.Environment{Mode: "cli", BrowserID: 5001, ProfileName: "bad2"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled UpsertEnvironment err = %v, want context.Canceled", err)
	}
	if err := st.DeleteEnvironment(canceled, env.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled DeleteEnvironment err = %v, want context.Canceled", err)
	}
	if err := st.DeleteProxy(canceled, p2.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled DeleteProxy err = %v, want context.Canceled", err)
	}

	got, err := st.ListEnvironments(ctx)
	if err != nil || len(got) != 1 {
		t.Fatalf("envs after canceled ops = %+v err=%v", got, err)
	}
	if got[0].ProfileName != "second" || len(got[0].AccountIDs) != 1 || got[0].AccountIDs[0] != a2.ID {
		t.Fatalf("canceled config update mutated env: %+v", got[0])
	}

	// Successful transactional config update replaces bindings atomically.
	updated, err := st.UpdateEnvironmentConfig(ctx, env.ID, apitypes.Environment{
		ProfileName: "third", ProxyID: &p1.ID, AccountIDs: []int64{a1.ID, a2.ID},
	})
	if err != nil || updated.ProfileName != "third" || len(updated.AccountIDs) != 2 || updated.ProxyID == nil || *updated.ProxyID != p1.ID {
		t.Fatalf("updated config = %+v err=%v", updated, err)
	}

	// DeleteProxy clears env references and launch settings in one transaction.
	if err := st.DeleteProxy(ctx, p1.ID); err != nil {
		t.Fatal(err)
	}
	u, err := st.Me(ctx)
	if err != nil || u.LaunchConfig.ProxyMode != "off" || u.LaunchConfig.ProxyID != 0 {
		t.Fatalf("launch config after DeleteProxy = %+v err=%v", u.LaunchConfig, err)
	}
	got, _ = st.ListEnvironments(ctx)
	if got[0].ProxyID != nil || got[0].ProxyName != "" {
		t.Fatalf("env proxy not cleared: %+v", got[0])
	}

	// DeleteAccount cleans bindings and the account row.
	if err := st.DeleteAccount(ctx, a2.ID); err != nil {
		t.Fatal(err)
	}
	accounts, _ := st.ListAccounts(ctx)
	if len(accounts) != 1 || accounts[0].ID != a1.ID {
		t.Fatalf("accounts after delete = %+v", accounts)
	}

	// DeleteEnvironment removes row and bindings together.
	if err := st.DeleteEnvironment(ctx, env.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateEnvironmentState(ctx, env.ID, 0, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}
