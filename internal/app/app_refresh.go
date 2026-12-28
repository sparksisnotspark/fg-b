package app

import (
	"context"
	"fg-b/internal/apitypes"
	"fg-b/internal/browser"
	ys "fg-b/internal/legacyys"
	"fg-b/locales"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

func (a *App) restore(c *ui.Context) {
	if !a.needRestore {
		return
	}
	a.needRestore = false
	c.Post(func() { a.restoreNow(c) })
}

func (a *App) restoreNow(c *ui.Context) {
	if a.api == nil {
		return
	}
	a.refreshData(c)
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
		if a.procs.Running(rows[i].RecordID) {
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
	a.envFPSeed.Set(browser.RandomSeed())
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
