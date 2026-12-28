package app

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"fg-b/internal/browser"
	"fg-b/locales"
)

var arrModeOptions = []string{browser.WinLayoutAutoGrid, browser.WinLayoutGrid, browser.WinLayoutDiagonal}

func (a *App) arrModeLabel(v string) string {
	switch v {
	case browser.WinLayoutAutoGrid:
		return locales.ArrModeAutoGrid()
	case browser.WinLayoutGrid:
		return locales.ArrModeGrid()
	case browser.WinLayoutDiagonal:
		return locales.ArrModeDiagonal()
	default:
		return v
	}
}

func (a *App) openArrangeDialog() {
	a.arrError.Set("")
	a.showArrangeDialog.Set(true)
}

// selectedRunningWindowTargets returns selected environments that have a live
// local process with a known PID, preserving the table's display order.
func (a *App) selectedRunningWindowTargets() []browser.WindowTarget {
	rows := a.selectedEnvRows()
	out := make([]browser.WindowTarget, 0, len(rows))
	for _, r := range rows {
		if r.RecordID <= 0 {
			continue
		}
		p := a.procs.Get(r.RecordID)
		if p == nil {
			continue
		}
		pid := processPID(p)
		if pid <= 0 {
			continue
		}
		out = append(out, browser.WindowTarget{RowID: r.RecordID, Name: r.ProfileName, PID: pid})
	}
	return out
}

// processPID reads the OS PID when available without widening the
// browser.BrowserProcess interface (keeps existing test mocks compiling).
func processPID(p browser.BrowserProcess) int {
	if pp, ok := p.(interface{ PID() int }); ok {
		return pp.PID()
	}
	return 0
}

type intFieldTarget struct {
	sig *ui.Signal[string]
	dst *int
}

func parseIntFields(fields []intFieldTarget) bool {
	for _, f := range fields {
		n, err := strconv.Atoi(strings.TrimSpace(f.sig.Peek()))
		if err != nil {
			return false
		}
		*f.dst = n
	}
	return true
}

// parseLayoutParams parses only the fields used by the active layout mode, so
// stale or empty hidden fields never block a valid layout operation.
func (a *App) parseLayoutParams() (browser.LayoutParams, error) {
	p := browser.LayoutParams{Mode: a.arrMode.Peek()}
	var ok bool
	switch p.Mode {
	case browser.WinLayoutAutoGrid:
		return p, nil
	case browser.WinLayoutGrid:
		ok = parseIntFields([]intFieldTarget{
			{a.arrX0, &p.X0}, {a.arrY0, &p.Y0},
			{a.arrW, &p.W}, {a.arrH, &p.H},
			{a.arrCols, &p.Cols},
			{a.arrGapX, &p.GapX}, {a.arrGapY, &p.GapY},
		})
	case browser.WinLayoutDiagonal:
		ok = parseIntFields([]intFieldTarget{
			{a.arrX0, &p.X0}, {a.arrY0, &p.Y0},
			{a.arrW, &p.W}, {a.arrH, &p.H},
			{a.arrOffsetX, &p.OffsetX}, {a.arrOffsetY, &p.OffsetY},
		})
	default:
		return p, browser.ErrInvalidLayoutParams
	}
	if !ok {
		return p, browser.ErrInvalidLayoutParams
	}
	// Reuse browser.ComputeWindowRects' range validation with one dummy slot.
	if _, err := browser.ComputeWindowRects(1, p, browser.WindowRect{W: 1920, H: 1080}); err != nil {
		return p, err
	}
	return p, nil
}

func targetPIDs(targets []browser.WindowTarget) []int {
	pids := make([]int, len(targets))
	for i, t := range targets {
		pids[i] = t.PID
	}
	return pids
}

func (a *App) applyWindowLayout(c *ui.Context) {
	targets := a.selectedRunningWindowTargets()
	if len(targets) == 0 {
		a.arrError.Set(locales.ArrNoRunning())
		return
	}
	p, err := a.parseLayoutParams()
	if err != nil {
		a.arrError.Set(locales.ArrInvalidValue())
		return
	}
	rects, err := browser.ComputeWindowRects(len(targets), p, browser.PrimaryWorkArea())
	if err != nil {
		a.arrError.Set(locales.ArrInvalidValue())
		return
	}
	pids := targetPIDs(targets)
	a.arrError.Set("")
	// SetWindowPos can block briefly on unresponsive window threads; keep it off the UI goroutine.
	a.exec(func() {
		moved := browser.MoveWindowsByPIDRetry(pids, rects, 3*time.Second)
		c.Post(func() {
			a.showArrangeDialog.Set(false)
			if moved == len(targets) {
				c.Toast(locales.ArrApplied(strconv.Itoa(moved)))
			} else {
				c.Toast(locales.ArrPartial(strconv.Itoa(moved)))
			}
		})
	})
}

func (a *App) minimizeSelectedWindows(c *ui.Context) {
	targets := a.selectedRunningWindowTargets()
	if len(targets) == 0 {
		a.arrError.Set(locales.ArrNoRunning())
		return
	}
	pids := targetPIDs(targets)
	a.arrError.Set("")
	a.exec(func() {
		n := browser.MinimizeWindowsByPID(pids)
		c.Post(func() {
			a.showArrangeDialog.Set(false)
			c.Toast(locales.ArrMinimized(strconv.Itoa(n)))
		})
	})
}
