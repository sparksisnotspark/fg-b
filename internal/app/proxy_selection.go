package app

import (
	"context"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	s "github.com/egoist/mygo/style"

	"fg-b/internal/apitypes"
	"fg-b/internal/browser"
	"fg-b/locales"
)

const (
	testStateTesting = "testing"
	testStateOK      = "ok"
	testStateFail    = "fail"
)

// proxyTestState is the per-proxy latest test result shown in the list.
type proxyTestState struct {
	Status string
	Text   string
}

// syncProxyChecks keeps one selection and result signal per proxy record so
// rows stay bound to stable signals across refreshes.
func (a *App) syncProxyChecks(proxies []apitypes.Proxy) {
	if a.proxyChecks == nil {
		a.proxyChecks = make(map[int64]*ui.Signal[bool])
	}
	if a.proxyTestStates == nil {
		a.proxyTestStates = make(map[int64]*ui.Signal[proxyTestState])
	}
	seen := make(map[int64]bool, len(proxies))
	for _, p := range proxies {
		if p.ID <= 0 {
			continue
		}
		seen[p.ID] = true
		if _, ok := a.proxyChecks[p.ID]; !ok {
			a.proxyChecks[p.ID] = ui.NewSignal(false)
		}
		if _, ok := a.proxyTestStates[p.ID]; !ok {
			a.proxyTestStates[p.ID] = ui.NewSignal(proxyTestState{})
		}
	}
	for id := range a.proxyChecks {
		if !seen[id] {
			delete(a.proxyChecks, id)
		}
	}
	for id := range a.proxyTestStates {
		if !seen[id] {
			delete(a.proxyTestStates, id)
		}
	}
}

func (a *App) proxyCheckSignal(id int64) *ui.Signal[bool] {
	if a.proxyChecks == nil {
		a.proxyChecks = make(map[int64]*ui.Signal[bool])
	}
	if sig, ok := a.proxyChecks[id]; ok {
		return sig
	}
	sig := ui.NewSignal(false)
	a.proxyChecks[id] = sig
	return sig
}

func (a *App) proxyTestStateSignal(id int64) *ui.Signal[proxyTestState] {
	if a.proxyTestStates == nil {
		a.proxyTestStates = make(map[int64]*ui.Signal[proxyTestState])
	}
	if sig, ok := a.proxyTestStates[id]; ok {
		return sig
	}
	sig := ui.NewSignal(proxyTestState{})
	a.proxyTestStates[id] = sig
	return sig
}

func (a *App) resetProxySelection() {
	a.proxyChecks = make(map[int64]*ui.Signal[bool])
	a.proxyTestStates = make(map[int64]*ui.Signal[proxyTestState])
	a.proxySelectAll.Set(ui.CheckOff)
}

func (a *App) selectedProxies() []apitypes.Proxy {
	rows := a.proxies.Peek()
	out := make([]apitypes.Proxy, 0, len(rows))
	for _, p := range rows {
		if sig, ok := a.proxyChecks[p.ID]; ok && sig.Peek() {
			out = append(out, p)
		}
	}
	return out
}

func (a *App) selectedProxyCount() int {
	n := 0
	for _, p := range a.proxies.Get() {
		if a.proxyCheckSignal(p.ID).Get() {
			n++
		}
	}
	return n
}

func (a *App) setVisibleProxySelection(selected bool) {
	for _, p := range a.visibleProxies.Peek() {
		if p.ID > 0 {
			a.proxyCheckSignal(p.ID).Set(selected)
		}
	}
}

func (a *App) clearProxySelection() {
	for _, sig := range a.proxyChecks {
		if sig.Peek() {
			sig.Set(false)
		}
	}
	a.proxySelectAll.Set(ui.CheckOff)
}

