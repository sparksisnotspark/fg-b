package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"fg-b/internal/apitypes"
	"fg-b/internal/store"
)

type testEnv struct {
	t   *testing.T
	srv *httptest.Server
	st  *store.Store
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(New(st))
	t.Cleanup(func() {
		srv.Close()
		st.Close()
	})
	return &testEnv{t: t, srv: srv, st: st}
}

func (e *testEnv) do(method, path, token string, body any) (int, []byte) {
	e.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.srv.URL+path, rdr)
	if err != nil {
		e.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

func (e *testEnv) register(email, password, tenant string) apitypes.AuthResponse {
	e.t.Helper()
	status, data := e.do("POST", "/api/auth/register", "", apitypes.Credentials{
		Email: email, Password: password, TenantName: tenant,
	})
	if status != http.StatusCreated {
		e.t.Fatalf("register status %d: %s", status, data)
	}
	var out apitypes.AuthResponse
	if err := json.Unmarshal(data, &out); err != nil {
		e.t.Fatal(err)
	}
	return out
}

func TestLaunchConfigSaveValidateAndDeleteProxy(t *testing.T) {
	e := newTestEnv(t)
	alice := e.register("launch-a@example.com", "password123", "Launch A")
	bob := e.register("launch-b@example.com", "password123", "Launch B")

	status, data := e.do("POST", "/api/proxies", alice.Token, apitypes.Proxy{
		Name: "Outer", Type: "http", Host: "outer.test", Port: 8080,
	})
	if status != http.StatusCreated {
		t.Fatalf("create proxy: %d %s", status, data)
	}
	proxy := decode[apitypes.Proxy](t, data)

	// Defaults on a fresh user.
	status, data = e.do("GET", "/api/me", alice.Token, nil)
	if status != http.StatusOK {
		t.Fatalf("me: %d %s", status, data)
	}
	me := decode[apitypes.User](t, data)
	if me.LaunchConfig.Enabled || me.LaunchConfig.ProxyMode != "off" {
		t.Fatalf("unexpected default launch config: %+v", me.LaunchConfig)
	}

	cfg := apitypes.LaunchConfig{
		Enabled: true, ProxyMode: "proxy", ProxyID: proxy.ID,
		DisableImages: true, StartURL: "https://ipinfo.io/json",
	}
	status, data = e.do("PUT", "/api/me/launch-config", alice.Token, cfg)
	if status != http.StatusOK {
		t.Fatalf("save launch config: %d %s", status, data)
	}
	me = decode[apitypes.User](t, data)
	if !me.LaunchConfig.Enabled || me.LaunchConfig.ProxyMode != "proxy" || me.LaunchConfig.ProxyID != proxy.ID ||
		!me.LaunchConfig.DisableImages || me.LaunchConfig.StartURL != "https://ipinfo.io/json" {
		t.Fatalf("launch config not saved: %+v", me.LaunchConfig)
	}

	// Validation: unknown mode, bad URL, missing proxy, another tenant's proxy.
	if status, _ := e.do("PUT", "/api/me/launch-config", alice.Token, apitypes.LaunchConfig{ProxyMode: "bogus"}); status != http.StatusBadRequest {
		t.Fatalf("bogus mode should be 400, got %d", status)
	}
	if status, _ := e.do("PUT", "/api/me/launch-config", alice.Token, apitypes.LaunchConfig{
		ProxyMode: "off", StartURL: "ftp://example.com",
	}); status != http.StatusBadRequest {
		t.Fatalf("bad start URL should be 400, got %d", status)
	}
	if status, _ := e.do("PUT", "/api/me/launch-config", alice.Token, apitypes.LaunchConfig{ProxyMode: "proxy"}); status != http.StatusBadRequest {
		t.Fatalf("missing proxy id should be 400, got %d", status)
	}
	if status, _ := e.do("PUT", "/api/me/launch-config", bob.Token, apitypes.LaunchConfig{
		ProxyMode: "proxy", ProxyID: proxy.ID,
	}); status != http.StatusBadRequest {
		t.Fatalf("foreign proxy should be 400, got %d", status)
	}

	// Disabling keeps the selected configuration.
	cfg.Enabled = false
	status, data = e.do("PUT", "/api/me/launch-config", alice.Token, cfg)
	if status != http.StatusOK {
		t.Fatalf("disable launch config: %d %s", status, data)
	}
	me = decode[apitypes.User](t, data)
	if me.LaunchConfig.Enabled || me.LaunchConfig.ProxyMode != "proxy" || me.LaunchConfig.ProxyID != proxy.ID ||
		!me.LaunchConfig.DisableImages || me.LaunchConfig.StartURL != "https://ipinfo.io/json" {
		t.Fatalf("disabling lost config: %+v", me.LaunchConfig)
	}

	// Deleting the global proxy resets forwarding to off.
	if status, data := e.do("DELETE", fmt.Sprintf("/api/proxies/%d", proxy.ID), alice.Token, nil); status != http.StatusNoContent {
		t.Fatalf("delete proxy: %d %s", status, data)
	}
	status, data = e.do("GET", "/api/me", alice.Token, nil)
	if status != http.StatusOK {
		t.Fatalf("me after delete: %d %s", status, data)
	}
	me = decode[apitypes.User](t, data)
	if me.LaunchConfig.ProxyMode != "off" || me.LaunchConfig.ProxyID != 0 {
		t.Fatalf("deleted proxy still referenced: %+v", me.LaunchConfig)
	}
}

func decode[T any](t *testing.T, data []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}
	return v
}

