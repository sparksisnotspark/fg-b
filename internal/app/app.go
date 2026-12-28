package app

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"fg-b/internal/apitypes"
	"fg-b/internal/browser"
	"fg-b/internal/config"
	ys "fg-b/internal/legacyys"
	"fg-b/internal/proxy"
	"fg-b/internal/store"
)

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
	api       store.Backend
	ysFactory func(apiKey string) *ys.Client
	execFn    func(func()) // tests run actions synchronously
	procs     *browser.ProcManager
	// refreshSeq identifies the latest refreshData call: results of an older
	// refresh are dropped, so saving new settings never leaves the previous
	// mode's state behind.
	refreshSeq  atomic.Uint64
	startProc   browser.ProcStarter
	lookupExit  browser.ExitLookup
	lookupChain browser.ChainLookup
	relays      *proxy.RelayManager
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

	// local single-user store
	localStore *store.LocalStore

	// current local profile/settings user
	user *ui.Signal[*apitypes.User]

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

	// window arrangement dialog
	showArrangeDialog *ui.Signal[bool]
	arrMode           *ui.Signal[string]
	arrX0             *ui.Signal[string]
	arrY0             *ui.Signal[string]
	arrW              *ui.Signal[string]
	arrH              *ui.Signal[string]
	arrCols           *ui.Signal[string]
	arrGapX           *ui.Signal[string]
	arrGapY           *ui.Signal[string]
	arrOffsetX        *ui.Signal[string]
	arrOffsetY        *ui.Signal[string]
	arrError          *ui.Signal[string]

	// group dialog
	showGroupDialog  *ui.Signal[bool]
	groupDialogTitle *ui.Signal[string]
	editingGroupID   int64
	gName            *ui.Signal[string]
	gSort            *ui.Signal[string]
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
		ysFactory:   func(apiKey string) *ys.Client { return ys.NewClient(apiKey) },
		procs:       browser.NewProcManager(),
		relays:      proxy.NewRelayManager(),
		startProc:   browser.StartOSProcess,
		lookupExit:  browser.LookupProxyExit,
		lookupChain: lookupChainExit,
		user:        ui.NewSignal[*apitypes.User](nil),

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

		showArrangeDialog: ui.NewSignal(false),
		arrMode:           ui.NewSignal(browser.WinLayoutAutoGrid),
		arrX0:             ui.NewSignal("20"),
		arrY0:             ui.NewSignal("20"),
		arrW:              ui.NewSignal("800"),
		arrH:              ui.NewSignal("600"),
		arrCols:           ui.NewSignal("3"),
		arrGapX:           ui.NewSignal("20"),
		arrGapY:           ui.NewSignal("20"),
		arrOffsetX:        ui.NewSignal("60"),
		arrOffsetY:        ui.NewSignal("50"),
		arrError:          ui.NewSignal(""),

		showGroupDialog:  ui.NewSignal(false),
		groupDialogTitle: ui.NewSignal(""),
		gName:            ui.NewSignal(""),
		gSort:            ui.NewSignal("0"),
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
		cp.YSPath = config.BundledKernelPath()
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
	return config.DefaultProfilesDir()
}

func (a *App) effectiveProfilesDir() string {
	if d := strings.TrimSpace(a.profilesDir.Peek()); d != "" {
		return d
	}
	return defaultProfilesDir()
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
