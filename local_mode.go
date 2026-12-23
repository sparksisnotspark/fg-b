package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"fg-b/internal/api"
	"fg-b/internal/store"
)

// Local no-login mode: the desktop app starts its own multi-tenant HTTP API
// on a random loopback port, backed by a SQLite database in the user config
// directory, and signs in a fixed local account automatically.
const (
	localAccountEmail    = "local@fg-b.local"
	localAccountPassword = "fg-b-local-password"
	localAccountTenant   = "本地模式"
)

type localAppServer struct {
	ln      net.Listener
	srv     *http.Server
	st      *store.Store
	baseURL string
}

// localDBPath keeps the local-mode database beside session.json and
// builtin-api.json, under the same test override directory.
func localDBPath() (string, error) {
	sp, err := sessionPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(sp), "local.db"), nil
}

// startLocalAppServer starts the embedded API and signs the app in as the
// local account. It returns the server so main can shut it down on exit.
func startLocalAppServer(a *App) (*localAppServer, error) {
	dbPath, err := localDBPath()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return nil, err
	}
	st, err := store.Open(dbPath)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	srv := &http.Server{Handler: api.New(st), ReadHeaderTimeout: 10 * time.Second}
	s := &localAppServer{
		ln:      ln,
		srv:     srv,
		st:      st,
		baseURL: "http://" + ln.Addr().String(),
	}
	go func() { _ = srv.Serve(ln) }()
	if err := s.autoLogin(a); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func (s *localAppServer) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.srv.Shutdown(ctx)
	_ = s.ln.Close()
	return s.st.Close()
}

// bundledKernelPath returns the YSbrowser executable shipped next to the app
// by the installer, or "" when this build has no bundled kernel.
func bundledKernelPath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(exe)
	for _, rel := range []string{
		filepath.Join("Chrome-bin", "YSbrowser.exe"),
		filepath.Join("Chrome-bin", "chrome.exe"),
		filepath.Join("resources", "Chrome-bin", "YSbrowser.exe"),
		filepath.Join("resources", "Chrome-bin", "chrome.exe"),
	} {
		p := filepath.Join(dir, rel)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

// autoLogin registers the local account on first run and logs in on later
// runs, then wires the app to the embedded server.
func (s *localAppServer) autoLogin(a *App) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cl := newClient(s.baseURL, "")
	resp, err := cl.Register(ctx, localAccountEmail, localAccountPassword, localAccountTenant)
	if err != nil {
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Status != http.StatusConflict {
			return err
		}
		resp, err = cl.Login(ctx, localAccountEmail, localAccountPassword)
		if err != nil {
			return err
		}
	}
	a.api = newClient(s.baseURL, resp.Token)
	a.serverURL.Set(s.baseURL)
	a.localMode = true
	// The view calls restore() once; restoreNow triggers the initial refresh
	// for local mode instead of reading a saved session token.
	a.needRestore = true
	a.applyUser(resp.User)
	a.loggedIn.Set(true)
	a.loadBuiltinAPI()
	return nil
}
