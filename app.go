package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"fg-b/internal/apitypes"
	"fg-b/internal/ys"
	"fg-b/locales"
)

const defaultServerURL = "http://127.0.0.1:8080"

// directProxyLabel is the stable option value for "no proxy" in the env
// dialog; proxyOptionLabel displays it in the current language.
const directProxyLabel = "__direct__"

var envTimezoneOptions = []string{
	"Asia/Shanghai", "Asia/Hong_Kong", "Asia/Tokyo", "Asia/Singapore",
	"America/Los_Angeles", "America/New_York", "Europe/London", "Europe/Berlin",
}

var envLangOptions = []string{"zh-CN", "zh-TW", "en-US", "ja-JP", "ko-KR", "de-DE", "fr-FR"}

// accountTypeOptions are the platforms offered by the account dialog. "Other"
// is displayed through accountTypeOptionLabel in the active language.
var accountTypeOptions = []string{
	"Twitter", "Facebook", "Instagram", "TikTok", "YouTube", "Telegram",
	"Discord", "Reddit", "LinkedIn", "Gmail", "Outlook", "GitHub",
	"Amazon", "Shopee", "eBay", "PayPal", "Other",
}

// envChromeVersionOptions are versions the "random fingerprint" button picks
// from for --chrome-version; empty/other values stay editable in the field.
var envChromeVersionOptions = []string{"140", "141", "142", "143", "144", "145", "146", "147", "148", "149", "150", "151", "152", "153", "154"}

// apitypesProxyAlias aliases the shared proxy type for the view code.
type apitypesProxyAlias = apitypes.Proxy

type envRow struct {
	RecordID        int64
	Mode            string
	BrowserID       int64
	ProfileID       string
	ProfileName     string
	GroupID         int64
	GroupName       string
	BrowserVersion  string
	PlatformVersion string
	OSName          int
	OSVersion       int
	Tabs            string
	ProxyConfig     string
	ProxyID         *int64
	ProxyName       string
	AccountIDs      []int64
	Status          int
	LastIP          string
	ProfileDir      string
	FPSeed          string
	Timezone        string
	Lang            string
	AcceptLang      string
	ExtraArgs       string
}

// envRowsEqual compares rows including the slice fields that make envRow
// non-comparable.
func envRowsEqual(a, b []envRow) bool {
	return reflect.DeepEqual(a, b)
}

// ungroupedLabel is the stable option value for "no group" in the env dialog;
// groupOptionLabel displays it in the current language.
const ungroupedLabel = "__ungrouped__"

// Values of the environment group filter. Group filters keep the group ID
// (or name, for API-mode groups without an ID) so renaming a group keeps
// the filter on it.
const (
	envGroupFilterAll       = "all"
	envGroupFilterUngrouped = "ungrouped"
	envGroupFilterGroupPref = "group:"
	envGroupFilterNamePref  = "group-name:"
)

type deleteTarget struct {
	kind    string // "env" | "env-batch" | "proxy" | "group" | "account"
	env     envRow
	envs    []envRow
	proxy   apitypes.Proxy
	group   apitypes.Group
	account apitypes.Account
}

type App struct {
	api       *client
	ysFactory func(apiKey string) *ys.Client
	execFn    func(func()) // tests run actions synchronously
	procs     *procManager
	// refreshSeq identifies the latest refreshData call: results of an older
	// refresh are dropped, so saving new settings never leaves the previous
	// mode's state behind.
	refreshSeq  atomic.Uint64
	startProc   procStarter
	lookupExit  exitLookup
	lookupChain chainLookup
	relays      *relayManager
	// openDialog picks a file or directory; tests replace it so no native
	// dialog opens.
	openDialog func(mygo.OpenDialogOptions) ([]string, error)

	// UI context for posting state updates from background work, and a
	// thread-safe snapshot of launchable state read by the built-in API.
	uiCtxMu         sync.RWMutex
	uiCtx           *ui.Context
	snapshotMu      sync.RWMutex
	snapEnvs        []envRow
	snapProxies     []apitypes.Proxy
	snapExePath     string
	snapProfilesDir string
	snapLaunch      apitypes.LaunchConfig

	// localMode is set on the no-login branch: the app talks to its embedded
	// local API and hides the logout controls.
	localMode bool

	// session/auth
	loggedIn   *ui.Signal[bool]
	restoring  *ui.Signal[bool]
	user       *ui.Signal[*apitypes.User]
	serverURL  *ui.Signal[string]
	authMode   *ui.Signal[string]
	tenantName *ui.Signal[string]
	email      *ui.Signal[string]
	password   *ui.Signal[string]
	authError  *ui.Signal[string]
	authBusy   *ui.Signal[bool]

	// main
	tab         *ui.Signal[int]
	busy        *ui.Signal[bool]
	proxies     *ui.Signal[[]apitypes.Proxy]
	envs        *ui.Signal[[]envRow]
	ysEnvs      map[int64]ys.Environment
	groups      *ui.Signal[[]ys.Group]
	groupOpts   *ui.Signal[[]string]
	appGroups   *ui.Signal[[]apitypes.Group]
	ysOnline    *ui.Signal[bool]
	ysMessage   *ui.Signal[string]
	ysProxyOpts *ui.Signal[[]string]

	// list filters and derived visible rows
	envQuery           *ui.Signal[string]
	envFilter          *ui.Signal[string]
	envGroupFilter     *ui.Signal[string]
	envGroupFilterOpts *ui.Memo[[]string]
	visibleEnvs        *ui.Memo[[]envRow]
	envChecks          map[int64]*ui.Signal[bool]
	envSelectAll       *ui.Signal[ui.CheckState]
	proxyQuery         *ui.Signal[string]
	visibleProxies     *ui.Memo[[]apitypes.Proxy]
	proxyChecks        map[int64]*ui.Signal[bool]
	proxySelectAll     *ui.Signal[ui.CheckState]
	proxyTestStates    map[int64]*ui.Signal[proxyTestState]
	groupQuery         *ui.Signal[string]
	visibleGroups      *ui.Memo[[]apitypes.Group]
	accounts           *ui.Signal[[]apitypes.Account]
	accountQuery       *ui.Signal[string]
	visibleAccounts    *ui.Memo[[]apitypes.Account]

	// environment dialog
	showEnvDialog      *ui.Signal[bool]
	envDialogTitle     *ui.Signal[string]
	envDialogTab       *ui.Signal[int]
	envDialogScroll    *ui.ScrollState
	envScrollContent   ui.Element
	envScrollSections  [4]ui.Element
	envEditing         *ui.Signal[bool]
	editingEnvID       int64
	envName            *ui.Signal[string]
	envGroup           *ui.Signal[string]
	envProxy           *ui.Signal[string]
	envAccounts        *ui.Signal[[]string]
	envVersion         *ui.Signal[string]
	envChromeVersion   *ui.Signal[string]
	envPlatformVersion *ui.Signal[string]
	envOS              *ui.Signal[string]
	envTabs            *ui.Signal[string]
	envFPSeed          *ui.Signal[string]
	envTimezone        *ui.Signal[string]
	envLang            *ui.Signal[string]
	envExtraArgs       *ui.Signal[string]
	envError           *ui.Signal[string]

	// proxy dialog
	showProxyDialog  *ui.Signal[bool]
	proxyDialogTitle *ui.Signal[string]
	editingProxyID   int64
	pName            *ui.Signal[string]
	pLink            *ui.Signal[string]
	pType            *ui.Signal[string]
	pHost            *ui.Signal[string]
	pPort            *ui.Signal[string]
	pUser            *ui.Signal[string]
	pPass            *ui.Signal[string]
	pRemark          *ui.Signal[string]
	pCheckDup        *ui.Signal[bool]
	proxyError       *ui.Signal[string]
	proxyTestResult  *ui.Signal[string]

	// global launch config
	launchCfg        *ui.Signal[apitypes.LaunchConfig]
	launchSwitch     *ui.Signal[bool]
	showLaunchDialog *ui.Signal[bool]
	lProxyChoice     *ui.Signal[string]
	lDisableImages   *ui.Signal[bool]
	lStartURL        *ui.Signal[string]
	launchError      *ui.Signal[string]

	// group dialog
	showGroupDialog  *ui.Signal[bool]
	groupDialogTitle *ui.Signal[string]
	editingGroupID   int64
	gName            *ui.Signal[string]
	gSort            *ui.Signal[string]
	gOwner           *ui.Signal[string]
	groupError       *ui.Signal[string]

	// account dialog
	showAccountDialog  *ui.Signal[bool]
	accountDialogTitle *ui.Signal[string]
	editingAccountID   int64
	acType             *ui.Signal[string]
	acUsername         *ui.Signal[string]
	acPassword         *ui.Signal[string]
	acEmail            *ui.Signal[string]
	acPhone            *ui.Signal[string]
	acPlatformUID      *ui.Signal[string]
	acHomepage         *ui.Signal[string]
	acTwoFA            *ui.Signal[string]
	acRecoveryEmail    *ui.Signal[string]
	acRemark           *ui.Signal[string]
	accountError       *ui.Signal[string]
	showEnvDetail      *ui.Signal[bool]
	envDetailRow       *ui.Signal[*envRow]

	// delete confirmation
	showDeleteDialog *ui.Signal[bool]
	deleteTarget     deleteTarget

	// settings; modeIndex is the applied mode (0 = CLI, 1 = legacy Local API
	// data). The settings page always uses the CLI integration.
	modeIndex     *ui.Signal[int]
	profilesDir   *ui.Signal[string]
	ysKey         *ui.Signal[string]
	ysPath        *ui.Signal[string]
	settingsError *ui.Signal[string]

	// built-in API mode: an HTTP service authenticated with an API key. It
	// listens on loopback by default and can bind a non-loopback host.
	builtinAPIEnabled *ui.Signal[bool]
	builtinAPIRemote  *ui.Signal[bool]
	builtinAPIHost    *ui.Signal[string]
	builtinAPIPort    *ui.Signal[string]
	builtinAPIKey     *ui.Signal[string]
	builtinAPIRunning *ui.Signal[bool]
	builtinAPIState   *ui.Signal[string]
	builtinAPIBase    *ui.Signal[string]
	builtinAPIError   *ui.Signal[string]
	builtinAPI        *builtinAPIManager
	// builtinAPIDefaultOn enables the built-in API on first sign-in when no
	// config exists yet. main turns it on; tests opt in explicitly.
	builtinAPIDefaultOn   bool
	builtinAPIDefaultPort int

	// interface language: "" follows the system, otherwise a BCP 47 tag such
	// as "zh-Hans" or "en". The catalog functions render the active language.
	languageChoice *ui.Signal[string]
	localeSetter   func(string)

	needRestore bool
}

