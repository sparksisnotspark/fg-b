package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"fg-b/internal/apitypes"
	"fg-b/internal/browser"
	"fg-b/internal/browserapi"
	"fg-b/internal/cdprelay"
	fgcfg "fg-b/internal/config"
	"fg-b/locales"
)

const (
	defaultBuiltinAPIHost = fgcfg.DefaultBuiltinAPIHost
	defaultBuiltinAPIPort = fgcfg.DefaultBuiltinAPIPort
	builtinAPIVersion     = "0.1.0"

	builtinAPIStateStopped = "stopped"
	builtinAPIStateRunning = "running"
	builtinAPIStateFailed  = "failed"
)

// newBuiltinAPIKey generates a random API key for the built-in service.
func newBuiltinAPIKey() string {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "fgb_" + browser.RandomSeed() + browser.RandomSeed()
	}
	return "fgb_" + hex.EncodeToString(b[:])
}

// builtinAPIManager owns the running built-in API server.
type builtinAPIManager struct {
	mu       sync.Mutex
	srv      *browserapi.Server
	baseURL  string
	bindHost string
}

func newBuiltinAPIManager() *builtinAPIManager { return &builtinAPIManager{} }

// Stop shuts the running server down, if any.
func (m *builtinAPIManager) Stop() {
	m.mu.Lock()
	srv := m.srv
	m.srv = nil
	m.baseURL = ""
	m.bindHost = ""
	m.mu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
}

// BaseURL is the current base URL, or "" when stopped.
func (m *builtinAPIManager) BaseURL() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.baseURL
}

// BindHost is the listen host of the running API, or "" when stopped.
func (m *builtinAPIManager) BindHost() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bindHost
}

// startBuiltinAPIServer starts (or restarts) the built-in API on host.
// port 0 picks a free port (used by tests). It updates the status signals and
// must run on the UI goroutine.
func (a *App) startBuiltinAPIServer(host string, port int, key string) (string, error) {
	host = fgcfg.NormalizeBindHost(host)
	if !fgcfg.ValidBindHost(host) {
		return "", errors.New(locales.BuiltinErrHostInvalid())
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return "", errors.New(locales.BuiltinErrKeyRequired())
	}
	if port < 0 || port > 65535 {
		return "", errors.New(locales.BuiltinErrPortRange())
	}
	a.builtinAPI.Stop()
	srv := browserapi.New(&builtinAPIController{app: a}, key, builtinAPIVersion)
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	if err := srv.Listen(addr); err != nil {
		a.builtinAPIRunning.Set(false)
		a.builtinAPIState.Set(builtinAPIStateFailed)
		a.builtinAPIBase.Set("")
		return "", err
	}
	displayHost := host
	if fgcfg.IsUnspecifiedHost(host) {
		displayHost = defaultBuiltinAPIHost
	}
	_, actualPort, perr := net.SplitHostPort(srv.Addr())
	if perr != nil {
		actualPort = strconv.Itoa(port)
	}
	base := "http://" + net.JoinHostPort(displayHost, actualPort)
	a.builtinAPI.mu.Lock()
	a.builtinAPI.srv = srv
	a.builtinAPI.baseURL = base
	a.builtinAPI.bindHost = host
	a.builtinAPI.mu.Unlock()
	a.builtinAPIRunning.Set(true)
	a.builtinAPIState.Set(builtinAPIStateRunning)
	a.builtinAPIBase.Set(base)
	a.builtinAPIError.Set("")
	return base, nil
}

// stopBuiltinAPIServer stops the service and resets its running status.
func (a *App) stopBuiltinAPIServer() {
	a.builtinAPI.Stop()
	a.builtinAPIRunning.Set(false)
	a.builtinAPIState.Set(builtinAPIStateStopped)
	a.builtinAPIBase.Set("")
}