func TestRegisterLoginMeLogout(t *testing.T) {
	e := newTestEnv(t)

	if status, _ := e.do("POST", "/api/auth/register", "", apitypes.Credentials{
		Email: "bad", Password: "12345678",
	}); status != http.StatusBadRequest {
		t.Fatalf("bad email: want 400, got %d", status)
	}
	if status, _ := e.do("POST", "/api/auth/register", "", apitypes.Credentials{
		Email: "a@example.com", Password: "short",
	}); status != http.StatusBadRequest {
		t.Fatalf("short password: want 400, got %d", status)
	}

	alice := e.register("Alice@Example.com", "password123", "Alice Co")
	if alice.Token == "" || alice.User.Email != "alice@example.com" || alice.User.TenantName != "Alice Co" {
		t.Fatalf("unexpected register response: %+v", alice)
	}
	if status, _ := e.do("POST", "/api/auth/register", "", apitypes.Credentials{
		Email: "alice@example.com", Password: "password123",
	}); status != http.StatusConflict {
		t.Fatalf("duplicate email: want 409, got %d", status)
	}

	if status, _ := e.do("POST", "/api/auth/login", "", apitypes.Credentials{
		Email: "alice@example.com", Password: "wrongpass1",
	}); status != http.StatusUnauthorized {
		t.Fatalf("wrong password: want 401, got %d", status)
	}
	status, data := e.do("POST", "/api/auth/login", "", apitypes.Credentials{
		Email: "alice@example.com", Password: "password123",
	})
	if status != http.StatusOK {
		t.Fatalf("login: want 200, got %d: %s", status, data)
	}
	login := decode[apitypes.AuthResponse](t, data)

	if status, _ := e.do("GET", "/api/me", "", nil); status != http.StatusUnauthorized {
		t.Fatalf("me without token: want 401, got %d", status)
	}
	status, data = e.do("GET", "/api/me", login.Token, nil)
	if status != http.StatusOK {
		t.Fatalf("me: want 200, got %d", status)
	}
	if me := decode[apitypes.User](t, data); me.ID != alice.User.ID {
		t.Fatalf("me id %d, want %d", me.ID, alice.User.ID)
	}

	// Settings persist and are only visible to the owner.
	status, data = e.do("PUT", "/api/me/settings", login.Token, apitypes.SettingsRequest{
		YSApiKey: "  key-123  ", YSPath: `C:\YSBrowser\YSBrowser.exe`,
	})
	if status != http.StatusOK {
		t.Fatalf("settings: want 200, got %d: %s", status, data)
	}
	if me := decode[apitypes.User](t, data); me.YSApiKey != "key-123" || me.YSPath != `C:\YSBrowser\YSBrowser.exe` {
		t.Fatalf("settings not saved: %+v", me)
	}

	// Logout invalidates the token.
	if status, _ := e.do("POST", "/api/auth/logout", login.Token, nil); status != http.StatusNoContent {
		t.Fatalf("logout: want 204, got %d", status)
	}
	if status, _ := e.do("GET", "/api/me", login.Token, nil); status != http.StatusUnauthorized {
		t.Fatalf("me after logout: want 401, got %d", status)
	}
	// The first session from register still works.
	if status, _ := e.do("GET", "/api/me", alice.Token, nil); status != http.StatusOK {
		t.Fatalf("register token after other-session logout: want 200, got %d", status)
	}
}

