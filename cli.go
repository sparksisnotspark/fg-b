package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"fg-b/internal/apitypes"
	"fg-b/locales"
)

// browserProcess is the minimal handle needed to track a launched browser.
type browserProcess interface {
	Wait() error
	Kill() error
}

type osBrowserProcess struct {
	cmd *exec.Cmd
}

func (p *osBrowserProcess) Wait() error { return p.cmd.Wait() }

func (p *osBrowserProcess) PID() int {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

func (p *osBrowserProcess) Kill() error {
	if p.cmd == nil || p.cmd.Process == nil {
		return errors.New(locales.CliNoProcess())
	}
	if runtime.GOOS == "windows" {
		// Kill the whole Chromium process tree so child processes exit too.
		if err := exec.Command("taskkill", "/PID", strconv.Itoa(p.cmd.Process.Pid), "/T", "/F").Run(); err == nil {
			return nil
		}
	}
	return p.cmd.Process.Kill()
}

type procStarter func(exePath string, args []string) (browserProcess, error)

func startOSProcess(exePath string, args []string) (browserProcess, error) {
	cmd := exec.Command(exePath, args...)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &osBrowserProcess{cmd: cmd}, nil
}

type proxyExitInfo struct {
	IP       string
	Location string
}

type exitLookup func(ctx context.Context, p apitypes.Proxy) (proxyExitInfo, error)

// chainLookup queries the exit IP through an inner proxy (optional, the
// environment's proxy) and an outer proxy (the global forwarding proxy).
type chainLookup func(ctx context.Context, inner, outer *apitypes.Proxy) (proxyExitInfo, error)

// cdpInfo is the loopback DevTools endpoint written by Chromium to the
// profile's DevToolsActivePort file for FG-B-managed browsers.
type cdpInfo struct {
	Port int
	WS   string
	HTTP string
	Path string
}

// procManager tracks CLI-mode browser processes by environment record ID.
// A pending reservation blocks a second launch while the first is starting.
type procManager struct {
	mu      sync.Mutex
	procs   map[int64]browserProcess
	pending map[int64]bool
	cdp     map[int64]cdpInfo
}

func newProcManager() *procManager {
	return &procManager{
		procs:   make(map[int64]browserProcess),
		pending: make(map[int64]bool),
		cdp:     make(map[int64]cdpInfo),
	}
}

// reserve claims id for a launch that is about to start a process.
func (m *procManager) reserve(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.procs[id]; ok || m.pending[id] {
		return false
	}
	m.pending[id] = true
	return true
}

// cancel releases a reservation when starting the process failed.
func (m *procManager) cancel(id int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.pending, id)
}

func (m *procManager) set(id int64, p browserProcess) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.pending, id)
	m.procs[id] = p
}

func (m *procManager) get(id int64) browserProcess {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.procs[id]
}

func (m *procManager) starting(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pending[id]
}

func (m *procManager) remove(id int64, p browserProcess) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.procs[id]; ok && cur == p {
		delete(m.procs, id)
		delete(m.cdp, id)
	}
}

// setCDP rejects stale endpoints if the process exited or was replaced.
func (m *procManager) setCDP(id int64, p browserProcess, info cdpInfo) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.procs[id] != p {
		return false
	}
	m.cdp[id] = info
	return true
}

// getCDP returns the DevTools endpoint of a running FG-B-managed process.
func (m *procManager) getCDP(id int64) (cdpInfo, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	info, ok := m.cdp[id]
	return info, ok
}

func (m *procManager) running(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, hasProc := m.procs[id]
	return hasProc || m.pending[id]
}

func (m *procManager) ids() []int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]int64, 0, len(m.procs)+len(m.pending))
	for id := range m.procs {
		out = append(out, id)
	}
	for id := range m.pending {
		if _, ok := m.procs[id]; !ok {
			out = append(out, id)
		}
	}
	return out
}