// resetBuiltinAPIState clears the visible built-in API settings without
// touching the saved config file (used on logout).
func (a *App) resetBuiltinAPIState() {
	a.builtinAPIRunning.Set(false)
	a.builtinAPIEnabled.Set(false)
	a.builtinAPIRemote.Set(false)
	a.builtinAPIHost.Set(defaultBuiltinAPIHost)
	a.builtinAPIPort.Set(strconv.Itoa(defaultBuiltinAPIPort))
	a.builtinAPIKey.Set("")
	a.builtinAPIState.Set(builtinAPIStateStopped)
	a.builtinAPIBase.Set("")
	a.builtinAPIError.Set("")
}

// loadBuiltinAPI loads the local built-in API config for the signed-in user
// and starts the service when it was enabled. It must run on the UI goroutine.
func (a *App) loadBuiltinAPI() {
	a.builtinAPI.Stop()
	apiCfg, err := fgcfg.LoadBuiltinAPIConfig()
	var saveErr error
	if errors.Is(err, os.ErrNotExist) && a.builtinAPIDefaultOn {
		// First sign-in with no saved config: enable the built-in API by
		// default so it runs alongside CLI mode, with a generated key.
		port := defaultBuiltinAPIPort
		if a.builtinAPIDefaultPort > 0 {
			port = a.builtinAPIDefaultPort
		}
		apiCfg = fgcfg.BuiltinAPIConfig{Enabled: true, Host: defaultBuiltinAPIHost, Port: port, APIKey: newBuiltinAPIKey()}
		saveErr = fgcfg.SaveBuiltinAPIConfig(apiCfg)
		err = nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		a.builtinAPIEnabled.Set(false)
		a.builtinAPIRemote.Set(false)
		a.builtinAPIHost.Set(defaultBuiltinAPIHost)
		a.builtinAPIPort.Set(strconv.Itoa(defaultBuiltinAPIPort))
		a.builtinAPIKey.Set("")
		a.builtinAPIRunning.Set(false)
		a.builtinAPIState.Set(builtinAPIStateFailed)
		a.builtinAPIBase.Set("")
		a.builtinAPIError.Set(locales.BuiltinErrReadConfig(err.Error()))
		return
	}
	apiCfg = fgcfg.NormalizeBuiltinAPIConfig(apiCfg)
	a.builtinAPIEnabled.Set(apiCfg.Enabled)
	a.builtinAPIRemote.Set(apiCfg.AllowRemote)
	a.builtinAPIHost.Set(apiCfg.Host)
	a.builtinAPIPort.Set(strconv.Itoa(apiCfg.Port))
	a.builtinAPIKey.Set(apiCfg.APIKey)
	a.builtinAPIRunning.Set(false)
	a.builtinAPIBase.Set("")
	a.builtinAPIState.Set(builtinAPIStateStopped)
	a.builtinAPIError.Set("")
	if !apiCfg.Enabled {
		return
	}
	if apiCfg.APIKey == "" {
		a.builtinAPIEnabled.Set(false)
		a.builtinAPIState.Set(builtinAPIStateStopped)
		a.builtinAPIError.Set(locales.BuiltinErrKeyMissing())
		return
	}
	if _, err := a.startBuiltinAPIServer(apiCfg.EffectiveHost(), apiCfg.Port, apiCfg.APIKey); err != nil {
		a.builtinAPIError.Set(locales.BuiltinErrStart(err.Error()))
	} else if saveErr != nil {
		a.builtinAPIError.Set(locales.BuiltinErrSaveConfig(saveErr.Error()))
	}
}

