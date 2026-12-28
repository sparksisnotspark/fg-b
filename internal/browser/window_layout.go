// Package browser holds the OS-facing window layout/placement and system-proxy
// helpers used by the desktop app.
package browser

import (
	"errors"
	"math"
)

const (
	WinLayoutAutoGrid = "auto_grid"
	WinLayoutGrid     = "grid"
	WinLayoutDiagonal = "diagonal"

	MinWindowWidth  = 200
	MinWindowHeight = 150
)

var ErrInvalidLayoutParams = errors.New("invalid window layout parameters")

// WindowRect is a screen rectangle in physical pixels. X/Y may be negative on
// multi-monitor setups that extend to the left/above the primary monitor.
type WindowRect struct {
	X, Y, W, H int
}

// LayoutParams holds the parsed settings from the window arrange dialog.
type LayoutParams struct {
	Mode             string
	X0, Y0           int
	W, H             int
	Cols             int
	GapX, GapY       int
	OffsetX, OffsetY int
}

type WindowTarget struct {
	RowID int64
	Name  string
	PID   int
}

// ComputeWindowRects calculates the target rectangle for each of n windows
// ordered by the caller's list order. workArea is the monitor work area
// (excluding the taskbar) used by the auto-grid mode.
func ComputeWindowRects(n int, p LayoutParams, workArea WindowRect) ([]WindowRect, error) {
	if n <= 0 {
		return nil, nil
	}
	out := make([]WindowRect, n)
	switch p.Mode {
	case WinLayoutAutoGrid:
		cols := int(math.Ceil(math.Sqrt(float64(n))))
		if cols < 1 {
			cols = 1
		}
		rows := (n + cols - 1) / cols
		availW := workArea.W
		availH := workArea.H
		if availW < MinWindowWidth || availH < MinWindowHeight {
			return nil, ErrInvalidLayoutParams
		}
		// Proportional edges tile the exact work area with no rounding drift.
		for i := 0; i < n; i++ {
			col, row := i%cols, i/cols
			left := workArea.X + col*availW/cols
			right := workArea.X + (col+1)*availW/cols
			top := workArea.Y + row*availH/rows
			bottom := workArea.Y + (row+1)*availH/rows
			w, h := right-left, bottom-top
			if w < MinWindowWidth {
				w = MinWindowWidth
			}
			if h < MinWindowHeight {
				h = MinWindowHeight
			}
			out[i] = WindowRect{X: left, Y: top, W: w, H: h}
		}
		return out, nil

	case WinLayoutGrid:
		if p.Cols < 1 || p.W < MinWindowWidth || p.H < MinWindowHeight || p.GapX < 0 || p.GapY < 0 {
			return nil, ErrInvalidLayoutParams
		}
		for i := 0; i < n; i++ {
			col, row := i%p.Cols, i/p.Cols
			out[i] = WindowRect{
				X: p.X0 + col*(p.W+p.GapX),
				Y: p.Y0 + row*(p.H+p.GapY),
				W: p.W,
				H: p.H,
			}
		}
		return out, nil

	case WinLayoutDiagonal:
		if p.W < MinWindowWidth || p.H < MinWindowHeight || p.OffsetX < 0 || p.OffsetY < 0 {
			return nil, ErrInvalidLayoutParams
		}
		for i := 0; i < n; i++ {
			out[i] = WindowRect{
				X: p.X0 + i*p.OffsetX,
				Y: p.Y0 + i*p.OffsetY,
				W: p.W,
				H: p.H,
			}
		}
		return out, nil

	default:
		return nil, ErrInvalidLayoutParams
	}
}