func NewApp() *App {
	a := &App{
		api:         newClient(defaultServerURL, ""),
		ysFactory:   func(apiKey string) *ys.Client { return ys.NewClient(apiKey) },
		procs:       newProcManager(),
		relays:      newRelayManager(),
		startProc:   startOSProcess,
		lookupExit:  lookupProxyExit,
		lookupChain: lookupChainExit,
		loggedIn:    ui.NewSignal(false),
		restoring:   ui.NewSignal(false),
		user:        ui.NewSignal[*apitypes.User](nil),
		serverURL:   ui.NewSignal(defaultServerURL),
		authMode:    ui.NewSignal("login"),
		tenantName:  ui.NewSignal(""),
		email:       ui.NewSignal(""),
		password:    ui.NewSignal(""),
		authError:   ui.NewSignal(""),
		authBusy:    ui.NewSignal(false),

		tab:             ui.NewSignal(3),
		busy:            ui.NewSignal(false),
		proxies:         ui.NewSignalFunc([]apitypes.Proxy{}, nil),
		envs:            ui.NewSignalFunc([]envRow{}, nil),
		ysEnvs:          map[int64]ys.Environment{},
		groups:          ui.NewSignalFunc([]ys.Group{}, nil),
		groupOpts:       ui.NewSignalFunc([]string{}, slices.Equal[[]string]),
		appGroups:       ui.NewSignalFunc([]apitypes.Group{}, nil),
		ysOnline:        ui.NewSignal(false),
		ysMessage:       ui.NewSignal(""),
		ysProxyOpts:     ui.NewSignalFunc([]string{}, slices.Equal[[]string]),
		envQuery:        ui.NewSignal(""),
		envFilter:       ui.NewSignal("all"),
		envGroupFilter:  ui.NewSignal(envGroupFilterAll),
		envChecks:       make(map[int64]*ui.Signal[bool]),
		envSelectAll:    ui.NewSignal(ui.CheckOff),
		proxyQuery:      ui.NewSignal(""),
		proxyChecks:     make(map[int64]*ui.Signal[bool]),
		proxySelectAll:  ui.NewSignal(ui.CheckOff),
		proxyTestStates: make(map[int64]*ui.Signal[proxyTestState]),
		groupQuery:      ui.NewSignal(""),
		accounts:        ui.NewSignalFunc([]apitypes.Account{}, nil),
		accountQuery:    ui.NewSignal(""),

		showEnvDialog:      ui.NewSignal(false),
		envDialogTitle:     ui.NewSignal(""),
		envDialogTab:       ui.NewSignal(0),
		envDialogScroll:    ui.NewScrollState(),
		envEditing:         ui.NewSignal(false),
		envName:            ui.NewSignal(""),
		envGroup:           ui.NewSignal(""),
		envProxy:           ui.NewSignal(""),
		envAccounts:        ui.NewSignalFunc([]string{}, slices.Equal[[]string]),
		envVersion:         ui.NewSignal("139"),
		envChromeVersion:   ui.NewSignal(""),
		envPlatformVersion: ui.NewSignal(""),
		envOS:              ui.NewSignal("Windows 11"),
		envTabs:            ui.NewSignal(""),
		envFPSeed:          ui.NewSignal(""),
		envTimezone:        ui.NewSignal("Asia/Shanghai"),
		envLang:            ui.NewSignal("zh-CN"),
		envExtraArgs:       ui.NewSignal(""),
		envError:           ui.NewSignal(""),

		showProxyDialog:  ui.NewSignal(false),
		proxyDialogTitle: ui.NewSignal(""),
		pName:            ui.NewSignal(""),
		pLink:            ui.NewSignal(""),
		pType:            ui.NewSignal("http"),
		pHost:            ui.NewSignal(""),
		pPort:            ui.NewSignal("8080"),
		pUser:            ui.NewSignal(""),
		pPass:            ui.NewSignal(""),
		pRemark:          ui.NewSignal(""),
		pCheckDup:        ui.NewSignal(true),
		proxyError:       ui.NewSignal(""),
		proxyTestResult:  ui.NewSignal(""),

		launchCfg:        ui.NewSignal(apitypes.LaunchConfig{ProxyMode: "off"}),
		launchSwitch:     ui.NewSignal(false),
		showLaunchDialog: ui.NewSignal(false),
		lProxyChoice:     ui.NewSignal("off"),
		lDisableImages:   ui.NewSignal(false),
		lStartURL:        ui.NewSignal(""),
		launchError:      ui.NewSignal(""),

		showGroupDialog:  ui.NewSignal(false),
		groupDialogTitle: ui.NewSignal(""),
		gName:            ui.NewSignal(""),
		gSort:            ui.NewSignal("0"),
		gOwner:           ui.NewSignal(""),
		groupError:       ui.NewSignal(""),

		showAccountDialog:  ui.NewSignal(false),
		accountDialogTitle: ui.NewSignal(""),
		acType:             ui.NewSignal("Twitter"),
		acUsername:         ui.NewSignal(""),
		acPassword:         ui.NewSignal(""),
		acEmail:            ui.NewSignal(""),
		acPhone:            ui.NewSignal(""),
		acPlatformUID:      ui.NewSignal(""),
		acHomepage:         ui.NewSignal(""),
		acTwoFA:            ui.NewSignal(""),
		acRecoveryEmail:    ui.NewSignal(""),
		acRemark:           ui.NewSignal(""),
		accountError:       ui.NewSignal(""),
		showEnvDetail:      ui.NewSignal(false),
		envDetailRow:       ui.NewSignal[*envRow](nil),

		showDeleteDialog: ui.NewSignal(false),

		modeIndex:     ui.NewSignal(0),
		profilesDir:   ui.NewSignal(""),
		ysKey:         ui.NewSignal(""),
		ysPath:        ui.NewSignal(""),
		settingsError: ui.NewSignal(""),

		builtinAPIEnabled: ui.NewSignal(false),
		builtinAPIRemote:  ui.NewSignal(false),
		builtinAPIHost:    ui.NewSignal(defaultBuiltinAPIHost),
		builtinAPIPort:    ui.NewSignal(strconv.Itoa(defaultBuiltinAPIPort)),
		builtinAPIKey:     ui.NewSignal(""),
		builtinAPIRunning: ui.NewSignal(false),
		builtinAPIState:   ui.NewSignal(builtinAPIStateStopped),
		builtinAPIBase:    ui.NewSignal(""),
		builtinAPIError:   ui.NewSignal(""),
		builtinAPI:        newBuiltinAPIManager(),
		languageChoice:    ui.NewSignal("zh-Hans"),

		needRestore: true,
	}
	a.envGroupFilterOpts = ui.NewMemoFunc(a.envGroupFilterValues, slices.Equal[[]string])
	a.visibleEnvs = ui.NewMemoFunc(func() []envRow {
		rows := a.envs.Get()
		q := strings.ToLower(strings.TrimSpace(a.envQuery.Get()))
		f := a.envFilter.Get()
		gf := a.envGroupFilter.Get()
		out := make([]envRow, 0, len(rows))
		for _, r := range rows {
			if f == "running" && r.Status != 1 {
				continue
			}
			if f == "stopped" && r.Status == 1 {
				continue
			}
			if gf != envGroupFilterAll && envRowGroupKey(r) != gf {
				continue
			}
			if q != "" {
				hay := strings.ToLower(strings.Join([]string{
					r.ProfileName, r.ProfileID, r.ProxyName, r.FPSeed, r.Timezone, r.Lang,
					r.LastIP, r.ProfileDir, r.Tabs, r.GroupName,
				}, " ") + " " + strings.Join(a.envAccountLabels(r.AccountIDs), " "))
				if !strings.Contains(hay, q) {
					continue
				}
			}
			out = append(out, r)
		}
		return out
	}, envRowsEqual)
	a.visibleProxies = ui.NewMemoFunc(func() []apitypes.Proxy {
		ps := a.proxies.Get()
		q := strings.ToLower(strings.TrimSpace(a.proxyQuery.Get()))
		if q == "" {
			return ps
		}
		out := make([]apitypes.Proxy, 0, len(ps))
		for _, p := range ps {
			hay := strings.ToLower(strings.Join([]string{
				p.Name, p.Type, p.Host, strconv.Itoa(p.Port), p.Username, p.Remark,
			}, " "))
			if strings.Contains(hay, q) {
				out = append(out, p)
			}
		}
		return out
	}, slices.Equal[[]apitypes.Proxy])
	a.visibleGroups = ui.NewMemoFunc(func() []apitypes.Group {
		gs := a.appGroups.Get()
		q := strings.ToLower(strings.TrimSpace(a.groupQuery.Get()))
		if q == "" {
			return gs
		}
		out := make([]apitypes.Group, 0, len(gs))
		for _, g := range gs {
			if strings.Contains(strings.ToLower(g.Name), q) {
				out = append(out, g)
			}
		}
		return out
	}, slices.Equal[[]apitypes.Group])
	a.visibleAccounts = ui.NewMemoFunc(func() []apitypes.Account {
		as := a.accounts.Get()
		q := strings.ToLower(strings.TrimSpace(a.accountQuery.Get()))
		if q == "" {
			return as
		}
		out := make([]apitypes.Account, 0, len(as))
		for _, ac := range as {
			hay := strings.ToLower(strings.Join([]string{
				ac.AccountType, ac.Username, ac.Email, ac.Phone, ac.PlatformUID,
				ac.HomepageURL, ac.RecoveryEmail, ac.Remark,
			}, " "))
			if strings.Contains(hay, q) {
				out = append(out, ac)
			}
		}
		return out
	}, slices.Equal[[]apitypes.Account])
	return a
}

func (a *App) SetExec(fn func(func())) { a.execFn = fn }

// pickPath opens a native file or directory dialog and writes the chosen path
// into sig. Cancel leaves the current value untouched. The dialog and the
// result both belong to the UI goroutine: Signal.Set off it corrupts a frame.
func (a *App) pickPath(c *ui.Context, sig *ui.Signal[string], opts func() mygo.OpenDialogOptions) {
	open := a.openDialog
	if open == nil {
		open = mygo.Dialog.Open
	}
	o := opts()
	a.exec(func() {
		paths, err := open(o)
		if err != nil || len(paths) == 0 {
			return
		}
		if p := strings.TrimSpace(paths[0]); p != "" {
			c.Post(func() { sig.Set(p) })
		}
	})
}

func (a *App) exec(fn func()) {
	if a.execFn != nil {
		a.execFn(fn)
		return
	}
	go fn()
}

func (a *App) newYS(apiKey string) *ys.Client {
	if a.ysFactory != nil {
		return a.ysFactory(apiKey)
	}
	return ys.NewClient(apiKey)
}

func (a *App) applyUser(u apitypes.User) {
	cp := u
	if strings.TrimSpace(cp.YSPath) == "" {
		cp.YSPath = bundledKernelPath()
	}
	a.user.Set(&cp)
	a.snapshotUser(cp)
	if u.YSMode == "api" {
		a.modeIndex.Set(1)
	} else {
		a.modeIndex.Set(0)
	}
	a.ysKey.Set(cp.YSApiKey)
	a.ysPath.Set(cp.YSPath)
	a.profilesDir.Set(u.ProfilesDir)
	a.applyLaunchConfig(u.LaunchConfig)
}

// normalizeLaunchConfig keeps the stored launch config self-consistent.
func normalizeLaunchConfig(cfg apitypes.LaunchConfig) apitypes.LaunchConfig {
	if cfg.ProxyMode != "system" && cfg.ProxyMode != "proxy" {
		cfg.ProxyMode = "off"
	}
	if cfg.ProxyMode != "proxy" {
		cfg.ProxyID = 0
	}
	cfg.StartURL = strings.TrimSpace(cfg.StartURL)
	return cfg
}

// applyLaunchConfig updates the UI signals and the background snapshot.
func (a *App) applyLaunchConfig(cfg apitypes.LaunchConfig) {
	cfg = normalizeLaunchConfig(cfg)
	a.launchCfg.Set(cfg)
	a.launchSwitch.Set(cfg.Enabled)
	a.snapshotLaunchConfig(cfg)
}

// mode returns "cli" or "api" for the selected YSbrowser integration.
func (a *App) mode() string {
	if a.modeIndex.Peek() == 1 {
		return "api"
	}
	return "cli"
}

func defaultProfilesDir() string {
	dir, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return filepath.Join(".", "ysprofiles")
	}
	return filepath.Join(dir, "fg-b", "profiles")
}

func (a *App) effectiveProfilesDir() string {
	if d := strings.TrimSpace(a.profilesDir.Peek()); d != "" {
		return d
	}
	return defaultProfilesDir()
}

// --- validation helpers ---

func validateServerURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return locales.ErrServerRequired()
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return locales.ErrServerScheme()
	}
	if strings.ContainsAny(u, " \t\r\n") {
		return locales.ErrServerSpaces()
	}
	return ""
}

func validateAuth(mode, base, email, password string) string {
	if msg := validateServerURL(base); msg != "" {
		return msg
	}
	email = strings.TrimSpace(email)
	if email == "" || !strings.Contains(email, "@") {
		return locales.ErrInvalidEmail()
	}
	if len(password) < 8 {
		return locales.ErrPasswordShort()
	}
	return ""
}

func proxyLabel(p apitypes.Proxy) string {
	return fmt.Sprintf("#%d %s (%s://%s:%d)", p.ID, p.Name, p.Type, p.Host, p.Port)
}

func groupLabel(g ys.Group) string {
	return fmt.Sprintf("%s (#%d)", g.GroupName, g.GroupID)
}

func appGroupLabel(g apitypes.Group) string {
	return fmt.Sprintf("%s (#%d)", g.Name, g.ID)
}

func localGroupOpts(groups []apitypes.Group) []string {
	opts := make([]string, 0, len(groups)+1)
	opts = append(opts, ungroupedLabel)
	for _, g := range groups {
		opts = append(opts, appGroupLabel(g))
	}
	return opts
}

func findAppGroupByLabel(groups []apitypes.Group, label string) (apitypes.Group, bool) {
	for _, g := range groups {
		if appGroupLabel(g) == label {
			return g, true
		}
	}
	return apitypes.Group{}, false
}

func resolveCLIAppGroup(groups []apitypes.Group, label string) (*apitypes.Group, bool) {
	label = strings.TrimSpace(label)
	if label == "" || label == ungroupedLabel {
		return nil, true
	}
	g, ok := findAppGroupByLabel(groups, label)
	if !ok {
		return nil, false
	}
	return &g, true
}