func findProxyByID(proxies []apitypes.Proxy, id int64) (apitypes.Proxy, bool) {
	for _, p := range proxies {
		if p.ID == id {
			return p, true
		}
	}
	return apitypes.Proxy{}, false
}

// proxyServerURL returns scheme://host:port without credentials; YSbrowser
// takes proxy credentials separately via --proxy-auth.
func proxyServerURL(p apitypes.Proxy) string {
	scheme := strings.ToLower(strings.TrimSpace(p.Type))
	if scheme == "" {
		scheme = "http"
	}
	return scheme + "://" + net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
}

// defaultWebRTCPolicyArg stops WebRTC from gathering candidates over
// non-proxied UDP, which would otherwise bypass --proxy-server and expose the
// machine's real public IP. Verified via CDP on the bundled Chromium 154
// YSbrowser build: Chromium's default policy still returned real srflx
// candidates with an unreachable proxy, while this switch yielded none.
const defaultWebRTCPolicyArg = "--webrtc-ip-handling-policy=disable_non_proxied_udp"

// defaultWebRTCProxyPolicyArg is YSbrowser's fail-closed ICE policy: WebRTC
// only uses proxy paths and never falls back to direct connections. It is
// only applied when a proxy (or local relay) is used, because with a direct
// connection it would block all ICE candidates. Verified via CDP on the
// bundled 154 build (--webrtc-ip-policy=proxy with an unreachable proxy
// produced zero candidates). Users can override it in extraArgs.
const defaultWebRTCProxyPolicyArg = "--webrtc-ip-policy=proxy"

// hasWebRTCPolicyOverride reports whether extraArgs already sets the WebRTC
// IP handling policy, in which case the default protection is left out.
func hasWebRTCPolicyOverride(extra []string) bool {
	for _, tok := range extra {
		lower := strings.ToLower(tok)
		if lower == "--webrtc-ip-handling-policy" || strings.HasPrefix(lower, "--webrtc-ip-handling-policy=") {
			return true
		}
	}
	return false
}

// hasWebRTCProxyPolicyOverride reports whether extraArgs already sets
// YSbrowser's --webrtc-ip-policy switch.
func hasWebRTCProxyPolicyOverride(extra []string) bool {
	for _, tok := range extra {
		lower := strings.ToLower(tok)
		if lower == "--webrtc-ip-policy" || strings.HasPrefix(lower, "--webrtc-ip-policy=") {
			return true
		}
	}
	return false
}

// buildCLIArgs assembles the launch arguments for the modified Chromium
// YSbrowser build (selfshore/yuese-code). No API key or local service is used.
func buildCLIArgs(r envRow, proxy *apitypes.Proxy) []string {
	return buildCLIArgsWithConfig(r, proxy, launchFlags{})
}

// launchFlags are the non-environment launch settings applied on top of the
// environment's own configuration.
type launchFlags struct {
	disableImages bool
	startURL      string
}

func buildCLIArgsWithConfig(r envRow, proxy *apitypes.Proxy, opt launchFlags) []string {
	args := []string{
		"--no-first-run",
		"--no-default-browser-check",
		"--user-data-dir=" + r.ProfileDir,
	}
	if seed := strings.TrimSpace(r.FPSeed); seed != "" {
		args = append(args, "--fpseed="+seed)
	}
	if tz := strings.TrimSpace(r.Timezone); tz != "" {
		args = append(args, "--timezone="+tz)
	}
	if lang := strings.TrimSpace(r.Lang); lang != "" {
		args = append(args, "--lang="+lang)
	}
	if accept := strings.TrimSpace(r.AcceptLang); accept != "" {
		args = append(args, "--accept-lang="+accept)
	}
	if version := strings.TrimSpace(r.BrowserVersion); version != "" {
		args = append(args, "--chrome-version="+version)
	}
	if platformVersion := strings.TrimSpace(r.PlatformVersion); platformVersion != "" {
		args = append(args, "--platformversion="+platformVersion)
	}
	extra := splitArgs(r.ExtraArgs)
	if !hasWebRTCPolicyOverride(extra) {
		args = append(args, defaultWebRTCPolicyArg)
	}
	if proxy != nil && !hasWebRTCProxyPolicyOverride(extra) {
		args = append(args, defaultWebRTCProxyPolicyArg)
	}
	if opt.disableImages {
		args = append(args, "--blink-settings=imagesEnabled=false")
	}
	// Port 0 picks a free loopback port; Chromium writes the chosen port
	// and browser WebSocket path into <profile>/DevToolsActivePort.
	args = append(args, "--remote-debugging-port=0")
	if proxy != nil {
		args = append(args, "--proxy-server="+proxyServerURL(*proxy))
		if proxy.Username != "" || proxy.Password != "" {
			args = append(args, "--proxy-auth="+proxy.Username+":"+proxy.Password)
		}
	}
	tabs := splitTabs(r.Tabs)
	if su := strings.TrimSpace(opt.startURL); su != "" {
		has := false
		for _, u := range tabs {
			if u == su {
				has = true
				break
			}
		}
		if !has {
			tabs = append(tabs, su)
		}
	}
	for _, u := range tabs {
		args = append(args, u)
	}
	args = append(args, extra...)
	return args
}