func TestProxyCRUDAndTenantIsolation(t *testing.T) {
	e := newTestEnv(t)
	alice := e.register("alice@example.com", "password123", "")
	bob := e.register("bob@example.com", "password123", "")

	for _, bad := range []apitypes.Proxy{
		{Name: "", Type: "http", Host: "h", Port: 8080},
		{Name: "p", Type: "ftp", Host: "h", Port: 8080},
		{Name: "p", Type: "http", Host: "", Port: 8080},
		{Name: "p", Type: "http", Host: "h", Port: 70000},
	} {
		if status, _ := e.do("POST", "/api/proxies", alice.Token, bad); status != http.StatusBadRequest {
			t.Fatalf("invalid proxy %+v: want 400, got %d", bad, status)
		}
	}

	status, data := e.do("POST", "/api/proxies", alice.Token, apitypes.Proxy{
		Name: "US-1", Type: "HTTP", Host: "us.proxy.test", Port: 8080,
		Username: "u", Password: "p", Remark: "fast",
	})
	if status != http.StatusCreated {
		t.Fatalf("create proxy: want 201, got %d: %s", status, data)
	}
	p := decode[apitypes.Proxy](t, data)
	if p.Type != "http" || p.Name != "US-1" || p.Port != 8080 {
		t.Fatalf("unexpected proxy: %+v", p)
	}

	status, data = e.do("GET", "/api/proxies", alice.Token, nil)
	if status != http.StatusOK {
		t.Fatalf("list proxies: %d", status)
	}
	if list := decode[apitypes.ProxyList](t, data); len(list.Proxies) != 1 || list.Proxies[0].ID != p.ID {
		t.Fatalf("unexpected proxy list: %+v", list)
	}

	// Bob sees nothing of Alice's and cannot update or delete it.
	status, data = e.do("GET", "/api/proxies", bob.Token, nil)
	if status != http.StatusOK || len(decode[apitypes.ProxyList](t, data).Proxies) != 0 {
		t.Fatalf("bob should see no proxies: %d %s", status, data)
	}
	if status, _ := e.do("PUT", "/api/proxies/"+itoa(p.ID), bob.Token, apitypes.Proxy{
		Name: "hack", Type: "http", Host: "x", Port: 1,
	}); status != http.StatusNotFound {
		t.Fatalf("bob update alice proxy: want 404, got %d", status)
	}
	if status, _ := e.do("DELETE", "/api/proxies/"+itoa(p.ID), bob.Token, nil); status != http.StatusNotFound {
		t.Fatalf("bob delete alice proxy: want 404, got %d", status)
	}
	if status, _ := e.do("POST", "/api/environments", bob.Token, apitypes.Environment{
		BrowserID: 1, ProfileID: "x", ProfileName: "x", ProxyID: &p.ID,
	}); status != http.StatusBadRequest {
		t.Fatalf("bob binding alice proxy: want 400, got %d", status)
	}

	status, data = e.do("PUT", "/api/proxies/"+itoa(p.ID), alice.Token, apitypes.Proxy{
		Name: "US-2", Type: "socks5", Host: "us2.proxy.test", Port: 1080,
	})
	if status != http.StatusOK {
		t.Fatalf("update proxy: %d %s", status, data)
	}
	if up := decode[apitypes.Proxy](t, data); up.Name != "US-2" || up.Type != "socks5" {
		t.Fatalf("unexpected update: %+v", up)
	}

	if status, _ := e.do("DELETE", "/api/proxies/"+itoa(p.ID), alice.Token, nil); status != http.StatusNoContent {
		t.Fatalf("delete proxy: want 204, got %d", status)
	}
	status, data = e.do("GET", "/api/proxies", alice.Token, nil)
	if status != http.StatusOK || len(decode[apitypes.ProxyList](t, data).Proxies) != 0 {
		t.Fatalf("proxy still listed: %s", data)
	}
}