// saveBuiltinAPISettings validates and persists the settings shown in the
// built-in API card, then starts or stops the service accordingly.
func (a *App) saveBuiltinAPISettings(c *ui.Context) {
	enabled := a.builtinAPIEnabled.Peek()
	allowRemote := a.builtinAPIRemote.Peek()
	host := fgcfg.NormalizeBindHost(a.builtinAPIHost.Peek())
	if !fgcfg.ValidBindHost(host) {
		a.builtinAPIError.Set(locales.BuiltinErrHostInvalid())
		return
	}
	port, err := strconv.Atoi(strings.TrimSpace(a.builtinAPIPort.Peek()))
	if err != nil || port < 1 || port > 65535 {
		a.builtinAPIError.Set(locales.BuiltinErrPortRange())
		return
	}
	key := strings.TrimSpace(a.builtinAPIKey.Peek())
	if enabled && key == "" {
		key = newBuiltinAPIKey()
		a.builtinAPIKey.Set(key)
	}
	if key != "" && (len(key) < 8 || len(key) > 128) {
		a.builtinAPIError.Set(locales.BuiltinErrKeyLength())
		return
	}
	a.builtinAPIError.Set("")
	a.builtinAPIHost.Set(host)
	a.builtinAPIPort.Set(strconv.Itoa(port))
	a.builtinAPIKey.Set(key)
	a.stopBuiltinAPIServer()
	apiCfg := fgcfg.BuiltinAPIConfig{Enabled: enabled, AllowRemote: allowRemote, Host: host, Port: port, APIKey: key}
	if err := fgcfg.SaveBuiltinAPIConfig(apiCfg); err != nil {
		a.builtinAPIRunning.Set(false)
		a.builtinAPIState.Set(builtinAPIStateStopped)
		a.builtinAPIBase.Set("")
		a.builtinAPIError.Set(locales.BuiltinErrSaveConfig(err.Error()))
		return
	}
	if !enabled {
		c.Toast(locales.BuiltinStoppedToast())
		return
	}
	base, err := a.startBuiltinAPIServer(apiCfg.EffectiveHost(), port, key)
	if err != nil {
		a.builtinAPIError.Set(locales.BuiltinErrStart(err.Error()))
		c.Toast(locales.BuiltinStartFailedToast(err.Error()))
		return
	}
	c.Toast(locales.BuiltinStartedToast(base))
}

// builtinAPIController implements browserapi.Controller on top of the app's
// command-line browser launcher and saved state snapshots.
type builtinAPIController struct {
	cdpOnce sync.Once
	cdp     *cdprelay.Manager
	app     *App
}

func envRowToAPI(r envRow, running bool, lastIP string) browserapi.Environment {
	if lastIP == "" {
		lastIP = r.LastIP
	}
	return browserapi.Environment{
		ID: r.RecordID, BrowserID: r.BrowserID, ProfileName: r.ProfileName, ProfileID: r.ProfileID,
		GroupID: r.GroupID, GroupName: r.GroupName, ProxyID: r.ProxyID, ProxyName: r.ProxyName,
		BrowserVersion: r.BrowserVersion, PlatformVersion: r.PlatformVersion,
		Timezone: r.Timezone, Lang: r.Lang, FPSeed: r.FPSeed, ProfileDir: r.ProfileDir,
		Running: running, LastIP: lastIP,
	}
}

func (c *builtinAPIController) ListEnvironments(ctx context.Context) ([]browserapi.Environment, error) {
	if err := ctx.Err(); err != nil {
		return nil, browserapi.Errorf(http.StatusRequestTimeout, "%s", locales.ApiErrCancelled())
	}
	envs, _, _ := c.app.readSnapshot()
	out := make([]browserapi.Environment, 0, len(envs))
	for _, r := range envs {
		if r.Mode != "cli" {
			continue
		}
		out = append(out, envRowToAPI(r, c.app.procs.Running(r.RecordID), r.LastIP))
	}
	return out, nil
}

// resolve finds a CLI-mode environment by id or browser id in the snapshot.
func (c *builtinAPIController) resolve(req browserapi.OpenRequest) (envRow, *apitypes.Proxy, string, error) {
	envs, proxies, exePath := c.app.readSnapshot()
	var found *envRow
	for i := range envs {
		r := &envs[i]
		if r.Mode != "cli" {
			continue
		}
		if (req.EnvironmentID > 0 && r.RecordID == req.EnvironmentID) || (req.BrowserID > 0 && r.BrowserID == req.BrowserID) {
			found = r
			break
		}
	}
	if found == nil {
		return envRow{}, nil, "", browserapi.Errorf(http.StatusNotFound, "%s", locales.ApiErrEnvNotFound())
	}
	row := *found
	if strings.TrimSpace(exePath) == "" {
		return envRow{}, nil, "", browserapi.Errorf(http.StatusBadRequest, "%s", locales.ApiErrExeNotConfigured())
	}
	if strings.TrimSpace(row.ProfileDir) == "" {
		return envRow{}, nil, "", browserapi.Errorf(http.StatusBadRequest, "%s", locales.ApiErrProfileDirMissing())
	}
	var proxy *apitypes.Proxy
	if row.ProxyID != nil {
		for i := range proxies {
			if proxies[i].ID == *row.ProxyID {
				p := proxies[i]
				proxy = &p
				break
			}
		}
	}
	return row, proxy, exePath, nil
}