func splitTabs(tabs string) []string {
	return strings.FieldsFunc(tabs, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == '\t' || r == ' '
	})
}

// splitArgs splits extra command-line arguments, honoring single and double
// quotes so paths with spaces survive.
func splitArgs(raw string) []string {
	var out []string
	var cur strings.Builder
	inToken := false
	var quote rune
	for _, r := range raw {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
				continue
			}
			cur.WriteRune(r)
		case r == '"' || r == '\'':
			quote = r
			inToken = true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if inToken {
				out = append(out, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteRune(r)
			inToken = true
		}
	}
	if inToken {
		out = append(out, cur.String())
	}
	return out
}

func validateExtraArgs(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if len(raw) > 2048 {
		return errors.New(locales.CliExtraArgsTooLong())
	}
	for _, tok := range splitArgs(raw) {
		lower := strings.ToLower(tok)
		for _, managed := range []string{"--remote-debugging-port", "--remote-debugging-address", "--remote-debugging-pipe", "--user-data-dir", "--proxy-server", "--proxy-auth", "--fpseed", "--chrome-version", "--platformversion"} {
			if lower == managed || strings.HasPrefix(lower, managed+"=") {
				return errors.New(locales.CliExtraArgOverride(managed))
			}
		}
	}
	return nil
}

// validVersionString accepts one to four dot-separated numeric parts, such as
// 148, 148.0.0.0, or 15.0.0, matching Chromium version/platform-version flags.
func validVersionString(raw string) bool {
	v := strings.TrimSpace(raw)
	if v == "" || len(v) > 32 {
		return false
	}
	parts := strings.Split(v, ".")
	if len(parts) < 1 || len(parts) > 4 {
		return false
	}
	for _, part := range parts {
		if part == "" || len(part) > 6 {
			return false
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}

func acceptLangFor(lang string) string {
	lang = strings.TrimSpace(lang)
	if lang == "" {
		return ""
	}
	if i := strings.IndexByte(lang, '-'); i > 0 {
		return lang + "," + lang[:i]
	}
	return lang
}

func randomSeed() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b)
}

func newLocalID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return strconv.FormatInt(time.Now().UnixMilli(), 36) + hex.EncodeToString(b)
}

func safeDirName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "profile"
	}
	if len(out) > 32 {
		out = out[:32]
	}
	return out
}

type cliProfileSpec struct {
	ProfileID  string
	BrowserID  int64
	ProfileDir string
	FPSeed     string
	Timezone   string
	Lang       string
	AcceptLang string
	ExtraArgs  string
}