func TestEnvironmentUpsertStateAndIsolation(t *testing.T) {
	e := newTestEnv(t)
	alice := e.register("alice@example.com", "password123", "")
	bob := e.register("bob@example.com", "password123", "")

	_, data := e.do("POST", "/api/proxies", alice.Token, apitypes.Proxy{
		Name: "P", Type: "http", Host: "proxy.test", Port: 3128,
	})
	proxy := decode[apitypes.Proxy](t, data)

	env := apitypes.Environment{
		BrowserID: 3240519, ProfileID: "mu7yr32yQ9", ProfileName: "shop-1",
		GroupID: 1059, GroupName: "shop", ProxyID: &proxy.ID,
		BrowserVersion: "139", OSName: 0, OSVersion: 11, Tabs: "https://example.com",
	}
	status, data := e.do("POST", "/api/environments", alice.Token, env)
	if status != http.StatusCreated {
		t.Fatalf("upsert env: want 201, got %d: %s", status, data)
	}
	saved := decode[apitypes.Environment](t, data)
	if saved.ID == 0 || saved.BrowserID != 3240519 || saved.ProxyName != "P" || saved.ProxyID == nil || *saved.ProxyID != proxy.ID {
		t.Fatalf("unexpected env: %+v", saved)
	}

	// Re-syncing the same browserId updates instead of duplicating, and a nil
	// proxy keeps the existing binding.
	env.ProfileName = "shop-renamed"
	env.ProxyID = nil
	env.Status = 0
	status, data = e.do("POST", "/api/environments", alice.Token, env)
	if status != http.StatusCreated {
		t.Fatalf("re-upsert env: %d %s", status, data)
	}
	saved2 := decode[apitypes.Environment](t, data)
	if saved2.ID != saved.ID || saved2.ProfileName != "shop-renamed" || saved2.ProxyName != "P" {
		t.Fatalf("unexpected re-upsert: %+v", saved2)
	}

	status, data = e.do("PUT", "/api/environments/"+itoa(saved.ID), alice.Token, apitypes.EnvironmentStateRequest{
		Status: 1, LastIP: "1.2.3.4",
	})
	if status != http.StatusOK {
		t.Fatalf("update env state: %d %s", status, data)
	}
	if st := decode[apitypes.Environment](t, data); st.Status != 1 || st.LastIP != "1.2.3.4" {
		t.Fatalf("unexpected env state: %+v", st)
	}

	// Invalid payloads.
	for _, bad := range []apitypes.Environment{
		{BrowserID: 0, ProfileID: "x", ProfileName: "x"},
		{BrowserID: 2, ProfileID: "", ProfileName: "x"},
		{BrowserID: 2, ProfileID: "x", ProfileName: ""},
		{BrowserID: 2, ProfileID: "x", ProfileName: "x", OSName: 9},
		{BrowserID: 2, ProfileID: "x", ProfileName: "x", Status: 3},
	} {
		if status, _ := e.do("POST", "/api/environments", alice.Token, bad); status != http.StatusBadRequest {
			t.Fatalf("invalid env %+v: want 400, got %d", bad, status)
		}
	}

	// Bob cannot list, update, or delete Alice's environments.
	status, data = e.do("GET", "/api/environments", bob.Token, nil)
	if status != http.StatusOK || len(decode[apitypes.EnvironmentList](t, data).Environments) != 0 {
		t.Fatalf("bob env list: %d %s", status, data)
	}
	if status, _ := e.do("PUT", "/api/environments/"+itoa(saved.ID), bob.Token, apitypes.EnvironmentStateRequest{Status: 1}); status != http.StatusNotFound {
		t.Fatalf("bob update alice env: want 404, got %d", status)
	}
	if status, _ := e.do("DELETE", "/api/environments/"+itoa(saved.ID), bob.Token, nil); status != http.StatusNotFound {
		t.Fatalf("bob delete alice env: want 404, got %d", status)
	}

	// Deleting the proxy unbinds it from Alice's environment.
	if status, _ := e.do("DELETE", "/api/proxies/"+itoa(proxy.ID), alice.Token, nil); status != http.StatusNoContent {
		t.Fatalf("delete proxy: %d", status)
	}
	status, data = e.do("GET", "/api/environments", alice.Token, nil)
	list := decode[apitypes.EnvironmentList](t, data)
	if status != http.StatusOK || len(list.Environments) != 1 || list.Environments[0].ProxyID != nil {
		t.Fatalf("proxy not unbound: %s", data)
	}

	if status, _ := e.do("DELETE", "/api/environments/"+itoa(saved.ID), alice.Token, nil); status != http.StatusNoContent {
		t.Fatalf("delete env: want 204, got %d", status)
	}
	status, data = e.do("GET", "/api/environments", alice.Token, nil)
	if status != http.StatusOK || len(decode[apitypes.EnvironmentList](t, data).Environments) != 0 {
		t.Fatalf("env still listed: %s", data)
	}
}