// resolveRow finds a CLI-mode environment by id or browser id only.
func (c *builtinAPIController) resolveRow(req browserapi.OpenRequest) (envRow, error) {
	envs, _, _ := c.app.readSnapshot()
	for _, r := range envs {
		if r.Mode != "cli" {
			continue
		}
		if (req.EnvironmentID > 0 && r.RecordID == req.EnvironmentID) || (req.BrowserID > 0 && r.BrowserID == req.BrowserID) {
			return r, nil
		}
	}
	return envRow{}, browserapi.Errorf(http.StatusNotFound, "%s", locales.ApiErrEnvNotFound())
}

func builtinAPIError(err error) error {
	if errors.Is(err, errBrowserRunning) || errors.Is(err, errBrowserNotRunning) || errors.Is(err, errBrowserStarting) {
		return browserapi.Errorf(http.StatusConflict, "%s", err.Error())
	}
	return browserapi.Errorf(http.StatusInternalServerError, "%s", err.Error())
}

func (c *builtinAPIController) OpenBrowser(ctx context.Context, req browserapi.OpenRequest) (browserapi.OpenResult, error) {
	row, proxy, exePath, err := c.resolve(req)
	if err != nil {
		return browserapi.OpenResult{}, err
	}
	info, err := c.app.launchCLIProcess(row, exePath, proxy)
	if err != nil {
		return browserapi.OpenResult{}, builtinAPIError(err)
	}
	env := envRowToAPI(row, true, info.IP)
	result := browserapi.OpenResult{Environment: env, IP: info.IP, Location: info.Location}
	result.CDPInfo = c.issueCDP(ctx, req.RequestHost, row.RecordID, info.CDP)
	return result, nil
}

func (c *builtinAPIController) ConnectBrowser(ctx context.Context, req browserapi.OpenRequest) (browserapi.OpenResult, error) {
	row, err := c.resolveRow(req)
	if err != nil {
		return browserapi.OpenResult{}, err
	}
	info, ok := c.app.procs.GetCDP(row.RecordID)
	if !ok {
		return browserapi.OpenResult{}, browserapi.Errorf(http.StatusConflict, "No active CDP session")
	}
	return browserapi.OpenResult{Environment: envRowToAPI(row, true, ""), CDPInfo: c.issueCDP(ctx, req.RequestHost, row.RecordID, info)}, nil
}

func (c *builtinAPIController) CloseBrowser(ctx context.Context, req browserapi.OpenRequest) (browserapi.CloseResult, error) {
	row, err := c.resolveRow(req)
	if err != nil {
		return browserapi.CloseResult{}, err
	}
	if err := c.app.closeCLIProcess(row); err != nil {
		return browserapi.CloseResult{}, builtinAPIError(err)
	}
	return browserapi.CloseResult{EnvironmentID: row.RecordID, Closed: true}, nil
}

func (c *builtinAPIController) TestProxy(ctx context.Context, req browserapi.ProxyTestRequest) (browserapi.ProxyTestResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	info, err := c.app.lookupExit(ctx, apitypes.Proxy{
		Type: req.Type, Host: req.Host, Port: req.Port, Username: req.Username, Password: req.Password,
	})
	if err != nil {
		return browserapi.ProxyTestResult{}, browserapi.Errorf(http.StatusBadGateway, "%s", locales.ApiErrProxyTestFailed(err.Error()))
	}
	return browserapi.ProxyTestResult{IP: info.IP, Location: info.Location}, nil
}

func (c *builtinAPIController) RunningBrowsers() int {
	return len(c.app.procs.IDs())
}
