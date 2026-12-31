package app

import (
	"fmt"
	"maps"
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
	uiCtxMu     sync.RWMutex
	uiCtx       *ui.Context
	snapshotMu  sync.RWMutex
	snapEnvs    []envRow
	snapProxies []apitypes.Proxy
	snapExePath string
	snapLaunch  apitypes.LaunchConfig

	// local single-user store
	localStore *store.LocalStore

	// current local profile/settings user
	user *ui.Signal[*apitypes.User]

	// Domain state groups (anonymous so a.field accesses stay unchanged).
	mainListFields
	listFilterFields
	envDialogFields
	proxyDialogFields
	launchFormFields
	arrangeDialogFields
	groupDialogFields
	accountDialogFields
	settingsFields
	builtinAPIFields

	// delete confirmation
	showDeleteDialog *ui.Signal[bool]
	deleteTarget     deleteTarget

	// interface language: "" follows the system, otherwise a BCP 47 tag such
	// as "zh-Hans" or "en". The catalog functions render the active language.
	languageChoice *ui.Signal[string]
	localeSetter   func(string)

	needRestore bool
}

func NewApp() *App {
	a := &App{
		ysFactory:           func(apiKey string) *ys.Client { return ys.NewClient(apiKey) },
		procs:               browser.NewProcManager(),
		relays:              proxy.NewRelayManager(),
		startProc:           browser.StartOSProcess,
		lookupExit:          browser.LookupProxyExit,
		lookupChain:         lookupChainExit,
		user:                ui.NewSignal[*apitypes.User](nil),
		mainListFields:      newMainListFields(),
		listFilterFields:    newListFilterFields(),
		envDialogFields:     newEnvDialogFields(),
		proxyDialogFields:   newProxyDialogFields(),
		launchFormFields:    newLaunchFormFields(),
		arrangeDialogFields: newArrangeDialogFields(),
		groupDialogFields:   newGroupDialogFields(),
		accountDialogFields: newAccountDialogFields(),
		settingsFields:      newSettingsFields(),
		builtinAPIFields:    newBuiltinAPIFields(),
		showDeleteDialog:    ui.NewSignal(false),
		languageChoice:      ui.NewSignal("zh-Hans"),

		needRestore: true,
	}
	a.envGroupFilterOpts = ui.NewMemoFunc(a.envGroupFilterValues, slices.Equal[[]string])
	// Account ID -> display label, rebuilt only when the account list changes.
	a.accountLabelByID = ui.NewMemoFunc(func() map[int64]string {
		as := a.accounts.Get()
		byID := make(map[int64]string, len(as))
		for _, ac := range as {
			byID[ac.ID] = accountBindingLabel(ac.AccountType, accountDisplayName(ac))
		}
		return byID
	}, maps.Equal)
	// Precomputed lowercase search haystack per env row, parallel to a.envs.Get().
	// Search keystrokes only do strings.Contains over this slice without rebuilding it.
	a.envSearchTexts = ui.NewMemoFunc(func() []string {
		rows := a.envs.Get()
		labelByID := a.accountLabelByID.Get()
		out := make([]string, len(rows))
		for i, r := range rows {
			labels := make([]string, 0, len(r.AccountIDs))
			for _, id := range r.AccountIDs {
				if s, ok := labelByID[id]; ok {
					labels = append(labels, s)
				}
			}
			out[i] = strings.ToLower(strings.Join([]string{
				r.ProfileName, r.ProfileID, r.ProxyName, r.FPSeed, r.Timezone, r.Lang,
				r.LastIP, r.ProfileDir, r.Tabs, r.GroupName,
			}, " ") + " " + strings.Join(labels, " "))
		}
		return out
	}, slices.Equal[[]string])
	a.visibleEnvs = ui.NewMemoFunc(func() []envRow {
		rows := a.envs.Get()
		searchTexts := a.envSearchTexts.Get()
		q := strings.ToLower(strings.TrimSpace(a.envQuery.Get()))
		f := a.envFilter.Get()
		gf := a.envGroupFilter.Get()
		out := make([]envRow, 0, len(rows))
		for i, r := range rows {
			if f == "running" && r.Status != 1 {
				continue
			}
			if f == "stopped" && r.Status == 1 {
				continue
			}
			if gf != envGroupFilterAll && envRowGroupKey(r) != gf {
				continue
			}
			if q != "" && !strings.Contains(searchTexts[i], q) {
				continue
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