func TestUpdateEnvironmentConfig(t *testing.T) {
	e := newTestEnv(t)
	alice := e.register("alice@example.com", "password123", "Alice")
	bob := e.register("bob@example.com", "password123", "Bob")

	_, data := e.do("POST", "/api/proxies", alice.Token, apitypes.Proxy{
		Name: "P1", Type: "http", Host: "p1.test", Port: 8080,
	})
	p1 := decode[apitypes.Proxy](t, data)
	_, data = e.do("POST", "/api/proxies", alice.Token, apitypes.Proxy{
		Name: "P2", Type: "socks5", Host: "p2.test", Port: 1080, Username: "u", Password: "p",
	})
	p2 := decode[apitypes.Proxy](t, data)

	status, data := e.do("POST", "/api/environments", alice.Token, apitypes.Environment{
		Mode: "cli", BrowserID: 1700000000100, ProfileID: "local-edit", ProfileName: "shop-1",
		ProxyID: &p1.ID, ProfileDir: `D:\profiles\shop-1`, FPSeed: "seed-1",
		Timezone: "Asia/Shanghai", Lang: "zh-CN", AcceptLang: "zh-CN,zh", Status: 1, LastIP: "1.1.1.1",
	})
	if status != http.StatusCreated {
		t.Fatalf("create env: %d %s", status, data)
	}
	saved := decode[apitypes.Environment](t, data)

	// Edit user-managed fields; profile dir, status and exit IP stay untouched.
	status, data = e.do("PUT", "/api/environments/"+itoa(saved.ID)+"/config", alice.Token, apitypes.Environment{
		ProfileName: "shop-2", ProxyID: &p2.ID, Tabs: "https://edited.example.com",
		FPSeed: "seed-2", Timezone: "Europe/London", Lang: "en-US", AcceptLang: "en-US,en",
		ExtraArgs: "--window-size=1440,900",
	})
	if status != http.StatusOK {
		t.Fatalf("update env config: %d %s", status, data)
	}
	updated := decode[apitypes.Environment](t, data)
	if updated.ID != saved.ID || updated.ProfileName != "shop-2" || updated.ProxyID == nil || *updated.ProxyID != p2.ID ||
		updated.ProxyName != "P2" || updated.FPSeed != "seed-2" || updated.Timezone != "Europe/London" ||
		updated.Lang != "en-US" || updated.AcceptLang != "en-US,en" || updated.Tabs != "https://edited.example.com" ||
		updated.ExtraArgs != "--window-size=1440,900" || updated.ProfileDir != saved.ProfileDir ||
		updated.BrowserID != saved.BrowserID || updated.ProfileID != saved.ProfileID ||
		updated.Status != 1 || updated.LastIP != "1.1.1.1" {
		t.Fatalf("unexpected updated env: %+v", updated)
	}

	// Invalid payloads: foreign proxy, managed extra arg, empty name.
	if status, _ := e.do("POST", "/api/proxies", bob.Token, apitypes.Proxy{
		Name: "BobP", Type: "http", Host: "bob.test", Port: 8080,
	}); status != http.StatusCreated {
		t.Fatalf("create bob proxy: %d", status)
	}
	_, data = e.do("GET", "/api/proxies", bob.Token, nil)
	bobProxy := decode[apitypes.ProxyList](t, data).Proxies[0]
	for _, bad := range []apitypes.Environment{
		{ProfileName: "x", ProxyID: &bobProxy.ID},
		{ProfileName: "x", ExtraArgs: "--user-data-dir=/evil"},
		{ProfileName: ""},
	} {
		if status, _ := e.do("PUT", "/api/environments/"+itoa(saved.ID)+"/config", alice.Token, bad); status != http.StatusBadRequest {
			t.Fatalf("invalid config %+v: want 400, got %d", bad, status)
		}
	}

	// Bob cannot edit Alice's environment; API-mode rows are not editable here.
	if status, _ := e.do("PUT", "/api/environments/"+itoa(saved.ID)+"/config", bob.Token, apitypes.Environment{ProfileName: "hack"}); status != http.StatusNotFound {
		t.Fatalf("bob edit alice env: want 404, got %d", status)
	}
	status, data = e.do("POST", "/api/environments", alice.Token, apitypes.Environment{
		Mode: "api", BrowserID: 3240519, ProfileID: "remote", ProfileName: "remote-env",
	})
	if status != http.StatusCreated {
		t.Fatalf("create api env: %d %s", status, data)
	}
	apiEnv := decode[apitypes.Environment](t, data)
	if status, _ := e.do("PUT", "/api/environments/"+itoa(apiEnv.ID)+"/config", alice.Token, apitypes.Environment{ProfileName: "x"}); status != http.StatusNotFound {
		t.Fatalf("edit api env: want 404, got %d", status)
	}

	// A nil proxy unbinds; profile dir remains.
	status, data = e.do("PUT", "/api/environments/"+itoa(saved.ID)+"/config", alice.Token, apitypes.Environment{ProfileName: "shop-3"})
	if status != http.StatusOK {
		t.Fatalf("unbind proxy: %d %s", status, data)
	}
	if got := decode[apitypes.Environment](t, data); got.ProxyID != nil || got.ProfileName != "shop-3" || got.ProfileDir != saved.ProfileDir {
		t.Fatalf("unexpected unbind result: %+v", got)
	}
}

