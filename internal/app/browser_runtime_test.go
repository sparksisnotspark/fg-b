package app

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"fg-b/internal/apitypes"
	"fg-b/internal/browser"
)

// delayedWaitProcess lets a test keep Wait() blocked even after Kill(), to
// reproduce an old process's exit callback arriving after a relaunch.
type delayedWaitProcess struct {
	waitCh chan struct{}
	once   sync.Once
	mu     sync.Mutex
	killed bool
}

func newDelayedWaitProcess() *delayedWaitProcess {
	return &delayedWaitProcess{waitCh: make(chan struct{})}
}

func (p *delayedWaitProcess) Wait() error {
	<-p.waitCh
	return nil
}

func (p *delayedWaitProcess) Kill() error {
	p.mu.Lock()
	p.killed = true
	p.mu.Unlock()
	return nil
}

func (p *delayedWaitProcess) finish() { p.once.Do(func() { close(p.waitCh) }) }

func (p *delayedWaitProcess) isKilled() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.killed
}

func launchTestArgsProxyPort(t *testing.T, args []string) int {
	t.Helper()
	for _, a := range args {
		if strings.HasPrefix(a, "--proxy-server=socks5://127.0.0.1:") {
			port, err := strconv.Atoi(strings.TrimPrefix(a, "--proxy-server=socks5://127.0.0.1:"))
			if err != nil {
				t.Fatalf("invalid local relay proxy arg %q: %v", a, err)
			}
			return port
		}
	}
	t.Fatalf("no socks5 relay arg in %v", args)
	return 0
}