func proxyConfigFor(p apitypes.Proxy) ys.ProxyConfig {
	return ys.ProxyConfig{
		ProxyMode: "batch",
		ProxyType: p.Type,
		Host:      p.Host,
		Port:      p.Port,
		Username:  p.Username,
		Password:  p.Password,
	}
}

func proxyLabels(proxies []apitypes.Proxy) []string {
	out := make([]string, 0, len(proxies))
	for _, p := range proxies {
		out = append(out, proxyLabel(p))
	}
	return out
}

func findProxyByLabel(proxies []apitypes.Proxy, label string) (apitypes.Proxy, bool) {
	for _, p := range proxies {
		if proxyLabel(p) == label {
			return p, true
		}
	}
	return apitypes.Proxy{}, false
}

func findGroupByLabel(groups []ys.Group, label string) (ys.Group, bool) {
	for _, g := range groups {
		if groupLabel(g) == label {
			return g, true
		}
	}
	return ys.Group{}, false
}

func matchProxy(proxies []apitypes.Proxy, proxyConfig string) *int64 {
	pc, err := ys.ParseProxyConfig(proxyConfig)
	if err != nil {
		return nil
	}
	for _, p := range proxies {
		if p.Host == pc.Host && p.Port == pc.Port && p.Type == pc.ProxyType && p.Username == pc.Username {
			id := p.ID
			return &id
		}
	}
	return nil
}

func proxyNameByID(proxies []apitypes.Proxy, id *int64) string {
	if id == nil {
		return ""
	}
	for _, p := range proxies {
		if p.ID == *id {
			return p.Name
		}
	}
	return ""
}

func joinNonEmpty(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, strings.TrimSpace(p))
		}
	}
	return strings.Join(out, ", ")
}

// --- startup / auth ---

func (a *App) restore(c *ui.Context) {
	if !a.needRestore {
		return
	}
	a.needRestore = false
	c.Post(func() { a.restoreNow(c) })
}

func (a *App) restoreNow(c *ui.Context) {
	if a.localMode {
		a.refreshData(c)
		return
	}
	sf, err := loadSession()
	if err != nil || strings.TrimSpace(sf.Token) == "" {
		return
	}
	if validateServerURL(sf.ServerURL) != "" {
		return
	}
	a.serverURL.Set(sf.ServerURL)
	a.api = newClient(sf.ServerURL, sf.Token)
	api := a.api
	a.restoring.Set(true)
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		u, err := api.Me(ctx)
		if err != nil {
			// Only an explicitly rejected token clears the saved session; a
			// transient network/server outage keeps it for the next launch.
			var apiErr *APIError
			unauthorized := errors.As(err, &apiErr) && apiErr.Status == http.StatusUnauthorized
			msg := friendlyErr(err)
			c.Post(func() {
				a.restoring.Set(false)
				a.authMode.Set("login")
				if unauthorized {
					_ = clearSession()
				} else {
					a.authError.Set(locales.AuthErrConnect(msg))
				}
			})
			return
		}
		c.Post(func() {
			a.restoring.Set(false)
			a.applyUser(u)
			a.loadBuiltinAPI()
			a.loggedIn.Set(true)
			a.refreshData(c)
		})
	})
}

func (a *App) submitAuth(c *ui.Context) {
	if a.authBusy.Peek() {
		return
	}
	mode := a.authMode.Peek()
	base := strings.TrimRight(strings.TrimSpace(a.serverURL.Peek()), "/")
	email := strings.TrimSpace(a.email.Peek())
	pw := a.password.Peek()
	tenant := strings.TrimSpace(a.tenantName.Peek())
	if msg := validateAuth(mode, base, email, pw); msg != "" {
		a.authError.Set(msg)
		return
	}
	a.authError.Set("")
	a.authBusy.Set(true)
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		cl := newClient(base, "")
		var resp apitypes.AuthResponse
		var err error
		if mode == "register" {
			resp, err = cl.Register(ctx, email, pw, tenant)
		} else {
			resp, err = cl.Login(ctx, email, pw)
		}
		if err != nil {
			msg := friendlyErr(err)
			c.Post(func() {
				a.authBusy.Set(false)
				a.authError.Set(msg)
			})
			return
		}
		saveErr := saveSession(sessionFile{ServerURL: base, Token: resp.Token})
		c.Post(func() {
			a.authBusy.Set(false)
			a.api = newClient(base, resp.Token)
			a.applyUser(resp.User)
			a.loadBuiltinAPI()
			a.password.Set("")
			a.authError.Set("")
			a.loggedIn.Set(true)
			if saveErr != nil {
				c.Toast(locales.AuthSessionSaveFailed(saveErr.Error()))
			}
			a.refreshData(c)
		})
	})
}

func (a *App) logout(c *ui.Context) {
	api := a.api
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = api.Logout(ctx)
		a.stopAllProcesses()
		c.Post(func() {
			_ = clearSession()
			a.stopBuiltinAPIServer()
			a.resetBuiltinAPIState()
			a.api = newClient(a.serverURL.Peek(), "")
			a.loggedIn.Set(false)
			a.user.Set(nil)
			a.password.Set("")
			a.authMode.Set("login")
			a.authError.Set("")
			a.tab.Set(0)
			a.proxies.Set([]apitypes.Proxy{})
			a.resetEnvSelection()
			a.envs.Set([]envRow{})
			a.ysEnvs = map[int64]ys.Environment{}
			a.groups.Set([]ys.Group{})
			a.groupOpts.Set([]string{})
			a.appGroups.Set([]apitypes.Group{})
			a.envGroupFilter.Set(envGroupFilterAll)
			a.groupQuery.Set("")
			a.accounts.Set([]apitypes.Account{})
			a.accountQuery.Set("")
			a.ysProxyOpts.Set([]string{})
			a.ysOnline.Set(false)
			a.ysMessage.Set("")
			a.busy.Set(false)
			a.proxyTestResult.Set("")
			a.snapshotEnvs(nil)
			a.snapshotProxies(nil)
			a.snapshotUser(apitypes.User{})
			a.resetProxySelection()
			a.applyLaunchConfig(apitypes.LaunchConfig{ProxyMode: "off"})
		})
	})
}

// --- data loading ---

func envRowFromSaved(e apitypes.Environment, ye ys.Environment) envRow {
	mode := e.Mode
	if mode == "" {
		mode = "api"
	}
	return envRow{
		RecordID: e.ID, Mode: mode, BrowserID: e.BrowserID, ProfileID: e.ProfileID, ProfileName: e.ProfileName,
		GroupID: e.GroupID, GroupName: e.GroupName, BrowserVersion: e.BrowserVersion,
		PlatformVersion: e.PlatformVersion,
		OSName:          e.OSName, OSVersion: e.OSVersion, Tabs: e.Tabs, ProxyConfig: ye.ProxyConfig,
		ProxyID: e.ProxyID, ProxyName: e.ProxyName, AccountIDs: e.AccountIDs,
		Status: e.Status, LastIP: e.LastIP,
		ProfileDir: e.ProfileDir, FPSeed: e.FPSeed, Timezone: e.Timezone, Lang: e.Lang,
		AcceptLang: e.AcceptLang, ExtraArgs: e.ExtraArgs,
	}
}

func envRowsFromRecords(records []apitypes.Environment) []envRow {
	out := make([]envRow, 0, len(records))
	for _, e := range records {
		mode := e.Mode
		if mode == "" {
			mode = "api"
		}
		out = append(out, envRow{
			RecordID: e.ID, Mode: mode, BrowserID: e.BrowserID, ProfileID: e.ProfileID, ProfileName: e.ProfileName,
			GroupID: e.GroupID, GroupName: e.GroupName, BrowserVersion: e.BrowserVersion,
			PlatformVersion: e.PlatformVersion,
			OSName:          e.OSName, OSVersion: e.OSVersion, Tabs: e.Tabs,
			ProxyID: e.ProxyID, ProxyName: e.ProxyName, AccountIDs: e.AccountIDs,
			Status: e.Status, LastIP: e.LastIP,
			ProfileDir: e.ProfileDir, FPSeed: e.FPSeed, Timezone: e.Timezone, Lang: e.Lang,
			AcceptLang: e.AcceptLang, ExtraArgs: e.ExtraArgs,
		})
	}
	return out
}

func filterModeRecords(records []apitypes.Environment, mode string) []apitypes.Environment {
	out := make([]apitypes.Environment, 0, len(records))
	for _, e := range records {
		m := e.Mode
		if m == "" {
			m = "api"
		}
		if m == mode {
			out = append(out, e)
		}
	}
	return out
}

// cliRowsFromRecords builds CLI-mode rows and derives running status from the
// processes this desktop instance launched.
func cliRowsFromRecords(records []apitypes.Environment, a *App) []envRow {
	rows := envRowsFromRecords(filterModeRecords(records, "cli"))
	for i := range rows {
		if a.procs.running(rows[i].RecordID) {
			rows[i].Status = 1
		} else {
			rows[i].Status = 0
		}
	}
	return rows
}

func (a *App) applyAccounts(accounts []apitypes.Account) {
	if accounts == nil {
		accounts = []apitypes.Account{}
	}
	a.accounts.Set(accounts)
	if cur := a.envAccounts.Peek(); len(cur) > 0 {
		valid := make(map[string]bool, len(accounts))
		for _, ac := range accounts {
			valid[strconv.FormatInt(ac.ID, 10)] = true
		}
		next := make([]string, 0, len(cur))
		for _, v := range cur {
			if valid[v] {
				next = append(next, v)
			}
		}
		if len(next) != len(cur) {
			a.envAccounts.Set(next)
		}
	}
}

func (a *App) applyAppGroups(groups []apitypes.Group) {
	if groups == nil {
		groups = []apitypes.Group{}
	}
	a.appGroups.Set(groups)
	a.normalizeEnvGroupFilter()
	if a.mode() == "cli" {
		opts := localGroupOpts(groups)
		a.groupOpts.Set(opts)
		if !slices.Contains(opts, a.envGroup.Peek()) {
			a.envGroup.Set(ungroupedLabel)
		}
	}
}

func envGroupFilterGroupValue(id int64) string {
	return envGroupFilterGroupPref + strconv.FormatInt(id, 10)
}

// envRowGroupKey is the group filter value an environment belongs to.
func envRowGroupKey(r envRow) string {
	if r.GroupID != 0 {
		return envGroupFilterGroupValue(r.GroupID)
	}
	if name := strings.TrimSpace(r.GroupName); name != "" {
		return envGroupFilterNamePref + name
	}
	return envGroupFilterUngrouped
}

// envGroupFilterValues lists the choices of the environment group filter:
// all groups, ungrouped, the tenant's groups, then any groups that only
// appear on environments (such as groups synced from YSBrowser Local API).
func (a *App) envGroupFilterValues() []string {
	opts := []string{envGroupFilterAll, envGroupFilterUngrouped}
	seen := make(map[string]bool, len(opts))
	for _, g := range a.appGroups.Get() {
		if strings.TrimSpace(g.Name) == "" {
			continue
		}
		v := envGroupFilterGroupValue(g.ID)
		if !seen[v] {
			seen[v] = true
			opts = append(opts, v)
		}
	}
	for _, r := range a.envs.Get() {
		v := envRowGroupKey(r)
		if v == envGroupFilterUngrouped || seen[v] {
			continue
		}
		seen[v] = true
		opts = append(opts, v)
	}
	return opts
}

// envGroupFilterName shows the label of a group filter value. It reads the
// group and environment signals so a renamed group updates the selector.
func (a *App) envGroupFilterName(value string) string {
	switch value {
	case envGroupFilterAll, "":
		return locales.EnvAllGroups()
	case envGroupFilterUngrouped:
		return locales.EnvUngrouped()
	}
	if raw, ok := strings.CutPrefix(value, envGroupFilterGroupPref); ok {
		id, _ := strconv.ParseInt(raw, 10, 64)
		for _, g := range a.appGroups.Get() {
			if g.ID == id && strings.TrimSpace(g.Name) != "" {
				return g.Name
			}
		}
		for _, r := range a.envs.Get() {
			if r.GroupID == id && strings.TrimSpace(r.GroupName) != "" {
				return r.GroupName
			}
		}
		return locales.EnvAllGroups()
	}
	if name, ok := strings.CutPrefix(value, envGroupFilterNamePref); ok {
		return name
	}
	return locales.EnvAllGroups()
}

// normalizeEnvGroupFilter falls back to all groups when the selected group
// no longer exists (for example after it was deleted).
func (a *App) normalizeEnvGroupFilter() {
	cur := a.envGroupFilter.Peek()
	if cur == "" || !slices.Contains(a.envGroupFilterOpts.Peek(), cur) {
		a.envGroupFilter.Set(envGroupFilterAll)
	}
}