func TestCLIEnvironmentAndSettings(t *testing.T) {
	e := newTestEnv(t)
	alice := e.register("alice@example.com", "password123", "Alice")
	bob := e.register("bob@example.com", "password123", "Bob")

	// Settings: CLI mode without API key, custom profiles directory.
	status, data := e.do("PUT", "/api/me/settings", alice.Token, apitypes.SettingsRequest{
		YSMode: "CLI", YSPath: `C:\YSbrowser\YSbrowser.exe`, ProfilesDir: `D:\fg-b\profiles`,
	})
	if status != http.StatusOK {
		t.Fatalf("cli settings: want 200, got %d: %s", status, data)
	}
	me := decode[apitypes.User](t, data)
	if me.YSMode != "cli" || me.YSPath != `C:\YSbrowser\YSbrowser.exe` || me.ProfilesDir != `D:\fg-b\profiles` || me.YSApiKey != "" {
		t.Fatalf("unexpected cli settings: %+v", me)
	}
	if status, _ := e.do("PUT", "/api/me/settings", alice.Token, apitypes.SettingsRequest{YSMode: "bogus"}); status != http.StatusBadRequest {
		t.Fatalf("invalid ysMode: want 400, got %d", status)
	}

	_, data = e.do("POST", "/api/proxies", alice.Token, apitypes.Proxy{
		Name: "US-1", Type: "socks5", Host: "us.proxy.test", Port: 1080, Username: "u", Password: "p",
	})
	proxy := decode[apitypes.Proxy](t, data)

	env := apitypes.Environment{
		Mode: "cli", BrowserID: 1700000000000, ProfileID: "local-abc", ProfileName: "shop-1",
		ProxyID: &proxy.ID, Tabs: "https://example.com", ProfileDir: `D:\fg-b\profiles\shop-1-abc`,
		FPSeed: "seed-1", Timezone: "Asia/Shanghai", Lang: "zh-CN", AcceptLang: "zh-CN,zh",
		ExtraArgs: "--window-size=1280,800",
	}
	status, data = e.do("POST", "/api/environments", alice.Token, env)
	if status != http.StatusCreated {
		t.Fatalf("create cli env: want 201, got %d: %s", status, data)
	}
	saved := decode[apitypes.Environment](t, data)
	if saved.ID == 0 || saved.Mode != "cli" || saved.ProfileDir != env.ProfileDir ||
		saved.FPSeed != "seed-1" || saved.Timezone != "Asia/Shanghai" || saved.Lang != "zh-CN" ||
		saved.AcceptLang != "zh-CN,zh" || saved.ExtraArgs != "--window-size=1280,800" ||
		saved.ProxyName != "US-1" || saved.ProxyID == nil || *saved.ProxyID != proxy.ID {
		t.Fatalf("unexpected cli env: %+v", saved)
	}

	// CLI rows require a profile directory and valid mode.
	for _, bad := range []apitypes.Environment{
		{Mode: "cli", BrowserID: 1700000000001, ProfileID: "local-bad", ProfileName: "x"},
		{Mode: "bogus", BrowserID: 1700000000002, ProfileID: "local-bad", ProfileName: "x", ProfileDir: "D:\\x"},
	} {
		if status, _ := e.do("POST", "/api/environments", alice.Token, bad); status != http.StatusBadRequest {
			t.Fatalf("invalid cli env %+v: want 400, got %d", bad, status)
		}
	}

	// State updates work for CLI rows.
	status, data = e.do("PUT", "/api/environments/"+itoa(saved.ID), alice.Token, apitypes.EnvironmentStateRequest{
		Status: 1, LastIP: "203.0.113.9",
	})
	if status != http.StatusOK {
		t.Fatalf("update cli env state: %d %s", status, data)
	}
	if st := decode[apitypes.Environment](t, data); st.Status != 1 || st.LastIP != "203.0.113.9" || st.FPSeed != "seed-1" {
		t.Fatalf("unexpected cli env state: %+v", st)
	}

	// Tenant isolation: Bob cannot see or delete Alice's CLI profile.
	status, data = e.do("GET", "/api/environments", bob.Token, nil)
	if status != http.StatusOK || len(decode[apitypes.EnvironmentList](t, data).Environments) != 0 {
		t.Fatalf("bob should see no CLI envs: %d %s", status, data)
	}
	if status, _ := e.do("DELETE", "/api/environments/"+itoa(saved.ID), bob.Token, nil); status != http.StatusNotFound {
		t.Fatalf("bob delete alice cli env: want 404, got %d", status)
	}

	if status, _ := e.do("DELETE", "/api/environments/"+itoa(saved.ID), alice.Token, nil); status != http.StatusNoContent {
		t.Fatalf("delete cli env: want 204, got %d", status)
	}
	status, data = e.do("GET", "/api/environments", alice.Token, nil)
	if status != http.StatusOK || len(decode[apitypes.EnvironmentList](t, data).Environments) != 0 {
		t.Fatalf("cli env still listed: %s", data)
	}
}

