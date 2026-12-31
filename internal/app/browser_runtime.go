package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"fg-b/internal/apitypes"
	"fg-b/internal/browser"
	proxypkg "fg-b/internal/proxy"
	"fg-b/locales"
)

// browserStateError is a sentinel launch/close state error whose message is
// rendered in the current interface language. The built-in API matches the
// sentinels with errors.Is and maps them to HTTP 409.
type browserStateError struct{ kind string }

func (e *browserStateError) Error() string {
	switch e.kind {
	case "running":
		return locales.RuntimeRunning()
	case "not-running":
		return locales.RuntimeNotRunning()
	default:
		return locales.RuntimeStarting()
	}
}

var (
	errBrowserRunning    = &browserStateError{kind: "running"}
	errBrowserNotRunning = &browserStateError{kind: "not-running"}
	errBrowserStarting   = &browserStateError{kind: "starting"}
)

// setUIContext remembers the window's context so background work (including
// the built-in API server) can apply state changes on the UI goroutine.
func (a *App) setUIContext(c *ui.Context) {
	a.uiCtxMu.Lock()
	a.uiCtx = c
	a.uiCtxMu.Unlock()
}

// postUI runs fn on the UI goroutine via the window that rendered the view.
func (a *App) postUI(fn func()) {
	a.uiCtxMu.RLock()
	c := a.uiCtx
	a.uiCtxMu.RUnlock()
	if c != nil {
		c.Post(fn)
	}
}

// snapshotLaunchConfig records the saved global launch config for background
// readers (built-in API launches and proxy tests).
func (a *App) snapshotLaunchConfig(cfg apitypes.LaunchConfig) {
	a.snapshotMu.Lock()
	a.snapLaunch = normalizeLaunchConfig(cfg)
	a.snapshotMu.Unlock()
}

// readLaunchSnapshot returns the global launch config and current proxies.
func (a *App) readLaunchSnapshot() (apitypes.LaunchConfig, []apitypes.Proxy) {
	a.snapshotMu.RLock()
	defer a.snapshotMu.RUnlock()
	proxies := make([]apitypes.Proxy, len(a.snapProxies))
	copy(proxies, a.snapProxies)
	return a.snapLaunch, proxies
}

// resolveGlobalOuter resolves the global proxy-forwarding setting into one
// outer proxy: a stored proxy record or the Windows system proxy. It returns
// nil when forwarding is disabled.
func resolveGlobalOuter(cfg apitypes.LaunchConfig, proxies []apitypes.Proxy) (*apitypes.Proxy, error) {
	if !cfg.Enabled {
		return nil, nil
	}
	switch cfg.ProxyMode {
	case "system":
		p, err := browser.SystemProxy()
		if err != nil {
			return nil, errors.New(locales.LaunchSystemProxyError(err.Error()))
		}
		return p, nil
	case "proxy":
		if p, ok := browser.FindProxyByID(proxies, cfg.ProxyID); ok {
			cp := p
			return &cp, nil
		}
		return nil, errors.New(locales.LaunchProxyMissing())
	default:
		return nil, nil
	}
}

// snapshotUser records the saved CLI launch settings for the built-in API.
func (a *App) snapshotUser(u apitypes.User) {
	a.snapshotMu.Lock()
	defer a.snapshotMu.Unlock()
	a.snapExePath = strings.TrimSpace(u.YSPath)
}

// snapshotEnvs records the current environment rows for the built-in API.
func (a *App) snapshotEnvs(rows []envRow) {
	cp := make([]envRow, len(rows))
	copy(cp, rows)
	a.snapshotMu.Lock()
	a.snapEnvs = cp
	a.snapshotMu.Unlock()
}

// snapshotProxies records the current proxy list for the built-in API.
func (a *App) snapshotProxies(proxies []apitypes.Proxy) {
	cp := make([]apitypes.Proxy, len(proxies))
	copy(cp, proxies)
	a.snapshotMu.Lock()
	a.snapProxies = cp
	a.snapshotMu.Unlock()
}

// readSnapshot returns copies of the state the built-in API reads.
func (a *App) readSnapshot() (envs []envRow, proxies []apitypes.Proxy, exePath string) {
	a.snapshotMu.RLock()
	defer a.snapshotMu.RUnlock()
	envs = make([]envRow, len(a.snapEnvs))
	copy(envs, a.snapEnvs)
	proxies = make([]apitypes.Proxy, len(a.snapProxies))
	copy(proxies, a.snapProxies)
	return envs, proxies, a.snapExePath
}