// applyEnvs replaces the environment rows and keeps the group filter valid.
func (a *App) applyEnvs(rows []envRow) {
	a.syncEnvChecks(rows)
	a.envs.Set(rows)
	a.normalizeEnvGroupFilter()
	a.snapshotEnvs(rows)
}

func (a *App) applyProxies(proxies []apitypes.Proxy) {
	if proxies == nil {
		proxies = []apitypes.Proxy{}
	}
	a.proxies.Set(proxies)
	a.syncProxyChecks(proxies)
	a.snapshotProxies(proxies)
	raw := proxyLabels(proxies)
	opts := append([]string(nil), raw...)
	if a.mode() == "cli" {
		opts = append([]string{directProxyLabel}, opts...)
	}
	a.ysProxyOpts.Set(opts)
	cur := a.envProxy.Peek()
	if cur == "" || !slices.Contains(opts, cur) {
		if len(raw) > 0 {
			a.envProxy.Set(raw[0])
		} else if len(opts) > 0 {
			a.envProxy.Set(opts[0])
		} else {
			a.envProxy.Set("")
		}
	}
}

// resolveCLIProxy accepts the direct-connection choice as well as a bound proxy.
func resolveCLIProxy(proxies []apitypes.Proxy, label string) (*apitypes.Proxy, bool) {
	label = strings.TrimSpace(label)
	if label == "" || label == directProxyLabel {
		return nil, true
	}
	p, ok := findProxyByLabel(proxies, label)
	if !ok {
		return nil, false
	}
	return &p, true
}

// randomChromeVersionExcept picks a core version different from current so
// clicking "换一换" visibly changes the User-Agent preview.
func randomChromeVersionExcept(current string) string {
	current = strings.TrimSpace(current)
	choices := make([]string, 0, len(envChromeVersionOptions))
	for _, v := range envChromeVersionOptions {
		if v != current {
			choices = append(choices, v)
		}
	}
	if len(choices) == 0 {
		if len(envChromeVersionOptions) == 0 {
			return ""
		}
		return envChromeVersionOptions[0]
	}
	return choices[rand.IntN(len(choices))]
}

func (a *App) randomizeEnvFingerprint() {
	a.envFPSeed.Set(randomSeed())
	if len(envChromeVersionOptions) > 0 {
		a.envChromeVersion.Set(envChromeVersionOptions[rand.IntN(len(envChromeVersionOptions))])
	}
	if len(envTimezoneOptions) > 0 && len(envLangOptions) > 0 {
		tz := envTimezoneOptions[rand.IntN(len(envTimezoneOptions))]
		lang := envLangOptions[rand.IntN(len(envLangOptions))]
		a.envTimezone.Set(tz)
		a.envLang.Set(lang)
	}
}

// refreshData reloads proxies and environments from the server, then syncs
// environments from the local YSBrowser service (launching it when needed).
func (a *App) refreshData(c *ui.Context) {
	seq := a.refreshSeq.Add(1)
	a.busy.Set(true)
	api := a.api
	mode := a.mode()
	apiKey := strings.TrimSpace(a.ysKey.Peek())
	ysPath := strings.TrimSpace(a.ysPath.Peek())
	factory := a.ysFactory
	// post applies the result on the UI goroutine only when this refresh is
	// still the latest one; a superseded refresh leaves busy to its successor.
	post := func(fn func()) {
		c.Post(func() {
			if a.refreshSeq.Load() != seq {
				return
			}
			fn()
		})
	}
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		proxies, err := api.ListProxies(ctx)
		if err != nil {
			msg := friendlyErr(err)
			post(func() {
				a.busy.Set(false)
				c.Toast(locales.ToastLoadProxiesFailed(msg))
			})
			return
		}
		if proxies == nil {
			proxies = []apitypes.Proxy{}
		}
		serverEnvs, err := api.ListEnvironments(ctx)
		if err != nil {
			msg := friendlyErr(err)
			post(func() {
				a.busy.Set(false)
				a.applyProxies(proxies)
				c.Toast(locales.ToastLoadEnvsFailed(msg))
			})
			return
		}
		appGroups, err := api.ListGroups(ctx)
		if err != nil {
			msg := friendlyErr(err)
			post(func() {
				a.busy.Set(false)
				a.applyProxies(proxies)
				c.Toast(locales.ToastLoadGroupsFailed(msg))
			})
			return
		}
		accounts, err := api.ListAccounts(ctx)
		if err != nil {
			msg := friendlyErr(err)
			post(func() {
				a.busy.Set(false)
				a.applyProxies(proxies)
				a.applyAppGroups(appGroups)
				c.Toast(locales.ToastLoadAccountsFailed(msg))
			})
			return
		}

		if mode == "cli" {
			rows := cliRowsFromRecords(serverEnvs, a)
			ready := ysPath != ""
			post(func() {
				a.busy.Set(false)
				a.applyProxies(proxies)
				a.applyAppGroups(appGroups)
				a.applyAccounts(accounts)
				a.ysOnline.Set(ready)
				if ready {
					a.ysMessage.Set(locales.YsCliReady(filepath.Base(ysPath)))
				} else {
					a.ysMessage.Set(locales.HomeYsNoPath())
				}
				a.ysEnvs = map[int64]ys.Environment{}
				a.groups.Set([]ys.Group{})
				a.applyEnvs(rows)
			})
			return
		}
		apiEnvs := filterModeRecords(serverEnvs, "api")

		if strings.TrimSpace(apiKey) == "" {
			rows := envRowsFromRecords(apiEnvs)
			post(func() {
				a.busy.Set(false)
				a.applyProxies(proxies)
				a.applyAppGroups(appGroups)
				a.applyAccounts(accounts)
				a.ysOnline.Set(false)
				a.ysMessage.Set(locales.HomeYsNoKey())
				a.ysEnvs = map[int64]ys.Environment{}
				a.groups.Set([]ys.Group{})
				a.groupOpts.Set([]string{})
				a.applyEnvs(rows)
			})
			return
		}

		yc := factory(apiKey)
		ysStatus, stErr := yc.Status(ctx)
		if stErr != nil && strings.TrimSpace(ysPath) != "" {
			if launchErr := ys.Launch(ysPath, apiKey); launchErr == nil {
				deadline := time.Now().Add(8 * time.Second)
				for {
					if s, e := yc.Status(ctx); e == nil {
						ysStatus, stErr = s, nil
						break
					}
					if time.Now().After(deadline) || ctx.Err() != nil {
						break
					}
					time.Sleep(300 * time.Millisecond)
				}
			}
		}
		if stErr != nil {
			stErrText := stErr.Error()
			rows := envRowsFromRecords(apiEnvs)
			post(func() {
				a.busy.Set(false)
				a.applyProxies(proxies)
				a.applyAppGroups(appGroups)
				a.applyAccounts(accounts)
				a.ysOnline.Set(false)
				a.ysMessage.Set(locales.YsNotConnectedErr(stErrText))
				a.ysEnvs = map[int64]ys.Environment{}
				a.groups.Set([]ys.Group{})
				a.groupOpts.Set([]string{})
				a.applyEnvs(rows)
			})
			return
		}

		ysList, listErr := yc.ListAllEnvironments(ctx)
		if listErr != nil {
			listErrText := listErr.Error()
			rows := envRowsFromRecords(apiEnvs)
			post(func() {
				a.busy.Set(false)
				a.applyProxies(proxies)
				a.applyAppGroups(appGroups)
				a.applyAccounts(accounts)
				a.ysOnline.Set(false)
				a.ysMessage.Set(locales.YsReadEnvFailed(listErrText))
				a.ysEnvs = map[int64]ys.Environment{}
				a.groups.Set([]ys.Group{})
				a.groupOpts.Set([]string{})
				a.applyEnvs(rows)
			})
			return
		}
		groups, _ := yc.ListAllGroups(ctx)
		if groups == nil {
			groups = []ys.Group{}
		}

		recByBrowser := make(map[int64]apitypes.Environment, len(apiEnvs))
		for _, r := range apiEnvs {
			recByBrowser[r.BrowserID] = r
		}
		ysEnvMap := make(map[int64]ys.Environment, len(ysList))
		rows := make([]envRow, 0, len(ysList))
		for _, ye := range ysList {
			ysEnvMap[ye.BrowserID] = ye
			rec, hasRec := recByBrowser[ye.BrowserID]
			var proxyID *int64
			if hasRec {
				proxyID = rec.ProxyID
			}
			if proxyID == nil {
				proxyID = matchProxy(proxies, ye.ProxyConfig)
			}
			req := apitypes.Environment{
				Mode: "api", BrowserID: ye.BrowserID, ProfileID: ye.ProfileID, ProfileName: ye.ProfileName,
				GroupID: ye.GroupID, GroupName: ye.GroupName, ProxyID: proxyID,
				BrowserVersion: string(ye.BrowserVersion), OSName: ye.OSName, OSVersion: ye.OSVersion,
				Tabs: ye.Tabs, Status: ye.Status,
			}
			if hasRec {
				req.LastIP = rec.LastIP
			}
			saved, serr := api.UpsertEnvironment(ctx, req)
			if serr != nil {
				saved = apitypes.Environment{
					ID: rec.ID, BrowserID: req.BrowserID, ProfileID: req.ProfileID, ProfileName: req.ProfileName,
					GroupID: req.GroupID, GroupName: req.GroupName, ProxyID: proxyID,
					ProxyName: proxyNameByID(proxies, proxyID), BrowserVersion: req.BrowserVersion,
					OSName: req.OSName, OSVersion: req.OSVersion, Tabs: req.Tabs, Status: req.Status, LastIP: req.LastIP,
				}
				if hasRec {
					saved.AccountIDs = rec.AccountIDs
				}
			}
			rows = append(rows, envRowFromSaved(saved, ye))
		}
		for _, r := range apiEnvs {
			if _, ok := ysEnvMap[r.BrowserID]; !ok {
				_ = api.DeleteEnvironment(ctx, r.ID)
			}
		}

		post(func() {
			a.busy.Set(false)
			a.applyProxies(proxies)
			a.applyAppGroups(appGroups)
			a.applyAccounts(accounts)
			a.ysOnline.Set(true)
			a.ysMessage.Set(locales.YsConnected(ysStatus.Version, ysStatus.RunningBrowsers))
			a.ysEnvs = ysEnvMap
			a.groups.Set(groups)
			opts := make([]string, 0, len(groups))
			for _, g := range groups {
				opts = append(opts, groupLabel(g))
			}
			a.groupOpts.Set(opts)
			if !slices.Contains(opts, a.envGroup.Peek()) {
				if len(opts) > 0 {
					a.envGroup.Set(opts[0])
				} else {
					a.envGroup.Set("")
				}
			}
			a.applyEnvs(rows)
		})
	})
}

// --- environment actions ---

func (a *App) openNewEnvDialog() {
	a.editingEnvID = 0
	a.envEditing.Set(false)
	a.envDialogTitle.Set(locales.EnvDialogCreate())
	a.envDialogTab.Set(0)
	a.envDialogScroll.ScrollTo(0, 0)
	a.envError.Set("")
	a.envName.Set("")
	a.envTabs.Set("")
	a.envFPSeed.Set("")
	a.envChromeVersion.Set("")
	a.envPlatformVersion.Set("")
	a.envTimezone.Set("Asia/Shanghai")
	a.envLang.Set("zh-CN")
	a.envExtraArgs.Set("")
	a.envAccounts.Set([]string{})
	if a.mode() == "cli" {
		opts := localGroupOpts(a.appGroups.Peek())
		if !slices.Contains(opts, a.envGroup.Peek()) {
			a.envGroup.Set(ungroupedLabel)
		}
	} else if len(a.groupOpts.Peek()) > 0 && a.envGroup.Peek() == "" {
		a.envGroup.Set(a.groupOpts.Peek()[0])
	}
	opts := a.ysProxyOpts.Peek()
	if len(opts) > 0 {
		if cur := a.envProxy.Peek(); cur == "" || !slices.Contains(opts, cur) {
			pick := opts[0]
			for _, o := range opts {
				if o != directProxyLabel {
					pick = o
					break
				}
			}
			a.envProxy.Set(pick)
		}
	}
	a.showEnvDialog.Set(true)
}