func TestGroupCRUDAndEnvironmentBinding(t *testing.T) {
	e := newTestEnv(t)
	alice := e.register("alice@example.com", "password123", "Alice")
	bob := e.register("bob@example.com", "password123", "Bob")

	// Validation.
	if status, _ := e.do("POST", "/api/groups", alice.Token, apitypes.Group{Name: "  ", Sort: 0}); status != http.StatusBadRequest {
		t.Fatalf("blank group name: want 400, got %d", status)
	}
	if status, _ := e.do("POST", "/api/groups", alice.Token, apitypes.Group{Name: "x", Sort: 1000000}); status != http.StatusBadRequest {
		t.Fatalf("out-of-range sort: want 400, got %d", status)
	}

	status, data := e.do("POST", "/api/groups", alice.Token, apitypes.Group{Name: "店铺A", Sort: 2})
	if status != http.StatusCreated {
		t.Fatalf("create group: %d %s", status, data)
	}
	ga := decode[apitypes.Group](t, data)
	status, data = e.do("POST", "/api/groups", alice.Token, apitypes.Group{Name: "店铺B", Sort: 1})
	if status != http.StatusCreated {
		t.Fatalf("create group B: %d %s", status, data)
	}
	gb := decode[apitypes.Group](t, data)

	// List is sorted by sort asc, then id asc.
	status, data = e.do("GET", "/api/groups", alice.Token, nil)
	list := decode[apitypes.GroupList](t, data)
	if status != http.StatusOK || len(list.Groups) != 2 || list.Groups[0].ID != gb.ID || list.Groups[1].ID != ga.ID {
		t.Fatalf("unexpected group order: %d %s", status, data)
	}

	// Tenant isolation: Bob cannot list, update or delete Alice's groups.
	status, data = e.do("GET", "/api/groups", bob.Token, nil)
	if status != http.StatusOK || len(decode[apitypes.GroupList](t, data).Groups) != 0 {
		t.Fatalf("bob group list: %d %s", status, data)
	}
	if status, _ := e.do("PUT", "/api/groups/"+itoa(ga.ID), bob.Token, apitypes.Group{Name: "hack", Sort: 0}); status != http.StatusNotFound {
		t.Fatalf("bob update alice group: want 404, got %d", status)
	}
	if status, _ := e.do("DELETE", "/api/groups/"+itoa(ga.ID), bob.Token, nil); status != http.StatusNotFound {
		t.Fatalf("bob delete alice group: want 404, got %d", status)
	}

	// CLI environments can bind a tenant group; the server stores the group name.
	env := apitypes.Environment{
		Mode: "cli", BrowserID: 1700000000100, ProfileID: "local-g1", ProfileName: "group-env",
		GroupID: ga.ID, GroupName: "spoofed", ProfileDir: `D:\profiles\group-env`,
	}
	status, data = e.do("POST", "/api/environments", alice.Token, env)
	if status != http.StatusCreated {
		t.Fatalf("create grouped env: %d %s", status, data)
	}
	saved := decode[apitypes.Environment](t, data)
	if saved.GroupID != ga.ID || saved.GroupName != "店铺A" {
		t.Fatalf("group not bound correctly: %+v", saved)
	}
	env.BrowserID = 1700000000101
	env.ProfileID = "local-g2"
	env.ProfileName = "bad-group"
	env.GroupID = 99999
	if status, _ := e.do("POST", "/api/environments", alice.Token, env); status != http.StatusBadRequest {
		t.Fatalf("missing group binding: want 400, got %d", status)
	}

	status, data = e.do("GET", "/api/groups", alice.Token, nil)
	list = decode[apitypes.GroupList](t, data)
	if status != http.StatusOK || len(list.Groups) != 2 || list.Groups[1].WindowCount != 1 || list.Groups[0].WindowCount != 0 {
		t.Fatalf("group window count mismatch: %d %s", status, data)
	}

	// Renaming a group updates its environments and re-sorts the list.
	status, data = e.do("PUT", "/api/groups/"+itoa(ga.ID), alice.Token, apitypes.Group{Name: "店铺A-改", Sort: 0})
	if status != http.StatusOK {
		t.Fatalf("update group: %d %s", status, data)
	}
	if ug := decode[apitypes.Group](t, data); ug.Name != "店铺A-改" || ug.Sort != 0 || ug.WindowCount != 1 {
		t.Fatalf("unexpected updated group: %+v", ug)
	}
	_, data = e.do("GET", "/api/environments", alice.Token, nil)
	envs := decode[apitypes.EnvironmentList](t, data).Environments
	if len(envs) != 1 || envs[0].GroupName != "店铺A-改" || envs[0].GroupID != ga.ID {
		t.Fatalf("env group name not synced: %+v", envs)
	}

	// Config update can move the environment to another group or ungroup it.
	status, data = e.do("PUT", "/api/environments/"+itoa(saved.ID)+"/config", alice.Token, apitypes.Environment{
		ProfileName: "group-env", GroupID: gb.ID,
	})
	if status != http.StatusOK {
		t.Fatalf("move env group: %d %s", status, data)
	}
	if up := decode[apitypes.Environment](t, data); up.GroupID != gb.ID || up.GroupName != "店铺B" {
		t.Fatalf("env group not moved: %+v", up)
	}
	if status, _ := e.do("PUT", "/api/environments/"+itoa(saved.ID)+"/config", alice.Token, apitypes.Environment{
		ProfileName: "group-env", GroupID: 99999,
	}); status != http.StatusBadRequest {
		t.Fatalf("invalid group on config update: want 400, got %d", status)
	}

	// Deleting a group ungroups its environments.
	if status, _ := e.do("DELETE", "/api/groups/"+itoa(gb.ID), alice.Token, nil); status != http.StatusNoContent {
		t.Fatalf("delete group: want 204, got %d", status)
	}
	_, data = e.do("GET", "/api/environments", alice.Token, nil)
	envs = decode[apitypes.EnvironmentList](t, data).Environments
	if len(envs) != 1 || envs[0].GroupID != 0 || envs[0].GroupName != "" {
		t.Fatalf("env not ungrouped after group delete: %+v", envs)
	}
	if status, _ := e.do("DELETE", "/api/groups/"+itoa(gb.ID), alice.Token, nil); status != http.StatusNotFound {
		t.Fatalf("delete missing group: want 404, got %d", status)
	}
}

func itoa(n int64) string {
	return jsonNumber(n)
}

func jsonNumber(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