// cliLaunchResult carries the exit IP lookup and, for API launches, the
// DevTools/CDP endpoint of the started browser.
type cliLaunchResult struct {
	browser.ProxyExitInfo
	CDP browser.CDPInfo
}

// launchCLIProcess starts the modified YSbrowser for row with the CLI flags,
// tracks the process, queries its exit IP and persists its state. It is shared
// by the desktop UI and the built-in API server.
func (a *App) launchCLIProcess(row envRow, exePath string, proxy *apitypes.Proxy) (cliLaunchResult, error) {
	exePath = strings.TrimSpace(exePath)
	if exePath == "" {
		return cliLaunchResult{}, errors.New(locales.RuntimeNoExe())
	}
	if strings.TrimSpace(row.ProfileDir) == "" {
		return cliLaunchResult{}, errors.New(locales.RuntimeNoProfileDir())
	}
	if row.RecordID <= 0 {
		return cliLaunchResult{}, errors.New(locales.RuntimeNoRecordID())
	}
	if err := browser.ValidateExtraArgs(row.ExtraArgs); err != nil {
		return cliLaunchResult{}, err
	}
	if err := browser.ValidateTabs(row.Tabs); err != nil {
		return cliLaunchResult{}, err
	}
	if !a.procs.Reserve(row.RecordID) {
		return cliLaunchResult{}, errBrowserRunning
	}
	committed := false
	var relay *proxypkg.Relay
	defer func() {
		if !committed {
			a.procs.Cancel(row.RecordID)
			if relay != nil {
				_ = relay.Close()
			}
		}
	}()
	if err := browser.EnsureProfileDir(row.ProfileDir); err != nil {
		return cliLaunchResult{}, errors.New(locales.RuntimeMkdirFailed(err.Error()))
	}
	// Do not attach to a previous browser if its endpoint file cannot be cleared.
	if err := os.Remove(filepath.Join(row.ProfileDir, "DevToolsActivePort")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return cliLaunchResult{}, err
	}
	cfg, proxies := a.readLaunchSnapshot()
	if su := strings.TrimSpace(cfg.StartURL); su != "" && !browser.ValidTabURL(su) {
		return cliLaunchResult{}, errors.New(locales.LaunchErrURL())
	}
	outer, err := resolveGlobalOuter(cfg, proxies)
	if err != nil {
		return cliLaunchResult{}, err
	}
	browserProxy := proxy
	// Route global forwarding chains and authenticated proxies through the
	// loopback relay so Chromium never receives proxy credentials on argv
	// (--proxy-auth is readable by any local process via WMI).
	proxyHasAuth := proxy != nil && (proxy.Username != "" || proxy.Password != "")
	if outer != nil || proxyHasAuth {
		rl, rerr := proxypkg.StartLocalRelay(proxy, outer)
		if rerr != nil {
			return cliLaunchResult{}, errors.New(locales.LaunchChainFailed(rerr.Error()))
		}
		relay = rl
		browserProxy = &apitypes.Proxy{Type: "socks5", Host: "127.0.0.1", Port: rl.Port()}
	}
	flags := browser.LaunchFlags{}
	if cfg.Enabled {
		flags.DisableImages = cfg.DisableImages
		flags.StartURL = cfg.StartURL
	}
	args := browser.BuildCLIArgsWithConfig(browser.EnvSpec{
		ProfileDir:      row.ProfileDir,
		FPSeed:          row.FPSeed,
		Timezone:        row.Timezone,
		Lang:            row.Lang,
		AcceptLang:      row.AcceptLang,
		BrowserVersion:  row.BrowserVersion,
		PlatformVersion: row.PlatformVersion,
		Tabs:            row.Tabs,
		ExtraArgs:       row.ExtraArgs,
	}, browserProxy, flags)
	p, err := a.startProc(exePath, args)
	if err != nil {
		return cliLaunchResult{}, errors.New(locales.RuntimeStartFailed(friendlyErr(err)))
	}
	a.procs.Set(row.RecordID, p)
	committed = true
	if relay != nil {
		a.relays.Set(row.RecordID, relay)
	}

	api := a.api
	launchRelay := relay
	go func() {
		_ = p.Wait()
		removed := a.procs.Remove(row.RecordID, p)
		if launchRelay != nil {
			a.relays.CloseIf(row.RecordID, launchRelay)
		}
		// Intentional closes are persisted by closeCLIProcess; only persist
		// here when this process was still tracked, and never overwrite a
		// newer launch that has already claimed the environment.
		if !removed || a.procs.Get(row.RecordID) != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if api != nil {
			_, _ = api.UpdateEnvironmentState(ctx, row.RecordID, 0, "")
		}
		cancel()
		a.postUI(func() {
			if a.procs.Get(row.RecordID) == nil {
				a.setEnvStatusByRecord(row.RecordID, 0, "")
			}
		})
	}()

	cdp, err := waitForDevToolsActivePort(row.ProfileDir, 15*time.Second)
	if err != nil {
		// Never leave a browser we failed to attach to running; the waiter
		// goroutine performs identity-checked cleanup once it exits.
		_ = p.Kill()
		return cliLaunchResult{}, err
	}
	if !a.procs.SetCDP(row.RecordID, p, cdp) {
		_ = p.Kill()
		return cliLaunchResult{}, errors.New(locales.RuntimeCDPTimeout())
	}
	a.postUI(func() { a.setEnvStatusByRecord(row.RecordID, 1, "") })

	info := browser.ProxyExitInfo{}
	if outer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		got, ierr := a.lookupChain(ctx, proxy, outer)
		cancel()
		if ierr == nil && got.IP != "" {
			info = got
		}
	} else if proxy != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		got, ierr := a.lookupExit(ctx, *proxy)
		cancel()
		if ierr == nil && got.IP != "" {
			info = got
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	if api != nil {
		_, _ = api.UpdateEnvironmentState(ctx, row.RecordID, 1, info.IP)
	}
	cancel()
	if info.IP != "" {
		ip := info.IP
		a.postUI(func() { a.setEnvStatusByRecord(row.RecordID, 1, ip) })
	}
	return cliLaunchResult{ProxyExitInfo: info, CDP: cdp}, nil
}

