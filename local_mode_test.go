package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"fg-b/internal/apitypes"
)

func TestLocalModeAutoLoginAndPersistence(t *testing.T) {
	sessionDirOverride = t.TempDir()
	t.Cleanup(func() { sessionDirOverride = "" })

	a := newTestApp()
	a.SetExec(func(f func()) { f() })
	srv, err := startLocalAppServer(a)
	if err != nil {
		t.Fatal(err)
	}
	if !a.localMode || !a.loggedIn.Peek() || a.api == nil {
		t.Fatalf("local mode not initialized: local=%v loggedIn=%v api=%v", a.localMode, a.loggedIn.Peek(), a.api != nil)
	}
	if u := a.user.Get(); u == nil || u.Email != localAccountEmail {
		t.Fatalf("local user = %+v", u)
	}
	if _, err := os.Stat(filepath.Join(sessionDirOverride, "local.db")); err != nil {
		t.Fatalf("local db missing: %v", err)
	}

	ctx := context.Background()
	if _, err := a.api.CreateProxy(ctx, apitypes.Proxy{Name: "Local proxy", Type: "http", Host: "127.0.0.1", Port: 8080}); err != nil {
		t.Fatal(err)
	}

	// The main view is shown directly, without a login form or logout button.
	tt := ui.NewTester(a.view, 1120, 900)
	defer tt.Close()
	tt.Frame()
	if !drain(tt, func() bool { return len(a.proxies.Peek()) == 1 }) {
		t.Fatalf("local data not refreshed: %+v", a.proxies.Peek())
	}
	if tt.HasExactText("登录") || tt.HasText("退出登录") || tt.HasText("注册") {
		t.Fatalf("login UI should not be visible in local mode: %v", tt.Texts())
	}

	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}

	// Restarting logs into the existing local account and keeps the data.
	a2 := newTestApp()
	a2.SetExec(func(f func()) { f() })
	srv2, err := startLocalAppServer(a2)
	if err != nil {
		t.Fatal(err)
	}
	defer srv2.Close()
	proxies, err := a2.api.ListProxies(ctx)
	if err != nil || len(proxies) != 1 || proxies[0].Name != "Local proxy" {
		t.Fatalf("persisted proxies = %+v err=%v", proxies, err)
	}
}
