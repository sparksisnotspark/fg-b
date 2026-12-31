package app

import (
	"context"
	"errors"
	"fg-b/internal/apitypes"
	"fg-b/internal/browser"
	ys "fg-b/internal/legacyys"
	"fg-b/locales"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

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
	if row.Status == 1 || a.procs.Running(row.RecordID) {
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
		if p, ok := browser.FindProxyByID(a.proxies.Peek(), *row.ProxyID); ok {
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
	if chromeVersion != "" && !browser.ValidVersionString(chromeVersion) {
		a.envError.Set(locales.ErrChromeVersionInvalid())
		return
	}
	platformVersion := strings.TrimSpace(a.envPlatformVersion.Peek())
	if platformVersion != "" && !browser.ValidVersionString(platformVersion) {
		a.envError.Set(locales.ErrPlatformVersionInvalid())
		return
	}
	root := a.effectiveProfilesDir()
	spec, err := browser.MakeCLIProfileSpec(name, a.envFPSeed.Peek(), a.envTimezone.Peek(), a.envLang.Peek(),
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
		if err := browser.EnsureProfileDir(spec.ProfileDir); err != nil {
			msg := locales.ErrCreateLocalDir(err.Error())
			c.Post(func() {
				a.busy.Set(false)
				a.envError.Set(msg)
			})
			return
		}
		if _, err := api.UpsertEnvironment(ctx, req); err != nil {
			_, _ = browser.RemoveProfileDir(root, spec.ProfileDir)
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
	if err := browser.ValidateExtraArgs(a.envExtraArgs.Peek()); err != nil {
		a.envError.Set(err.Error())
		return
	}
	if err := browser.ValidateTabs(a.envTabs.Peek()); err != nil {
		a.envError.Set(err.Error())
		return
	}
	chromeVersion := strings.TrimSpace(a.envChromeVersion.Peek())
	if chromeVersion != "" && !browser.ValidVersionString(chromeVersion) {
		a.envError.Set(locales.ErrChromeVersionInvalid())
		return
	}
	platformVersion := strings.TrimSpace(a.envPlatformVersion.Peek())
	if platformVersion != "" && !browser.ValidVersionString(platformVersion) {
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
		seed = browser.RandomSeed()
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
		FPSeed: seed, Timezone: tz, Lang: lang, AcceptLang: browser.AcceptLangFor(lang),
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
		if p, ok := browser.FindProxyByID(a.proxies.Peek(), *row.ProxyID); ok {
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
	p := a.procs.Get(recordID)
	if p == nil {
		return errors.New(locales.RuntimeNoProcess())
	}
	err := p.Kill()
	a.procs.Remove(recordID, p)
	return err
}

// --- proxy actions ---