func makeCLIProfileSpec(name, fpseed, tz, lang, tabs, extraArgs, profilesRoot string) (cliProfileSpec, error) {
	if err := validateExtraArgs(extraArgs); err != nil {
		return cliProfileSpec{}, err
	}
	id := newLocalID()
	seed := strings.TrimSpace(fpseed)
	if seed == "" {
		seed = randomSeed()
	}
	tz = strings.TrimSpace(tz)
	if tz == "" {
		tz = "Asia/Shanghai"
	}
	lang = strings.TrimSpace(lang)
	if lang == "" {
		lang = "zh-CN"
	}
	dir := filepath.Join(profilesRoot, safeDirName(name)+"-"+id)
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	browserID := time.Now().UnixMicro()
	if browserID <= 0 {
		browserID = time.Now().UnixNano()
	}
	if browserID <= 0 {
		browserID = 1
	}
	return cliProfileSpec{
		ProfileID:  "local-" + id,
		BrowserID:  browserID,
		ProfileDir: dir,
		FPSeed:     seed,
		Timezone:   tz,
		Lang:       lang,
		AcceptLang: acceptLangFor(lang),
		ExtraArgs:  strings.TrimSpace(extraArgs),
	}, nil
}

func ensureProfileDir(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return errors.New(locales.CliNoProfileDir())
	}
	return os.MkdirAll(dir, 0o700)
}

// removeProfileDir removes dir only when it lives strictly inside root, so a
// tampered record cannot delete arbitrary directories.
func removeProfileDir(root, dir string) (bool, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return false, nil
	}
	rootAbs, err := filepath.Abs(strings.TrimSpace(root))
	if err != nil {
		return false, err
	}
	dirAbs, err := filepath.Abs(dir)
	if err != nil {
		return false, err
	}
	rel, err := filepath.Rel(rootAbs, dirAbs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return false, nil
	}
	if err := os.RemoveAll(dirAbs); err != nil {
		return false, err
	}
	return true, nil
}

// lookupProxyExit requests an IP info endpoint through the proxy to prove the
// proxy works and learn the exit IP. Supports http, https and socks5 proxies
// with basic username/password authentication.
func lookupProxyExit(ctx context.Context, p apitypes.Proxy) (proxyExitInfo, error) {
	scheme := strings.ToLower(strings.TrimSpace(p.Type))
	if scheme == "" {
		scheme = "http"
	}
	pu, err := url.Parse(scheme + "://" + net.JoinHostPort(p.Host, strconv.Itoa(p.Port)))
	if err != nil {
		return proxyExitInfo{}, errors.New(locales.CliProxyAddrInvalid(err.Error()))
	}
	if p.Username != "" || p.Password != "" {
		pu.User = url.UserPassword(p.Username, p.Password)
	}
	tr := &http.Transport{Proxy: http.ProxyURL(pu)}
	defer tr.CloseIdleConnections()
	cl := &http.Client{Transport: tr, Timeout: 15 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"http://ip-api.com/json/?fields=status,message,countryCode,regionName,city,query", nil)
	if err != nil {
		return proxyExitInfo{}, err
	}
	resp, err := cl.Do(req)
	if err != nil {
		return proxyExitInfo{}, errors.New(locales.CliProxyConnectFailed(err.Error()))
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return proxyExitInfo{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return proxyExitInfo{}, errors.New(locales.CliProxyHTTPStatus(resp.StatusCode))
	}
	var out struct {
		Status      string `json:"status"`
		Message     string `json:"message"`
		Query       string `json:"query"`
		CountryCode string `json:"countryCode"`
		Region      string `json:"regionName"`
		City        string `json:"city"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return proxyExitInfo{}, errors.New(locales.CliProxyParseFailed(err.Error()))
	}
	if out.Status != "" && out.Status != "success" {
		msg := out.Message
		if msg == "" {
			msg = locales.CliProxyQueryFailed()
		}
		return proxyExitInfo{}, errors.New(msg)
	}
	if strings.TrimSpace(out.Query) == "" {
		return proxyExitInfo{}, errors.New(locales.CliProxyNoIP())
	}
	return proxyExitInfo{
		IP:       out.Query,
		Location: joinNonEmpty(out.City, out.Region, out.CountryCode),
	}, nil
}
