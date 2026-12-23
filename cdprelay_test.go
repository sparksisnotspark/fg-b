package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"fg-b/internal/apitypes"
)

func TestBuiltinAPIHostHelpers(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "0.0.0.0", "::", "192.168.1.10", "localhost", "my-host.local"} {
		if !validBindHost(host) {
			t.Errorf("validBindHost(%q) = false", host)
		}
	}
	for _, host := range []string{"", "http://127.0.0.1", "a b", "bad/host", "host:80"} {
		if validBindHost(host) {
			t.Errorf("validBindHost(%q) = true", host)
		}
	}
	if got := normalizeBindHost("  "); got != defaultBuiltinAPIHost {
		t.Fatalf("normalizeBindHost(empty) = %q", got)
	}
	if got := normalizeBindHost("[::1]"); got != "::1" {
		t.Fatalf("normalizeBindHost(ipv6) = %q", got)
	}
	if !isLoopbackHost("localhost") || !isLoopbackHost("127.0.0.1") || !isLoopbackHost("::1") {
		t.Fatal("loopback hosts not recognized")
	}
	if isLoopbackHost("0.0.0.0") || isLoopbackHost("192.168.1.10") {
		t.Fatal("non-loopback host treated as loopback")
	}
	cases := []struct{ bind, request, want string }{
		{"127.0.0.1", "192.168.1.5:54033", "127.0.0.1"},
		{"0.0.0.0", "192.168.1.5:54033", "192.168.1.5"},
		{"192.168.1.5", "", "192.168.1.5"},
		{"0.0.0.0", "", "127.0.0.1"},
	}
	for _, tc := range cases {
		if got := cdpExposedHost(tc.bind, tc.request); got != tc.want {
			t.Errorf("cdpExposedHost(%q, %q) = %q, want %q", tc.bind, tc.request, got, tc.want)
		}
	}
}

func TestBuiltinAPIRemoteSwitchConfig(t *testing.T) {
	sessionDirOverride = t.TempDir()
	t.Cleanup(func() { sessionDirOverride = "" })

	cfg := normalizeBuiltinAPIConfig(builtinAPIConfig{Enabled: true, Host: "0.0.0.0", Port: 54033, APIKey: "remote-key-123456"})
	if cfg.AllowRemote || cfg.effectiveHost() != defaultBuiltinAPIHost {
		t.Fatalf("remote off effective host = %q allow=%v", cfg.effectiveHost(), cfg.AllowRemote)
	}
	cfg.AllowRemote = true
	if cfg.effectiveHost() != "0.0.0.0" {
		t.Fatalf("remote on effective host = %q", cfg.effectiveHost())
	}

	// A saved non-loopback host is ignored until remote access is enabled.
	port1 := freeLoopbackPort(t)
	if err := saveBuiltinAPIConfig(builtinAPIConfig{Enabled: true, Host: "0.0.0.0", Port: port1, APIKey: "remote-key-123456"}); err != nil {
		t.Fatal(err)
	}
	a := newTestApp()
	a.loadBuiltinAPI()
	if !a.builtinAPIRunning.Peek() || a.builtinAPIRemote.Peek() || a.builtinAPIHost.Peek() != "0.0.0.0" || a.builtinAPI.BindHost() != defaultBuiltinAPIHost {
		t.Fatalf("remote off: running=%v remote=%v host=%q bind=%q", a.builtinAPIRunning.Peek(), a.builtinAPIRemote.Peek(), a.builtinAPIHost.Peek(), a.builtinAPI.BindHost())
	}
	a.stopBuiltinAPIServer()

	// Turning the switch on binds the configured non-loopback address.
	port2 := freeLoopbackPort(t)
	if err := saveBuiltinAPIConfig(builtinAPIConfig{Enabled: true, AllowRemote: true, Host: "0.0.0.0", Port: port2, APIKey: "remote-key-123456"}); err != nil {
		t.Fatal(err)
	}
	a.loadBuiltinAPI()
	defer a.stopBuiltinAPIServer()
	if !a.builtinAPIRunning.Peek() || !a.builtinAPIRemote.Peek() || a.builtinAPI.BindHost() != "0.0.0.0" {
		t.Fatalf("remote on: running=%v remote=%v bind=%q err=%q", a.builtinAPIRunning.Peek(), a.builtinAPIRemote.Peek(), a.builtinAPI.BindHost(), a.builtinAPIError.Peek())
	}
}