func (a *App) openEditEnvDialog(c *ui.Context, row envRow) {
	if row.Mode == "api" || a.mode() == "api" {
		c.Toast(locales.ToastApiEditUnsupported())
		return
	}
	if row.Status == 1 || a.procs.running(row.RecordID) {
		c.Toast(locales.ToastEnvRunningCannotEdit())
		return
	}
	a.editingEnvID = row.RecordID
	a.envEditing.Set(true)
	a.envDialogTitle.Set(locales.EnvDialogEdit())
	a.envDialogTab.Set(0)
	a.envDialogScroll.ScrollTo(0, 0)
	a.envError.Set("")
	a.envName.Set(row.ProfileName)
	a.envTabs.Set(row.Tabs)
	a.envFPSeed.Set(row.FPSeed)
	a.envChromeVersion.Set(row.BrowserVersion)
	a.envPlatformVersion.Set(row.PlatformVersion)
	a.envTimezone.Set(row.Timezone)
	a.envLang.Set(row.Lang)
	a.envExtraArgs.Set(row.ExtraArgs)
	if a.mode() == "cli" {
		groupLabel := ungroupedLabel
		if row.GroupID != 0 {
			for _, g := range a.appGroups.Peek() {
				if g.ID == row.GroupID {
					groupLabel = appGroupLabel(g)
					break
				}
			}
		}
		a.envGroup.Set(groupLabel)
	}
	label := directProxyLabel
	if row.ProxyID != nil {
		if p, ok := findProxyByID(a.proxies.Peek(), *row.ProxyID); ok {
			label = proxyLabel(p)
		}
	}
	a.envProxy.Set(label)
	accountSel := make([]string, 0, len(row.AccountIDs))
	for _, id := range row.AccountIDs {
		accountSel = append(accountSel, strconv.FormatInt(id, 10))
	}
	a.envAccounts.Set(accountSel)
	a.showEnvDialog.Set(true)
}

func (a *App) createEnvironment(c *ui.Context) {
	if a.busy.Peek() {
		return
	}
	name := strings.TrimSpace(a.envName.Peek())
	if name == "" {
		a.envError.Set(locales.ErrEnvNameRequired())
		return
	}
	if len(name) > 64 {
		a.envError.Set(locales.ErrEnvNameTooLong())
		return
	}
	if a.mode() == "cli" {
		if a.editingEnvID > 0 {
			a.updateCLIEnvironment(c, name)
			return
		}
		a.createCLIEnvironment(c, name)
		return
	}
	group, ok := findGroupByLabel(a.groups.Peek(), a.envGroup.Peek())
	if !ok {
		a.envError.Set(locales.ErrEnvGroupRequiredApi())
		return
	}
	proxy, ok := findProxyByLabel(a.proxies.Peek(), a.envProxy.Peek())
	if !ok {
		a.envError.Set(locales.ErrProxyRequired())
		return
	}
	version := strings.TrimSpace(a.envVersion.Peek())
	if version == "" {
		a.envError.Set(locales.ErrVersionRequired())
		return
	}
	osName := a.envOS.Peek()
	if osName == "" {
		osName = "Windows 11"
	}
	apiKey := strings.TrimSpace(a.ysKey.Peek())
	ysPath := strings.TrimSpace(a.ysPath.Peek())
	if apiKey == "" {
		a.envError.Set(locales.ErrApiKeyMissing())
		return
	}
	tabs := strings.TrimSpace(a.envTabs.Peek())
	pc := proxyConfigFor(proxy)
	req := ys.AddEnvironmentRequest{
		GroupID: group.GroupID, BrowserType: 1, Browsers: "chrome_" + version, OS: osName,
		Resolutions: "1920x1080", WebRTC: 1, Canvas: 1, WebGL: 0, Audio: 1, FontMode: "default",
		CPUCores: 0, RAMSize: 0, Tabs: tabs, ProxyConfig: pc.String(),
	}
	a.envError.Set("")
	a.busy.Set(true)
	factory := a.ysFactory
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		yc := factory(apiKey)
		if err := ys.EnsureRunning(ctx, yc, ysPath, 8*time.Second); err != nil {
			msg := friendlyErr(err)
			c.Post(func() {
				a.busy.Set(false)
				a.envError.Set(locales.EnvErrorYsNotReady(msg))
			})
			return
		}
		if err := yc.AddEnvironments(ctx, []ys.AddEnvironmentRequest{req}); err != nil {
			msg := friendlyErr(err)
			c.Post(func() {
				a.busy.Set(false)
				a.envError.Set(locales.EnvErrorCreateFailed(msg))
			})
			return
		}
		c.Post(func() {
			a.busy.Set(false)
			a.showEnvDialog.Set(false)
			a.envName.Set("")
			a.envTabs.Set("")
			c.Toast(locales.ToastEnvCreated())
			a.refreshData(c)
		})
	})
}

func (a *App) createCLIEnvironment(c *ui.Context, name string) {
	proxy, ok := resolveCLIProxy(a.proxies.Peek(), a.envProxy.Peek())
	if !ok {
		a.envError.Set(locales.ErrProxyRequired())
		return
	}
	accountIDs, ok := resolveCLIAccounts(a.accounts.Peek(), a.envAccounts.Peek())
	if !ok {
		a.envError.Set(locales.ErrEnvAccountInvalid())
		return
	}
	group, ok := resolveCLIAppGroup(a.appGroups.Peek(), a.envGroup.Peek())
	if !ok {
		a.envError.Set(locales.ErrEnvInvalidGroup())
		return
	}
	chromeVersion := strings.TrimSpace(a.envChromeVersion.Peek())
	if chromeVersion != "" && !validVersionString(chromeVersion) {
		a.envError.Set(locales.ErrChromeVersionInvalid())
		return
	}
	platformVersion := strings.TrimSpace(a.envPlatformVersion.Peek())
	if platformVersion != "" && !validVersionString(platformVersion) {
		a.envError.Set(locales.ErrPlatformVersionInvalid())
		return
	}
	root := a.effectiveProfilesDir()
	spec, err := makeCLIProfileSpec(name, a.envFPSeed.Peek(), a.envTimezone.Peek(), a.envLang.Peek(),
		a.envTabs.Peek(), a.envExtraArgs.Peek(), root)
	if err != nil {
		a.envError.Set(err.Error())
		return
	}
	var proxyID *int64
	if proxy != nil {
		id := proxy.ID
		proxyID = &id
	}
	var groupID int64
	var groupName string
	if group != nil {
		groupID, groupName = group.ID, group.Name
	}
	req := apitypes.Environment{
		Mode: "cli", BrowserID: spec.BrowserID, ProfileID: spec.ProfileID, ProfileName: name,
		GroupID: groupID, GroupName: groupName,
		ProxyID: proxyID, AccountIDs: accountIDs, Tabs: strings.TrimSpace(a.envTabs.Peek()), Status: 0,
		BrowserVersion: chromeVersion, PlatformVersion: platformVersion,
		ProfileDir: spec.ProfileDir, FPSeed: spec.FPSeed, Timezone: spec.Timezone,
		Lang: spec.Lang, AcceptLang: spec.AcceptLang, ExtraArgs: spec.ExtraArgs,
	}
	a.envError.Set("")
	a.busy.Set(true)
	api := a.api
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := ensureProfileDir(spec.ProfileDir); err != nil {
			msg := locales.ErrCreateLocalDir(err.Error())
			c.Post(func() {
				a.busy.Set(false)
				a.envError.Set(msg)
			})
			return
		}
		if _, err := api.UpsertEnvironment(ctx, req); err != nil {
			_, _ = removeProfileDir(root, spec.ProfileDir)
			msg := friendlyErr(err)
			c.Post(func() {
				a.busy.Set(false)
				a.envError.Set(locales.EnvErrorCreateFailed(msg))
			})
			return
		}
		c.Post(func() {
			a.busy.Set(false)
			a.showEnvDialog.Set(false)
			a.envName.Set("")
			a.envTabs.Set("")
			a.envFPSeed.Set("")
			a.envChromeVersion.Set("")
			a.envPlatformVersion.Set("")
			a.envExtraArgs.Set("")
			c.Toast(locales.ToastEnvCreated())
			a.refreshData(c)
		})
	})
}

func (a *App) updateCLIEnvironment(c *ui.Context, name string) {
	proxy, ok := resolveCLIProxy(a.proxies.Peek(), a.envProxy.Peek())
	if !ok {
		a.envError.Set(locales.ErrProxyRequired())
		return
	}
	accountIDs, ok := resolveCLIAccounts(a.accounts.Peek(), a.envAccounts.Peek())
	if !ok {
		a.envError.Set(locales.ErrEnvAccountInvalid())
		return
	}
	group, ok := resolveCLIAppGroup(a.appGroups.Peek(), a.envGroup.Peek())
	if !ok {
		a.envError.Set(locales.ErrEnvInvalidGroup())
		return
	}
	if err := validateExtraArgs(a.envExtraArgs.Peek()); err != nil {
		a.envError.Set(err.Error())
		return
	}
	chromeVersion := strings.TrimSpace(a.envChromeVersion.Peek())
	if chromeVersion != "" && !validVersionString(chromeVersion) {
		a.envError.Set(locales.ErrChromeVersionInvalid())
		return
	}
	platformVersion := strings.TrimSpace(a.envPlatformVersion.Peek())
	if platformVersion != "" && !validVersionString(platformVersion) {
		a.envError.Set(locales.ErrPlatformVersionInvalid())
		return
	}
	tz := strings.TrimSpace(a.envTimezone.Peek())
	if tz == "" {
		tz = "Asia/Shanghai"
	}
	lang := strings.TrimSpace(a.envLang.Peek())
	if lang == "" {
		lang = "zh-CN"
	}
	seed := strings.TrimSpace(a.envFPSeed.Peek())
	if seed == "" {
		seed = randomSeed()
	}
	var proxyID *int64
	if proxy != nil {
		id := proxy.ID
		proxyID = &id
	}
	var groupID int64
	var groupName string
	if group != nil {
		groupID, groupName = group.ID, group.Name
	}
	req := apitypes.Environment{
		ProfileName: name, GroupID: groupID, GroupName: groupName,
		ProxyID: proxyID, AccountIDs: accountIDs, Tabs: strings.TrimSpace(a.envTabs.Peek()),
		BrowserVersion: chromeVersion, PlatformVersion: platformVersion,
		FPSeed: seed, Timezone: tz, Lang: lang, AcceptLang: acceptLangFor(lang),
		ExtraArgs: strings.TrimSpace(a.envExtraArgs.Peek()),
	}
	id := a.editingEnvID
	a.envError.Set("")
	a.busy.Set(true)
	api := a.api
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if _, err := api.UpdateEnvironmentConfig(ctx, id, req); err != nil {
			msg := friendlyErr(err)
			c.Post(func() {
				a.busy.Set(false)
				a.envError.Set(locales.ErrSaveFailed(msg))
			})
			return
		}
		c.Post(func() {
			a.busy.Set(false)
			a.showEnvDialog.Set(false)
			a.editingEnvID = 0
			a.envEditing.Set(false)
			c.Toast(locales.ToastEnvUpdated())
			a.refreshData(c)
		})
	})
}

func (a *App) setEnvStatus(browserID int64, status int, lastIP string) {
	a.setEnvStatusMatch(func(r envRow) bool { return r.BrowserID == browserID }, status, lastIP)
}

func (a *App) setEnvStatusByRecord(recordID int64, status int, lastIP string) {
	a.setEnvStatusMatch(func(r envRow) bool { return r.RecordID == recordID }, status, lastIP)
}

func (a *App) setEnvStatusMatch(match func(envRow) bool, status int, lastIP string) {
	rows := a.envs.Peek()
	next := make([]envRow, len(rows))
	copy(next, rows)
	for i := range next {
		if match(next[i]) {
			next[i].Status = status
			if lastIP != "" {
				next[i].LastIP = lastIP
			}
		}
	}
	a.applyEnvs(next)
}

func (a *App) openEnvironment(c *ui.Context, row envRow) {
	if row.Mode == "cli" || a.mode() == "cli" {
		a.openCLIEnvironment(c, row)
		return
	}
	if !a.ysOnline.Peek() {
		c.Toast(locales.ToastYsDisconnected())
		return
	}
	ye, ok := a.ysEnvs[row.BrowserID]
	if !ok {
		c.Toast(locales.ToastYsEnvNotFound())
		return
	}
	if strings.TrimSpace(ye.ProxyConfig) == "" || ye.ProxyConfig == "{}" {
		c.Toast(locales.ToastYsNoProxy())
		return
	}
	var apiKey string
	if u := a.user.Peek(); u != nil {
		apiKey = u.YSApiKey
	}
	api := a.api
	factory := a.ysFactory
	req := ys.OpenBrowserRequest(ye)
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		yc := factory(apiKey)
		ip, err := yc.OpenBrowser(ctx, req)
		if err != nil {
			msg := friendlyErr(err)
			c.Post(func() { c.Toast(locales.ToastStartFailed(msg)) })
			return
		}
		ipStr, loc := "", ""
		if ip != nil {
			ipStr = ip.IP
			loc = joinNonEmpty(ip.City, ip.Region, ip.CountryCode)
		}
		if row.RecordID > 0 {
			_, _ = api.UpdateEnvironmentState(ctx, row.RecordID, 1, ipStr)
		}
		c.Post(func() {
			a.setEnvStatus(row.BrowserID, 1, ipStr)
			switch {
			case ipStr != "" && loc != "":
				c.Toast(locales.ToastStartedIPLoc(row.ProfileName, ipStr, loc))
			case ipStr != "":
				c.Toast(locales.ToastStartedIP(row.ProfileName, ipStr))
			default:
				c.Toast(locales.ToastStarted(row.ProfileName))
			}
		})
	})
}

