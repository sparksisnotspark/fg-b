package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"fg-b/internal/apitypes"
)

func TestCDPRelayForwardsAndCloses(t *testing.T) {
	backend, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = backend.Close() })
	go func() {
		for {
			c, err := backend.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(c)
		}
	}()

	relay, err := startCDPRelay("0.0.0.0", backend.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(relay.Port()))
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("relay echo = %q err=%v", buf, err)
	}

	if err := relay.Close(); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Read(buf); err == nil {
		t.Fatal("active relay connection stayed open after Close")
	}
	_ = conn.Close()
	if c, err := net.DialTimeout("tcp", addr, 300*time.Millisecond); err == nil {
		_ = c.Close()
		t.Fatal("relay still listening after Close")
	}
}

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
	debugPort := int(body["debugPort"].(float64))
	if debugPort <= 0 || debugPort == fakeCDPPort {
		t.Fatalf("debugPort = %d, want relay ephemeral port (not %d)", debugPort, fakeCDPPort)
	}
	wantWS := "ws://127.0.0.1:" + strconv.Itoa(debugPort) + fakeCDPWS
	wantHTTP := "127.0.0.1:" + strconv.Itoa(debugPort)
	if body["ws"] != wantWS || body["http"] != wantHTTP || body["cdpUrl"] != wantWS {
		t.Fatalf("open CDP fields = %v", body)
	}
	if cdp, ok := a.procs.getCDP(row.RecordID); !ok || cdp.Port != debugPort || cdp.WS != wantWS {
		t.Fatalf("tracked CDP = %+v ok=%v", cdp, ok)
	}
	if c, err := net.DialTimeout("tcp", wantHTTP, 2*time.Second); err != nil {
		t.Fatalf("relay not listening at %s: %v", wantHTTP, err)
	} else {
		_ = c.Close()
	}

	status, body = builtinAPIRequest(t, http.MethodPost, base+"/api/browser/close/"+strconv.FormatInt(row.RecordID, 10), "relay-key-123456", nil)
	if status != http.StatusOK || body["closed"] != true {
		t.Fatalf("close = %d body=%v", status, body)
	}
	if c, err := net.DialTimeout("tcp", wantHTTP, 300*time.Millisecond); err == nil {
		_ = c.Close()
		t.Fatal("relay still listening after close")
	}
}