func TestBuiltinAPINonLoopbackUsesCDPRelay(t *testing.T) {
	sessionDirOverride = t.TempDir()
	t.Cleanup(func() { sessionDirOverride = "" })

	a := newTestApp()
	a.SetExec(func(f func()) { f() })
	runner := &fakeProcRunner{}
	a.startProc = runner.start
	a.lookupExit = func(context.Context, apitypes.Proxy) (proxyExitInfo, error) {
		return proxyExitInfo{}, nil
	}
	exePath := `C:\YSbrowser\YSbrowser.exe`
	a.snapshotUser(apitypes.User{YSPath: exePath})
	row := envRow{
		RecordID: 42, Mode: "cli", BrowserID: 170000000042,
		ProfileID: "relay-env", ProfileName: "relay-env",
		ProfileDir: filepath.Join(t.TempDir(), "relay-env"),
	}
	a.snapshotEnvs([]envRow{row})

	if _, err := a.startBuiltinAPIServer("0.0.0.0", 0, "relay-key-123456"); err != nil {
		t.Fatal(err)
	}
	defer a.stopBuiltinAPIServer()
	if a.builtinAPI.BindHost() != "0.0.0.0" {
		t.Fatalf("bind host = %q", a.builtinAPI.BindHost())
	}

	base := a.builtinAPI.BaseURL()
	status, body := builtinAPIRequest(t, http.MethodPost, base+"/api/browser/open", "relay-key-123456", map[string]any{"environmentId": row.RecordID})
	if status != http.StatusOK {
		t.Fatalf("open = %d body=%v", status, body)
	}
	assertSharedCDP(t, base, body)
	old := body["http"].(string)
	status, body = builtinAPIRequest(t, http.MethodPost, base+"/api/browser/connect", "relay-key-123456", map[string]any{"environmentId": row.RecordID})
	if status != 200 || body["http"] == old {
		t.Fatalf("connect %d %v", status, body)
	}
	assertSharedCDP(t, base, body)
	status, body = builtinAPIRequest(t, http.MethodPost, base+"/api/browser/close/"+strconv.FormatInt(row.RecordID, 10), "relay-key-123456", nil)
	if status != http.StatusOK || body["closed"] != true {
		t.Fatalf("close = %d body=%v", status, body)
	}
	status, _ = builtinAPIRequest(t, http.MethodGet, "http://"+old+"/json/version", "", nil)
	if status != 404 {
		t.Fatalf("stale CDP returned %d", status)
	}
}

func assertSharedCDP(t *testing.T, base string, body map[string]any) {
	t.Helper()
	authority := strings.TrimPrefix(base, "http://")
	_, port, _ := net.SplitHostPort(authority)
	endpoint := body["http"].(string)
	if !strings.HasPrefix(endpoint, authority+"/cdp/") || body["ws"] != "ws://"+endpoint || body["ws"] != body["cdpUrl"] || strconv.Itoa(int(body["debugPort"].(float64))) != port {
		t.Fatalf("CDP fields %v", body)
	}
	status, data := builtinAPIRequest(t, http.MethodGet, "http://"+endpoint+"/json/version/", "", nil)
	if status != 200 || data["webSocketDebuggerUrl"] != body["ws"] {
		t.Fatalf("discovery %d %v", status, data)
	}
}

func TestCDPTicketExpiryAndIsolation(t *testing.T) {
	a := newTestApp()
	c := &builtinAPIController{app: a}
	ctx := context.WithValue(context.Background(), http.LocalAddrContextKey, &net.TCPAddr{Port: 8765})
	for i := int64(1); i <= 2; i++ {
		proc := newFakeBrowserProcess()
		a.procs.set(i, proc)
		info := cdpInfo{Port: 9000 + int(i), Path: "/devtools/browser/test"}
		a.procs.setCDP(i, proc, info)
		endpoint := c.issueCDP(ctx, "127.0.0.1:8765", i, info)
		token := strings.TrimPrefix(endpoint.HTTP, "127.0.0.1:8765/cdp/")
		if i == 1 {
			ticket := c.pending[token]
			ticket.expires = time.Now().Add(-time.Second)
			c.pending[token] = ticket
		} else {
			a.procs.remove(i, proc)
			next := newFakeBrowserProcess()
			a.procs.set(i, next)
			a.procs.setCDP(i, next, cdpInfo{Port: info.Port, Path: "/devtools/browser/replacement"})
		}
		r := httptest.NewRequest("GET", "http://"+endpoint.HTTP+"/json/version", nil)
		r.SetPathValue("ticket", token)
		w := httptest.NewRecorder()
		c.ServeCDP(w, r)
		if w.Code != 404 {
			t.Fatalf("invalid ticket returned %d", w.Code)
		}
	}
}