func (a *App) closeEnvironment(c *ui.Context, row envRow) {
	if row.Mode == "cli" || a.mode() == "cli" {
		a.closeCLIEnvironment(c, row)
		return
	}
	if !a.ysOnline.Peek() {
		c.Toast(locales.ToastYsDisconnectedClose())
		return
	}
	var apiKey string
	if u := a.user.Peek(); u != nil {
		apiKey = u.YSApiKey
	}
	api := a.api
	factory := a.ysFactory
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		yc := factory(apiKey)
		if err := yc.CloseBrowser(ctx, row.BrowserID); err != nil {
			msg := friendlyErr(err)
			c.Post(func() { c.Toast(locales.ToastCloseFailed(msg)) })
			return
		}
		if row.RecordID > 0 {
			_, _ = api.UpdateEnvironmentState(ctx, row.RecordID, 0, row.LastIP)
		}
		c.Post(func() {
			a.setEnvStatus(row.BrowserID, 0, row.LastIP)
			c.Toast(locales.ToastClosed(row.ProfileName))
		})
	})
}

// openCLIEnvironment launches the modified YSbrowser directly with per-profile
// command-line flags (no API key, no local API service). The launch itself is
// shared with the built-in API server.
func (a *App) openCLIEnvironment(c *ui.Context, row envRow) {
	exePath := strings.TrimSpace(a.ysPath.Peek())
	var proxy *apitypes.Proxy
	if row.ProxyID != nil {
		if p, ok := findProxyByID(a.proxies.Peek(), *row.ProxyID); ok {
			proxy = &p
		}
	}
	a.exec(func() {
		info, err := a.launchCLIProcess(row, exePath, proxy)
		c.Post(func() {
			if err != nil {
				c.Toast(err.Error())
				return
			}
			switch {
			case info.IP != "" && info.Location != "":
				c.Toast(locales.ToastStartedIPLoc(row.ProfileName, info.IP, info.Location))
			case info.IP != "":
				c.Toast(locales.ToastStartedIP(row.ProfileName, info.IP))
			default:
				c.Toast(locales.ToastStarted(row.ProfileName))
			}
		})
	})
}

func (a *App) closeCLIEnvironment(c *ui.Context, row envRow) {
	a.exec(func() {
		if err := a.closeCLIProcess(row); err != nil {
			c.Post(func() { c.Toast(err.Error()) })
			return
		}
		c.Post(func() { c.Toast(locales.ToastClosed(row.ProfileName)) })
	})
}

// stopProcessTree kills a tracked CLI browser process and removes it.
func (a *App) stopProcessTree(recordID int64) error {
	p := a.procs.get(recordID)
	if p == nil {
		return errors.New(locales.RuntimeNoProcess())
	}
	err := p.Kill()
	a.procs.remove(recordID, p)
	return err
}

// --- proxy actions ---

func (a *App) openNewProxyDialog() {
	a.editingProxyID = 0
	a.proxyDialogTitle.Set(locales.ProxyDialogAdd())
	a.proxyError.Set("")
	a.proxyTestResult.Set("")
	a.pCheckDup.Set(true)
	a.pName.Set("")
	a.pLink.Set("")
	a.pType.Set("http")
	a.pHost.Set("")
	a.pPort.Set("8080")
	a.pUser.Set("")
	a.pPass.Set("")
	a.pRemark.Set("")
	a.showProxyDialog.Set(true)
}

func (a *App) openEditProxyDialog(p apitypes.Proxy) {
	a.editingProxyID = p.ID
	a.proxyDialogTitle.Set(locales.ProxyDialogEdit())
	a.proxyError.Set("")
	a.proxyTestResult.Set("")
	a.pCheckDup.Set(true)
	a.pName.Set(p.Name)
	a.pLink.Set("")
	a.pType.Set(p.Type)
	a.pHost.Set(p.Host)
	a.pPort.Set(strconv.Itoa(p.Port))
	a.pUser.Set(p.Username)
	a.pPass.Set(p.Password)
	a.pRemark.Set(p.Remark)
	a.showProxyDialog.Set(true)
}

func proxyPortValid(port string) bool {
	n, err := strconv.Atoi(strings.TrimSpace(port))
	return err == nil && n >= 1 && n <= 65535
}

// parseProxyLink extracts proxy fields from a pasted link. It accepts
// "scheme://user:pass@host:port" and "scheme://host:port:user:pass", with the
// scheme optional for the userinfo form. typ is empty when no scheme is given.
func parseProxyLink(raw string) (typ, host, port, user, pass string, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", "", "", "", false
	}
	if i := strings.Index(s, "://"); i > 0 {
		switch strings.ToLower(strings.TrimSpace(s[:i])) {
		case "http", "https":
			typ = "http"
		case "socks5", "socks5h", "socks":
			typ = "socks5"
		default:
			return "", "", "", "", "", false
		}
		s = strings.TrimSpace(s[i+3:])
	}
	if s == "" {
		return "", "", "", "", "", false
	}
	if at := strings.LastIndex(s, "@"); at >= 0 {
		info, hostport := s[:at], s[at+1:]
		if u, p, has := strings.Cut(info, ":"); has {
			user, pass = u, p
		} else {
			user = info
		}
		if dec, err := url.PathUnescape(user); err == nil {
			user = dec
		}
		if dec, err := url.PathUnescape(pass); err == nil {
			pass = dec
		}
		h, p, err := net.SplitHostPort(hostport)
		if err != nil || !proxyPortValid(p) {
			return "", "", "", "", "", false
		}
		return typ, strings.Trim(h, "[]"), p, user, pass, true
	}
	parts := strings.SplitN(s, ":", 4)
	if len(parts) < 2 || !proxyPortValid(parts[1]) {
		return "", "", "", "", "", false
	}
	host = parts[0]
	port = parts[1]
	if len(parts) >= 3 {
		user = parts[2]
	}
	if len(parts) >= 4 {
		pass = parts[3]
	}
	return typ, host, port, user, pass, true
}

// applyProxyLink fills the proxy dialog fields from the pasted link.
func (a *App) applyProxyLink() {
	typ, host, port, user, pass, ok := parseProxyLink(a.pLink.Get())
	if !ok {
		return
	}
	if typ != "" {
		a.pType.Set(typ)
	}
	a.pHost.Set(host)
	a.pPort.Set(port)
	a.pUser.Set(user)
	a.pPass.Set(pass)
}

func validateProxyForm(name, typ, host, portStr, username, password, remark string) (apitypes.Proxy, error) {
	host = strings.TrimSpace(host)
	typ = strings.ToLower(strings.TrimSpace(typ))
	// Accept a pasted proxy link in the host field as well.
	if strings.Contains(host, "://") || strings.Contains(host, "@") || strings.Count(host, ":") >= 2 {
		if pt, ph, pp, pu, pw, ok := parseProxyLink(host); ok {
			if pt != "" {
				typ = pt
			}
			host = ph
			if strings.TrimSpace(portStr) == "" {
				portStr = pp
			}
			if strings.TrimSpace(username) == "" {
				username = pu
			}
			if password == "" {
				password = pw
			}
		}
	}
	p := apitypes.Proxy{
		Name: strings.TrimSpace(name), Type: typ, Host: host,
		Username: strings.TrimSpace(username), Password: password, Remark: strings.TrimSpace(remark),
	}
	if p.Name == "" {
		return p, errors.New(locales.ProxyErrName())
	}
	if p.Type != "http" && p.Type != "socks5" {
		return p, errors.New(locales.ProxyErrType())
	}
	if p.Host == "" {
		return p, errors.New(locales.ProxyErrHost())
	}
	port, err := strconv.Atoi(strings.TrimSpace(portStr))
	if err != nil || port < 1 || port > 65535 {
		return p, errors.New(locales.ProxyErrPort())
	}
	p.Port = port
	return p, nil
}

// proxyFormValues validates the proxy dialog fields. An empty name falls back
// to "host:port", matching BitBrowser where proxies have no separate name.
func (a *App) proxyFormValues() (apitypes.Proxy, error) {
	rawName := strings.TrimSpace(a.pName.Peek())
	name := rawName
	if name == "" {
		name = locales.ProxyDefaultName()
	}
	p, err := validateProxyForm(name, a.pType.Peek(), a.pHost.Peek(), a.pPort.Peek(),
		a.pUser.Peek(), a.pPass.Peek(), a.pRemark.Peek())
	if err != nil {
		return p, err
	}
	if rawName == "" {
		p.Name = p.Host + ":" + strconv.Itoa(p.Port)
	}
	return p, nil
}

func (a *App) saveProxy(c *ui.Context) {
	p, err := a.proxyFormValues()
	if err != nil {
		a.proxyError.Set(err.Error())
		return
	}
	if a.pCheckDup.Peek() {
		for _, ex := range a.proxies.Peek() {
			if ex.ID == a.editingProxyID {
				continue
			}
			if strings.EqualFold(ex.Host, p.Host) && ex.Port == p.Port && strings.EqualFold(ex.Type, p.Type) {
				a.proxyError.Set(locales.ProxyErrDuplicate(ex.Host, strconv.Itoa(ex.Port)))
				return
			}
		}
	}
	a.proxyError.Set("")
	editID := a.editingProxyID
	api := a.api
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var err error
		if editID > 0 {
			_, err = api.UpdateProxy(ctx, editID, p)
		} else {
			_, err = api.CreateProxy(ctx, p)
		}
		if err != nil {
			e := friendlyErr(err)
			c.Post(func() { a.proxyError.Set(e) })
			return
		}
		c.Post(func() {
			a.showProxyDialog.Set(false)
			a.editingProxyID = 0
			if editID > 0 {
				// Connection details changed: the previous test result is stale.
				a.proxyTestStateSignal(editID).Set(proxyTestState{})
				c.Toast(locales.ToastProxyUpdated())
			} else {
				c.Toast(locales.ToastProxyAdded())
			}
			a.refreshData(c)
		})
	})
}

// testProxyDraft checks the values currently typed into the proxy dialog
// without saving them first.
func (a *App) testProxyDraft(c *ui.Context) {
	p, err := a.proxyFormValues()
	if err != nil {
		a.proxyError.Set(err.Error())
		return
	}
	// Draft testing does not need a stored name; fall back to the host.
	if strings.TrimSpace(a.pName.Peek()) == "" {
		p.Name = p.Host
	}
	a.proxyError.Set("")
	a.testProxy(c, p)
}

