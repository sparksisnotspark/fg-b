package app

import (
	"context"
	"net/http"
	"strings"
	"time"

	"fg-b/internal/browser"
	"fg-b/internal/browserapi"
)

// ArrangeWindows implements browserapi.Controller's window layout operation
// against local running browser processes tracked by this desktop instance.
func (c *builtinAPIController) ArrangeWindows(_ context.Context, req browserapi.ArrangeRequest) (browserapi.ArrangeResult, error) {
	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = browser.WinLayoutAutoGrid
	}
	const minimizeMode = "minimize"
	switch mode {
	case browser.WinLayoutAutoGrid, browser.WinLayoutGrid, browser.WinLayoutDiagonal, minimizeMode:
	default:
		return browserapi.ArrangeResult{}, browserapi.Errorf(http.StatusBadRequest,
			"invalid arrange mode %q (want auto_grid, grid, diagonal or minimize)", mode)
	}

	envs, _, _ := c.app.readSnapshot()
	var idSet map[int64]bool
	if len(req.EnvironmentIDs) > 0 {
		idSet = make(map[int64]bool, len(req.EnvironmentIDs))
		for _, id := range req.EnvironmentIDs {
			idSet[id] = true
		}
	}
	pids := make([]int, 0)
	seen := make(map[int64]bool)
	// Keep the environment list order so layout positions are deterministic
	// and match what the user sees in the table.
	for _, r := range envs {
		if r.Mode != "cli" || r.RecordID <= 0 || seen[r.RecordID] {
			continue
		}
		if idSet != nil && !idSet[r.RecordID] {
			continue
		}
		seen[r.RecordID] = true
		p := c.app.procs.Get(r.RecordID)
		if p == nil {
			continue
		}
		if pid := processPID(p); pid > 0 {
			pids = append(pids, pid)
		}
	}

	if mode == minimizeMode {
		n := browser.MinimizeWindowsByPID(pids)
		return browserapi.ArrangeResult{Arranged: n, Matched: len(pids), Rects: []browserapi.WindowRectInfo{}}, nil
	}

	intOr := func(p *int, def int) int {
		if p == nil {
			return def
		}
		return *p
	}
	params := browser.LayoutParams{
		Mode:    mode,
		X0:      intOr(req.X, 20),
		Y0:      intOr(req.Y, 20),
		W:       intOr(req.Width, 800),
		H:       intOr(req.Height, 600),
		Cols:    intOr(req.Cols, 3),
		GapX:    intOr(req.GapX, 20),
		GapY:    intOr(req.GapY, 20),
		OffsetX: intOr(req.OffsetX, 60),
		OffsetY: intOr(req.OffsetY, 50),
	}
	workArea := browser.PrimaryWorkArea()
	// Validate parameters even when zero windows matched.
	if _, err := browser.ComputeWindowRects(1, params, workArea); err != nil {
		return browserapi.ArrangeResult{}, browserapi.Errorf(http.StatusBadRequest, "invalid layout parameters for mode %q", mode)
	}
	rects := make([]browser.WindowRect, len(pids))
	if len(pids) > 0 {
		rects, _ = browser.ComputeWindowRects(len(pids), params, workArea)
	}
	info := make([]browserapi.WindowRectInfo, len(rects))
	for i, rc := range rects {
		info[i] = browserapi.WindowRectInfo{X: rc.X, Y: rc.Y, W: rc.W, H: rc.H}
	}
	moved := browser.MoveWindowsByPIDRetry(pids, rects, 3*time.Second)
	return browserapi.ArrangeResult{Arranged: moved, Matched: len(pids), Rects: info}, nil
}