func canDialPort(port int) bool {
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 200*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func setupRelayLaunchApp(t *testing.T) (*App, envRow, *[]*delayedWaitProcess, *[][]string) {
	t.Helper()
	a := newLocalTestApp(t)
	a.lookupChain = func(context.Context, *apitypes.Proxy, *apitypes.Proxy) (browser.ProxyExitInfo, error) {
		return browser.ProxyExitInfo{}, nil
	}
	outer := apitypes.Proxy{ID: 7, Type: "socks5", Host: "127.0.0.1", Port: 10808}
	a.snapshotLaunchConfig(apitypes.LaunchConfig{Enabled: true, ProxyMode: "proxy", ProxyID: outer.ID})
	a.snapshotProxies([]apitypes.Proxy{outer})

	dir := filepath.Join(t.TempDir(), "profile")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	saved, err := a.api.UpsertEnvironment(context.Background(), apitypes.Environment{
		Mode: "cli", BrowserID: 990001, ProfileName: "env-1", ProfileDir: dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	row := envRow{RecordID: saved.ID, Mode: "cli", BrowserID: saved.BrowserID, ProfileName: "env-1", ProfileDir: dir}

	procs := &[]*delayedWaitProcess{}
	allArgs := &[][]string{}
	var mu sync.Mutex
	a.startProc = func(exe string, args []string) (browser.BrowserProcess, error) {
		mu.Lock()
		defer mu.Unlock()
		p := newDelayedWaitProcess()
		*procs = append(*procs, p)
		*allArgs = append(*allArgs, append([]string(nil), args...))
		if err := os.WriteFile(filepath.Join(dir, "DevToolsActivePort"), []byte("9333\n/devtools/browser/test\n"), 0o600); err != nil {
			return nil, err
		}
		return p, nil
	}
	return a, row, procs, allArgs
}

func TestLateOldProcessExitDoesNotKillRelaunchedRelay(t *testing.T) {
	a, row, procs, allArgs := setupRelayLaunchApp(t)

	if _, err := a.launchCLIProcess(row, `C:\YSbrowser\YSbrowser.exe`, nil); err != nil {
		t.Fatalf("first launch: %v", err)
	}
	oldPort := launchTestArgsProxyPort(t, (*allArgs)[0])

	if err := a.closeCLIProcess(row); err != nil {
		t.Fatalf("close: %v", err)
	}
	// Old process's Wait() has NOT returned yet; relaunch immediately.
	if _, err := a.launchCLIProcess(row, `C:\YSbrowser\YSbrowser.exe`, nil); err != nil {
		t.Fatalf("second launch: %v", err)
	}
	newPort := launchTestArgsProxyPort(t, (*allArgs)[1])
	if !canDialPort(newPort) {
		t.Fatalf("new relay port %d not listening right after launch", newPort)
	}
	g2 := (*procs)[1]
	t.Cleanup(func() { _ = g2.Kill(); g2.finish() })

	// Now the old process's Wait() finally returns.
	(*procs)[0].finish()
	for range 10 {
		time.Sleep(20 * time.Millisecond)
		envs, err := a.api.ListEnvironments(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range envs {
			if e.ID == row.RecordID && e.Status != 1 {
				t.Fatalf("old exit reset DB status to %d while relaunched browser is running", e.Status)
			}
		}
	}
	if !canDialPort(newPort) {
		t.Fatalf("new relay on port %d was closed by late exit of old process (old port %d)", newPort, oldPort)
	}
	if a.procs.Get(row.RecordID) != browser.BrowserProcess(g2) {
		t.Fatal("old exit removed the new process from ProcManager")
	}
}

func TestUnexpectedProcessExitClosesItsRelayAndClearsStatus(t *testing.T) {
	a, row, procs, allArgs := setupRelayLaunchApp(t)

	if _, err := a.launchCLIProcess(row, `C:\YSbrowser\YSbrowser.exe`, nil); err != nil {
		t.Fatalf("launch: %v", err)
	}
	port := launchTestArgsProxyPort(t, (*allArgs)[0])
	if !canDialPort(port) {
		t.Fatalf("relay port %d not listening", port)
	}

	// Process exits on its own (crash) without closeCLIProcess.
	(*procs)[0].finish()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		envs, err := a.api.ListEnvironments(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		status := -1
		for _, e := range envs {
			if e.ID == row.RecordID {
				status = e.Status
			}
		}
		if status == 0 && !canDialPort(port) && a.procs.Get(row.RecordID) == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("unexpected exit did not clean status/relay: status/port listening = %v", canDialPort(port))
}

func TestSetCDPFailureKillsProcessAndCleansRelay(t *testing.T) {
	a, row, _, _ := setupRelayLaunchApp(t)
	// Partial DevToolsActivePort keeps waitForDevToolsActivePort polling while
	// the process exits and is removed from tracking before the file completes.
	portFile := filepath.Join(row.ProfileDir, "DevToolsActivePort")
	if err := os.WriteFile(portFile, []byte("partial\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var started *delayedWaitProcess
	relayPortCh := make(chan int, 1)
	a.startProc = func(exe string, args []string) (browser.BrowserProcess, error) {
		started = newDelayedWaitProcess()
		relayPortCh <- launchTestArgsProxyPort(t, args)
		go func() {
			time.Sleep(20 * time.Millisecond)
			started.finish()
			a.procs.Remove(row.RecordID, started)
			time.Sleep(60 * time.Millisecond)
			_ = os.WriteFile(portFile, []byte("9333\n/devtools/browser/test\n"), 0o600)
		}()
		return started, nil
	}
	if _, err := a.launchCLIProcess(row, `C:\YSbrowser\YSbrowser.exe`, nil); err == nil {
		t.Fatal("launch succeeded despite process exiting during CDP setup")
	}
	relayPort := <-relayPortCh
	if !started.isKilled() {
		t.Fatal("launch failure did not kill the browser process on SetCDP failure")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && canDialPort(relayPort) {
		time.Sleep(20 * time.Millisecond)
	}
	if canDialPort(relayPort) {
		t.Fatal("relay was leaked after failed launch")
	}
}

func TestAuthenticatedProxyUsesRelayWithoutArgvCredentials(t *testing.T) {
	a := newLocalTestApp(t)
	a.lookupExit = func(context.Context, apitypes.Proxy) (browser.ProxyExitInfo, error) {
		return browser.ProxyExitInfo{IP: "198.51.100.77"}, nil
	}
	dir := filepath.Join(t.TempDir(), "auth-env")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var gotArgs []string
	a.startProc = func(exe string, args []string) (browser.BrowserProcess, error) {
		gotArgs = append([]string(nil), args...)
		if err := os.WriteFile(filepath.Join(dir, "DevToolsActivePort"), []byte("9334\n/devtools/browser/auth\n"), 0o600); err != nil {
			return nil, err
		}
		return newFakeBrowserProcess(), nil
	}
	proxy := apitypes.Proxy{Type: "http", Host: "proxy.example.com", Port: 8080, Username: "secretuser", Password: "secretpass"}
	row := envRow{RecordID: 88, Mode: "cli", BrowserID: 8801, ProfileDir: dir, ProxyID: &proxy.ID}

	res, err := a.launchCLIProcess(row, `C:\YSbrowser\YSbrowser.exe`, &proxy)
	if err != nil {
		t.Fatalf("launch with authenticated proxy: %v", err)
	}
	t.Cleanup(func() { _ = a.stopProcessTree(row.RecordID) })
	if res.IP != "198.51.100.77" {
		t.Fatalf("exit IP lookup broken: %+v", res)
	}
	var relayPort int
	for _, arg := range gotArgs {
		if strings.HasPrefix(arg, "--proxy-auth") || strings.Contains(arg, "secretuser") || strings.Contains(arg, "secretpass") || strings.Contains(arg, "proxy.example.com") {
			t.Fatalf("proxy secret or upstream address leaked on Chromium argv: %q", arg)
		}
		if strings.HasPrefix(arg, "--proxy-server=socks5://127.0.0.1:") {
			relayPort, _ = strconv.Atoi(strings.TrimPrefix(arg, "--proxy-server=socks5://127.0.0.1:"))
		}
	}
	if relayPort == 0 || !canDialPort(relayPort) {
		t.Fatalf("local relay not passed to Chromium (port=%d): %v", relayPort, gotArgs)
	}
}

func TestLaunchRejectsNonURLTabsFromSavedRecord(t *testing.T) {
	a := newLocalTestApp(t)
	dir := t.TempDir()
	started := false
	a.startProc = func(exe string, args []string) (browser.BrowserProcess, error) {
		started = true
		return nil, nil
	}
	row := envRow{RecordID: 77, Mode: "cli", ProfileDir: dir, Tabs: "https://ok.example --remote-debugging-address=0.0.0.0"}
	if _, err := a.launchCLIProcess(row, `C:\YSbrowser\YSbrowser.exe`, nil); err == nil {
		t.Fatal("launch accepted switch token in saved Tabs")
	}
	if started {
		t.Fatal("browser process was started for invalid tabs")
	}
}
