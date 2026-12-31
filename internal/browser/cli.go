package browser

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

func joinNonEmpty(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, strings.TrimSpace(p))
		}
	}
	return strings.Join(out, ", ")
}

// EnvSpec is the environment launch configuration consumed by the browser CLI.
type EnvSpec struct {
	ProfileDir      string
	FPSeed          string
	Timezone        string
	Lang            string
	AcceptLang      string
	BrowserVersion  string
	PlatformVersion string
	Tabs            string
	ExtraArgs       string
}

// BrowserProcess is the minimal handle needed to track a launched browser.
type BrowserProcess interface {
	Wait() error
	Kill() error
}

type OSBrowserProcess struct {
	cmd *exec.Cmd
}

func (p *OSBrowserProcess) Wait() error { return p.cmd.Wait() }

func (p *OSBrowserProcess) PID() int {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

func (p *OSBrowserProcess) Kill() error {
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

type ProcStarter func(exePath string, args []string) (BrowserProcess, error)

func StartOSProcess(exePath string, args []string) (BrowserProcess, error) {
	cmd := exec.Command(exePath, args...)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &OSBrowserProcess{cmd: cmd}, nil
}

type ProxyExitInfo struct {
	IP       string
	Location string
}

type ExitLookup func(ctx context.Context, p apitypes.Proxy) (ProxyExitInfo, error)

// ChainLookup queries the exit IP through an inner proxy (optional, the
// environment's proxy) and an outer proxy (the global forwarding proxy).
type ChainLookup func(ctx context.Context, inner, outer *apitypes.Proxy) (ProxyExitInfo, error)

// CDPInfo is the loopback DevTools endpoint written by Chromium to the
// profile's DevToolsActivePort file for FG-B-managed browsers.
type CDPInfo struct {
	Port int
	WS   string
	HTTP string
	Path string
}

// ProcManager tracks CLI-mode browser processes by environment record ID.
// A pending reservation blocks a second launch while the first is starting.
type ProcManager struct {
	mu      sync.Mutex
	procs   map[int64]BrowserProcess
	pending map[int64]bool
	cdp     map[int64]CDPInfo
}

func NewProcManager() *ProcManager {
	return &ProcManager{
		procs:   make(map[int64]BrowserProcess),
		pending: make(map[int64]bool),
		cdp:     make(map[int64]CDPInfo),
	}
}

// reserve claims id for a launch that is about to start a process.
func (m *ProcManager) Reserve(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.procs[id]; ok || m.pending[id] {
		return false
	}
	m.pending[id] = true
	return true
}

// cancel releases a reservation when starting the process failed.
func (m *ProcManager) Cancel(id int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.pending, id)
}

func (m *ProcManager) Set(id int64, p BrowserProcess) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.pending, id)
	m.procs[id] = p
}

func (m *ProcManager) Get(id int64) BrowserProcess {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.procs[id]
}

func (m *ProcManager) Starting(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pending[id]
}

func (m *ProcManager) Remove(id int64, p BrowserProcess) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.procs[id]; ok && cur == p {
		delete(m.procs, id)
		delete(m.cdp, id)
		return true
	}
	return false
}

// setCDP rejects stale endpoints if the process exited or was replaced.
func (m *ProcManager) SetCDP(id int64, p BrowserProcess, info CDPInfo) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.procs[id] != p {
		return false
	}
	m.cdp[id] = info
	return true
}

// getCDP returns the DevTools endpoint of a running FG-B-managed process.
func (m *ProcManager) GetCDP(id int64) (CDPInfo, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	info, ok := m.cdp[id]
	return info, ok
}

func (m *ProcManager) Running(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, hasProc := m.procs[id]
	return hasProc || m.pending[id]
}