func (a *App) testProxy(c *ui.Context, p apitypes.Proxy) {
	a.proxyTestResult.Set(locales.ProxyTesting(p.Name))
	if p.ID > 0 {
		a.proxyTestStateSignal(p.ID).Set(proxyTestState{Status: testStateTesting})
	}
	if a.mode() == "cli" {
		lookup := a.lookupExit
		lookupChain := a.lookupChain
		cfg, proxies := a.readLaunchSnapshot()
		outer, outerErr := resolveGlobalOuter(cfg, proxies)
		var stateSig *ui.Signal[proxyTestState]
		if p.ID > 0 {
			stateSig = a.proxyTestStateSignal(p.ID)
		}
		a.exec(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			var info proxyExitInfo
			var err error
			switch {
			case outerErr != nil:
				err = outerErr
			case outer != nil:
				info, err = lookupChain(ctx, &p, outer)
			default:
				info, err = lookup(ctx, p)
			}
			if err != nil {
				msg := friendlyErr(err)
				if stateSig != nil {
					c.Post(func() { stateSig.Set(proxyTestState{Status: testStateFail, Text: msg}) })
				}
				c.Post(func() {
					a.proxyTestResult.Set(locales.ProxyTestFail(p.Name, msg))
					c.Toast(locales.ToastProxyTestFailed(msg))
				})
				return
			}
			c.Post(func() {
				if stateSig != nil {
					stateSig.Set(proxyTestState{Status: testStateOK, Text: joinNonEmpty(info.IP, info.Location)})
				}
				txt := proxyTestSuccessText(p.Name, info.IP, info.Location)
				a.proxyTestResult.Set(txt)
				c.Toast(txt)
			})
		})
		return
	}
	apiKey := strings.TrimSpace(a.ysKey.Peek())
	if apiKey == "" {
		a.proxyTestResult.Set("")
		if p.ID > 0 {
			a.proxyTestStateSignal(p.ID).Set(proxyTestState{})
		}
		c.Toast(locales.ErrApiKeyMissing())
		return
	}
	factory := a.ysFactory
	var stateSig *ui.Signal[proxyTestState]
	if p.ID > 0 {
		stateSig = a.proxyTestStateSignal(p.ID)
	}
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		yc := factory(apiKey)
		res, err := yc.TestProxy(ctx, p.Host, p.Port, p.Username, p.Password)
		if err != nil {
			msg := friendlyErr(err)
			if stateSig != nil {
				c.Post(func() { stateSig.Set(proxyTestState{Status: testStateFail, Text: msg}) })
			}
			c.Post(func() {
				a.proxyTestResult.Set(locales.ProxyTestFail(p.Name, msg))
				c.Toast(locales.ToastProxyTestFailed(msg))
			})
			return
		}
		loc := joinNonEmpty(res.IPInfo.City, res.IPInfo.CountryCode)
		c.Post(func() {
			if stateSig != nil {
				stateSig.Set(proxyTestState{Status: testStateOK, Text: joinNonEmpty(res.IP, loc)})
			}
			txt := proxyTestSuccessText(p.Name, res.IP, loc)
			a.proxyTestResult.Set(txt)
			c.Toast(txt)
		})
	})
}

// --- group actions ---

func (a *App) openNewGroupDialog() {
	a.editingGroupID = 0
	a.groupDialogTitle.Set(locales.GroupDialogAdd())
	a.groupError.Set("")
	a.gName.Set("")
	a.gSort.Set("0")
	a.gOwner.Set(a.currentEmail())
	a.showGroupDialog.Set(true)
}

func (a *App) openEditGroupDialog(g apitypes.Group) {
	a.editingGroupID = g.ID
	a.groupDialogTitle.Set(locales.GroupDialogEdit())
	a.groupError.Set("")
	a.gName.Set(g.Name)
	a.gSort.Set(strconv.Itoa(g.Sort))
	a.gOwner.Set(a.currentEmail())
	a.showGroupDialog.Set(true)
}

func (a *App) currentEmail() string {
	if u := a.user.Peek(); u != nil {
		return u.Email
	}
	return ""
}

func validateGroupForm(name, sortStr string) (apitypes.Group, error) {
	var g apitypes.Group
	g.Name = strings.TrimSpace(name)
	if g.Name == "" || len(g.Name) > 64 {
		return g, errors.New(locales.GroupErrName())
	}
	sort, err := strconv.Atoi(strings.TrimSpace(sortStr))
	if err != nil || sort < -999999 || sort > 999999 {
		return g, errors.New(locales.GroupErrSort())
	}
	g.Sort = sort
	return g, nil
}

func (a *App) saveGroup(c *ui.Context) {
	if a.busy.Peek() {
		return
	}
	g, err := validateGroupForm(a.gName.Peek(), a.gSort.Peek())
	if err != nil {
		a.groupError.Set(err.Error())
		return
	}
	a.groupError.Set("")
	editID := a.editingGroupID
	api := a.api
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if editID > 0 {
			_, err = api.UpdateGroup(ctx, editID, g)
		} else {
			_, err = api.CreateGroup(ctx, g)
		}
		if err != nil {
			e := friendlyErr(err)
			c.Post(func() { a.groupError.Set(e) })
			return
		}
		c.Post(func() {
			a.showGroupDialog.Set(false)
			a.editingGroupID = 0
			if editID > 0 {
				c.Toast(locales.ToastGroupUpdated())
			} else {
				c.Toast(locales.ToastGroupAdded())
			}
			a.refreshData(c)
		})
	})
}

func copyGroupName(base string, existing map[string]bool) string {
	for n := 1; ; n++ {
		suffix := locales.GroupCopySuffix()
		if n > 1 {
			suffix = locales.GroupCopySuffixN(n)
		}
		maxBase := 64 - len(suffix)
		b := base
		if len(b) > maxBase {
			runes := []rune(b)
			for len(string(runes)) > maxBase {
				runes = runes[:len(runes)-1]
			}
			b = string(runes)
		}
		cand := b + suffix
		if !existing[strings.ToLower(cand)] {
			return cand
		}
	}
}

func (a *App) duplicateGroup(c *ui.Context, g apitypes.Group) {
	if a.busy.Peek() {
		return
	}
	names := make(map[string]bool, len(a.appGroups.Peek()))
	for _, ex := range a.appGroups.Peek() {
		names[strings.ToLower(ex.Name)] = true
	}
	cp := apitypes.Group{Name: copyGroupName(g.Name, names), Sort: g.Sort}
	api := a.api
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if _, err := api.CreateGroup(ctx, cp); err != nil {
			msg := friendlyErr(err)
			c.Post(func() { c.Toast(locales.ToastCopyGroupFailed(msg)) })
			return
		}
		c.Post(func() {
			c.Toast(locales.ToastGroupCopied(cp.Name))
			a.refreshData(c)
		})
	})
}

func (a *App) askDeleteGroup(g apitypes.Group) {
	a.deleteTarget = deleteTarget{kind: "group", group: g}
	a.showDeleteDialog.Set(true)
}

// --- account actions ---

// accountBindingLabel renders "Type · Username" for a bound account.
func accountBindingLabel(typ, name string) string {
	typ, name = strings.TrimSpace(typ), strings.TrimSpace(name)
	switch {
	case name == "":
		return typ
	case typ == "" || typ == name:
		return name
	default:
		return typ + " · " + name
	}
}

// envAccountLabels resolves bound account IDs to display labels. Unknown IDs
// (for example an account deleted by another session) are skipped.
func (a *App) envAccountLabels(ids []int64) []string {
	if len(ids) == 0 {
		return nil
	}
	byID := make(map[int64]apitypes.Account, len(a.accounts.Get()))
	for _, ac := range a.accounts.Get() {
		byID[ac.ID] = ac
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if ac, ok := byID[id]; ok {
			out = append(out, accountBindingLabel(ac.AccountType, accountDisplayName(ac)))
		}
	}
	return out
}

