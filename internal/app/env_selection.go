package app

import (
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"fg-b/internal/apitypes"
	"fg-b/internal/browser"
	"fg-b/locales"
)

// syncEnvChecks keeps one selection signal per environment record so rows can
// bind ui.Checkbox to stable signals across refreshes. Removed environments
// lose their selection.
func (a *App) syncEnvChecks(rows []envRow) {
	if a.envChecks == nil {
		a.envChecks = make(map[int64]*ui.Signal[bool])
	}
	seen := make(map[int64]bool, len(rows))
	for _, r := range rows {
		if r.RecordID <= 0 {
			continue
		}
		seen[r.RecordID] = true
		if _, ok := a.envChecks[r.RecordID]; !ok {
			a.envChecks[r.RecordID] = ui.NewSignal(false)
		}
	}
	for id := range a.envChecks {
		if !seen[id] {
			delete(a.envChecks, id)
		}
	}
}

// envCheckSignal returns the requested selection signal for an environment,
// creating it when rows were set without applyEnvs (as in tests).
func (a *App) envCheckSignal(id int64) *ui.Signal[bool] {
	if a.envChecks == nil {
		a.envChecks = make(map[int64]*ui.Signal[bool])
	}
	if sig, ok := a.envChecks[id]; ok {
		return sig
	}
	sig := ui.NewSignal(false)
	a.envChecks[id] = sig
	return sig
}

// removeEnvSelection unchecks specific environment records after deletion.
func (a *App) removeEnvSelection(ids []int64) {
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if sig, ok := a.envChecks[id]; ok {
			sig.Set(false)
		}
	}
}

// resetEnvSelection clears all selection state (logout).
func (a *App) resetEnvSelection() {
	a.envChecks = make(map[int64]*ui.Signal[bool])
	a.envSelectAll.Set(ui.CheckOff)
}

// selectedEnvRows returns the selected environments on the UI goroutine.
func (a *App) selectedEnvRows() []envRow {
	rows := a.envs.Peek()
	out := make([]envRow, 0, len(rows))
	for _, r := range rows {
		if sig, ok := a.envChecks[r.RecordID]; ok && sig.Peek() {
			out = append(out, r)
		}
	}
	return out
}

// selectedEnvCount is the reactive count of selected environments, for view
// bindings (it follows each row's selection signal).
func (a *App) selectedEnvCount() int {
	n := 0
	for _, r := range a.envs.Get() {
		if a.envCheckSignal(r.RecordID).Get() {
			n++
		}
	}
	return n
}

// setVisibleEnvSelection selects or clears every environment visible under the
// current search, status tab and group filter.
func (a *App) setVisibleEnvSelection(selected bool) {
	for _, r := range a.visibleEnvs.Peek() {
		if r.RecordID > 0 {
			a.envCheckSignal(r.RecordID).Set(selected)
		}
	}
}

// clearEnvSelection unchecks every environment.
func (a *App) clearEnvSelection() {
	for _, sig := range a.envChecks {
		if sig.Peek() {
			sig.Set(false)
		}
	}
	a.envSelectAll.Set(ui.CheckOff)
}

// watchEnvSelection keeps the header "select all" checkbox in sync with the
// visible rows (off / on / mixed) and applies header clicks to those rows.
func (a *App) watchEnvSelection() {
	ui.Watch(func() ui.CheckState {
		vis := a.visibleEnvs.Get()
		if len(vis) == 0 {
			return ui.CheckOff
		}
		on := 0
		for _, r := range vis {
			if r.RecordID > 0 && a.envCheckSignal(r.RecordID).Get() {
				on++
			}
		}
		if on == 0 {
			return ui.CheckOff
		}
		if on == len(vis) {
			return ui.CheckOn
		}
		return ui.CheckMixed
	}, func(state, _ ui.CheckState) {
		if a.envSelectAll.Peek() != state {
			a.envSelectAll.Set(state)
		}
	})
	ui.Watch(func() ui.CheckState {
		return a.envSelectAll.Get()
	}, func(state, prev ui.CheckState) {
		if state == prev {
			return
		}
		switch state {
		case ui.CheckOn:
			a.setVisibleEnvSelection(true)
		case ui.CheckOff:
			a.setVisibleEnvSelection(false)
		}
	})
}

// batchStartSelected launches every selected environment that is not already
// running, sharing launchCLIProcess with the single-row start action.
func (a *App) batchStartSelected(c *ui.Context) {
	rows := a.selectedEnvRows()
	targets := make([]envRow, 0, len(rows))
	for _, r := range rows {
		if a.procs.Running(r.RecordID) {
			continue
		}
		if r.Mode != "cli" && a.mode() != "cli" {
			continue
		}
		targets = append(targets, r)
	}
	if len(targets) == 0 {
		c.Toast(locales.EnvBatchNothingToStart())
		return
	}
	exePath := strings.TrimSpace(a.ysPath.Peek())
	proxies := append([]apitypes.Proxy(nil), a.proxies.Peek()...)
	a.exec(func() {
		results := make([]error, len(targets))
		var wg sync.WaitGroup
		for i, row := range targets {
			var proxy *apitypes.Proxy
			if row.ProxyID != nil {
				if p, ok := browser.FindProxyByID(proxies, *row.ProxyID); ok {
					proxy = &p
				}
			}
			wg.Add(1)
			go func(i int, row envRow, proxy *apitypes.Proxy) {
				defer wg.Done()
				_, results[i] = a.launchCLIProcess(row, exePath, proxy)
			}(i, row, proxy)
		}
		wg.Wait()
		okCount, firstErr := 0, ""
		for _, err := range results {
			if err == nil {
				okCount++
			} else if firstErr == "" {
				firstErr = err.Error()
			}
		}
		failed := len(targets) - okCount
		c.Post(func() {
			switch {
			case failed == 0:
				c.Toast(locales.EnvBatchStarted(okCount))
			case okCount == 0:
				c.Toast(locales.EnvBatchStartNone(firstErr))
			default:
				c.Toast(locales.EnvBatchStartPartial(okCount, failed, firstErr))
			}
		})
	})
}

// batchCloseSelected stops every selected environment that is running.
func (a *App) batchCloseSelected(c *ui.Context) {
	rows := a.selectedEnvRows()
	targets := make([]envRow, 0, len(rows))
	for _, r := range rows {
		if a.procs.Running(r.RecordID) {
			targets = append(targets, r)
		}
	}
	if len(targets) == 0 {
		c.Toast(locales.EnvBatchNothingToClose())
		return
	}
	a.exec(func() {
		results := make([]error, len(targets))
		var wg sync.WaitGroup
		for i, row := range targets {
			wg.Add(1)
			go func(i int, row envRow) {
				defer wg.Done()
				results[i] = a.closeCLIProcess(row)
			}(i, row)
		}
		wg.Wait()
		okCount, firstErr := 0, ""
		for _, err := range results {
			if err == nil {
				okCount++
			} else if firstErr == "" {
				firstErr = err.Error()
			}
		}
		failed := len(targets) - okCount
		c.Post(func() {
			switch {
			case failed == 0:
				c.Toast(locales.EnvBatchStopped(okCount))
			case okCount == 0:
				c.Toast(locales.EnvBatchStopNone(firstErr))
			default:
				c.Toast(locales.EnvBatchStopPartial(okCount, failed, firstErr))
			}
		})
	})
}