// watchProxySelection keeps the header select-all checkbox in sync with the
// visible proxies and applies header clicks to those rows.
func (a *App) watchProxySelection() {
	ui.Watch(func() ui.CheckState {
		vis := a.visibleProxies.Get()
		if len(vis) == 0 {
			return ui.CheckOff
		}
		on := 0
		for _, p := range vis {
			if p.ID > 0 && a.proxyCheckSignal(p.ID).Get() {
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
		if a.proxySelectAll.Peek() != state {
			a.proxySelectAll.Set(state)
		}
	})
	ui.Watch(func() ui.CheckState {
		return a.proxySelectAll.Get()
	}, func(state, prev ui.CheckState) {
		if state == prev {
			return
		}
		switch state {
		case ui.CheckOn:
			a.setVisibleProxySelection(true)
		case ui.CheckOff:
			a.setVisibleProxySelection(false)
		}
	})
}

func proxyStatusText(st proxyTestState) string {
	switch st.Status {
	case testStateTesting:
		return locales.ProxyStatusTesting()
	case testStateOK:
		if st.Text != "" {
			return locales.ProxyStatusOkDetail(st.Text)
		}
		return locales.ProxyStatusOk()
	case testStateFail:
		if st.Text != "" {
			return locales.ProxyStatusFailDetail(st.Text)
		}
		return locales.ProxyStatusFail()
	default:
		return locales.ProxyStatusUntested()
	}
}

func proxyStatusColor(st proxyTestState) s.Color {
	switch st.Status {
	case testStateOK:
		return colSuccess
	case testStateFail:
		return colDanger
	default:
		return colMuted
	}
}

// runCLIProxyLookup resolves the exit IP of p, going through the global proxy
// forwarding chain when it is enabled.
func (a *App) runCLIProxyLookup(ctx context.Context, p apitypes.Proxy) (browser.ProxyExitInfo, error) {
	cfg, proxies := a.readLaunchSnapshot()
	outer, err := resolveGlobalOuter(cfg, proxies)
	if err != nil {
		return browser.ProxyExitInfo{}, err
	}
	if outer != nil {
		inner := p
		return a.lookupChain(ctx, &inner, outer)
	}
	return a.lookupExit(ctx, p)
}

// batchTestSelectedProxies tests every selected proxy concurrently (up to 4
// at a time) and writes each row's green/red result as it finishes.
func (a *App) batchTestSelectedProxies(c *ui.Context) {
	rows := a.selectedProxies()
	if len(rows) == 0 {
		return
	}
	if a.mode() != "cli" {
		// Legacy API mode has no local lookup path; reuse the single-row test.
		for _, p := range rows {
			a.testProxy(c, p)
		}
		return
	}
	sigs := make(map[int64]*ui.Signal[proxyTestState], len(rows))
	for _, p := range rows {
		if p.ID <= 0 {
			continue
		}
		sig := a.proxyTestStateSignal(p.ID)
		sig.Set(proxyTestState{Status: testStateTesting})
		sigs[p.ID] = sig
	}
	lookup := a.runCLIProxyLookup
	a.exec(func() {
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		var mu sync.Mutex
		okCount, failCount := 0, 0
		for _, p := range rows {
			sig := sigs[p.ID]
			wg.Add(1)
			sem <- struct{}{}
			go func(p apitypes.Proxy, sig *ui.Signal[proxyTestState]) {
				defer wg.Done()
				defer func() { <-sem }()
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				info, err := lookup(ctx, p)
				cancel()
				if err != nil {
					mu.Lock()
					failCount++
					mu.Unlock()
					msg := friendlyErr(err)
					if sig != nil {
						c.Post(func() { sig.Set(proxyTestState{Status: testStateFail, Text: msg}) })
					}
					return
				}
				mu.Lock()
				okCount++
				mu.Unlock()
				if sig != nil {
					detail := joinNonEmpty(info.IP, info.Location)
					c.Post(func() { sig.Set(proxyTestState{Status: testStateOK, Text: detail}) })
				}
			}(p, sig)
		}
		wg.Wait()
		summary := locales.ProxyBatchTestSummary(okCount, failCount)
		c.Post(func() {
			a.proxyTestResult.Set(summary)
			c.Toast(summary)
		})
	})
}