// envAccountSelectionText joins the currently selected accounts in the dialog.
func (a *App) envAccountSelectionText() string {
	sel := a.envAccounts.Get()
	if len(sel) == 0 {
		return locales.EnvAccountUnbound()
	}
	ids := make([]int64, 0, len(sel))
	for _, raw := range sel {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	labels := a.envAccountLabels(ids)
	if len(labels) == 0 {
		return locales.EnvAccountUnbound()
	}
	return strings.Join(labels, ", ")
}

// resolveCLIAccounts maps the dialog's selected IDs to account IDs; empty is
// valid and returns a non-nil slice so the API clears the binding.
func resolveCLIAccounts(accounts []apitypes.Account, selected []string) ([]int64, bool) {
	valid := make(map[int64]bool, len(accounts))
	for _, ac := range accounts {
		valid[ac.ID] = true
	}
	out := make([]int64, 0, len(selected))
	seen := make(map[int64]bool, len(selected))
	for _, raw := range selected {
		id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || id <= 0 || !valid[id] {
			return nil, false
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, true
}

func (a *App) accountTypeOptionLabel(v string) string {
	if v == "Other" {
		return locales.AccountTypeOther()
	}
	return v
}

// accountTypeOptionValues keeps a legacy/custom value selectable when editing.
func (a *App) accountTypeOptionValues() []string {
	vals := append([]string(nil), accountTypeOptions...)
	if cur := strings.TrimSpace(a.acType.Peek()); cur != "" && !slices.Contains(vals, cur) {
		vals = append(vals, cur)
	}
	return vals
}

// accountByID looks up an account in the tenant's loaded account list.
func (a *App) accountByID(id int64) (apitypes.Account, bool) {
	for _, ac := range a.accounts.Peek() {
		if ac.ID == id {
			return ac, true
		}
	}
	return apitypes.Account{}, false
}

// openEnvDetail shows the read-only details of a browser window, including
// its bound accounts. Clicking the window name or account line calls this.
func (a *App) openEnvDetail(r envRow) {
	cp := r
	cp.AccountIDs = append([]int64(nil), r.AccountIDs...)
	a.envDetailRow.Set(&cp)
	a.showEnvDetail.Set(true)
}

func accountDisplayName(ac apitypes.Account) string {
	for _, v := range []string{ac.Username, ac.Email, ac.PlatformUID, ac.AccountType} {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return strconv.FormatInt(ac.ID, 10)
}

func (a *App) openNewAccountDialog() {
	a.editingAccountID = 0
	a.accountDialogTitle.Set(locales.AccountDialogAdd())
	a.accountError.Set("")
	a.acType.Set("Twitter")
	a.acUsername.Set("")
	a.acPassword.Set("")
	a.acEmail.Set("")
	a.acPhone.Set("")
	a.acPlatformUID.Set("")
	a.acHomepage.Set("")
	a.acTwoFA.Set("")
	a.acRecoveryEmail.Set("")
	a.acRemark.Set("")
	a.showAccountDialog.Set(true)
}

func (a *App) openEditAccountDialog(ac apitypes.Account) {
	a.editingAccountID = ac.ID
	a.accountDialogTitle.Set(locales.AccountDialogEdit())
	a.accountError.Set("")
	a.acType.Set(ac.AccountType)
	a.acUsername.Set(ac.Username)
	a.acPassword.Set(ac.Password)
	a.acEmail.Set(ac.Email)
	a.acPhone.Set(ac.Phone)
	a.acPlatformUID.Set(ac.PlatformUID)
	a.acHomepage.Set(ac.HomepageURL)
	a.acTwoFA.Set(ac.TwoFASecret)
	a.acRecoveryEmail.Set(ac.RecoveryEmail)
	a.acRemark.Set(ac.Remark)
	a.showAccountDialog.Set(true)
}

func validateAccountForm(typeVal, username, password, email, phone, uid, homepage, twofa, recovery, remark string) (apitypes.Account, error) {
	ac := apitypes.Account{
		AccountType:   strings.TrimSpace(typeVal),
		Username:      strings.TrimSpace(username),
		Password:      password,
		Email:         strings.TrimSpace(email),
		Phone:         strings.TrimSpace(phone),
		PlatformUID:   strings.TrimSpace(uid),
		HomepageURL:   strings.TrimSpace(homepage),
		TwoFASecret:   strings.TrimSpace(twofa),
		RecoveryEmail: strings.TrimSpace(recovery),
		Remark:        strings.TrimSpace(remark),
	}
	if ac.AccountType == "" || len(ac.AccountType) > 64 {
		return ac, errors.New(locales.AccountErrType())
	}
	if len(ac.Username) > 255 || len(ac.Password) > 512 || len(ac.Email) > 254 ||
		len(ac.Phone) > 64 || len(ac.PlatformUID) > 128 || len(ac.HomepageURL) > 1024 ||
		len(ac.TwoFASecret) > 512 || len(ac.RecoveryEmail) > 254 || len(ac.Remark) > 2000 {
		return ac, errors.New(locales.AccountErrTooLong())
	}
	return ac, nil
}

func (a *App) saveAccount(c *ui.Context) {
	if a.busy.Peek() {
		return
	}
	ac, err := validateAccountForm(
		a.acType.Peek(), a.acUsername.Peek(), a.acPassword.Peek(), a.acEmail.Peek(),
		a.acPhone.Peek(), a.acPlatformUID.Peek(), a.acHomepage.Peek(), a.acTwoFA.Peek(),
		a.acRecoveryEmail.Peek(), a.acRemark.Peek(),
	)
	if err != nil {
		a.accountError.Set(err.Error())
		return
	}
	a.accountError.Set("")
	editID := a.editingAccountID
	api := a.api
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if editID > 0 {
			_, err = api.UpdateAccount(ctx, editID, ac)
		} else {
			_, err = api.CreateAccount(ctx, ac)
		}
		if err != nil {
			e := friendlyErr(err)
			c.Post(func() { a.accountError.Set(e) })
			return
		}
		c.Post(func() {
			a.showAccountDialog.Set(false)
			a.editingAccountID = 0
			if editID > 0 {
				c.Toast(locales.ToastAccountUpdated())
			} else {
				c.Toast(locales.ToastAccountAdded())
			}
			a.refreshData(c)
		})
	})
}

func (a *App) askDeleteAccount(ac apitypes.Account) {
	a.deleteTarget = deleteTarget{kind: "account", account: ac}
	a.showDeleteDialog.Set(true)
}

// --- delete confirmation ---

func (a *App) askDeleteEnv(row envRow) {
	a.deleteTarget = deleteTarget{kind: "env", env: row}
	a.showDeleteDialog.Set(true)
}

func (a *App) askDeleteSelectedEnvs() {
	rows := a.selectedEnvRows()
	if len(rows) == 0 {
		return
	}
	a.deleteTarget = deleteTarget{kind: "env-batch", envs: rows}
	a.showDeleteDialog.Set(true)
}

func (a *App) askDeleteProxy(p apitypes.Proxy) {
	a.deleteTarget = deleteTarget{kind: "proxy", proxy: p}
	a.showDeleteDialog.Set(true)
}

func (a *App) confirmDelete(c *ui.Context) {
	t := a.deleteTarget
	a.showDeleteDialog.Set(false)
	api := a.api
	if t.kind == "env" {
		row := t.env
		if row.Mode == "cli" || a.mode() == "cli" {
			root := a.effectiveProfilesDir()
			a.exec(func() {
				if a.procs.running(row.RecordID) {
					_ = a.stopProcessTree(row.RecordID)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				if row.RecordID > 0 {
					if err := api.DeleteEnvironment(ctx, row.RecordID); err != nil {
						msg := friendlyErr(err)
						c.Post(func() { c.Toast(locales.ToastDeleteFailed(msg)) })
						return
					}
				}
				removed, rerr := removeProfileDir(root, row.ProfileDir)
				c.Post(func() {
					msg := locales.ToastEnvDeleted(row.ProfileName)
					if rerr != nil {
						msg = locales.ToastEnvDeletedDirFailed(row.ProfileName, rerr.Error())
					} else if removed {
						msg = locales.ToastEnvDeletedCleaned(row.ProfileName)
					}
					c.Toast(msg)
					a.refreshData(c)
				})
			})
			return
		}
		apiKey := strings.TrimSpace(a.ysKey.Peek())
		factory := a.ysFactory
		a.exec(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if row.Status == 1 {
				_ = factory(apiKey).CloseBrowser(ctx, row.BrowserID)
			}
			if err := factory(apiKey).DeleteEnvironments(ctx, []string{strconv.FormatInt(row.BrowserID, 10)}); err != nil {
				msg := friendlyErr(err)
				c.Post(func() { c.Toast(locales.ToastDeleteFailed(msg)) })
				return
			}
			if row.RecordID > 0 {
				_ = api.DeleteEnvironment(ctx, row.RecordID)
			}
			c.Post(func() {
				c.Toast(locales.ToastEnvDeleted(row.ProfileName))
				a.refreshData(c)
			})
		})
		return
	}
	if t.kind == "env-batch" {
		rows := t.envs
		isCLI := a.mode() == "cli"
		if !isCLI {
			isCLI = true
			for _, r := range rows {
				if r.Mode != "cli" {
					isCLI = false
					break
				}
			}
		}
		root := a.effectiveProfilesDir()
		apiKey := strings.TrimSpace(a.ysKey.Peek())
		factory := a.ysFactory
		a.exec(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second+time.Duration(len(rows))*5*time.Second)
			defer cancel()
			if isCLI {
				okCount, failCount, dirFailCount := 0, 0, 0
				firstErr, firstDirErr := "", ""
				var deletedIDs []int64
				for _, row := range rows {
					if row.RecordID > 0 && a.procs.running(row.RecordID) {
						_ = a.stopProcessTree(row.RecordID)
					}
					if row.RecordID > 0 {
						if err := api.DeleteEnvironment(ctx, row.RecordID); err != nil {
							failCount++
							if firstErr == "" {
								firstErr = friendlyErr(err)
							}
							continue
						}
					}
					okCount++
					deletedIDs = append(deletedIDs, row.RecordID)
					if _, rerr := removeProfileDir(root, row.ProfileDir); rerr != nil {
						dirFailCount++
						if firstDirErr == "" {
							firstDirErr = rerr.Error()
						}
					}
				}
				c.Post(func() {
					switch {
					case okCount == 0:
						c.Toast(locales.EnvBatchDeleteNone(firstErr))
					case failCount > 0:
						c.Toast(locales.EnvBatchDeletedPartial(okCount, failCount, firstErr))
					case dirFailCount > 0:
						c.Toast(locales.EnvBatchDeletedDirFailed(okCount, dirFailCount, firstDirErr))
					default:
						c.Toast(locales.EnvBatchDeleted(okCount))
					}
					a.removeEnvSelection(deletedIDs)
					a.refreshData(c)
				})
				return
			}
			// Legacy API-mode batch delete: close running browsers through the
			// YSBrowser service, delete them there and remove local records.
			okCount, failCount := 0, 0
			firstErr := ""
			var deletedIDs []int64
			for _, row := range rows {
				if row.Status == 1 {
					_ = factory(apiKey).CloseBrowser(ctx, row.BrowserID)
				}
				if err := factory(apiKey).DeleteEnvironments(ctx, []string{strconv.FormatInt(row.BrowserID, 10)}); err != nil {
					failCount++
					if firstErr == "" {
						firstErr = friendlyErr(err)
					}
					continue
				}
				if row.RecordID > 0 {
					_ = api.DeleteEnvironment(ctx, row.RecordID)
				}
				okCount++
				deletedIDs = append(deletedIDs, row.RecordID)
			}
			c.Post(func() {
				switch {
				case okCount == 0:
					c.Toast(locales.EnvBatchDeleteNone(firstErr))
				case failCount > 0:
					c.Toast(locales.EnvBatchDeletedPartial(okCount, failCount, firstErr))
				default:
					c.Toast(locales.EnvBatchDeleted(okCount))
				}
				a.removeEnvSelection(deletedIDs)
				a.refreshData(c)
			})
		})
		return
	}
	if t.kind == "account" {
		ac := t.account
		a.exec(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := api.DeleteAccount(ctx, ac.ID); err != nil {
				msg := friendlyErr(err)
				c.Post(func() { c.Toast(locales.ToastDeleteFailed(msg)) })
				return
			}
			c.Post(func() {
				c.Toast(locales.ToastAccountDeleted(accountDisplayName(ac)))
				a.refreshData(c)
			})
		})
		return
	}
	if t.kind == "group" {
		g := t.group
		a.exec(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := api.DeleteGroup(ctx, g.ID); err != nil {
				msg := friendlyErr(err)
				c.Post(func() { c.Toast(locales.ToastDeleteFailed(msg)) })
				return
			}
			c.Post(func() {
				c.Toast(locales.ToastGroupDeleted(g.Name))
				a.refreshData(c)
			})
		})
		return
	}
	if t.kind == "proxy" {
		p := t.proxy
		a.exec(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := api.DeleteProxy(ctx, p.ID); err != nil {
				msg := friendlyErr(err)
				c.Post(func() { c.Toast(locales.ToastDeleteFailed(msg)) })
				return
			}
			// Deleting the proxy may reset the global launch proxy selection.
			var me *apitypes.User
			if u, merr := api.Me(ctx); merr == nil {
				me = &u
			}
			c.Post(func() {
				if me != nil {
					a.applyUser(*me)
				}
				c.Toast(locales.ToastProxyDeleted(p.Name))
				a.refreshData(c)
			})
		})
	}
}

// --- global launch config ---

func launchChoiceString(cfg apitypes.LaunchConfig) string {
	switch cfg.ProxyMode {
	case "system":
		return "system"
	case "proxy":
		return "proxy:" + strconv.FormatInt(cfg.ProxyID, 10)
	default:
		return "off"
	}
}

func parseLaunchChoice(v string) (mode string, id int64) {
	switch {
	case v == "system":
		return "system", 0
	case strings.HasPrefix(v, "proxy:"):
		if n, err := strconv.ParseInt(strings.TrimPrefix(v, "proxy:"), 10, 64); err == nil {
			return "proxy", n
		}
		return "off", 0
	default:
		return "off", 0
	}
}

func validStartURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func (a *App) launchProxyOptions() []string {
	out := []string{"off", "system"}
	for _, p := range a.proxies.Get() {
		out = append(out, "proxy:"+strconv.FormatInt(p.ID, 10))
	}
	return out
}

func (a *App) launchProxyOptionName(v string) string {
	switch {
	case v == "off":
		return locales.LaunchProxyForwardOff()
	case v == "system":
		return locales.LaunchProxyForwardSystem()
	case strings.HasPrefix(v, "proxy:"):
		id, _ := strconv.ParseInt(strings.TrimPrefix(v, "proxy:"), 10, 64)
		for _, p := range a.proxies.Get() {
			if p.ID == id {
				return p.Name + " (" + p.Type + "://" + net.JoinHostPort(p.Host, strconv.Itoa(p.Port)) + ")"
			}
		}
		return locales.LaunchProxyDeleted()
	}
	return v
}

func (a *App) openLaunchDialog() {
	cfg := a.launchCfg.Peek()
	a.lProxyChoice.Set(launchChoiceString(cfg))
	a.lDisableImages.Set(cfg.DisableImages)
	a.lStartURL.Set(cfg.StartURL)
	a.launchError.Set("")
	a.showLaunchDialog.Set(true)
}

func (a *App) cancelLaunchDialog() {
	a.showLaunchDialog.Set(false)
	a.launchSwitch.Set(a.launchCfg.Peek().Enabled)
}

// onLaunchSwitchChanged runs when the user toggles the toolbar switch: turning
// it on opens the config dialog, turning it off saves the disabled state.
func (a *App) onLaunchSwitchChanged(c *ui.Context) {
	if a.launchSwitch.Peek() {
		a.openLaunchDialog()
		return
	}
	cfg := a.launchCfg.Peek()
	cfg.Enabled = false
	api := a.api
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		u, err := api.UpdateLaunchConfig(ctx, cfg)
		if err != nil {
			msg := friendlyErr(err)
			c.Post(func() {
				a.launchSwitch.Set(a.launchCfg.Peek().Enabled)
				c.Toast(locales.ToastLaunchConfigFailed(msg))
			})
			return
		}
		c.Post(func() {
			a.applyUser(u)
			c.Toast(locales.ToastLaunchConfigOff())
		})
	})
}

func (a *App) saveLaunchDialog(c *ui.Context) {
	cfg := a.launchCfg.Peek()
	mode, id := parseLaunchChoice(a.lProxyChoice.Peek())
	cfg.Enabled = true
	cfg.ProxyMode = mode
	cfg.ProxyID = id
	cfg.DisableImages = a.lDisableImages.Peek()
	cfg.StartURL = strings.TrimSpace(a.lStartURL.Peek())
	if cfg.StartURL != "" && !validStartURL(cfg.StartURL) {
		a.launchError.Set(locales.LaunchErrURL())
		return
	}
	if mode == "proxy" && id <= 0 {
		a.launchError.Set(locales.LaunchProxyMissing())
		return
	}
	a.launchError.Set("")
	api := a.api
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		u, err := api.UpdateLaunchConfig(ctx, cfg)
		if err != nil {
			msg := friendlyErr(err)
			c.Post(func() {
				a.launchError.Set(msg)
				a.launchSwitch.Set(a.launchCfg.Peek().Enabled)
			})
			return
		}
		c.Post(func() {
			a.showLaunchDialog.Set(false)
			a.applyUser(u)
			c.Toast(locales.ToastLaunchConfigSaved())
		})
	})
}

// --- settings ---

func (a *App) saveSettings(c *ui.Context) {
	if a.busy.Peek() {
		return
	}
	// The settings page no longer offers the commercial Local API mode:
	// saving always keeps the CLI integration.
	mode := "cli"
	key := strings.TrimSpace(a.ysKey.Peek())
	path := strings.TrimSpace(a.ysPath.Peek())
	dir := strings.TrimSpace(a.profilesDir.Peek())
	api := a.api
	a.settingsError.Set("")
	a.busy.Set(true)
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		u, err := api.UpdateSettings(ctx, mode, key, path, dir)
		if err != nil {
			msg := friendlyErr(err)
			c.Post(func() {
				a.busy.Set(false)
				a.settingsError.Set(msg)
			})
			return
		}
		c.Post(func() {
			a.applyUser(u)
			a.settingsError.Set("")
			c.Toast(locales.SettingsSaved())
			// busy stays set until refreshData finishes.
			a.refreshData(c)
		})
	})
}

// stopAllProcesses kills every CLI browser launched by this desktop instance.
func (a *App) stopAllProcesses() {
	for _, id := range a.procs.ids() {
		_ = a.stopProcessTree(id)
	}
	if a.relays != nil {
		a.relays.closeAll()
	}
}
