package app

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"

	"fg-b/internal/apitypes"
	"fg-b/internal/browser"
	ys "fg-b/internal/legacyys"
)

// Field groups embedded anonymously in App. Callers keep accessing fields
// directly (a.envName, a.pHost, ...); grouping only scopes declarations and
// keeps each constructor's signal defaults in one place.

// mainListFields holds top-level list signals and legacy API status signals.
type mainListFields struct {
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
}

func newMainListFields() mainListFields {
	return mainListFields{
		tab:         ui.NewSignal(3),
		busy:        ui.NewSignal(false),
		proxies:     ui.NewSignalFunc([]apitypes.Proxy{}, nil),
		envs:        ui.NewSignalFunc([]envRow{}, nil),
		ysEnvs:      map[int64]ys.Environment{},
		groups:      ui.NewSignalFunc([]ys.Group{}, nil),
		groupOpts:   ui.NewSignalFunc([]string{}, slices.Equal[[]string]),
		appGroups:   ui.NewSignalFunc([]apitypes.Group{}, nil),
		ysOnline:    ui.NewSignal(false),
		ysMessage:   ui.NewSignal(""),
		ysProxyOpts: ui.NewSignalFunc([]string{}, slices.Equal[[]string]),
	}
}

// listFilterFields holds list search/filter state, selection and derived rows.
// The Memo fields are wired in NewApp after the App literal is built.
type listFilterFields struct {
	envQuery           *ui.Signal[string]
	envFilter          *ui.Signal[string]
	envGroupFilter     *ui.Signal[string]
	envGroupFilterOpts *ui.Memo[[]string]
	accountLabelByID   *ui.Memo[map[int64]string]
	envSearchTexts     *ui.Memo[[]string]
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
}

func newListFilterFields() listFilterFields {
	return listFilterFields{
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
	}
}

// envDialogFields holds the create/edit environment form and its dialog state.
type envDialogFields struct {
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
}

func newEnvDialogFields() envDialogFields {
	return envDialogFields{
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
	}
}

// proxyDialogFields holds the create/edit proxy form state.
type proxyDialogFields struct {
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
}

func newProxyDialogFields() proxyDialogFields {
	return proxyDialogFields{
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
	}
}

// launchFormFields holds the global proxy-forwarding / launch dialog state.
type launchFormFields struct {
	launchCfg        *ui.Signal[apitypes.LaunchConfig]
	launchSwitch     *ui.Signal[bool]
	showLaunchDialog *ui.Signal[bool]
	lProxyChoice     *ui.Signal[string]
	lDisableImages   *ui.Signal[bool]
	lStartURL        *ui.Signal[string]
	launchError      *ui.Signal[string]
}

func newLaunchFormFields() launchFormFields {
	return launchFormFields{
		launchCfg:        ui.NewSignal(apitypes.LaunchConfig{ProxyMode: "off"}),
		launchSwitch:     ui.NewSignal(false),
		showLaunchDialog: ui.NewSignal(false),
		lProxyChoice:     ui.NewSignal("off"),
		lDisableImages:   ui.NewSignal(false),
		lStartURL:        ui.NewSignal(""),
		launchError:      ui.NewSignal(""),
	}
}

// arrangeDialogFields holds the window arrangement dialog form state.
type arrangeDialogFields struct {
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
}

func newArrangeDialogFields() arrangeDialogFields {
	return arrangeDialogFields{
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
	}
}

// groupDialogFields holds the group create/edit form state.
type groupDialogFields struct {
	showGroupDialog  *ui.Signal[bool]
	groupDialogTitle *ui.Signal[string]
	editingGroupID   int64
	gName            *ui.Signal[string]
	gSort            *ui.Signal[string]
	groupError       *ui.Signal[string]
}

func newGroupDialogFields() groupDialogFields {
	return groupDialogFields{
		showGroupDialog:  ui.NewSignal(false),
		groupDialogTitle: ui.NewSignal(""),
		gName:            ui.NewSignal(""),
		gSort:            ui.NewSignal("0"),
		groupError:       ui.NewSignal(""),
	}
}

// accountDialogFields holds the account create/edit form and env-detail modal.
type accountDialogFields struct {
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
}

func newAccountDialogFields() accountDialogFields {
	return accountDialogFields{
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
	}
}

// settingsFields holds the settings-page CLI integration state. modeIndex is
// the applied mode (0 = CLI, 1 = legacy Local API data); settings always use CLI.
type settingsFields struct {
	modeIndex     *ui.Signal[int]
	profilesDir   *ui.Signal[string]
	ysKey         *ui.Signal[string]
	ysPath        *ui.Signal[string]
	settingsError *ui.Signal[string]
}

func newSettingsFields() settingsFields {
	return settingsFields{
		modeIndex:     ui.NewSignal(0),
		profilesDir:   ui.NewSignal(""),
		ysKey:         ui.NewSignal(""),
		ysPath:        ui.NewSignal(""),
		settingsError: ui.NewSignal(""),
	}
}

// builtinAPIFields holds built-in API server settings, status and manager.
// builtinAPIDefaultOn enables the server on first run when no config exists yet
// (main turns it on; tests opt in explicitly).
type builtinAPIFields struct {
	builtinAPIEnabled     *ui.Signal[bool]
	builtinAPIRemote      *ui.Signal[bool]
	builtinAPIHost        *ui.Signal[string]
	builtinAPIPort        *ui.Signal[string]
	builtinAPIKey         *ui.Signal[string]
	builtinAPIRunning     *ui.Signal[bool]
	builtinAPIState       *ui.Signal[string]
	builtinAPIBase        *ui.Signal[string]
	builtinAPIError       *ui.Signal[string]
	builtinAPI            *builtinAPIManager
	builtinAPIDefaultOn   bool
	builtinAPIDefaultPort int
}

func newBuiltinAPIFields() builtinAPIFields {
	return builtinAPIFields{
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
	}
}
