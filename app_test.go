package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"fg-b/internal/api"
	"fg-b/internal/apitypes"
	"fg-b/internal/store"
	"fg-b/internal/ys"
)

// mockYS is a stateful fake of the YSBrowser local API for end-to-end tests.
type mockYS struct {
	mu       sync.Mutex
	envs     []ys.Environment
	addReqs  []ys.AddEnvironmentRequest
	deleted  []string
	opened   []int64
	closed   []int64
	proxyHit bool
}

func (m *mockYS) handler(t *testing.T) http.HandlerFunc {
	t.Helper()
	writeEnvelope := func(w http.ResponseWriter, data any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data, "message": "操作成功"})
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "ys-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"success":false,"message":"unauthorized"}`))
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		switch {
		case r.URL.Path == "/api/status":
			writeEnvelope(w, ys.Status{Version: "1.8.6", ProxyType: "glider", RunningBrowsers: 0})
		case r.URL.Path == "/api/environments/list":
			writeEnvelope(w, map[string]any{"total": len(m.envs), "rows": m.envs})
		case r.URL.Path == "/api/groups/list":
			writeEnvelope(w, map[string]any{"total": 1, "rows": []ys.Group{{GroupID: 1059, GroupName: "shop", BrowserNum: len(m.envs)}}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/environments/add":
			var reqs []ys.AddEnvironmentRequest
			if err := json.NewDecoder(r.Body).Decode(&reqs); err != nil {
				t.Errorf("decode add: %v", err)
			}
			m.addReqs = append(m.addReqs, reqs...)
			for _, req := range reqs {
				m.envs = append(m.envs, ys.Environment{
					BrowserID:      4000000 + int64(len(m.envs)),
					ProfileName:    "new-env",
					ProfileID:      "gen-profile-id",
					GroupID:        req.GroupID,
					GroupName:      "shop",
					Tabs:           req.Tabs,
					BrowserType:    1,
					BrowserVersion: ys.FlexString(strings.TrimPrefix(req.Browsers, "chrome_")),
					OSName:         0,
					OSVersion:      11,
					ProxyConfig:    req.ProxyConfig,
				})
			}
			writeEnvelope(w, nil)
		case r.Method == http.MethodPost && r.URL.Path == "/api/browser/open":
			var req ys.OpenRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode open: %v", err)
			}
			m.opened = append(m.opened, req.BrowserID)
			for i := range m.envs {
				if m.envs[i].BrowserID == req.BrowserID {
					m.envs[i].Status = 1
				}
			}
			_, _ = w.Write([]byte(`{"success":true,"message":"浏览器启动成功","ipInfo":{"ip":"86.133.133.88","timezone":"Europe/London","country_code":"GB","region":"England","city":"London"}}`))
		case strings.HasPrefix(r.URL.Path, "/api/browser/close/"):
			var id int64
			for _, c := range strings.Split(r.URL.Path, "/") {
				var n int64
				if _, err := fmt.Sscanf(c, "%d", &n); err == nil {
					id = n
				}
			}
			m.closed = append(m.closed, id)
			for i := range m.envs {
				if m.envs[i].BrowserID == id {
					m.envs[i].Status = 0
				}
			}
			_, _ = w.Write([]byte(`{"success":true,"message":"浏览器已关闭"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/environments/del":
			var req struct {
				BrowserIDs []string `json:"browserIds"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			m.deleted = append(m.deleted, req.BrowserIDs...)
			out := m.envs[:0]
			for _, e := range m.envs {
				if !slices.Contains(req.BrowserIDs, itoa64(e.BrowserID)) {
					out = append(out, e)
				}
			}
			m.envs = out
			writeEnvelope(w, nil)
		case r.URL.Path == "/api/proxies/test":
			m.proxyHit = true
			_, _ = w.Write([]byte(`{"success":true,"ip":"149.40.62.17","ipInfo":{"ip":"149.40.62.17","country_code":"US","city":"Seattle"},"proxyUrl":"http://u:p@us.proxy.test:8080"}`))
		default:
			t.Errorf("unexpected YS request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func itoa64(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func newTestApp() *App {
	a := NewApp()
	a.needRestore = false
	return a
}

func drain(tt *ui.Tester, cond func() bool) bool {
	for range 20 {
		tt.Frame()
		if cond() {
			return true
		}
	}
	return false
}

func TestAuthViewValidationAndModeSwitch(t *testing.T) {
	a := newTestApp()
	a.SetExec(func(f func()) { f() })
	tt := ui.NewTester(a.view, 1000, 780)
	defer tt.Close()

	if !tt.HasText("FG-B 指纹浏览器管理") || !tt.HasText("登录") {
		t.Fatalf("auth view not shown: %v", tt.Texts())
	}

	// Invalid server URL blocks the request before any network call.
	a.serverURL.Set("ftp://bad")
	a.email.Set("alice@example.com")
	a.password.Set("password123")
	if err := tt.Click("登录"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("服务器地址需以 http:// 或 https:// 开头") {
		t.Fatalf("missing URL validation error: %v", tt.Texts())
	}

	// Short password is rejected locally.
	a.serverURL.Set("http://127.0.0.1:8080")
	a.password.Set("short")
	tt.Click("登录")
	tt.Frame()
	if !tt.HasText("密码至少 8 位") {
		t.Fatalf("missing password validation error: %v", tt.Texts())
	}

	// Switching to register mode shows the tenant field and changes the button.
	if err := tt.Click("没有账号？注册"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("租户名称（可选）") || !tt.HasText("注册并登录") {
		t.Fatalf("register mode not shown: %v", tt.Texts())
	}
	if err := tt.Click("已有账号？去登录"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("登录") {
		t.Fatalf("login mode not restored: %v", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

func TestMainViewRendersEnvironmentsProxiesSettings(t *testing.T) {
	a := newTestApp()
	u := apitypes.User{ID: 1, Email: "alice@example.com", TenantName: "Alice Co"}
	a.user.Set(&u)
	a.loggedIn.Set(true)
	a.ysOnline.Set(true)
	a.ysMessage.Set("YSBrowser 1.8.6 已连接 · 运行中 0")
	pid := int64(7)
	a.proxies.Set([]apitypes.Proxy{{ID: 7, Name: "US-1", Type: "http", Host: "us.proxy.test", Port: 8080, Username: "u"}})
	a.envs.Set([]envRow{
		{RecordID: 1, BrowserID: 3240519, ProfileID: "mu7yr32yQ9", ProfileName: "shop-us-01", GroupID: 1059, GroupName: "shop",
			BrowserVersion: "139", OSName: 0, OSVersion: 11, ProxyID: &pid, ProxyName: "US-1", Status: 1, LastIP: "1.2.3.4"},
		{RecordID: 2, BrowserID: 3240520, ProfileID: "abc", ProfileName: "shop-eu-02", GroupID: 1059, GroupName: "shop",
			BrowserVersion: "139", OSName: 1, OSVersion: 15, Status: 0},
	})
	tt := ui.NewTester(a.view, 1120, 780)
	defer tt.Close()
	a.tab.Set(0)
	tt.Frame()

	for _, want := range []string{"shop-us-01", "shop-eu-02", "运行中", "未启动", "关闭", "启动", "最近出口 IP：1.2.3.4", "代理：US-1", "代理：未绑定"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in environment view: %v", want, tt.Texts())
		}
	}

	// Proxy tab.
	a.tab.Set(1)
	tt.Frame()
	for _, want := range []string{"US-1", "us.proxy.test:8080", "测试", "删除", "共 1 个代理"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in proxy view: %v", want, tt.Texts())
		}
	}

	// Delete confirmation dialog opens and cancels without deleting.
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("确认删除") || !tt.HasText("将删除代理「US-1」") {
		t.Fatalf("delete dialog not shown: %v", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("将删除代理「US-1」") {
		t.Fatalf("delete dialog did not close")
	}

	// Settings tab.
	a.tab.Set(2)
	tt.Frame()
	for _, want := range []string{"YSBrowser 设置", "保存并刷新", "命令行模式（魔改 YSbrowser）", "YSbrowser 执行文件路径", "当前服务器：http://127.0.0.1:8080", "租户：Alice Co · 邮箱：alice@example.com"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in settings view: %v", want, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

func TestEnvGroupFilter(t *testing.T) {
	a := newTestApp()
	u := apitypes.User{ID: 1, Email: "alice@example.com", TenantName: "Alice Co"}
	a.user.Set(&u)
	a.loggedIn.Set(true)
	a.ysOnline.Set(true)
	a.appGroups.Set([]apitypes.Group{
		{ID: 1, Name: "店铺A", Sort: 1},
		{ID: 2, Name: "店铺B", Sort: 2},
		{ID: 3, Name: "空分组", Sort: 3},
	})
	rows := []envRow{
		{RecordID: 1, BrowserID: 101, ProfileID: "p-a1", ProfileName: "env-a1", GroupID: 1, GroupName: "店铺A", Status: 1},
		{RecordID: 2, BrowserID: 102, ProfileID: "p-a2", ProfileName: "env-a2", GroupID: 1, GroupName: "店铺A", Status: 0},
		{RecordID: 3, BrowserID: 103, ProfileID: "p-b1", ProfileName: "env-b1", GroupID: 2, GroupName: "店铺B", Status: 1},
		{RecordID: 4, BrowserID: 104, ProfileID: "p-none", ProfileName: "env-none", GroupID: 0, GroupName: "", Status: 0},
	}
	a.applyEnvs(rows)
	tt := ui.NewTester(a.view, 1120, 780)
	defer tt.Close()
	a.tab.Set(0)
	tt.Frame()

	visible := func() []string {
		out := make([]string, 0, len(a.visibleEnvs.Peek()))
		for _, r := range a.visibleEnvs.Peek() {
			out = append(out, r.ProfileName)
		}
		return out
	}
	if got := a.envGroupFilterOpts.Peek(); !slices.Equal(got, []string{"all", "ungrouped", "group:1", "group:2", "group:3"}) {
		t.Fatalf("group filter options = %v", got)
	}
	if !tt.HasText("全部分组") || !tt.HasText("共 4 个环境") {
		t.Fatalf("initial group filter view missing: %v", tt.Texts())
	}

	// Pick a group from the drop-down beside the search box.
	if err := tt.Click("按分组筛选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"未分组", "店铺A", "店铺B", "空分组"} {
		if !tt.HasText(want) {
			t.Fatalf("group filter popup missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("店铺A"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.envGroupFilter.Peek() != "group:1" {
		t.Fatalf("group filter = %q, want group:1", a.envGroupFilter.Peek())
	}
	if got := visible(); !slices.Equal(got, []string{"env-a1", "env-a2"}) {
		t.Fatalf("visible envs for 店铺A = %v", got)
	}
	if !tt.HasText("共 2 个环境") || tt.HasText("env-b1") || tt.HasText("env-none") {
		t.Fatalf("group filter did not narrow the table: %v", tt.Texts())
	}

	// Search and status tabs combine with the group filter.
	a.envQuery.Set("a2")
	tt.Frame()
	if got := visible(); !slices.Equal(got, []string{"env-a2"}) || !tt.HasText("共 1 个环境") {
		t.Fatalf("group + search filter = %v", got)
	}
	a.envQuery.Set("")
	a.envFilter.Set("stopped")
	tt.Frame()
	if got := visible(); !slices.Equal(got, []string{"env-a2"}) || !tt.HasText("共 1 个环境") {
		t.Fatalf("group + status filter = %v", got)
	}
	a.envFilter.Set("all")
	tt.Frame()

	// Ungrouped environments have their own choice.
	if err := tt.Click("按分组筛选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("未分组"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.envGroupFilter.Peek() != "ungrouped" {
		t.Fatalf("group filter = %q, want ungrouped", a.envGroupFilter.Peek())
	}
	if got := visible(); !slices.Equal(got, []string{"env-none"}) || !tt.HasText("共 1 个环境") {
		t.Fatalf("ungrouped filter = %v", got)
	}

	// An empty group shows the filtered empty state.
	if err := tt.Click("按分组筛选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("空分组"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(visible()) != 0 || !tt.HasText("共 0 个环境") || !tt.HasText("当前筛选条件下没有环境") {
		t.Fatalf("empty group filter state wrong: visible=%v texts=%v", visible(), tt.Texts())
	}

	// Renaming the selected group keeps the filter and updates its label.
	if err := tt.Click("按分组筛选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("店铺A"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.appGroups.Set([]apitypes.Group{
		{ID: 1, Name: "店铺A-改", Sort: 1},
		{ID: 2, Name: "店铺B", Sort: 2},
		{ID: 3, Name: "空分组", Sort: 3},
	})
	tt.Frame()
	if a.envGroupFilter.Peek() != "group:1" || !tt.HasText("店铺A-改") || len(visible()) != 2 {
		t.Fatalf("rename did not keep filter: sel=%q visible=%v texts=%v", a.envGroupFilter.Peek(), visible(), tt.Texts())
	}

	// Deleting the selected group falls back to all groups.
	moved := []envRow{
		{RecordID: 1, BrowserID: 101, ProfileID: "p-a1", ProfileName: "env-a1", Status: 1},
		{RecordID: 2, BrowserID: 102, ProfileID: "p-a2", ProfileName: "env-a2", Status: 0},
		rows[2], rows[3],
	}
	a.appGroups.Set([]apitypes.Group{{ID: 2, Name: "店铺B", Sort: 2}, {ID: 3, Name: "空分组", Sort: 3}})
	a.applyEnvs(moved)
	tt.Frame()
	if a.envGroupFilter.Peek() != envGroupFilterAll || len(visible()) != 4 || !tt.HasText("共 4 个环境") {
		t.Fatalf("deleted group filter not reset: sel=%q visible=%v", a.envGroupFilter.Peek(), visible())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

func TestDialogsValidateForms(t *testing.T) {
	a := newTestApp()
	a.SetExec(func(f func()) { f() })
	a.modeIndex.Set(1) // API-mode dialog: groups/version/OS
	u := apitypes.User{ID: 1, Email: "alice@example.com", TenantName: "Alice"}
	a.user.Set(&u)
	a.loggedIn.Set(true)
	a.tab.Set(0)
	tt := ui.NewTester(a.view, 1120, 780)
	defer tt.Close()

	// New environment dialog without groups or proxies shows hints and
	// validates locally.
	if err := tt.Click("创建窗口"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("创建窗口") || !tt.HasText("需先在 YSBrowser 中创建分组") || !tt.HasText("请先在「代理」页添加代理") {
		t.Fatalf("env dialog not shown correctly: %v", tt.Texts())
	}
	if err := tt.Click("创建"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("请填写配置名称") {
		t.Fatalf("missing name validation: %v", tt.Texts())
	}
	a.envName.Set("shop-1")
	tt.Frame()
	if err := tt.Click("创建"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("请选择分组") {
		t.Fatalf("missing group validation: %v", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Proxy dialog validates port locally.
	a.tab.Set(1)
	tt.Frame()
	if err := tt.Click("添加代理"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.pName.Set("US-1")
	a.pHost.Set("us.proxy.test")
	a.pPort.Set("not-a-port")
	tt.Frame()
	if err := tt.Click("确定"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("端口需为 1-65535 的整数") {
		t.Fatalf("missing port validation: %v", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

func TestValidateProxyForm(t *testing.T) {
	p, err := validateProxyForm("US-1", "http", "us.proxy.test", "8080", "u", "p", "note")
	if err != nil {
		t.Fatal(err)
	}
	if p.Port != 8080 || p.Host != "us.proxy.test" || p.Type != "http" {
		t.Fatalf("unexpected proxy: %+v", p)
	}
	bad := [][2]string{{"", "8080"}, {"n", "0"}, {"n", "65536"}, {"n", "abc"}, {"n", "8080"}}
	// last case fails on empty host
	for i, c := range bad {
		name, port := c[0], c[1]
		host := "h"
		if i == len(bad)-1 {
			host = ""
		}
		if _, err := validateProxyForm(name, "http", host, port, "", "", ""); err == nil {
			t.Fatalf("case %d should fail", i)
		}
	}
	if _, err := validateProxyForm("n", "ftp", "h", "8080", "", "", ""); err == nil {
		t.Fatalf("ftp should fail")
	}
}

func TestParseProxyLink(t *testing.T) {
	cases := []struct {
		raw                   string
		typ, host, port, u, p string
		ok                    bool
	}{
		{"socks5://4tgulp3dms491f5:idzlar@66.93.84.147:7778", "socks5", "66.93.84.147", "7778", "4tgulp3dms491f5", "idzlar", true},
		{"http://user:p%40ss@proxy.test:8080", "http", "proxy.test", "8080", "user", "p@ss", true},
		{"https://u:p@127.0.0.1:443", "http", "127.0.0.1", "443", "u", "p", true},
		{"socks5://host.test:1080:user:pass", "socks5", "host.test", "1080", "user", "pass", true},
		{"http://host.test:8080", "http", "host.test", "8080", "", "", true},
		{"user:pass@host.test:3128", "", "host.test", "3128", "user", "pass", true},
		{"host.test:3128:u:p", "", "host.test", "3128", "u", "p", true},
		{"socks5://u:p@[2001:db8::1]:1080", "socks5", "2001:db8::1", "1080", "u", "p", true},
		{"", "", "", "", "", "", false},
		{"socks5://u:p@host:notaport", "", "", "", "", "", false},
		{"ftp://u:p@host:21", "", "", "", "", "", false},
		{"socks5://u:p@host", "", "", "", "", "", false},
	}
	for _, c := range cases {
		typ, host, port, u, p, ok := parseProxyLink(c.raw)
		if ok != c.ok || typ != c.typ || host != c.host || port != c.port || u != c.u || p != c.p {
			t.Errorf("parseProxyLink(%q) = %q %q %q %q %q %v, want %q %q %q %q %q %v",
				c.raw, typ, host, port, u, p, ok, c.typ, c.host, c.port, c.u, c.p, c.ok)
		}
	}
}

func TestAddProxyLinkAutoFill(t *testing.T) {
	a := newTestApp()
	a.SetExec(func(f func()) { f() })
	u := apitypes.User{ID: 1, Email: "alice@example.com", TenantName: "Alice Co", YSMode: "cli"}
	a.user.Set(&u)
	a.loggedIn.Set(true)
	tt := ui.NewTester(a.view, 1120, 1000)
	defer tt.Close()
	a.tab.Set(1)
	tt.Frame()
	if err := tt.Click("添加代理"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("代理链接（粘贴自动解析）"); err != nil {
		t.Fatal(err)
	}
	tt.Type("socks5://4tgulp3dms491f5:idzlar@66.93.84.147:7778")
	if a.pType.Peek() != "socks5" || a.pHost.Peek() != "66.93.84.147" || a.pPort.Peek() != "7778" ||
		a.pUser.Peek() != "4tgulp3dms491f5" || a.pPass.Peek() != "idzlar" {
		t.Fatalf("link not parsed into fields: type=%q host=%q port=%q user=%q pass=%q",
			a.pType.Peek(), a.pHost.Peek(), a.pPort.Peek(), a.pUser.Peek(), a.pPass.Peek())
	}
	p, err := validateProxyForm("x", a.pType.Peek(), a.pHost.Peek(), a.pPort.Peek(), a.pUser.Peek(), a.pPass.Peek(), "")
	if err != nil {
		t.Fatalf("filled fields invalid: %v", err)
	}
	if p.Host != "66.93.84.147" || p.Port != 7778 || p.Username != "4tgulp3dms491f5" || p.Password != "idzlar" {
		t.Fatalf("unexpected parsed proxy: %+v", p)
	}
}

func TestProxyMultiSelectBatchTestStatus(t *testing.T) {
	a := newTestApp()
	a.SetExec(func(f func()) { f() })
	u := apitypes.User{ID: 1, Email: "alice@example.com", TenantName: "Alice Co", YSMode: "cli"}
	a.user.Set(&u)
	a.loggedIn.Set(true)
	proxies := []apitypes.Proxy{
		{ID: 11, Name: "Good", Type: "http", Host: "good.test", Port: 8080},
		{ID: 12, Name: "Bad", Type: "http", Host: "bad.test", Port: 8080},
		{ID: 13, Name: "Other", Type: "socks5", Host: "other.test", Port: 1080},
	}
	a.applyProxies(proxies)
	var tested []string
	var mu sync.Mutex
	a.lookupExit = func(ctx context.Context, p apitypes.Proxy) (proxyExitInfo, error) {
		mu.Lock()
		tested = append(tested, p.Name)
		mu.Unlock()
		if p.Host == "bad.test" {
			return proxyExitInfo{}, errors.New("connection refused")
		}
		return proxyExitInfo{IP: "203.0.113.9", Location: "Seattle, US"}, nil
	}

	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	a.tab.Set(1)
	tt.Frame()
	if !tt.HasText("Good") || !tt.HasText("Bad") || !tt.HasText("Other") {
		t.Fatalf("proxies not listed: %v", tt.Texts())
	}

	// Pick two proxies via their row checkboxes.
	if err := tt.Click("选择代理 Good"); err != nil {
		t.Fatalf("select Good: %v", err)
	}
	tt.Frame()
	if err := tt.Click("选择代理 Bad"); err != nil {
		t.Fatalf("select Bad: %v", err)
	}
	tt.Frame()
	if a.selectedProxyCount() != 2 {
		t.Fatalf("selected count = %d, want 2", a.selectedProxyCount())
	}
	if !tt.HasText("已选择 2 个代理") || !tt.HasText("测试选中") {
		t.Fatalf("selection bar missing: %v", tt.Texts())
	}

	if err := tt.Click("测试选中"); err != nil {
		t.Fatalf("click batch test: %v", err)
	}
	if !drain(tt, func() bool {
		return a.proxyTestStateSignal(11).Peek().Status == testStateOK &&
			a.proxyTestStateSignal(12).Peek().Status == testStateFail
	}) {
		t.Fatalf("batch results not applied: good=%+v bad=%+v",
			a.proxyTestStateSignal(11).Peek(), a.proxyTestStateSignal(12).Peek())
	}
	if a.proxyTestStateSignal(13).Peek().Status != "" {
		t.Fatalf("unselected proxy should not be tested: %+v", a.proxyTestStateSignal(13).Peek())
	}
	mu.Lock()
	if len(tested) != 2 || !slices.Contains(tested, "Good") || !slices.Contains(tested, "Bad") {
		t.Fatalf("tested = %v, want Good and Bad", tested)
	}
	mu.Unlock()
	if !drain(tt, func() bool {
		return tt.HasText("● 成功 · 203.0.113.9, Seattle, US") && tt.HasText("● 失败 · connection refused")
	}) {
		t.Fatalf("row status texts missing: %v", tt.Texts())
	}
	if st := a.proxyTestStateSignal(11).Peek(); proxyStatusColor(st) != colSuccess {
		t.Fatalf("success status should be green")
	}
	if st := a.proxyTestStateSignal(12).Peek(); proxyStatusColor(st) != colDanger {
		t.Fatalf("failure status should be red")
	}

	// Clear selection, then header select-all picks every visible proxy.
	if err := tt.Click("取消选择"); err != nil {
		t.Fatalf("clear selection: %v", err)
	}
	tt.Frame()
	if a.selectedProxyCount() != 0 || tt.HasText("测试选中") {
		t.Fatalf("selection not cleared")
	}
	if err := tt.Click("全选"); err != nil {
		t.Fatalf("select all: %v", err)
	}
	tt.Frame()
	if a.selectedProxyCount() != 3 {
		t.Fatalf("select all count = %d, want 3", a.selectedProxyCount())
	}

	// The single-row test writes the same row status.
	if err := tt.Click("取消选择"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.proxyTestStateSignal(11).Set(proxyTestState{})
	tt.Frame()
	if err := tt.Click("测试"); err != nil {
		t.Fatalf("row test: %v", err)
	}
	if !drain(tt, func() bool { return a.proxyTestStateSignal(11).Peek().Status == testStateOK }) {
		t.Fatal("row test result not applied")
	}
}

func TestProxyBatchTestUsesGlobalForwarding(t *testing.T) {
	a := newTestApp()
	a.SetExec(func(f func()) { f() })
	u := apitypes.User{ID: 1, Email: "alice@example.com", TenantName: "Alice Co", YSMode: "cli"}
	a.user.Set(&u)
	a.loggedIn.Set(true)
	inner := apitypes.Proxy{ID: 21, Name: "Inner", Type: "socks5", Host: "inner.test", Port: 1080}
	outer := apitypes.Proxy{ID: 22, Name: "Outer", Type: "http", Host: "outer.test", Port: 8080}
	a.applyProxies([]apitypes.Proxy{inner, outer})
	a.applyLaunchConfig(apitypes.LaunchConfig{Enabled: true, ProxyMode: "proxy", ProxyID: outer.ID})

	var chainCalled bool
	var gotInner, gotOuter string
	a.lookupChain = func(ctx context.Context, in, out *apitypes.Proxy) (proxyExitInfo, error) {
		chainCalled = true
		gotInner, gotOuter = in.Host, out.Host
		return proxyExitInfo{IP: "198.51.100.1"}, nil
	}
	a.lookupExit = func(ctx context.Context, p apitypes.Proxy) (proxyExitInfo, error) {
		t.Fatalf("single lookup should not run when global forwarding is enabled")
		return proxyExitInfo{}, nil
	}
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	a.tab.Set(1)
	tt.Frame()
	if err := tt.Click("选择代理 Inner"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("测试选中"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool { return a.proxyTestStateSignal(inner.ID).Peek().Status == testStateOK }) {
		t.Fatal("chained batch test did not finish")
	}
	if !chainCalled || gotInner != "inner.test" || gotOuter != "outer.test" {
		t.Fatalf("lookupChain called=%v inner=%q outer=%q", chainCalled, gotInner, gotOuter)
	}
}

func TestProxyConfigAndLabelHelpers(t *testing.T) {
	p := apitypes.Proxy{ID: 3, Name: "P", Type: "socks5", Host: "h", Port: 1080, Username: "u", Password: "p"}
	pc := proxyConfigFor(p)
	if pc.ProxyMode != "batch" || pc.ProxyType != "socks5" || pc.Port != 1080 {
		t.Fatalf("unexpected proxy config: %+v", pc)
	}
	raw := pc.String()
	parsed, err := ys.ParseProxyConfig(raw)
	if err != nil || parsed.Host != "h" || parsed.Username != "u" {
		t.Fatalf("parse proxy config: %+v %v", parsed, err)
	}
	id := matchProxy([]apitypes.Proxy{p}, raw)
	if id == nil || *id != 3 {
		t.Fatalf("matchProxy failed: %v", id)
	}
	if id := matchProxy([]apitypes.Proxy{p}, `{"host":"other","port":1,"proxyType":"http"}`); id != nil {
		t.Fatalf("matchProxy should not match: %v", *id)
	}
	if osLabel(0, 11) != "Windows 11" || osLabel(1, 15) != "Android 15" || osLabel(2, 0) != "macOS" {
		t.Fatalf("osLabel: %q %q %q", osLabel(0, 11), osLabel(1, 15), osLabel(2, 0))
	}
}

// TestFullUILoginAndProxyFlow runs the desktop UI against a real fg-b HTTP
// server (in-process) with synchronous action execution.
func TestFullUILoginAndProxyFlow(t *testing.T) {
	sessionDirOverride = t.TempDir()
	t.Cleanup(func() { sessionDirOverride = "" })

	st, err := store.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(api.New(st))
	t.Cleanup(func() {
		srv.Close()
		st.Close()
	})

	a := NewApp()
	a.needRestore = false
	a.SetExec(func(f func()) { f() })
	a.serverURL.Set(srv.URL)
	tt := ui.NewTester(a.view, 1120, 780)
	defer tt.Close()

	// Register through the UI.
	if err := tt.Click("没有账号？注册"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.tenantName.Set("测试租户")
	a.email.Set("alice@example.com")
	a.password.Set("password123")
	tt.Frame()
	if err := tt.Click("注册并登录"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool { return a.loggedIn.Peek() && !a.busy.Peek() }) {
		t.Fatalf("login did not finish; authError=%q", a.authError.Peek())
	}
	if !tt.HasText("测试租户 · alice@example.com") {
		t.Fatalf("main view not shown after login: %v", tt.Texts())
	}
	if u := a.user.Peek(); u == nil || u.Email != "alice@example.com" {
		t.Fatalf("user not set: %+v", u)
	}
	// No YS API key yet: offline hint is shown, not a failure.
	if !a.ysOnline.Peek() || a.ysMessage.Peek() == "" {
		// ysOnline stays false when key is missing
	}
	if a.ysOnline.Peek() {
		t.Fatalf("ysOnline should be false without API key")
	}
	if !tt.HasText("未配置 YSbrowser 可执行文件路径，请到「设置」填写") {
		t.Fatalf("missing offline hint: %v", tt.Texts())
	}
	// Session persisted.
	if sf, err := loadSession(); err != nil || sf.Token == "" || sf.ServerURL != srv.URL {
		t.Fatalf("session not saved: %+v err=%v", sf, err)
	}

	// Switch to proxies tab and add a proxy through the dialog.
	if err := tt.Click("代理IP"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("添加代理"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.pName.Set("US-1")
	a.pType.Set("http")
	a.pHost.Set("us.proxy.test")
	a.pPort.Set("8080")
	a.pUser.Set("user")
	a.pPass.Set("pass")
	tt.Frame()
	if err := tt.Click("确定"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool { return !a.busy.Peek() && len(a.proxies.Peek()) == 1 }) {
		t.Fatalf("proxy not added through UI: %v", tt.Texts())
	}
	if !tt.HasText("US-1") || !tt.HasText("us.proxy.test:8080") {
		t.Fatalf("proxy not shown: %v", tt.Texts())
	}
	if len(a.proxies.Peek()) != 1 || a.proxies.Peek()[0].Password != "pass" {
		t.Fatalf("unexpected proxies: %+v", a.proxies.Peek())
	}

	// Delete through confirmation dialog.
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("将删除代理「US-1」") {
		t.Fatalf("delete dialog not shown: %v", tt.Texts())
	}
	if err := tt.Click("确认删除"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool { return !a.busy.Peek() && len(a.proxies.Peek()) == 0 }) {
		t.Fatalf("proxy not deleted through UI: %v", tt.Texts())
	}
	if !drain(tt, func() bool { return tt.HasText("共 0 个代理") }) {
		t.Fatalf("deleted proxy still listed: %v", tt.Texts())
	}

	// Logout clears session and returns to the auth view.
	a.tab.Set(2)
	tt.Frame()
	if err := tt.Click("退出登录"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool { return !a.loggedIn.Peek() }) {
		t.Fatalf("logout did not return to auth view")
	}
	if tt.HasText("测试租户 · alice@example.com") {
		t.Fatalf("main view still shown after logout")
	}
	if sf, err := loadSession(); err == nil && sf.Token != "" {
		t.Fatalf("session still on disk after logout: %+v", sf)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

// TestEnvironmentLifecycleWithMockYS drives environment refresh, proxy test,
// browser open/close, creation and deletion through the UI against the real
// fg-b server and a mock YSBrowser local service.
func TestEnvironmentLifecycleWithMockYS(t *testing.T) {
	sessionDirOverride = t.TempDir()
	t.Cleanup(func() { sessionDirOverride = "" })

	st, err := store.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(api.New(st))
	t.Cleanup(func() {
		srv.Close()
		st.Close()
	})

	mock := &mockYS{}
	mock.envs = []ys.Environment{{
		BrowserID: 3240519, ProfileName: "shop-us-01", ProfileID: "mu7yr32yQ9",
		GroupID: 1059, GroupName: "shop", Tabs: "https://www.ysbrowser.com/",
		BrowserType: 1, BrowserVersion: "139", OSName: 0, OSVersion: 11,
		ProxyConfig: `{"proxyMode":"batch","proxyType":"http","host":"us.proxy.test","port":8080,"username":"user","password":"pass"}`,
	}}
	mockSrv := httptest.NewServer(mock.handler(t))
	t.Cleanup(mockSrv.Close)

	ctx := context.Background()
	cl := newClient(srv.URL, "")
	auth, err := cl.Register(ctx, "alice@example.com", "password123", "Alice")
	if err != nil {
		t.Fatal(err)
	}
	cl.SetToken(auth.Token)
	u, err := cl.UpdateSettings(ctx, "api", "ys-key", `C:\YSBrowser\YSBrowser.exe`, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cl.CreateProxy(ctx, apitypes.Proxy{
		Name: "US-1", Type: "http", Host: "us.proxy.test", Port: 8080, Username: "user", Password: "pass",
	}); err != nil {
		t.Fatal(err)
	}

	a := NewApp()
	a.needRestore = false
	a.SetExec(func(f func()) { f() })
	a.api = cl
	a.serverURL.Set(srv.URL)
	a.applyUser(u)
	a.loggedIn.Set(true)
	a.ysFactory = func(key string) *ys.Client {
		c := ys.NewClient(key)
		c.BaseURL = mockSrv.URL
		return c
	}
	tt := ui.NewTester(a.view, 1120, 780)
	defer tt.Close()

	// Refresh connects to the mock YS, mirrors the environment to the server
	// and matches its proxyConfig to the tenant's proxy.
	if err := tt.Click("刷新"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		return a.ysOnline.Peek() && len(a.envs.Peek()) == 1 && !a.busy.Peek()
	}) {
		t.Fatalf("refresh did not finish: online=%v msg=%q envs=%d", a.ysOnline.Peek(), a.ysMessage.Peek(), len(a.envs.Peek()))
	}
	a.tab.Set(0)
	tt.Frame()
	row := a.envs.Peek()[0]
	if row.RecordID == 0 || row.ProxyName != "US-1" || row.ProxyID == nil {
		t.Fatalf("environment not synced/bound: %+v", row)
	}
	if !tt.HasText("shop-us-01") || !tt.HasText("代理：US-1") {
		t.Fatalf("environment view incomplete: %v", tt.Texts())
	}
	recs, err := cl.ListEnvironments(ctx)
	if err != nil || len(recs) != 1 || recs[0].ProxyID == nil || recs[0].ProxyName != "US-1" {
		t.Fatalf("server records: %+v err=%v", recs, err)
	}

	// Proxy test via YSBrowser.
	a.tab.Set(1)
	tt.Frame()
	if err := tt.Click("测试"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool { return mock.proxyHit && strings.Contains(a.proxyTestResult.Peek(), "149.40.62.17") }) {
		t.Fatalf("proxy test not reflected: %q", a.proxyTestResult.Peek())
	}
	if !tt.HasText("US-1 · 出口 IP 149.40.62.17 (Seattle, US)") {
		t.Fatalf("proxy test text missing: %v", tt.Texts())
	}

	// Open the environment: status and exit IP update in UI and on the server.
	a.tab.Set(0)
	tt.Frame()
	if err := tt.Click("启动"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		rows := a.envs.Peek()
		return len(rows) == 1 && rows[0].Status == 1 && rows[0].LastIP == "86.133.133.88"
	}) {
		t.Fatalf("open did not update state: %+v", a.envs.Peek())
	}
	if len(mock.opened) != 1 || mock.opened[0] != 3240519 {
		t.Fatalf("mock open calls: %v", mock.opened)
	}
	if !tt.HasText("关闭") || !tt.HasText("最近出口 IP：86.133.133.88") {
		t.Fatalf("open state not shown: %v", tt.Texts())
	}
	if !drain(tt, func() bool {
		rs, err := cl.ListEnvironments(ctx)
		return err == nil && len(rs) == 1 && rs[0].Status == 1 && rs[0].LastIP == "86.133.133.88"
	}) {
		t.Fatalf("server environment state not updated: %+v", recs)
	}

	// Close the environment.
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		rows := a.envs.Peek()
		return len(rows) == 1 && rows[0].Status == 0
	}) {
		t.Fatalf("close did not update state: %+v", a.envs.Peek())
	}
	if len(mock.closed) != 1 || mock.closed[0] != 3240519 {
		t.Fatalf("mock close calls: %v", mock.closed)
	}
	if !drain(tt, func() bool {
		rs, err := cl.ListEnvironments(ctx)
		return err == nil && len(rs) == 1 && rs[0].Status == 0
	}) {
		t.Fatalf("server environment state not updated after close")
	}

	// Create an environment through the dialog.
	if err := tt.Click("创建窗口"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.envName.Set("new-env")
	tt.Frame()
	if a.envGroup.Peek() == "" || a.envProxy.Peek() == "" {
		t.Fatalf("dialog defaults missing: group=%q proxy=%q", a.envGroup.Peek(), a.envProxy.Peek())
	}
	if err := tt.Click("创建"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		return len(a.envs.Peek()) == 2 && !a.busy.Peek() && !a.showEnvDialog.Peek()
	}) {
		t.Fatalf("create did not finish: envs=%d busy=%v err=%q", len(a.envs.Peek()), a.busy.Peek(), a.envError.Peek())
	}
	if len(mock.addReqs) != 1 {
		t.Fatalf("mock add calls: %+v", mock.addReqs)
	}
	add := mock.addReqs[0]
	if add.GroupID != 1059 || add.Browsers != "chrome_139" || add.OS != "Windows 11" || add.WebRTC != 1 || add.Canvas != 1 {
		t.Fatalf("unexpected add request: %+v", add)
	}
	pc, err := ys.ParseProxyConfig(add.ProxyConfig)
	if err != nil || pc.Host != "us.proxy.test" || pc.Port != 8080 || pc.Username != "user" || pc.Password != "pass" {
		t.Fatalf("proxy config in add request: %+v err=%v", pc, err)
	}
	if !tt.HasText("new-env") {
		t.Fatalf("new environment not shown: %v", tt.Texts())
	}

	// Delete the first environment through the confirmation dialog.
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("将删除环境「shop-us-01」") {
		t.Fatalf("delete env dialog not shown: %v", tt.Texts())
	}
	if err := tt.Click("确认删除"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool { return len(a.envs.Peek()) == 1 && !a.busy.Peek() }) {
		t.Fatalf("delete did not finish: envs=%d", len(a.envs.Peek()))
	}
	if !slices.Contains(mock.deleted, "3240519") {
		t.Fatalf("mock delete calls: %v", mock.deleted)
	}
	if !drain(tt, func() bool {
		rs, err := cl.ListEnvironments(ctx)
		return err == nil && len(rs) == 1 && rs[0].BrowserID != 3240519
	}) {
		t.Fatalf("server record not deleted")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

// fakeBrowserProcess blocks in Wait until Kill, like a running browser.
type fakeBrowserProcess struct {
	mu     sync.Mutex
	killed bool
	done   chan struct{}
	once   sync.Once
}

func newFakeBrowserProcess() *fakeBrowserProcess {
	return &fakeBrowserProcess{done: make(chan struct{})}
}

func (p *fakeBrowserProcess) Wait() error {
	<-p.done
	return nil
}

func (p *fakeBrowserProcess) Kill() error {
	p.once.Do(func() {
		p.mu.Lock()
		p.killed = true
		p.mu.Unlock()
		close(p.done)
	})
	return nil
}

func (p *fakeBrowserProcess) wasKilled() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.killed
}

type fakeProcRunner struct {
	mu    sync.Mutex
	exe   string
	args  [][]string
	procs []*fakeBrowserProcess
}

const (
	fakeCDPPort = 9333
	fakeCDPWS   = "/devtools/browser/fake-browser"
)

func userDataDirFromArgs(args []string) string {
	for _, a := range args {
		if strings.HasPrefix(a, "--user-data-dir=") {
			return strings.TrimPrefix(a, "--user-data-dir=")
		}
	}
	return ""
}

func (f *fakeProcRunner) start(exe string, args []string) (browserProcess, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := newFakeBrowserProcess()
	f.exe = exe
	f.args = append(f.args, append([]string(nil), args...))
	f.procs = append(f.procs, p)
	// All CLI launches request CDP: mimic Chromium writing DevToolsActivePort.
	if slices.Contains(args, "--remote-debugging-port=0") {
		if dir := userDataDirFromArgs(args); dir != "" {
			_ = os.WriteFile(filepath.Join(dir, "DevToolsActivePort"), []byte(strconv.Itoa(fakeCDPPort)+"\n"+fakeCDPWS+"\n"), 0o600)
		}
	}
	return p, nil
}

func (f *fakeProcRunner) snapshot() (string, [][]string, []*fakeBrowserProcess) {
	f.mu.Lock()
	defer f.mu.Unlock()
	args := make([][]string, len(f.args))
	copy(args, f.args)
	procs := append([]*fakeBrowserProcess(nil), f.procs...)
	return f.exe, args, procs
}

func hasArgPrefix(args []string, prefix string) bool {
	for _, a := range args {
		if strings.HasPrefix(a, prefix) {
			return true
		}
	}
	return false
}

// TestCLIEnvironmentLifecycle covers the default modified-YSbrowser CLI mode:
// settings without API key, profile creation, direct process launch with
// flags, exit IP lookup, stop, and delete with local profile cleanup.
func TestGroupFormValidationAndCopyNames(t *testing.T) {
	g, err := validateGroupForm("  店铺  ", " 3 ")
	if err != nil || g.Name != "店铺" || g.Sort != 3 {
		t.Fatalf("valid form rejected: %+v err=%v", g, err)
	}
	for _, tc := range [][2]string{{"", "0"}, {"x", "abc"}, {"x", "1000000"}} {
		if _, err := validateGroupForm(tc[0], tc[1]); err == nil {
			t.Fatalf("invalid group form accepted: %q %q", tc[0], tc[1])
		}
	}
	names := map[string]bool{"shop": true, "shop 副本": true}
	if got := copyGroupName("shop", names); got != "shop 副本2" {
		t.Fatalf("copy name: %q", got)
	}
	long := strings.Repeat("a", 64)
	got := copyGroupName(long, map[string]bool{})
	if len(got) > 64 || !strings.HasSuffix(got, " 副本") {
		t.Fatalf("long copy name invalid: len=%d %q", len(got), got)
	}
}

func TestGroupManagementUI(t *testing.T) {
	sessionDirOverride = t.TempDir()
	t.Cleanup(func() { sessionDirOverride = "" })

	st, err := store.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(api.New(st))
	t.Cleanup(func() {
		srv.Close()
		st.Close()
	})
	ctx := context.Background()
	cl := newClient(srv.URL, "")
	auth, err := cl.Register(ctx, "groups@example.com", "password123", "Groups Co")
	if err != nil {
		t.Fatal(err)
	}
	cl.SetToken(auth.Token)

	a := NewApp()
	a.needRestore = false
	a.SetExec(func(f func()) { f() })
	a.api = cl
	a.serverURL.Set(srv.URL)
	a.applyUser(auth.User)
	a.loggedIn.Set(true)

	tt := ui.NewTester(a.view, 1360, 860)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("分组管理"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool { return !a.busy.Peek() }) {
		t.Fatal("initial refresh did not finish")
	}
	if a.tab.Get() != 4 || !tt.HasText("窗口分组") || !tt.HasText("暂无分组") {
		t.Fatalf("groups page not shown: tab=%d texts=%v", a.tab.Get(), tt.Texts())
	}

	// Add two groups through the dialog.
	addGroup := func(name, sort string) {
		t.Helper()
		if err := tt.Click("添加分组"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("分组名称 *") || !tt.HasText("排序 *") || !tt.HasText("归属用户 *") ||
			!tt.HasText("说明：请输入数字，数字越小排序越靠前") || !tt.HasText("groups@example.com") {
			t.Fatalf("add group dialog not shown correctly: %v", tt.Texts())
		}
		a.gName.Set(name)
		a.gSort.Set(sort)
		tt.Frame()
		if err := tt.Click("确定"); err != nil {
			t.Fatal(err)
		}
	}
	addGroup("店铺A", "2")
	if !drain(tt, func() bool {
		return !a.busy.Peek() && !a.showGroupDialog.Peek() && len(a.appGroups.Peek()) == 1
	}) {
		t.Fatalf("create group A failed: err=%q groups=%+v", a.groupError.Peek(), a.appGroups.Peek())
	}
	addGroup("店铺B", "1")
	if !drain(tt, func() bool {
		return !a.busy.Peek() && !a.showGroupDialog.Peek() && len(a.appGroups.Peek()) == 2
	}) {
		t.Fatalf("create group B failed: err=%q groups=%+v", a.groupError.Peek(), a.appGroups.Peek())
	}
	gs := a.visibleGroups.Peek()
	if gs[0].Name != "店铺B" || gs[1].Name != "店铺A" || gs[0].Sort != 1 || gs[1].Sort != 2 {
		t.Fatalf("groups not sorted by sort asc: %+v", gs)
	}
	groupA, groupB := gs[1], gs[0]

	// Edit the first row (店铺B).
	if err := tt.Click("编辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("编辑分组") || a.gName.Peek() != "店铺B" || a.gSort.Peek() != "1" {
		t.Fatalf("edit group dialog not prefilled: name=%q sort=%q", a.gName.Peek(), a.gSort.Peek())
	}
	a.gName.Set("店铺B-改")
	a.gSort.Set("3")
	tt.Frame()
	if err := tt.Click("确定"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		if a.busy.Peek() || a.showGroupDialog.Peek() {
			return false
		}
		gs := a.appGroups.Peek()
		return len(gs) == 2 && gs[0].Name == "店铺A" && gs[1].Name == "店铺B-改"
	}) {
		t.Fatalf("edit group failed: err=%q groups=%+v", a.groupError.Peek(), a.appGroups.Peek())
	}
	groupB = a.appGroups.Peek()[1]
	if groupB.Name != "店铺B-改" || groupB.Sort != 3 {
		t.Fatalf("group edit not persisted: %+v", groupB)
	}

	// Copy the first row (店铺A).
	if err := tt.Click("复制"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		return !a.busy.Peek() && len(a.appGroups.Peek()) == 3
	}) {
		t.Fatalf("copy group failed: groups=%+v", a.appGroups.Peek())
	}
	var groupCopy apitypes.Group
	foundCopy := false
	for _, g := range a.appGroups.Peek() {
		if g.Name == "店铺A 副本" {
			groupCopy, foundCopy = g, true
		}
	}
	if !foundCopy || groupCopy.Sort != groupA.Sort {
		t.Fatalf("copied group missing: %+v", a.appGroups.Peek())
	}

	// Create a CLI environment bound to 店铺A.
	if err := tt.Click("浏览器窗口"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("创建窗口"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("基础设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("选择分组") {
		t.Fatalf("CLI create dialog missing group selector: %v", tt.Texts())
	}
	a.envName.Set("group-env")
	a.envFPSeed.Set("seed-g")
	a.envGroup.Set(appGroupLabel(groupA))
	a.envProxy.Set(directProxyLabel)
	tt.Frame()
	if err := tt.Click("创建"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		return !a.busy.Peek() && !a.showEnvDialog.Peek() && len(a.envs.Peek()) == 1
	}) {
		t.Fatalf("create grouped env failed: err=%q envs=%+v", a.envError.Peek(), a.envs.Peek())
	}
	row := a.envs.Peek()[0]
	if row.GroupID != groupA.ID || row.GroupName != "店铺A" {
		t.Fatalf("env not bound to group A: %+v", row)
	}
	// Group window counts are refreshed from the server.
	if gs := a.appGroups.Peek(); gs[0].WindowCount != 1 {
		t.Fatalf("group A window count not updated: %+v", gs)
	}

	// Edit the environment to move it to 店铺B-改.
	if err := tt.Click("编辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.envGroup.Peek() != appGroupLabel(groupA) {
		t.Fatalf("edit dialog group not prefilled: %q", a.envGroup.Peek())
	}
	a.envGroup.Set(appGroupLabel(groupB))
	tt.Frame()
	if err := tt.Click("保存修改"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		return !a.busy.Peek() && !a.showEnvDialog.Peek() && len(a.envs.Peek()) == 1 && a.envs.Peek()[0].GroupName == "店铺B-改"
	}) {
		t.Fatalf("move env group failed: err=%q envs=%+v", a.envError.Peek(), a.envs.Peek())
	}

	// Delete the group containing the environment through the confirmation dialog.
	if err := tt.Click("分组管理"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, g := range a.appGroups.Peek() {
		if g.Name == "店铺B-改" {
			groupB = g
		}
	}
	if groupB.WindowCount != 1 {
		t.Fatalf("group B window count before delete: %+v", groupB)
	}
	a.askDeleteGroup(groupB)
	tt.Frame()
	if !tt.HasText("将删除分组「店铺B-改」，该分组下的 1 个窗口会变为未分组，不可恢复。") {
		t.Fatalf("delete group confirm text missing: %v", tt.Texts())
	}
	if err := tt.Click("确认删除"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		return !a.busy.Peek() && len(a.appGroups.Peek()) == 2 && a.envs.Peek()[0].GroupName == ""
	}) {
		t.Fatalf("delete group failed: groups=%+v envs=%+v", a.appGroups.Peek(), a.envs.Peek())
	}
	serverGroups, err := cl.ListGroups(ctx)
	if err != nil || len(serverGroups) != 2 {
		t.Fatalf("server groups after delete: %+v err=%v", serverGroups, err)
	}
	recs, err := cl.ListEnvironments(ctx)
	if err != nil || len(recs) != 1 || recs[0].GroupID != 0 || recs[0].GroupName != "" {
		t.Fatalf("server env not ungrouped: %+v err=%v", recs, err)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

// Saving settings again while a slow refresh of the previous mode is still
// running must not drop the new refresh or let the old mode's error win.
func TestRefreshKeepsLatestModeWhenBusy(t *testing.T) {
	sessionDirOverride = t.TempDir()
	t.Cleanup(func() { sessionDirOverride = "" })

	st, err := store.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	handler := api.New(st)
	gate := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(gate) }) }
	defer release()
	started := make(chan struct{}, 1)
	var blockFirst sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/api/proxies" {
			first := false
			blockFirst.Do(func() { first = true })
			if first {
				started <- struct{}{}
				<-gate
			}
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		release()
		srv.Close()
		st.Close()
	})

	ctx := context.Background()
	cl := newClient(srv.URL, "")
	auth, err := cl.Register(ctx, "race@example.com", "password123", "Race Co")
	if err != nil {
		t.Fatal(err)
	}
	cl.SetToken(auth.Token)
	if _, err := cl.UpdateSettings(ctx, "api", "dummy-key", "", ""); err != nil {
		t.Fatal(err)
	}
	proxy, err := cl.CreateProxy(ctx, apitypes.Proxy{Name: "US-1", Type: "http", Host: "us.proxy.test", Port: 8080})
	if err != nil {
		t.Fatal(err)
	}
	profilesRoot := t.TempDir()
	exePath := `C:\YSbrowser\YSbrowser.exe`
	if _, err := cl.UpsertEnvironment(ctx, apitypes.Environment{
		Mode: "cli", BrowserID: 1700000000100, ProfileID: "local-race", ProfileName: "race-env",
		ProxyID: &proxy.ID, ProfileDir: filepath.Join(profilesRoot, "race-env"),
		Timezone: "Asia/Shanghai", Lang: "zh-CN",
	}); err != nil {
		t.Fatal(err)
	}
	me, err := cl.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}

	a := NewApp()
	a.needRestore = false
	var asyncWG sync.WaitGroup
	a.SetExec(func(f func()) {
		asyncWG.Add(1)
		go func() {
			defer asyncWG.Done()
			f()
		}()
	})
	a.api = cl
	a.serverURL.Set(srv.URL)
	a.applyUser(me)
	a.loggedIn.Set(true)
	var viewCtx *ui.Context
	tt := ui.NewTester(func() {
		viewCtx = ui.Current()
		a.view()
	}, 1120, 780)
	defer tt.Close()
	tt.Frame()
	if viewCtx == nil {
		t.Fatal("view context was not captured")
	}

	waitFor := func(cond func() bool) bool {
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			if cond() {
				return true
			}
			time.Sleep(5 * time.Millisecond)
		}
		return false
	}

	// First refresh in Local API mode reaches the server and blocks on
	// /api/proxies, leaving busy set.
	a.refreshData(viewCtx)
	if !waitFor(func() bool {
		select {
		case <-started:
			return true
		default:
			return false
		}
	}) {
		t.Fatal("first refresh never reached the server")
	}
	if !a.busy.Peek() || a.modeIndex.Peek() != 1 {
		t.Fatalf("first refresh state: busy=%v mode=%d", a.busy.Peek(), a.modeIndex.Peek())
	}

	// Start a second refresh in command-line mode while the API refresh is
	// still in flight. It must run and finish, not be dropped as busy.
	a.modeIndex.Set(0)
	a.ysPath.Set(exePath)
	a.profilesDir.Set(profilesRoot)
	a.refreshData(viewCtx)
	if !waitFor(func() bool { return !a.busy.Peek() && len(a.envs.Peek()) == 1 }) {
		t.Fatalf("second refresh did not finish: busy=%v mode=%d msg=%q envs=%d", a.busy.Peek(), a.modeIndex.Peek(), a.ysMessage.Peek(), len(a.envs.Peek()))
	}
	if !a.ysOnline.Peek() || a.modeIndex.Peek() != 0 || !strings.HasPrefix(a.ysMessage.Peek(), "命令行模式就绪") {
		t.Fatalf("CLI state wrong after second refresh: online=%v mode=%d msg=%q", a.ysOnline.Peek(), a.modeIndex.Peek(), a.ysMessage.Peek())
	}

	// Let the old Local API refresh finish; its stale 54032 error must be dropped.
	release()
	finished := make(chan struct{})
	go func() { asyncWG.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(4 * time.Second):
		t.Fatal("refreshes did not finish")
	}
	for range 5 {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	if !a.ysOnline.Peek() || a.busy.Peek() || len(a.envs.Peek()) != 1 || !strings.HasPrefix(a.ysMessage.Peek(), "命令行模式就绪") {
		t.Fatalf("stale API refresh overwrote CLI state: online=%v busy=%v msg=%q envs=%d", a.ysOnline.Peek(), a.busy.Peek(), a.ysMessage.Peek(), len(a.envs.Peek()))
	}
	if a.envs.Peek()[0].ProfileName != "race-env" {
		t.Fatalf("CLI envs lost: %+v", a.envs.Peek())
	}
}

func freeLoopbackPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func builtinAPIRequest(t *testing.T, method, url, key string, body any) (int, map[string]any) {
	t.Helper()
	var rd *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(raw)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("X-API-Key", key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	var decoded map[string]any
	_ = json.Unmarshal(buf.Bytes(), &decoded)
	return resp.StatusCode, decoded
}

func TestBuiltinAPIMode(t *testing.T) {
	sessionDirOverride = t.TempDir()
	t.Cleanup(func() { sessionDirOverride = "" })

	st, err := store.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(api.New(st))
	t.Cleanup(func() {
		srv.Close()
		st.Close()
	})

	ctx := context.Background()
	cl := newClient(srv.URL, "")
	auth, err := cl.Register(ctx, "builtin@example.com", "password123", "Builtin Co")
	if err != nil {
		t.Fatal(err)
	}
	cl.SetToken(auth.Token)
	profilesRoot := t.TempDir()
	exePath := `C:\YSbrowser\YSbrowser.exe`
	if _, err := cl.UpdateSettings(ctx, "cli", "", exePath, profilesRoot); err != nil {
		t.Fatal(err)
	}
	proxy, err := cl.CreateProxy(ctx, apitypes.Proxy{Name: "US-1", Type: "http", Host: "us.proxy.test", Port: 8080, Username: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	profileDir := filepath.Join(profilesRoot, "api-env")
	savedEnv, err := cl.UpsertEnvironment(ctx, apitypes.Environment{
		Mode: "cli", BrowserID: 1700000000200, ProfileID: "local-api-env", ProfileName: "api-env",
		ProxyID: &proxy.ID, Tabs: "https://example.com", ProfileDir: profileDir,
		FPSeed: "seed-api", Timezone: "Asia/Tokyo", Lang: "ja-JP", AcceptLang: "ja-JP,ja",
	})
	if err != nil {
		t.Fatal(err)
	}
	me, err := cl.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}

	a := newTestApp()
	a.SetExec(func(f func()) { f() })
	a.api = cl
	a.serverURL.Set(srv.URL)
	a.applyUser(me)
	a.loggedIn.Set(true)
	a.ysOnline.Set(true)
	runner := &fakeProcRunner{}
	a.startProc = runner.start
	var lookupMu sync.Mutex
	lookupHosts := []string{}
	a.lookupExit = func(ctx context.Context, p apitypes.Proxy) (proxyExitInfo, error) {
		lookupMu.Lock()
		lookupHosts = append(lookupHosts, p.Host)
		lookupMu.Unlock()
		return proxyExitInfo{IP: "203.0.113.9", Location: "Seattle, US"}, nil
	}
	a.applyProxies([]apitypes.Proxy{proxy})
	a.applyEnvs([]envRow{{
		RecordID: savedEnv.ID, Mode: "cli", BrowserID: savedEnv.BrowserID, ProfileID: savedEnv.ProfileID,
		ProfileName: savedEnv.ProfileName, ProxyID: savedEnv.ProxyID, ProxyName: proxy.Name, Status: 0,
		ProfileDir: savedEnv.ProfileDir, FPSeed: savedEnv.FPSeed, Timezone: savedEnv.Timezone,
		Lang: savedEnv.Lang, AcceptLang: savedEnv.AcceptLang, Tabs: savedEnv.Tabs,
	}})

	var viewCtx *ui.Context
	tt := ui.NewTester(func() {
		viewCtx = ui.Current()
		a.view()
	}, 1120, 1400)
	defer tt.Close()
	tt.Frame()

	// The settings card shows the built-in API section and its controls.
	a.tab.Set(2)
	tt.Frame()
	for _, want := range []string{"内建 API 模式", "启用内建 API 服务", "允许远程访问", "监听地址", "监听端口", "API Key", "随机生成", "保存 API 设置", "未开启"} {
		if !tt.HasText(want) {
			t.Fatalf("built-in API settings card missing %q: %v", want, tt.Texts())
		}
	}

	// Enable the service through the settings card and start it on a free port.
	port := freeLoopbackPort(t)
	apiKey := "test-builtin-key-123456"
	if err := tt.Click("启用内建 API 服务"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.builtinAPIEnabled.Peek() {
		t.Fatalf("switch did not enable the built-in API: %v", tt.Texts())
	}
	a.builtinAPIPort.Set(strconv.Itoa(port))
	a.builtinAPIKey.Set(apiKey)
	tt.Frame()
	if err := tt.Click("保存 API 设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.builtinAPIRunning.Peek() || a.builtinAPI.BaseURL() != fmt.Sprintf("http://127.0.0.1:%d", port) {
		t.Fatalf("built-in API not running: running=%v base=%q state=%q err=%q", a.builtinAPIRunning.Peek(), a.builtinAPI.BaseURL(), a.builtinAPIState.Peek(), a.builtinAPIError.Peek())
	}
	defer a.stopBuiltinAPIServer()
	for _, want := range []string{"运行中", "接口地址：http://127.0.0.1:" + strconv.Itoa(port), "鉴权请求头：X-API-Key"} {
		if !tt.HasText(want) {
			t.Fatalf("built-in API running card missing %q: %v", want, tt.Texts())
		}
	}
	cfg, err := loadBuiltinAPIConfig()
	if err != nil || !cfg.Enabled || cfg.Port != port || cfg.APIKey != apiKey {
		t.Fatalf("built-in API config = %+v err=%v", cfg, err)
	}
	if _, err := os.Stat(filepath.Join(sessionDirOverride, "builtin-api.json")); err != nil {
		t.Fatalf("built-in API config file missing: %v", err)
	}

	base := a.builtinAPI.BaseURL()
	if status, _ := builtinAPIRequest(t, http.MethodGet, base+"/healthz", "", nil); status != http.StatusOK {
		t.Fatalf("healthz = %d", status)
	}
	if status, _ := builtinAPIRequest(t, http.MethodGet, base+"/api/environments", "", nil); status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated list = %d, want 401", status)
	}
	if status, _ := builtinAPIRequest(t, http.MethodGet, base+"/api/environments", "wrong-key", nil); status != http.StatusUnauthorized {
		t.Fatalf("wrong key list = %d, want 401", status)
	}
	status, body := builtinAPIRequest(t, http.MethodGet, base+"/api/environments", apiKey, nil)
	if status != http.StatusOK {
		t.Fatalf("list environments = %d body=%v", status, body)
	}
	envList, _ := body["environments"].([]any)
	if len(envList) != 1 || envList[0].(map[string]any)["profileName"] != "api-env" || envList[0].(map[string]any)["running"] != false {
		t.Fatalf("environments = %v", body)
	}

	// Open via X-API-Key: the shared CLI launcher starts the fake process and
	// reports the proxy exit IP.
	status, body = builtinAPIRequest(t, http.MethodPost, base+"/api/browser/open", apiKey, map[string]any{"environmentId": savedEnv.ID})
	if status != http.StatusOK {
		t.Fatalf("open = %d body=%v", status, body)
	}
	if body["ip"] != "203.0.113.9" || body["location"] != "Seattle, US" {
		t.Fatalf("open result = %v", body)
	}
	wantWS := "ws://127.0.0.1:" + strconv.Itoa(fakeCDPPort) + fakeCDPWS
	assertSharedCDP(t, base, body)
	if cdp, ok := a.procs.getCDP(savedEnv.ID); !ok || cdp.WS != wantWS || cdp.Port != fakeCDPPort {
		t.Fatalf("tracked CDP = %+v ok=%v", cdp, ok)
	}
	if env := body["environment"].(map[string]any); env["running"] != true || env["lastIp"] != "203.0.113.9" {
		t.Fatalf("open environment = %v", env)
	}
	exe, args, procs := runner.snapshot()
	if exe != exePath || len(args) != 1 || len(procs) != 1 {
		t.Fatalf("fake runner: exe=%q args=%d procs=%d", exe, len(args), len(procs))
	}
	for _, prefix := range []string{"--user-data-dir=" + profileDir, "--fpseed=seed-api", "--timezone=Asia/Tokyo", "--lang=ja-JP", "--accept-lang=ja-JP,ja", "--proxy-server=http://us.proxy.test:8080", "--proxy-auth=u:p", "--no-first-run", "--remote-debugging-port=0"} {
		if !hasArgPrefix(args[0], prefix) && !slices.Contains(args[0], prefix) {
			t.Errorf("launch args missing %q: %v", prefix, args[0])
		}
	}
	if !drain(tt, func() bool {
		rows := a.envs.Peek()
		return len(rows) == 1 && rows[0].Status == 1 && rows[0].LastIP == "203.0.113.9"
	}) {
		t.Fatalf("UI env state not updated after API open: %+v", a.envs.Peek())
	}
	recs, err := cl.ListEnvironments(ctx)
	if err != nil || len(recs) != 1 || recs[0].Status != 1 || recs[0].LastIP != "203.0.113.9" {
		t.Fatalf("server env state after open = %+v err=%v", recs, err)
	}
	status, body = builtinAPIRequest(t, http.MethodGet, base+"/api/status", "", nil)
	if status != http.StatusUnauthorized || body["error"] == "" {
		t.Fatalf("unauthenticated status = %d body=%v", status, body)
	}
	req, _ := http.NewRequest(http.MethodGet, base+"/api/status", nil)
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var stBody map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&stBody)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || stBody["apiVersion"] != "v1" || stBody["runningBrowsers"].(float64) != 1 {
		t.Fatalf("status response = %d %v", resp.StatusCode, stBody)
	}
	status, body = builtinAPIRequest(t, http.MethodPost, base+"/api/browser/open", apiKey, map[string]any{"environmentId": savedEnv.ID})
	if status != http.StatusConflict || !strings.Contains(fmt.Sprint(body["error"]), "已在运行") {
		t.Fatalf("second open = %d body=%v", status, body)
	}

	// Close by path id.
	status, body = builtinAPIRequest(t, http.MethodPost, base+"/api/browser/close/"+strconv.FormatInt(savedEnv.ID, 10), apiKey, nil)
	if status != http.StatusOK || body["closed"] != true {
		t.Fatalf("close = %d body=%v", status, body)
	}
	if _, _, procs = runner.snapshot(); len(procs) != 1 || !procs[0].wasKilled() {
		t.Fatalf("process not killed by API close")
	}
	if _, ok := a.procs.getCDP(savedEnv.ID); ok {
		t.Fatalf("CDP endpoint should be cleared after close")
	}
	if !drain(tt, func() bool { return len(a.envs.Peek()) == 1 && a.envs.Peek()[0].Status == 0 }) {
		t.Fatalf("UI env state not updated after API close: %+v", a.envs.Peek())
	}
	if recs, _ = cl.ListEnvironments(ctx); len(recs) != 1 || recs[0].Status != 0 {
		t.Fatalf("server env state after close = %+v", recs)
	}
	status, body = builtinAPIRequest(t, http.MethodPost, base+"/api/browser/close/"+strconv.FormatInt(savedEnv.ID, 10), apiKey, nil)
	if status != http.StatusConflict || !strings.Contains(fmt.Sprint(body["error"]), "未在运行") {
		t.Fatalf("second close = %d body=%v", status, body)
	}

	// Open by browserId, close by body selector.
	status, body = builtinAPIRequest(t, http.MethodPost, base+"/api/browser/open", apiKey, map[string]any{"browserId": savedEnv.BrowserID})
	if status != http.StatusOK {
		t.Fatalf("open by browserId = %d body=%v", status, body)
	}
	status, body = builtinAPIRequest(t, http.MethodPost, base+"/api/browser/close", apiKey, map[string]any{"environmentId": savedEnv.ID})
	if status != http.StatusOK || body["closed"] != true {
		t.Fatalf("close by body = %d body=%v", status, body)
	}
	tt.Frame()

	// Proxy test endpoint.
	status, body = builtinAPIRequest(t, http.MethodPost, base+"/api/proxies/test", apiKey, map[string]any{"type": "http", "host": "us.proxy.test", "port": 8080, "username": "u", "password": "p"})
	if status != http.StatusOK || body["ip"] != "203.0.113.9" || body["location"] != "Seattle, US" {
		t.Fatalf("proxy test = %d body=%v", status, body)
	}

	// Unknown environment and missing key return clear errors.
	status, body = builtinAPIRequest(t, http.MethodPost, base+"/api/browser/open", apiKey, map[string]any{"environmentId": 9999})
	if status != http.StatusNotFound {
		t.Fatalf("unknown env open = %d body=%v", status, body)
	}
	status, body = builtinAPIRequest(t, http.MethodPost, base+"/api/browser/open", "", map[string]any{"environmentId": savedEnv.ID})
	if status != http.StatusUnauthorized {
		t.Fatalf("open without key = %d body=%v", status, body)
	}

	// Turning the switch off and saving stops the service.
	if err := tt.Click("启用内建 API 服务"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.builtinAPIEnabled.Peek() {
		t.Fatal("switch did not disable the built-in API")
	}
	if err := tt.Click("保存 API 设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.builtinAPIRunning.Peek() || a.builtinAPI.BaseURL() != "" || a.builtinAPIState.Peek() != builtinAPIStateStopped {
		t.Fatalf("service still running after disable: running=%v base=%q state=%q", a.builtinAPIRunning.Peek(), a.builtinAPI.BaseURL(), a.builtinAPIState.Peek())
	}
	if cfg, err := loadBuiltinAPIConfig(); err != nil || cfg.Enabled || cfg.APIKey != apiKey {
		t.Fatalf("disabled config = %+v err=%v", cfg, err)
	}

	// Reloading the saved config (as on next login) auto-starts the service.
	port2 := freeLoopbackPort(t)
	if err := saveBuiltinAPIConfig(builtinAPIConfig{Enabled: true, Port: port2, APIKey: "reload-key-123456"}); err != nil {
		t.Fatal(err)
	}
	a.loadBuiltinAPI()
	tt.Frame()
	if !a.builtinAPIRunning.Peek() || !a.builtinAPIEnabled.Peek() || a.builtinAPIKey.Peek() != "reload-key-123456" || a.builtinAPI.BaseURL() != fmt.Sprintf("http://127.0.0.1:%d", port2) {
		t.Fatalf("auto-start on reload failed: running=%v enabled=%v base=%q err=%q", a.builtinAPIRunning.Peek(), a.builtinAPIEnabled.Peek(), a.builtinAPI.BaseURL(), a.builtinAPIError.Peek())
	}
	if status, _ := builtinAPIRequest(t, http.MethodGet, a.builtinAPI.BaseURL()+"/api/status", "reload-key-123456", nil); status != http.StatusOK {
		t.Fatalf("reloaded service status = %d", status)
	}

	// Random key generation button.
	if err := tt.Click("随机生成"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if k := a.builtinAPIKey.Peek(); !strings.HasPrefix(k, "fgb_") || len(k) < 32 {
		t.Fatalf("generated key = %q", k)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	_ = viewCtx
}

// The settings page has no commercial Local API switch: it always shows CLI
// settings, while this app's own built-in API runs alongside CLI mode.
func TestSettingsShowsFixedCLIModeOnly(t *testing.T) {
	a := newTestApp()
	u := apitypes.User{ID: 1, Email: "alice@example.com", TenantName: "Alice Co", YSMode: "cli"}
	a.user.Set(&u)
	a.loggedIn.Set(true)
	a.ysOnline.Set(true)
	a.ysMessage.Set("命令行模式就绪 · chrome.exe")
	a.tab.Set(2)
	tt := ui.NewTester(a.view, 1120, 1000)
	defer tt.Close()
	tt.Frame()

	for _, want := range []string{
		"命令行模式（魔改 YSbrowser）",
		"当前仅支持命令行模式；本项目内建 API 模式与它同时运行，无需切换。",
		"YSbrowser 执行文件路径",
		"Profiles 根目录（可选）",
		"选择文件…",
		"选择目录…",
		"保存并刷新",
		"内建 API 模式",
	} {
		if !tt.HasText(want) {
			t.Fatalf("CLI-only settings missing %q: %v", want, tt.Texts())
		}
	}
	for _, unwanted := range []string{"Local API（API Key）", "接入模式", "YSBrowser.exe 路径", "当前生效模式：", "上方选项尚未保存"} {
		if tt.HasText(unwanted) {
			t.Fatalf("removed commercial Local API switch still shown via %q: %v", unwanted, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

func TestSettingsPathBrowseButtons(t *testing.T) {
	a := newTestApp()
	a.SetExec(func(f func()) { f() })
	u := apitypes.User{ID: 1, Email: "alice@example.com", TenantName: "Alice Co", YSMode: "cli", YSPath: `C:\old\chrome.exe`, ProfilesDir: `C:\old\profiles`}
	a.user.Set(&u)
	a.loggedIn.Set(true)
	a.ysPath.Set(u.YSPath)
	a.profilesDir.Set(u.ProfilesDir)
	a.tab.Set(2)

	var got []mygo.OpenDialogOptions
	paths := []string{`C:\YSbrowser\YSbrowser.exe`, `D:\profiles`}
	a.openDialog = func(opts mygo.OpenDialogOptions) ([]string, error) {
		got = append(got, opts)
		if len(paths) == 0 {
			return nil, nil
		}
		p := paths[0]
		paths = paths[1:]
		return []string{p}, nil
	}

	tt := ui.NewTester(a.view, 1120, 1000)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click("选择文件…"); err != nil {
		t.Fatalf("click browse file: %v", err)
	}
	tt.Frame()
	if len(got) != 1 {
		t.Fatalf("expected 1 dialog call, got %d", len(got))
	}
	if got[0].Directory || got[0].Title != "选择 YSbrowser 可执行文件" || got[0].DefaultPath != `C:\old\chrome.exe` {
		t.Fatalf("unexpected file dialog options: %+v", got[0])
	}
	if len(got[0].Filters) != 1 || len(got[0].Filters[0].Extensions) != 1 || got[0].Filters[0].Extensions[0] != "exe" {
		t.Fatalf("unexpected file dialog filters: %+v", got[0].Filters)
	}
	if a.ysPath.Get() != `C:\YSbrowser\YSbrowser.exe` {
		t.Fatalf("ysPath = %q", a.ysPath.Get())
	}

	tt.Frame()
	if err := tt.Click("选择目录…"); err != nil {
		t.Fatalf("click browse dir: %v", err)
	}
	tt.Frame()
	if len(got) != 2 {
		t.Fatalf("expected 2 dialog calls, got %d", len(got))
	}
	if !got[1].Directory || got[1].Title != "选择 Profiles 根目录" || got[1].DefaultPath != `C:\old\profiles` {
		t.Fatalf("unexpected directory dialog options: %+v", got[1])
	}
	if a.profilesDir.Get() != `D:\profiles` {
		t.Fatalf("profilesDir = %q", a.profilesDir.Get())
	}

	// Cancel keeps the existing value.
	paths = nil
	tt.Frame()
	if err := tt.Click("选择目录…"); err != nil {
		t.Fatalf("click browse dir (cancel): %v", err)
	}
	tt.Frame()
	if a.profilesDir.Get() != `D:\profiles` {
		t.Fatalf("cancel changed profilesDir to %q", a.profilesDir.Get())
	}
}

func TestGlobalLaunchConfigDialogAndPersist(t *testing.T) {
	sessionDirOverride = t.TempDir()
	t.Cleanup(func() { sessionDirOverride = "" })
	st, err := store.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(api.New(st))
	t.Cleanup(func() {
		srv.Close()
		st.Close()
	})
	ctx := context.Background()
	cl := newClient(srv.URL, "")
	auth, err := cl.Register(ctx, "launchcfg@example.com", "password123", "Launch Co")
	if err != nil {
		t.Fatal(err)
	}
	cl.SetToken(auth.Token)
	proxy, err := cl.CreateProxy(ctx, apitypes.Proxy{Name: "JP-Outer", Type: "http", Host: "jp.proxy.test", Port: 8080})
	if err != nil {
		t.Fatal(err)
	}
	me, err := cl.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}

	a := newTestApp()
	a.SetExec(func(f func()) { f() })
	a.api = cl
	a.serverURL.Set(srv.URL)
	a.applyUser(me)
	a.applyProxies([]apitypes.Proxy{proxy})
	a.loggedIn.Set(true)
	a.tab.Set(0)

	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("全局配置") {
		t.Fatalf("global config switch not shown: %v", tt.Texts())
	}

	// Open the dialog from the toolbar config button.
	if err := tt.Click("配置"); err != nil {
		t.Fatalf("click config: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"全局启动配置", "代理转发", "禁用图片", "启动访问地址"} {
		if !tt.HasText(want) {
			t.Fatalf("launch dialog missing %q: %v", want, tt.Texts())
		}
	}

	choice := "proxy:" + strconv.FormatInt(proxy.ID, 10)
	a.lProxyChoice.Set(choice)
	a.lDisableImages.Set(true)
	a.lStartURL.Set("https://ipinfo.io/json")
	tt.Frame()
	if err := tt.Click("确定"); err != nil {
		t.Fatalf("click confirm: %v", err)
	}
	if !drain(tt, func() bool { return !a.showLaunchDialog.Peek() && a.launchCfg.Peek().Enabled }) {
		t.Fatalf("launch config not saved: %v", tt.Texts())
	}
	cfg := a.launchCfg.Peek()
	if !cfg.Enabled || cfg.ProxyMode != "proxy" || cfg.ProxyID != proxy.ID || !cfg.DisableImages || cfg.StartURL != "https://ipinfo.io/json" {
		t.Fatalf("unexpected launch config state: %+v", cfg)
	}
	if !a.launchSwitch.Peek() {
		t.Fatalf("launch switch should be on")
	}
	persisted, err := cl.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !persisted.LaunchConfig.Enabled || persisted.LaunchConfig.ProxyMode != "proxy" ||
		persisted.LaunchConfig.ProxyID != proxy.ID || !persisted.LaunchConfig.DisableImages ||
		persisted.LaunchConfig.StartURL != "https://ipinfo.io/json" {
		t.Fatalf("launch config not persisted: %+v", persisted.LaunchConfig)
	}

	// Invalid start URL is rejected in the dialog.
	if err := tt.Click("配置"); err != nil {
		t.Fatalf("reopen config: %v", err)
	}
	tt.Frame()
	a.lStartURL.Set("not-a-url")
	tt.Frame()
	if err := tt.Click("确定"); err != nil {
		t.Fatalf("confirm invalid: %v", err)
	}
	tt.Frame()
	if !a.showLaunchDialog.Peek() || !tt.HasText("启动访问地址需以 http:// 或 https:// 开头") {
		t.Fatalf("invalid URL should keep dialog open with error: %v", tt.Texts())
	}
	// Cancel reverts the switch to the saved enabled state.
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	tt.Frame()
	if a.showLaunchDialog.Peek() || !a.launchSwitch.Peek() {
		t.Fatalf("cancel should close dialog and keep switch on")
	}

	// Turning the toolbar switch off saves the disabled state.
	if err := tt.Click("全局配置"); err != nil {
		t.Fatalf("toggle launch switch: %v", err)
	}
	if !drain(tt, func() bool { return !a.launchCfg.Peek().Enabled && !a.launchSwitch.Peek() }) {
		t.Fatalf("switch off not saved: %v", tt.Texts())
	}
	persisted, err = cl.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.LaunchConfig.Enabled {
		t.Fatalf("disabled state not persisted: %+v", persisted.LaunchConfig)
	}
	if persisted.LaunchConfig.ProxyMode != "proxy" || persisted.LaunchConfig.ProxyID != proxy.ID {
		t.Fatalf("disabling lost configuration: %+v", persisted.LaunchConfig)
	}
}

func TestLaunchAppliesGlobalForwarding(t *testing.T) {
	a := newTestApp()
	a.SetExec(func(f func()) { f() })
	runner := &fakeProcRunner{}
	a.startProc = runner.start

	inner := apitypes.Proxy{ID: 1, Name: "inner", Type: "http", Host: "inner.test", Port: 3128}
	outer := apitypes.Proxy{ID: 2, Name: "outer", Type: "http", Host: "outer.test", Port: 8080, Username: "ou", Password: "op"}
	a.applyProxies([]apitypes.Proxy{inner, outer})
	a.applyLaunchConfig(apitypes.LaunchConfig{
		Enabled: true, ProxyMode: "proxy", ProxyID: outer.ID,
		DisableImages: true, StartURL: "https://ipinfo.io/json",
	})

	var mu sync.Mutex
	var gotInner, gotOuter *apitypes.Proxy
	a.lookupChain = func(ctx context.Context, in, out *apitypes.Proxy) (proxyExitInfo, error) {
		mu.Lock()
		gotInner, gotOuter = in, out
		mu.Unlock()
		return proxyExitInfo{IP: "203.0.113.5", Location: "Tokyo, JP"}, nil
	}

	row := envRow{RecordID: 101, ProfileDir: t.TempDir(), ProxyID: &inner.ID, Tabs: "https://a.example.com"}
	res, err := a.launchCLIProcess(row, `C:\YSbrowser\YSbrowser.exe`, &inner)
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	_, launches, _ := runner.snapshot()
	if len(launches) != 1 {
		t.Fatalf("expected 1 launch, got %d", len(launches))
	}
	args := launches[0]
	var relayAddr string
	for _, arg := range args {
		if strings.HasPrefix(arg, "--proxy-server=socks5://") {
			relayAddr = strings.TrimPrefix(arg, "--proxy-server=socks5://")
		}
		if arg == "--proxy-server=http://inner.test:3128" || strings.HasPrefix(arg, "--proxy-auth=") {
			t.Fatalf("browser must not dial the inner proxy directly: %v", args)
		}
	}
	if relayAddr == "" || !strings.HasPrefix(relayAddr, "127.0.0.1:") {
		t.Fatalf("missing loopback relay proxy arg: %v", args)
	}
	if !slices.Contains(args, "--blink-settings=imagesEnabled=false") || !slices.Contains(args, "https://ipinfo.io/json") {
		t.Fatalf("global launch flags missing: %v", args)
	}
	if !slices.Contains(args, "https://a.example.com") {
		t.Fatalf("environment tabs missing: %v", args)
	}
	conn, err := net.DialTimeout("tcp", relayAddr, time.Second)
	if err != nil {
		t.Fatalf("relay %s not listening: %v", relayAddr, err)
	}
	_ = conn.Close()
	mu.Lock()
	if gotInner == nil || gotInner.ID != inner.ID || gotOuter == nil || gotOuter.ID != outer.ID {
		t.Fatalf("lookupChain got inner=%+v outer=%+v", gotInner, gotOuter)
	}
	mu.Unlock()
	if res.IP != "203.0.113.5" {
		t.Fatalf("exit IP not propagated through chain: %+v", res)
	}

	// Closing the environment stops the relay and removes its port.
	if err := a.closeCLIProcess(row); err != nil {
		t.Fatalf("close: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		c, derr := net.DialTimeout("tcp", relayAddr, 100*time.Millisecond)
		if derr != nil {
			break
		}
		_ = c.Close()
		if !time.Now().Before(deadline) {
			t.Fatalf("relay still listening after close: %s", relayAddr)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// An environment with no proxy also goes through the global forwarding
	// proxy: the relay is the only proxy hop.
	row2 := envRow{RecordID: 102, ProfileDir: t.TempDir()}
	res2, err := a.launchCLIProcess(row2, `C:\YSbrowser\YSbrowser.exe`, nil)
	if err != nil {
		t.Fatalf("launch unbound env: %v", err)
	}
	_, launches, _ = runner.snapshot()
	if len(launches) != 2 {
		t.Fatalf("expected 2 launches, got %d", len(launches))
	}
	foundLoop := false
	for _, arg := range launches[1] {
		if strings.HasPrefix(arg, "--proxy-server=socks5://127.0.0.1:") {
			foundLoop = true
		}
	}
	if !foundLoop {
		t.Fatalf("unbound env should use the loopback relay: %v", launches[1])
	}
	mu.Lock()
	if gotInner != nil || gotOuter == nil || gotOuter.ID != outer.ID {
		t.Fatalf("unbound lookupChain got inner=%+v outer=%+v", gotInner, gotOuter)
	}
	mu.Unlock()
	if res2.IP != "203.0.113.5" {
		t.Fatalf("unbound env exit IP missing: %+v", res2)
	}
	_ = a.closeCLIProcess(row2)
}

// With no saved config, the production default enables the built-in API on
// first sign-in with a generated key so it runs alongside CLI mode. An
// explicit saved "disabled" choice is respected.
func TestBuiltinAPIModeDefaultOn(t *testing.T) {
	sessionDirOverride = t.TempDir()
	t.Cleanup(func() { sessionDirOverride = "" })

	a := newTestApp()
	a.builtinAPIDefaultOn = true
	port := freeLoopbackPort(t)
	a.builtinAPIDefaultPort = port
	a.loadBuiltinAPI()
	defer a.stopBuiltinAPIServer()

	if !a.builtinAPIRunning.Peek() || !a.builtinAPIEnabled.Peek() {
		t.Fatalf("default-on service not running: running=%v enabled=%v err=%q", a.builtinAPIRunning.Peek(), a.builtinAPIEnabled.Peek(), a.builtinAPIError.Peek())
	}
	cfg, err := loadBuiltinAPIConfig()
	if err != nil || !cfg.Enabled || cfg.Port != port || !strings.HasPrefix(cfg.APIKey, "fgb_") || len(cfg.APIKey) < 32 {
		t.Fatalf("generated default config = %+v err=%v", cfg, err)
	}
	if a.builtinAPIKey.Peek() != cfg.APIKey || a.builtinAPIPort.Peek() != strconv.Itoa(port) {
		t.Fatalf("signals not synced from default config: port=%q key=%q", a.builtinAPIPort.Peek(), a.builtinAPIKey.Peek())
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	if status, body := builtinAPIRequest(t, http.MethodGet, base+"/api/status", cfg.APIKey, nil); status != http.StatusOK || body["apiVersion"] != "v1" {
		t.Fatalf("default-on API status = %d body=%v", status, body)
	}

	// The main-window top bar shows both the CLI mode badge and the
	// built-in API badge while the service is running next to CLI mode.
	a.loggedIn.Set(true)
	tt := ui.NewTester(a.view, 1120, 900)
	defer tt.Close()
	tt.Frame()
	if !tt.HasExactText("命令行模式") || !tt.HasExactText("内建 API") {
		t.Fatalf("top bar should show CLI mode and built-in API together: %v", tt.Texts())
	}

	// Explicitly disabling it is persisted and respected on the next load.
	a.stopBuiltinAPIServer()
	cfg.Enabled = false
	if err := saveBuiltinAPIConfig(cfg); err != nil {
		t.Fatal(err)
	}
	a.builtinAPIDefaultOn = true
	a.builtinAPIDefaultPort = 0
	a.loadBuiltinAPI()
	if a.builtinAPIRunning.Peek() || a.builtinAPIEnabled.Peek() || a.builtinAPIState.Peek() != builtinAPIStateStopped {
		t.Fatalf("saved disabled config was overridden: running=%v enabled=%v state=%q", a.builtinAPIRunning.Peek(), a.builtinAPIEnabled.Peek(), a.builtinAPIState.Peek())
	}
}

// The interface language selector switches every native UI string (including
// MyGo controls and validation messages) between Simplified Chinese and
// English, before and after signing in.
func TestLanguageSwitchChineseEnglish(t *testing.T) {
	sessionDirOverride = t.TempDir()
	t.Cleanup(func() { sessionDirOverride = "" })

	a := newTestApp()
	tt := ui.NewTester(a.view, 1120, 900)
	defer tt.Close()
	a.localeSetter = func(tag string) { tt.SetLocale(tag) }
	tt.Frame()

	// Auth page starts in Simplified Chinese with the language selector.
	if !tt.HasExactText("简体中文") || !tt.HasText("FG-B 指纹浏览器管理") || !tt.HasText("服务器地址") || !tt.HasText("登录") {
		t.Fatalf("auth page default language wrong: %v", tt.Texts())
	}
	a.email.Set("alice@example.com")
	a.password.Set("short")
	tt.Frame()
	if err := tt.Click("登录"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("密码至少 8 位") {
		t.Fatalf("Chinese validation message missing: %v", tt.Texts())
	}

	// Switch to English on the auth page.
	if err := tt.Click("界面语言"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("跟随系统") || !tt.HasText("简体中文") || !tt.HasText("English") {
		t.Fatalf("language options missing: %v", tt.Texts())
	}
	if err := tt.Click("English"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.languageChoice.Peek() != "en" {
		t.Fatalf("language choice = %q, want en", a.languageChoice.Peek())
	}
	for _, want := range []string{"FG-B Fingerprint Browser Manager", "Multi-tenant · Isolated fingerprint profiles · Proxy management", "Server URL", "Email", "Password", "Sign in", "No account? Register", "Language"} {
		if !tt.HasText(want) {
			t.Fatalf("English auth page missing %q: %v", want, tt.Texts())
		}
	}
	for _, unwanted := range []string{"服务器地址", "租户名称（可选）", "密码至少 8 位", "没有账号？注册"} {
		if tt.HasText(unwanted) {
			t.Fatalf("Chinese auth text %q still shown in English: %v", unwanted, tt.Texts())
		}
	}
	// Switching language clears the old-language error message.
	if err := tt.Click("Sign in"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Password must be at least 8 characters") {
		t.Fatalf("English validation message missing: %v", tt.Texts())
	}

	// Signed-in UI in English.
	u := apitypes.User{ID: 1, Email: "alice@example.com", TenantName: "Alice Co"}
	pid := int64(7)
	a.user.Set(&u)
	a.loggedIn.Set(true)
	a.ysOnline.Set(true)
	a.ysMessage.Set("CLI mode ready · chrome.exe")
	a.proxies.Set([]apitypes.Proxy{{ID: 7, Name: "US-1", Type: "http", Host: "us.proxy.test", Port: 8080, Username: "u"}})
	a.envs.Set([]envRow{
		{RecordID: 1, Mode: "cli", BrowserID: 3240519, ProfileID: "p1", ProfileName: "env-us", GroupID: 1, GroupName: "shop", ProxyID: &pid, ProxyName: "US-1", Status: 1, LastIP: "1.2.3.4"},
		{RecordID: 2, Mode: "cli", BrowserID: 3240520, ProfileID: "p2", ProfileName: "env-none", Status: 0, Timezone: "Asia/Tokyo", FPSeed: "seed-2"},
	})
	a.tab.Set(0)
	tt.Frame()
	for _, want := range []string{"Home", "Browser profiles", "Groups", "Proxies", "Settings", "Sign out", "CLI mode", "Create profile", "All groups", "Search environments", "All", "Running", "Stopped", "2 environments", "Environment", "Group", "Status", "Fingerprint", "Last exit IP", "Actions", "env-us", "env-none", "Proxy: US-1", "Proxy: None", "Last exit IP: 1.2.3.4", "Ungrouped", "Start", "Close", "Edit", "Delete"} {
		if !tt.HasText(want) {
			t.Fatalf("English environment view missing %q: %v", want, tt.Texts())
		}
	}
	for _, unwanted := range []string{"浏览器窗口", "共 2 个环境", "最近出口 IP：1.2.3.4", "代理：US-1", "未分组", "删除"} {
		if tt.HasText(unwanted) {
			t.Fatalf("Chinese environment text %q still shown in English: %v", unwanted, tt.Texts())
		}
	}

	// Settings, groups, proxies and dialogs in English.
	a.tab.Set(2)
	tt.Frame()
	for _, want := range []string{"Language", "Choose the language of the desktop interface and messages. Changes take effect immediately.", "YSBrowser settings", "Save and refresh", "CLI mode (modified YSbrowser)", "Only CLI mode is used; this app's built-in API mode runs alongside it with no switching.", "YSbrowser executable path", "Profiles root folder (optional)", "Built-in API mode", "Enable built-in API service", "Save API settings", "Account"} {
		if !tt.HasText(want) {
			t.Fatalf("English settings view missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("Local API (API key)") || tt.HasText("Integration mode") {
		t.Fatalf("commercial Local API switch still shown in English settings: %v", tt.Texts())
	}
	if !tt.HasExactText("English") {
		t.Fatalf("language selector does not show English: %v", tt.Texts())
	}
	a.tab.Set(1)
	tt.Frame()
	for _, want := range []string{"Add proxy", "Search proxies", "1 proxy", "Proxy name", "Address", "Username", "Note", "Test", "Edit", "Delete"} {
		if !tt.HasText(want) {
			t.Fatalf("English proxy view missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"Edit proxy", "Proxy name (optional)", "Proxy type", "Proxy host", "Proxy port", "Proxy username (optional)", "Proxy password (optional)", "Test proxy", "Note (optional)", "Check for duplicates", "Cancel", "OK"} {
		if !tt.HasText(want) {
			t.Fatalf("English proxy dialog missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	a.applyAppGroups([]apitypes.Group{{ID: 5, Name: "shop", Sort: 1, WindowCount: 1}})
	a.tab.Set(4)
	tt.Frame()
	for _, want := range []string{"Window groups", "Add group", "Search groups", "1 group", "Group name", "Sort ↑", "Profiles", "Owner", "Created", "Duplicate", "shop"} {
		if !tt.HasText(want) {
			t.Fatalf("English groups view missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("Add group"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"Group name *", "Sort order *", "Enter a number; smaller numbers appear first.", "Owner *", "Groups belong to the current tenant account. Data is isolated between tenants.", "Cancel", "OK"} {
		if !tt.HasText(want) {
			t.Fatalf("English group dialog missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.askDeleteGroup(a.appGroups.Peek()[0])
	tt.Frame()
	for _, want := range []string{"Confirm deletion", `Deleting group "shop" will ungroup its 1 window. This cannot be undone.`, "Cancel", "Delete"} {
		if !tt.HasText(want) {
			t.Fatalf("English delete dialog missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Switch back to Simplified Chinese from the settings page.
	a.tab.Set(2)
	tt.Frame()
	if err := tt.Click("Language"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("简体中文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.languageChoice.Peek() != "zh-Hans" {
		t.Fatalf("language choice = %q, want zh-Hans", a.languageChoice.Peek())
	}
	for _, want := range []string{"界面语言", "YSBrowser 设置", "保存并刷新", "当前仅支持命令行模式；本项目内建 API 模式与它同时运行，无需切换。", "内建 API 模式", "启用内建 API 服务", "保存 API 设置", "账号"} {
		if !tt.HasText(want) {
			t.Fatalf("Chinese settings view missing %q after switching back: %v", want, tt.Texts())
		}
	}
	for _, unwanted := range []string{"YSBrowser settings", "Save and refresh", "Built-in API mode"} {
		if tt.HasText(unwanted) {
			t.Fatalf("English text %q still shown after switching back: %v", unwanted, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

// The browser-profile list supports per-row selection, select all over the
// visible rows (with mixed state), clearing, and batch start/close.
func TestEnvironmentBatchSelectionAndActions(t *testing.T) {
	sessionDirOverride = t.TempDir()
	t.Cleanup(func() { sessionDirOverride = "" })

	st, err := store.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(api.New(st))
	t.Cleanup(func() {
		srv.Close()
		st.Close()
	})
	ctx := context.Background()
	cl := newClient(srv.URL, "")
	auth, err := cl.Register(ctx, "batch@example.com", "password123", "Batch Co")
	if err != nil {
		t.Fatal(err)
	}
	cl.SetToken(auth.Token)
	profilesRoot := t.TempDir()
	exePath := `C:\YSbrowser\YSbrowser.exe`
	if _, err := cl.UpdateSettings(ctx, "cli", "", exePath, profilesRoot); err != nil {
		t.Fatal(err)
	}
	me, err := cl.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"env-a", "env-b", "env-c"}
	ids := make(map[string]int64, len(names))
	for i, name := range names {
		saved, err := cl.UpsertEnvironment(ctx, apitypes.Environment{
			Mode: "cli", BrowserID: int64(1700000000300 + i), ProfileID: "p-" + name, ProfileName: name,
			ProfileDir: filepath.Join(profilesRoot, name), Timezone: "Asia/Shanghai", Lang: "zh-CN",
		})
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = saved.ID
	}

	a := newTestApp()
	a.SetExec(func(f func()) { f() })
	a.api = cl
	a.serverURL.Set(srv.URL)
	a.applyUser(me)
	a.loggedIn.Set(true)
	a.ysOnline.Set(true)
	runner := &fakeProcRunner{}
	a.startProc = runner.start
	records, err := cl.ListEnvironments(ctx)
	if err != nil {
		t.Fatal(err)
	}
	a.applyProxies(nil)
	a.applyEnvs(cliRowsFromRecords(records, a))
	tt := ui.NewTester(a.view, 1120, 900)
	defer tt.Close()
	a.tab.Set(0)
	tt.Frame()

	if !tt.HasText("共 3 个环境") || tt.HasText("批量启动") || tt.HasText("批量关闭") {
		t.Fatalf("initial selection UI wrong: %v", tt.Texts())
	}
	if _, ok := tt.AccessNamed("全选"); !ok {
		t.Fatalf("select-all header checkbox is not named 全选: %+v", tt.AccessAll())
	}

	// Select two rows individually.
	if err := tt.Click("选择环境 env-a"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("选择环境 env-b"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !drain(tt, func() bool { return a.envSelectAll.Peek() == ui.CheckMixed }) {
		t.Fatalf("select-all state = %v, want mixed", a.envSelectAll.Peek())
	}
	statusOf := func(id int64) int {
		for _, r := range a.envs.Peek() {
			if r.RecordID == id {
				return r.Status
			}
		}
		return -1
	}
	if got := a.selectedEnvRows(); len(got) != 2 || !slices.ContainsFunc(got, func(r envRow) bool { return r.ProfileName == "env-a" }) || !slices.ContainsFunc(got, func(r envRow) bool { return r.ProfileName == "env-b" }) {
		t.Fatalf("selected rows = %+v", got)
	}
	for _, want := range []string{"已选择 2 个环境", "批量启动", "批量关闭", "取消选择"} {
		if !tt.HasText(want) {
			t.Fatalf("batch bar missing %q: %v", want, tt.Texts())
		}
	}

	// Batch start launches only the two selected stopped environments.
	if err := tt.Click("批量启动"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		return len(a.envs.Peek()) == 3 && statusOf(ids["env-a"]) == 1 && statusOf(ids["env-b"]) == 1 && statusOf(ids["env-c"]) == 0 && a.procs.running(ids["env-a"]) && a.procs.running(ids["env-b"])
	}) {
		t.Fatalf("batch start did not finish: envs=%+v procs=%v", a.envs.Peek(), a.procs.ids())
	}
	_, args, procs := runner.snapshot()
	if len(procs) != 2 || procs[0].wasKilled() || procs[1].wasKilled() {
		t.Fatalf("fake runner after batch start: procs=%d", len(procs))
	}
	var parts []string
	for _, a := range args {
		parts = append(parts, strings.Join(a, " "))
	}
	joined := strings.Join(parts, " ")
	if !strings.Contains(joined, "env-a") || !strings.Contains(joined, "env-b") || strings.Contains(joined, "env-c") {
		t.Fatalf("unexpected batch start args: %v", args)
	}
	recs, _ := cl.ListEnvironments(ctx)
	statusByID := map[int64]int{}
	for _, r := range recs {
		statusByID[r.ID] = r.Status
	}
	if statusByID[ids["env-a"]] != 1 || statusByID[ids["env-b"]] != 1 || statusByID[ids["env-c"]] != 0 {
		t.Fatalf("server statuses after batch start = %v", statusByID)
	}
	for _, name := range []string{"env-a", "env-b"} {
		if _, ok := a.procs.getCDP(ids[name]); !ok {
			t.Fatalf("missing batch CDP for %s", name)
		}
	}
	if !tt.HasText("已启动 2 个环境") {
		t.Fatalf("batch start toast missing: %v", tt.Texts())
	}

	// Header checkbox with mixed state selects all visible rows.
	if err := tt.Click("全选"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		return a.envSelectAll.Peek() == ui.CheckOn && len(a.selectedEnvRows()) == 3
	}) {
		t.Fatalf("select all failed: state=%v selected=%d", a.envSelectAll.Peek(), len(a.selectedEnvRows()))
	}
	if !tt.HasText("已选择 3 个环境") {
		t.Fatalf("selected count after select all missing: %v", tt.Texts())
	}

	// Batch close stops the two running environments and leaves env-c stopped.
	if err := tt.Click("批量关闭"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		_, _, ps := runner.snapshot()
		return len(ps) == 2 && ps[0].wasKilled() && ps[1].wasKilled() && len(a.procs.ids()) == 0 && statusOf(ids["env-a"]) == 0 && statusOf(ids["env-b"]) == 0 && statusOf(ids["env-c"]) == 0
	}) {
		t.Fatalf("batch close did not finish: envs=%+v procs=%v", a.envs.Peek(), a.procs.ids())
	}
	recs, _ = cl.ListEnvironments(ctx)
	statusByID = map[int64]int{}
	for _, r := range recs {
		statusByID[r.ID] = r.Status
	}
	if statusByID[ids["env-a"]] != 0 || statusByID[ids["env-b"]] != 0 || statusByID[ids["env-c"]] != 0 {
		t.Fatalf("server statuses after batch close = %v", statusByID)
	}
	if !tt.HasText("已关闭 2 个环境") {
		t.Fatalf("batch close toast missing: %v", tt.Texts())
	}

	// Clicking the checked header box again clears every row.
	if err := tt.Click("全选"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		return a.envSelectAll.Peek() == ui.CheckOff && len(a.selectedEnvRows()) == 0
	}) {
		t.Fatalf("clear all failed: state=%v selected=%d", a.envSelectAll.Peek(), len(a.selectedEnvRows()))
	}
	if tt.HasText("批量启动") || tt.HasText("批量关闭") {
		t.Fatalf("batch bar still shown with no selection: %v", tt.Texts())
	}

	// "Select all" only selects rows visible under the current filter.
	a.envQuery.Set("env-c")
	tt.Frame()
	if !tt.HasText("共 1 个环境") || a.envSelectAll.Peek() != ui.CheckOff {
		t.Fatalf("filtered view wrong: count state=%v", a.envSelectAll.Peek())
	}
	if err := tt.Click("全选"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		return a.envSelectAll.Peek() == ui.CheckOn && len(a.selectedEnvRows()) == 1 && a.selectedEnvRows()[0].ProfileName == "env-c"
	}) {
		t.Fatalf("filtered select all selected %+v", a.selectedEnvRows())
	}
	a.envQuery.Set("")
	tt.Frame()
	if !tt.HasText("已选择 1 个环境") {
		t.Fatalf("selection lost after clearing filter: %v", tt.Texts())
	}

	// Clearing selection hides the batch bar; closing with a stopped selection
	// explains there is nothing running.
	if err := tt.Click("取消选择"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool { return len(a.selectedEnvRows()) == 0 && !tt.HasText("批量启动") }) {
		t.Fatalf("clear selection failed: selected=%d", len(a.selectedEnvRows()))
	}
	if err := tt.Click("选择环境 env-a"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("批量关闭"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("选中的环境均未在运行") {
		t.Fatalf("nothing-to-close message missing: %v", tt.Texts())
	}

	// Batch delete asks for confirmation, cancels safely, then stops a running
	// selected environment and removes the selected records and profile dirs.
	dirs := map[string]string{}
	for _, r := range a.envs.Peek() {
		dirs[r.ProfileName] = r.ProfileDir
		if err := os.MkdirAll(r.ProfileDir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.Click("批量启动"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool { return a.procs.running(ids["env-a"]) && statusOf(ids["env-a"]) == 1 }) {
		t.Fatalf("single selected start for delete failed: %+v", a.envs.Peek())
	}
	if err := tt.Click("选择环境 env-b"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("批量删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("确认删除") || !tt.HasText("将删除选中的 2 个环境、服务端记录和本地 profile 目录（运行中的会先关闭），不可恢复。") {
		t.Fatalf("batch delete dialog missing: %v", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.envs.Peek()) != 3 || !tt.HasText("已选择 2 个环境") {
		t.Fatalf("canceled batch delete changed state: envs=%d", len(a.envs.Peek()))
	}
	if err := tt.Click("批量删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("确认删除"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		rows := a.envs.Peek()
		return !a.busy.Peek() && len(rows) == 1 && rows[0].ProfileName == "env-c" &&
			len(a.selectedEnvRows()) == 0 && len(a.procs.ids()) == 0
	}) {
		t.Fatalf("batch delete did not finish: envs=%+v selected=%d procs=%v err=%q", a.envs.Peek(), len(a.selectedEnvRows()), a.procs.ids(), a.envError.Peek())
	}
	_, _, allProcs := runner.snapshot()
	if len(allProcs) != 3 || !allProcs[2].wasKilled() {
		t.Fatalf("running selected env not stopped before delete: procs=%d", len(allProcs))
	}
	recsAfterDelete, err := cl.ListEnvironments(ctx)
	if err != nil || len(recsAfterDelete) != 1 || recsAfterDelete[0].ProfileName != "env-c" {
		t.Fatalf("server records after batch delete = %+v err=%v", recsAfterDelete, err)
	}
	for _, name := range []string{"env-a", "env-b"} {
		if _, err := os.Stat(dirs[name]); !os.IsNotExist(err) {
			t.Fatalf("profile dir for %s not removed: %v", name, err)
		}
	}
	if st, err := os.Stat(dirs["env-c"]); err != nil || !st.IsDir() {
		t.Fatalf("unselected env-c dir should remain: %v", err)
	}
	if !tt.HasText("已删除 2 个环境") {
		t.Fatalf("batch delete toast missing: %v", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

func TestCLIEnvironmentLifecycle(t *testing.T) {
	sessionDirOverride = t.TempDir()
	t.Cleanup(func() { sessionDirOverride = "" })

	st, err := store.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(api.New(st))
	t.Cleanup(func() {
		srv.Close()
		st.Close()
	})

	ctx := context.Background()
	cl := newClient(srv.URL, "")
	auth, err := cl.Register(ctx, "cli@example.com", "password123", "CLI Co")
	if err != nil {
		t.Fatal(err)
	}
	cl.SetToken(auth.Token)
	proxy, err := cl.CreateProxy(ctx, apitypes.Proxy{
		Name: "US-1", Type: "http", Host: "us.proxy.test", Port: 8080, Username: "user", Password: "pass",
	})
	if err != nil {
		t.Fatal(err)
	}

	profilesRoot := t.TempDir()
	exePath := `C:\YSbrowser\YSbrowser.exe`

	a := NewApp()
	a.needRestore = false
	a.SetExec(func(f func()) { f() })
	a.api = cl
	a.serverURL.Set(srv.URL)
	a.applyUser(auth.User)
	a.loggedIn.Set(true)
	runner := &fakeProcRunner{}
	a.startProc = runner.start
	lookupCalls := 0
	a.lookupExit = func(ctx context.Context, p apitypes.Proxy) (proxyExitInfo, error) {
		lookupCalls++
		if p.ID != proxy.ID {
			t.Errorf("exit lookup used proxy %d, want %d", p.ID, proxy.ID)
		}
		return proxyExitInfo{IP: "203.0.113.9", Location: "Seattle, US"}, nil
	}

	tt := ui.NewTester(a.view, 1120, 780)
	defer tt.Close()
	tt.Frame()

	if !tt.HasText("命令行模式") {
		t.Fatalf("CLI mode badge missing: %v", tt.Texts())
	}

	// Settings in CLI mode: no API key field, save path and profiles root.
	a.tab.Set(2)
	tt.Frame()
	for _, want := range []string{"命令行模式（魔改 YSbrowser）", "YSbrowser 执行文件路径", "Profiles 根目录（可选）"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in CLI settings: %v", want, tt.Texts())
		}
	}
	if tt.HasText("Local API（API Key）") || tt.HasText("接入模式") || tt.HasText("YSBrowser.exe 路径") {
		t.Fatalf("commercial Local API switch or fields should be removed: %v", tt.Texts())
	}
	if !tt.HasText("当前仅支持命令行模式；本项目内建 API 模式与它同时运行，无需切换。") {
		t.Fatalf("missing fixed-CLI settings note: %v", tt.Texts())
	}
	a.ysPath.Set(exePath)
	a.profilesDir.Set(profilesRoot)
	tt.Frame()
	if err := tt.Click("保存并刷新"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool { return !a.busy.Peek() && a.ysOnline.Peek() }) {
		t.Fatalf("save/refresh did not finish: msg=%q err=%q", a.ysMessage.Peek(), a.settingsError.Peek())
	}
	me, err := cl.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if me.YSMode != "cli" || me.YSPath != exePath || me.ProfilesDir != profilesRoot {
		t.Fatalf("settings not persisted: %+v", me)
	}
	if !drain(tt, func() bool { return len(a.proxies.Peek()) == 1 }) {
		t.Fatalf("proxies not loaded after refresh")
	}

	// Edit proxy through the UI dialog.
	a.tab.Set(1)
	tt.Frame()
	if err := tt.Click("编辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("编辑代理") || a.pName.Peek() != "US-1" || a.pHost.Peek() != "us.proxy.test" || a.pPort.Peek() != "8080" || a.pUser.Peek() != "user" || a.pPass.Peek() != "pass" {
		t.Fatalf("edit proxy dialog not prefilled: name=%q host=%q port=%q", a.pName.Peek(), a.pHost.Peek(), a.pPort.Peek())
	}
	a.pName.Set("US-1-edited")
	a.pHost.Set("us2.proxy.test")
	a.pPort.Set("9090")
	tt.Frame()
	if err := tt.Click("确定"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		ps := a.proxies.Peek()
		return !a.busy.Peek() && !a.showProxyDialog.Peek() && len(ps) == 1 && ps[0].Name == "US-1-edited"
	}) {
		t.Fatalf("proxy edit did not finish: err=%q proxies=%+v", a.proxyError.Peek(), a.proxies.Peek())
	}
	proxy = a.proxies.Peek()[0]
	if proxy.ID == 0 || proxy.Host != "us2.proxy.test" || proxy.Port != 9090 || proxy.Username != "user" || proxy.Password != "pass" {
		t.Fatalf("proxy not updated: %+v", proxy)
	}
	serverProxies, err := cl.ListProxies(ctx)
	if err != nil || len(serverProxies) != 1 || serverProxies[0].Name != "US-1-edited" || serverProxies[0].Host != "us2.proxy.test" || serverProxies[0].Port != 9090 {
		t.Fatalf("proxy update not persisted: %+v err=%v", serverProxies, err)
	}

	// Back to environments and create a local profile.
	a.tab.Set(0)
	tt.Frame()
	if err := tt.Click("创建窗口"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("创建窗口") || !tt.HasText("指纹种子 fpseed") || tt.HasText("可选，留空自动生成") {
		t.Fatalf("CLI env dialog not shown correctly: %v", tt.Texts())
	}
	for _, want := range []string{"指纹设置", "浏览器与系统", "浏览器", "YSbrowser（魔改 Chromium）", "浏览器内核版本", "设备", "Android", "iOS", "操作系统", "Windows", "操作系统版本", "User Agent", "Chrome/154.0.0.0", "换一换"} {
		if !tt.HasText(want) {
			t.Fatalf("fingerprint dialog missing %q: %v", want, tt.Texts())
		}
	}
	// The dialog is one continuous scrolling page; the rail items are anchor
	// links like #fragments that jump to their section and highlight it.
	for _, want := range []string{"基础设置", "选择分组", "指纹设置", "浏览器与系统", "区域与网络", "打开指定网址", "高级设置", "附加启动参数（可选）"} {
		if !tt.HasText(want) {
			t.Fatalf("single-page dialog missing section content %q: %v", want, tt.Texts())
		}
	}
	if a.envDialogTab.Peek() != 0 || a.envDialogScroll.Y() != 0 {
		t.Fatalf("dialog should open at top: tab=%d y=%v", a.envDialogTab.Peek(), a.envDialogScroll.Y())
	}
	if err := tt.Click("区域与网络"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool { return a.envDialogTab.Peek() == 2 && a.envDialogScroll.Y() > 0 }) {
		t.Fatalf("region anchor did not scroll: tab=%d y=%v", a.envDialogTab.Peek(), a.envDialogScroll.Y())
	}
	regionY := a.envDialogScroll.Y()
	if err := tt.Click("高级设置"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool { return a.envDialogTab.Peek() == 3 && a.envDialogScroll.Y() >= regionY }) {
		t.Fatalf("advanced anchor did not scroll: tab=%d y=%v regionY=%v", a.envDialogTab.Peek(), a.envDialogScroll.Y(), regionY)
	}
	advancedY := a.envDialogScroll.Y()
	if err := tt.Click("指纹设置"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		return a.envDialogTab.Peek() == 1 && a.envDialogScroll.Y() > 0 && a.envDialogScroll.Y() <= regionY
	}) {
		t.Fatalf("fingerprint anchor did not scroll: tab=%d y=%v regionY=%v", a.envDialogTab.Peek(), a.envDialogScroll.Y(), regionY)
	}
	if err := tt.Click("基础设置"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool { return a.envDialogTab.Peek() == 0 && a.envDialogScroll.Y() == 0 }) {
		t.Fatalf("basic anchor did not return to top: tab=%d y=%v", a.envDialogTab.Peek(), a.envDialogScroll.Y())
	}
	_ = advancedY
	if tt.HasText("需先在 YSBrowser 中创建分组") {
		t.Fatalf("CLI dialog should not require YSBrowser groups")
	}
	a.envName.Set("cli-shop")
	a.envFPSeed.Set("seed-1")
	a.envChromeVersion.Set("148")
	a.envPlatformVersion.Set("15.0.0")
	a.envTimezone.Set("Asia/Shanghai")
	a.envLang.Set("zh-CN")
	a.envTabs.Set("https://example.com")
	a.envExtraArgs.Set("--window-size=1280,800")
	tt.Frame()
	if !tt.HasText("Chrome/148.0.0.0") {
		t.Fatalf("UA preview did not follow core version: %v", tt.Texts())
	}
	// Invalid version text is rejected before creating the record.
	a.envChromeVersion.Set("abc")
	tt.Frame()
	if err := tt.Click("创建"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("内核版本格式无效：请填写 1-4 段数字，例如 148 或 148.0.0.0") || !a.showEnvDialog.Peek() {
		t.Fatalf("invalid core version not rejected: err=%q", a.envError.Peek())
	}
	a.envChromeVersion.Set("148")
	tt.Frame()
	if err := tt.Click("创建"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		return !a.busy.Peek() && len(a.envs.Peek()) == 1 && !a.showEnvDialog.Peek()
	}) {
		t.Fatalf("CLI create did not finish: err=%q busy=%v envs=%d", a.envError.Peek(), a.busy.Peek(), len(a.envs.Peek()))
	}
	row := a.envs.Peek()[0]
	if row.Mode != "cli" || row.FPSeed != "seed-1" || row.Timezone != "Asia/Shanghai" ||
		row.Lang != "zh-CN" || row.AcceptLang != "zh-CN,zh" || row.ProxyID == nil || *row.ProxyID != proxy.ID ||
		row.BrowserVersion != "148" || row.PlatformVersion != "15.0.0" {
		t.Fatalf("unexpected CLI row: %+v", row)
	}
	if !strings.HasPrefix(row.ProfileDir, profilesRoot) {
		t.Fatalf("profile dir outside root: %s", row.ProfileDir)
	}
	if st, err := os.Stat(row.ProfileDir); err != nil || !st.IsDir() {
		t.Fatalf("profile dir not created: %v", err)
	}
	recs, err := cl.ListEnvironments(ctx)
	if err != nil || len(recs) != 1 || recs[0].Mode != "cli" || recs[0].FPSeed != "seed-1" ||
		recs[0].ProfileDir != row.ProfileDir || recs[0].ProxyName != "US-1-edited" ||
		recs[0].BrowserVersion != "148" || recs[0].PlatformVersion != "15.0.0" {
		t.Fatalf("server CLI record mismatch: %+v err=%v", recs, err)
	}
	if !tt.HasText("cli-shop") || !tt.HasText("种子 seed-1") || !tt.HasText("目录："+row.ProfileDir) {
		t.Fatalf("CLI row not rendered: %v", tt.Texts())
	}

	// Edit environment config through the UI dialog; profile dir stays.
	oldProfileDir := row.ProfileDir
	if err := tt.Click("编辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("编辑窗口") || !tt.HasText("保存修改") {
		t.Fatalf("edit env dialog not shown: %v", tt.Texts())
	}
	if a.envName.Peek() != "cli-shop" || a.envFPSeed.Peek() != "seed-1" || a.envTimezone.Peek() != "Asia/Shanghai" ||
		a.envLang.Peek() != "zh-CN" || a.envTabs.Peek() != "https://example.com" || a.envExtraArgs.Peek() != "--window-size=1280,800" ||
		a.envChromeVersion.Peek() != "148" || a.envPlatformVersion.Peek() != "15.0.0" {
		t.Fatalf("edit env dialog not prefilled: %q %q %q %q %q %q %q %q", a.envName.Peek(), a.envFPSeed.Peek(), a.envTimezone.Peek(), a.envLang.Peek(), a.envTabs.Peek(), a.envExtraArgs.Peek(), a.envChromeVersion.Peek(), a.envPlatformVersion.Peek())
	}
	a.envName.Set("cli-shop-2")
	a.envFPSeed.Set("seed-2")
	a.envChromeVersion.Set("149")
	a.envPlatformVersion.Set("10.0.0")
	a.envTimezone.Set("Europe/London")
	a.envLang.Set("en-US")
	a.envTabs.Set("https://edited.example.com")
	a.envExtraArgs.Set("--window-size=1440,900")
	tt.Frame()
	if err := tt.Click("保存修改"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		rows := a.envs.Peek()
		return !a.busy.Peek() && !a.showEnvDialog.Peek() && len(rows) == 1 && rows[0].ProfileName == "cli-shop-2"
	}) {
		t.Fatalf("env edit did not finish: err=%q envs=%+v", a.envError.Peek(), a.envs.Peek())
	}
	row = a.envs.Peek()[0]
	if row.ProfileName != "cli-shop-2" || row.FPSeed != "seed-2" || row.Timezone != "Europe/London" ||
		row.Lang != "en-US" || row.AcceptLang != "en-US,en" || row.Tabs != "https://edited.example.com" ||
		row.ExtraArgs != "--window-size=1440,900" || row.ProfileDir != oldProfileDir || row.ProxyID == nil || *row.ProxyID != proxy.ID ||
		row.BrowserVersion != "149" || row.PlatformVersion != "10.0.0" {
		t.Fatalf("unexpected CLI row after edit: %+v", row)
	}
	recs, err = cl.ListEnvironments(ctx)
	if err != nil || len(recs) != 1 || recs[0].ProfileName != "cli-shop-2" || recs[0].FPSeed != "seed-2" ||
		recs[0].Timezone != "Europe/London" || recs[0].Lang != "en-US" || recs[0].AcceptLang != "en-US,en" ||
		recs[0].Tabs != "https://edited.example.com" || recs[0].ExtraArgs != "--window-size=1440,900" ||
		recs[0].ProfileDir != oldProfileDir || recs[0].ProxyName != "US-1-edited" ||
		recs[0].BrowserVersion != "149" || recs[0].PlatformVersion != "10.0.0" {
		t.Fatalf("server CLI config not updated: %+v err=%v", recs, err)
	}

	// Start: direct exe launch with proxy/fingerprint args, no API key.
	if err := tt.Click("启动"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		rows := a.envs.Peek()
		return len(rows) == 1 && rows[0].Status == 1 && rows[0].LastIP == "203.0.113.9"
	}) {
		t.Fatalf("CLI start did not update UI: %+v", a.envs.Peek())
	}
	exe, calls, procs := runner.snapshot()
	if exe != exePath || len(calls) != 1 || len(procs) != 1 {
		t.Fatalf("unexpected launch: exe=%q calls=%d procs=%d", exe, len(calls), len(procs))
	}
	args := calls[0]
	for _, want := range []string{
		"--user-data-dir=" + row.ProfileDir,
		"--fpseed=seed-2",
		"--timezone=Europe/London",
		"--lang=en-US",
		"--accept-lang=en-US,en",
		"--chrome-version=149",
		"--platformversion=10.0.0",
		defaultWebRTCPolicyArg,
		"--proxy-server=http://us2.proxy.test:9090",
		"--proxy-auth=user:pass",
		"https://edited.example.com",
		"--window-size=1440,900",
	} {
		if !slices.Contains(args, want) {
			t.Errorf("missing launch arg %q in %v", want, args)
		}
	}
	if hasArgPrefix(args, "--api-key") {
		t.Fatalf("CLI launch must not use --api-key: %v", args)
	}
	if !slices.Contains(args, "--remote-debugging-port=0") {
		t.Fatalf("UI launch missing CDP: %v", args)
	}
	if _, ok := a.procs.getCDP(row.RecordID); !ok {
		t.Fatal("manual launch did not register CDP")
	}
	if lookupCalls != 1 {
		t.Fatalf("exit lookup calls = %d, want 1", lookupCalls)
	}
	if !tt.HasText("最近出口 IP：203.0.113.9") || !tt.HasText("运行中") {
		t.Fatalf("running state not rendered: %v", tt.Texts())
	}
	if !drain(tt, func() bool {
		rs, err := cl.ListEnvironments(ctx)
		return err == nil && len(rs) == 1 && rs[0].Status == 1 && rs[0].LastIP == "203.0.113.9"
	}) {
		t.Fatalf("server state not updated after start")
	}

	// Stop: kills the tracked process.
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		rows := a.envs.Peek()
		return len(rows) == 1 && rows[0].Status == 0 && procs[0].wasKilled()
	}) {
		t.Fatalf("CLI stop did not update UI: %+v killed=%v", a.envs.Peek(), procs[0].wasKilled())
	}
	if !procs[0].wasKilled() {
		t.Fatalf("process was not killed on close")
	}
	if !drain(tt, func() bool {
		rs, err := cl.ListEnvironments(ctx)
		return err == nil && len(rs) == 1 && rs[0].Status == 0
	}) {
		t.Fatalf("server state not updated after close")
	}

	// Start again, then delete while running: process killed, record and
	// profile directory removed.
	if err := tt.Click("启动"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool {
		_, cs, _ := runner.snapshot()
		rows := a.envs.Peek()
		return len(cs) == 2 && len(rows) == 1 && rows[0].Status == 1
	}) {
		t.Fatalf("second start did not happen")
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("将删除环境「cli-shop-2」、服务端记录和本地 profile 目录") {
		t.Fatalf("CLI delete dialog not shown: %v", tt.Texts())
	}
	if err := tt.Click("确认删除"); err != nil {
		t.Fatal(err)
	}
	if !drain(tt, func() bool { return !a.busy.Peek() && len(a.envs.Peek()) == 0 }) {
		t.Fatalf("CLI delete did not finish: envs=%d", len(a.envs.Peek()))
	}
	_, _, procs2 := runner.snapshot()
	if len(procs2) != 2 || !procs2[1].wasKilled() {
		t.Fatalf("running process not killed on delete: procs=%d", len(procs2))
	}
	if _, err := os.Stat(row.ProfileDir); !os.IsNotExist(err) {
		t.Fatalf("profile dir was not removed: %v", err)
	}
	if !drain(tt, func() bool {
		rs, err := cl.ListEnvironments(ctx)
		return err == nil && len(rs) == 0
	}) {
		t.Fatalf("server record not deleted")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}