func (m *ProcManager) IDs() []int64 {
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

func FindProxyByID(proxies []apitypes.Proxy, id int64) (apitypes.Proxy, bool) {
	for _, p := range proxies {
		if p.ID == id {
			return p, true
		}
	}
	return apitypes.Proxy{}, false
}

// ProxyServerURL returns scheme://host:port without credentials; YSbrowser
// takes proxy credentials separately via --proxy-auth.
func ProxyServerURL(p apitypes.Proxy) string {
	scheme := strings.ToLower(strings.TrimSpace(p.Type))
	if scheme == "" {
		scheme = "http"
	}
	return scheme + "://" + net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
}

// DefaultWebRTCPolicyArg stops WebRTC from gathering candidates over
// non-proxied UDP, which would otherwise bypass --proxy-server and expose the
// machine's real public IP. Verified via CDP on the bundled Chromium 154
// YSbrowser build: Chromium's default policy still returned real srflx
// candidates with an unreachable proxy, while this switch yielded none.
const DefaultWebRTCPolicyArg = "--webrtc-ip-handling-policy=disable_non_proxied_udp"

// DefaultWebRTCProxyPolicyArg is YSbrowser's fail-closed ICE policy: WebRTC
// only uses proxy paths and never falls back to direct connections. It is
// only applied when a proxy (or local relay) is used, because with a direct
// connection it would block all ICE candidates. Verified via CDP on the
// bundled 154 build (--webrtc-ip-policy=proxy with an unreachable proxy
// produced zero candidates). Users can override it in extraArgs.
const DefaultWebRTCProxyPolicyArg = "--webrtc-ip-policy=proxy"

// normalizeSwitchToken extracts a canonical switch name (lowercase, '-' separated,
// no leading dashes/slashes or '=value') the way Chromium parses switches.
func normalizeSwitchToken(tok string) (string, bool) {
	if tok == "" || (tok[0] != '-' && tok[0] != '/') {
		return "", false
	}
	s := strings.TrimLeft(tok, "-/")
	if s == "" {
		return "", false
	}
	if i := strings.IndexByte(s, '='); i >= 0 {
		s = s[:i]
	}
	return strings.ReplaceAll(strings.ToLower(s), "_", "-"), true
}

// HasWebRTCPolicyOverride reports whether extraArgs already sets the WebRTC
// IP handling policy, in which case the default protection is left out.
func HasWebRTCPolicyOverride(extra []string) bool {
	for _, tok := range extra {
		if name, ok := normalizeSwitchToken(tok); ok && name == "webrtc-ip-handling-policy" {
			return true
		}
	}
	return false
}

// HasWebRTCProxyPolicyOverride reports whether extraArgs already sets
// YSbrowser's --webrtc-ip-policy switch.
func HasWebRTCProxyPolicyOverride(extra []string) bool {
	for _, tok := range extra {
		if name, ok := normalizeSwitchToken(tok); ok && name == "webrtc-ip-policy" {
			return true
		}
	}
	return false
}

// BuildCLIArgs assembles the launch arguments for the modified Chromium
// YSbrowser build (selfshore/yuese-code). No API key or local service is used.
func BuildCLIArgs(r EnvSpec, proxy *apitypes.Proxy) []string {
	return BuildCLIArgsWithConfig(r, proxy, LaunchFlags{})
}

// LaunchFlags are the non-environment launch settings applied on top of the
// environment's own configuration.
type LaunchFlags struct {
	DisableImages bool
	StartURL      string
}

func BuildCLIArgsWithConfig(r EnvSpec, proxy *apitypes.Proxy, opt LaunchFlags) []string {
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
	extra := SplitArgs(r.ExtraArgs)
	if !HasWebRTCPolicyOverride(extra) {
		args = append(args, DefaultWebRTCPolicyArg)
	}
	if proxy != nil && !HasWebRTCProxyPolicyOverride(extra) {
		args = append(args, DefaultWebRTCProxyPolicyArg)
	}
	if opt.DisableImages {
		args = append(args, "--blink-settings=imagesEnabled=false")
	}
	// Port 0 picks a free loopback port; Chromium writes the chosen port
	// and browser WebSocket path into <profile>/DevToolsActivePort.
	args = append(args, "--remote-debugging-port=0")
	if proxy != nil {
		args = append(args, "--proxy-server="+ProxyServerURL(*proxy))
		if proxy.Username != "" || proxy.Password != "" {
			args = append(args, "--proxy-auth="+proxy.Username+":"+proxy.Password)
		}
	}
	tabs := SplitTabs(r.Tabs)
	if su := strings.TrimSpace(opt.StartURL); su != "" {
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

func SplitTabs(tabs string) []string {
	return strings.FieldsFunc(tabs, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == '\t' || r == ' '
	})
}

// SplitArgs splits extra command-line arguments, honoring single and double
// quotes so paths with spaces survive.
func SplitArgs(raw string) []string {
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

var managedCLISwitches = map[string]bool{
	"remote-debugging-port":    true,
	"remote-debugging-address": true,
	"remote-debugging-pipe":    true,
	"user-data-dir":            true,
	"proxy-server":             true,
	"proxy-auth":               true,
	"fpseed":                   true,
	"chrome-version":           true,
	"chromeversion":            true,
	"platformversion":          true,
	"platform-version":         true,
}

func ValidateExtraArgs(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if len(raw) > 2048 {
		return errors.New(locales.CliExtraArgsTooLong())
	}
	for _, tok := range SplitArgs(raw) {
		name, ok := normalizeSwitchToken(tok)
		if ok && managedCLISwitches[name] {
			return errors.New(locales.CliExtraArgOverride("--" + name))
		}
	}
	return nil
}

// ValidTabURL accepts only http:// or https:// URLs with a host, so tokens
// appended to Chromium argv can never be interpreted as command-line switches.
func ValidTabURL(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" || s != raw || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// ValidateTabs validates environment startup tab URLs before they are appended
// to Chromium's command line.
func ValidateTabs(tabs string) error {
	for _, tok := range SplitTabs(tabs) {
		if !ValidTabURL(tok) {
			return errors.New(locales.CliInvalidTabUrl(tok))
		}
	}
	return nil
}

// ValidVersionString accepts one to four dot-separated numeric parts, such as
// 148, 148.0.0.0, or 15.0.0, matching Chromium version/platform-version flags.
func ValidVersionString(raw string) bool {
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

func AcceptLangFor(lang string) string {
	lang = strings.TrimSpace(lang)
	if lang == "" {
		return ""
	}
	if i := strings.IndexByte(lang, '-'); i > 0 {
		return lang + "," + lang[:i]
	}
	return lang
}

func RandomSeed() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b)
}

func NewLocalID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return strconv.FormatInt(time.Now().UnixMilli(), 36) + hex.EncodeToString(b)
}

func SafeDirName(name string) string {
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

type CLIProfileSpec struct {
	ProfileID  string
	BrowserID  int64
	ProfileDir string
	FPSeed     string
	Timezone   string
	Lang       string
	AcceptLang string
	ExtraArgs  string
}

func MakeCLIProfileSpec(name, fpseed, tz, lang, tabs, extraArgs, profilesRoot string) (CLIProfileSpec, error) {
	if err := ValidateExtraArgs(extraArgs); err != nil {
		return CLIProfileSpec{}, err
	}
	if err := ValidateTabs(tabs); err != nil {
		return CLIProfileSpec{}, err
	}
	id := NewLocalID()
	seed := strings.TrimSpace(fpseed)
	if seed == "" {
		seed = RandomSeed()
	}
	tz = strings.TrimSpace(tz)
	if tz == "" {
		tz = "Asia/Shanghai"
	}
	lang = strings.TrimSpace(lang)
	if lang == "" {
		lang = "zh-CN"
	}
	dir := filepath.Join(profilesRoot, SafeDirName(name)+"-"+id)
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
	return CLIProfileSpec{
		ProfileID:  "local-" + id,
		BrowserID:  browserID,
		ProfileDir: dir,
		FPSeed:     seed,
		Timezone:   tz,
		Lang:       lang,
		AcceptLang: AcceptLangFor(lang),
		ExtraArgs:  strings.TrimSpace(extraArgs),
	}, nil
}

func EnsureProfileDir(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return errors.New(locales.CliNoProfileDir())
	}
	return os.MkdirAll(dir, 0o700)
}

// RemoveProfileDir removes dir only when it lives strictly inside root, so a
// tampered record cannot delete arbitrary directories.
func RemoveProfileDir(root, dir string) (bool, error) {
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

// LookupProxyExit requests an IP info endpoint through the proxy to prove the
// proxy works and learn the exit IP. Supports http, https and socks5 proxies
// with basic username/password authentication.
func LookupProxyExit(ctx context.Context, p apitypes.Proxy) (ProxyExitInfo, error) {
	scheme := strings.ToLower(strings.TrimSpace(p.Type))
	if scheme == "" {
		scheme = "http"
	}
	pu, err := url.Parse(scheme + "://" + net.JoinHostPort(p.Host, strconv.Itoa(p.Port)))
	if err != nil {
		return ProxyExitInfo{}, errors.New(locales.CliProxyAddrInvalid(err.Error()))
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
		return ProxyExitInfo{}, err
	}
	resp, err := cl.Do(req)
	if err != nil {
		return ProxyExitInfo{}, errors.New(locales.CliProxyConnectFailed(err.Error()))
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return ProxyExitInfo{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ProxyExitInfo{}, errors.New(locales.CliProxyHTTPStatus(resp.StatusCode))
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
		return ProxyExitInfo{}, errors.New(locales.CliProxyParseFailed(err.Error()))
	}
	if out.Status != "" && out.Status != "success" {
		msg := out.Message
		if msg == "" {
			msg = locales.CliProxyQueryFailed()
		}
		return ProxyExitInfo{}, errors.New(msg)
	}
	if strings.TrimSpace(out.Query) == "" {
		return ProxyExitInfo{}, errors.New(locales.CliProxyNoIP())
	}
	return ProxyExitInfo{
		IP:       out.Query,
		Location: joinNonEmpty(out.City, out.Region, out.CountryCode),
	}, nil
}
