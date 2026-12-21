package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"fg-b/internal/apitypes"
	"fg-b/internal/browserapi"
	"fg-b/locales"
)

const (
	defaultBuiltinAPIPort = 54033
	builtinAPIVersion     = "0.1.0"

	builtinAPIStateStopped = "stopped"
	builtinAPIStateRunning = "running"
	builtinAPIStateFailed  = "failed"
)

type builtinAPIConfig struct {
	Enabled bool   `json:"enabled"`
	Port    int    `json:"port"`
	APIKey  string `json:"apiKey"`
}

func defaultBuiltinAPIConfig() builtinAPIConfig {
	return builtinAPIConfig{Port: defaultBuiltinAPIPort}
}

func normalizeBuiltinAPIConfig(cfg builtinAPIConfig) builtinAPIConfig {
	if cfg.Port < 1 || cfg.Port > 65535 {
		cfg.Port = defaultBuiltinAPIPort
	}
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	return cfg
}

// builtinAPIConfigPath keeps the local API settings beside the session file,
// under the same test override directory.
func builtinAPIConfigPath() (string, error) {
	sp, err := sessionPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(sp), "builtin-api.json"), nil
}

func loadBuiltinAPIConfig() (builtinAPIConfig, error) {
	cfg := defaultBuiltinAPIConfig()
	p, err := builtinAPIConfigPath()
	if err != nil {
		return cfg, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return defaultBuiltinAPIConfig(), err
	}
	return normalizeBuiltinAPIConfig(cfg), nil
}

func saveBuiltinAPIConfig(cfg builtinAPIConfig) error {
	p, err := builtinAPIConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// newBuiltinAPIKey generates a random API key for the built-in service.
func newBuiltinAPIKey() string {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "fgb_" + randomSeed() + randomSeed()
	}
	return "fgb_" + hex.EncodeToString(b[:])
}

// builtinAPIManager owns the running loopback API server.
type builtinAPIManager struct {
	mu      sync.Mutex
	srv     *browserapi.Server
	baseURL string
}

func newBuiltinAPIManager() *builtinAPIManager { return &builtinAPIManager{} }

// Stop shuts the running server down, if any.
func (m *builtinAPIManager) Stop() {
	m.mu.Lock()
	srv := m.srv
	m.srv = nil
	m.baseURL = ""
	m.mu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
}

// BaseURL is the current loopback base URL, or "" when stopped.
func (m *builtinAPIManager) BaseURL() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.baseURL
}

// startBuiltinAPIServer starts (or restarts) the loopback API on 127.0.0.1.
// port 0 picks a free port (used by tests). It updates the status signals and
// must run on the UI goroutine.
func (a *App) startBuiltinAPIServer(port int, key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", errors.New(locales.BuiltinErrKeyRequired())
	}
	if port < 0 || port > 65535 {
		return "", errors.New(locales.BuiltinErrPortRange())
	}
	a.builtinAPI.Stop()
	srv := browserapi.New(&builtinAPIController{app: a}, key, builtinAPIVersion)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	if err := srv.Listen(addr); err != nil {
		a.builtinAPIRunning.Set(false)
		a.builtinAPIState.Set(builtinAPIStateFailed)
		a.builtinAPIBase.Set("")
		return "", err
	}
	base := srv.BaseURL()
	a.builtinAPI.mu.Lock()
	a.builtinAPI.srv = srv
	a.builtinAPI.baseURL = base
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
	cfg, err := loadBuiltinAPIConfig()
	var saveErr error
	if errors.Is(err, os.ErrNotExist) && a.builtinAPIDefaultOn {
		// First sign-in with no saved config: enable the built-in API by
		// default so it runs alongside CLI mode, with a generated key.
		port := defaultBuiltinAPIPort
		if a.builtinAPIDefaultPort > 0 {
			port = a.builtinAPIDefaultPort
		}
		cfg = builtinAPIConfig{Enabled: true, Port: port, APIKey: newBuiltinAPIKey()}
		saveErr = saveBuiltinAPIConfig(cfg)
		err = nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		a.builtinAPIEnabled.Set(false)
		a.builtinAPIPort.Set(strconv.Itoa(defaultBuiltinAPIPort))
		a.builtinAPIKey.Set("")
		a.builtinAPIRunning.Set(false)
		a.builtinAPIState.Set(builtinAPIStateFailed)
		a.builtinAPIBase.Set("")
		a.builtinAPIError.Set(locales.BuiltinErrReadConfig(err.Error()))
		return
	}
	cfg = normalizeBuiltinAPIConfig(cfg)
	a.builtinAPIEnabled.Set(cfg.Enabled)
	a.builtinAPIPort.Set(strconv.Itoa(cfg.Port))
	a.builtinAPIKey.Set(cfg.APIKey)
	a.builtinAPIRunning.Set(false)
	a.builtinAPIBase.Set("")
	a.builtinAPIState.Set(builtinAPIStateStopped)
	a.builtinAPIError.Set("")
	if !cfg.Enabled {
		return
	}
	if cfg.APIKey == "" {
		a.builtinAPIEnabled.Set(false)
		a.builtinAPIState.Set(builtinAPIStateStopped)
		a.builtinAPIError.Set(locales.BuiltinErrKeyMissing())
		return
	}
	if _, err := a.startBuiltinAPIServer(cfg.Port, cfg.APIKey); err != nil {
		a.builtinAPIError.Set(locales.BuiltinErrStart(err.Error()))
	} else if saveErr != nil {
		a.builtinAPIError.Set(locales.BuiltinErrSaveConfig(saveErr.Error()))
	}
}

// saveBuiltinAPISettings validates and persists the settings shown in the
// built-in API card, then starts or stops the service accordingly.
func (a *App) saveBuiltinAPISettings(c *ui.Context) {
	enabled := a.builtinAPIEnabled.Peek()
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
	a.builtinAPIPort.Set(strconv.Itoa(port))
	a.builtinAPIKey.Set(key)
	a.stopBuiltinAPIServer()
	cfg := builtinAPIConfig{Enabled: enabled, Port: port, APIKey: key}
	if err := saveBuiltinAPIConfig(cfg); err != nil {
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
	base, err := a.startBuiltinAPIServer(port, key)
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
	app *App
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
		out = append(out, envRowToAPI(r, c.app.procs.running(r.RecordID), r.LastIP))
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
	info, err := c.app.launchCLIProcessDebug(row, exePath, proxy)
	if err != nil {
		return browserapi.OpenResult{}, builtinAPIError(err)
	}
	env := envRowToAPI(row, true, info.IP)
	result := browserapi.OpenResult{Environment: env, IP: info.IP, Location: info.Location}
	if info.HasCDP {
		result.CDPInfo = browserapi.CDPInfo{
			WS:        info.CDP.WS,
			HTTP:      info.CDP.HTTP,
			CDPUrl:    info.CDP.WS,
			DebugPort: info.CDP.Port,
		}
	}
	return result, nil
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
	return len(c.app.procs.ids())
}