// waitForDevToolsActivePort reads the port and browser WebSocket path Chromium
// writes to <profile>/DevToolsActivePort after starting remote debugging.
func waitForDevToolsActivePort(profileDir string, timeout time.Duration) (browser.CDPInfo, error) {
	path := filepath.Join(profileDir, "DevToolsActivePort")
	deadline := time.Now().Add(timeout)
	for {
		if raw, err := os.ReadFile(path); err == nil {
			lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
			if len(lines) >= 2 {
				port, perr := strconv.Atoi(strings.TrimSpace(lines[0]))
				wsPath := strings.TrimSpace(lines[1])
				if perr == nil && port >= 1 && port <= 65535 && strings.HasPrefix(wsPath, "/") {
					return browser.CDPInfo{
						Port: port,
						WS:   fmt.Sprintf("ws://127.0.0.1:%d%s", port, wsPath),
						HTTP: fmt.Sprintf("127.0.0.1:%d", port),
						Path: wsPath,
					}, nil
				}
			}
		}
		if !time.Now().Before(deadline) {
			return browser.CDPInfo{}, errors.New(locales.RuntimeCDPTimeout())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// closeCLIProcess stops a tracked CLI browser and persists its state. It is
// shared by the desktop UI and the built-in API server.
func (a *App) closeCLIProcess(row envRow) error {
	if !a.procs.Running(row.RecordID) {
		return errBrowserNotRunning
	}
	if a.procs.Get(row.RecordID) == nil {
		return errBrowserStarting
	}
	if err := a.stopProcessTree(row.RecordID); err != nil {
		return errors.New(locales.RuntimeCloseFailed(friendlyErr(err)))
	}
	if a.procs.Get(row.RecordID) != nil {
		// Already replaced by a newer launch; do not clobber its state.
		return nil
	}
	if row.RecordID > 0 && a.api != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_, _ = a.api.UpdateEnvironmentState(ctx, row.RecordID, 0, row.LastIP)
		cancel()
	}
	ip := row.LastIP
	a.postUI(func() {
		if a.procs.Get(row.RecordID) == nil {
			a.setEnvStatusByRecord(row.RecordID, 0, ip)
		}
	})
	return nil
}
