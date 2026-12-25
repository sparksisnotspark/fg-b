package main

import (
	"errors"
	"math"
)

const (
	winLayoutAutoGrid = "auto_grid"
	winLayoutGrid     = "grid"
	winLayoutDiagonal = "diagonal"

	minWindowWidth  = 200
	minWindowHeight = 150
)

var errInvalidLayoutParams = errors.New("invalid window layout parameters")

// windowRect is a screen rectangle in physical pixels. X/Y may be negative on
// multi-monitor setups that extend to the left/above the primary monitor.
type windowRect struct {
	X, Y, W, H int
}

// layoutParams holds the parsed settings from the window arrange dialog.
type layoutParams struct {
	Mode              string
	X0, Y0            int
	W, H              int
	Cols              int
	GapX, GapY        int
	OffsetX, OffsetY  int
}

type windowTarget struct {
	RowID int64
	Name  string
	PID   int
}

// computeWindowRects calculates the target rectangle for each of n windows
// ordered by the caller's list order. workArea is the monitor work area
// (excluding the taskbar) used by the auto-grid mode.
func computeWindowRects(n int, p layoutParams, workArea windowRect) ([]windowRect, error) {
	if n <= 0 {
		return nil, nil
	}
	out := make([]windowRect, n)
	switch p.Mode {
	case winLayoutAutoGrid:
		cols := int(math.Ceil(math.Sqrt(float64(n))))
		if cols < 1 {
			cols = 1
		}
		rows := (n + cols - 1) / cols
		availW := workArea.W
		availH := workArea.H
		if availW < minWindowWidth || availH < minWindowHeight {
			return nil, errInvalidLayoutParams
		}
		// Proportional edges tile the exact work area with no rounding drift.
		for i := 0; i < n; i++ {
			col, row := i%cols, i/cols
			left := workArea.X + col*availW/cols
			right := workArea.X + (col+1)*availW/cols
			top := workArea.Y + row*availH/rows
			bottom := workArea.Y + (row+1)*availH/rows
			w, h := right-left, bottom-top
			if w < minWindowWidth {
				w = minWindowWidth
			}
			if h < minWindowHeight {
				h = minWindowHeight
			}
			out[i] = windowRect{X: left, Y: top, W: w, H: h}
		}
		return out, nil

	case winLayoutGrid:
		if p.Cols < 1 || p.W < minWindowWidth || p.H < minWindowHeight || p.GapX < 0 || p.GapY < 0 {
			return nil, errInvalidLayoutParams
		}
		for i := 0; i < n; i++ {
			col, row := i%p.Cols, i/p.Cols
			out[i] = windowRect{
				X: p.X0 + col*(p.W+p.GapX),
				Y: p.Y0 + row*(p.H+p.GapY),
				W: p.W,
				H: p.H,
			}
		}
		return out, nil

	case winLayoutDiagonal:
		if p.W < minWindowWidth || p.H < minWindowHeight || p.OffsetX < 0 || p.OffsetY < 0 {
			return nil, errInvalidLayoutParams
		}
		for i := 0; i < n; i++ {
			out[i] = windowRect{
				X: p.X0 + i*p.OffsetX,
				Y: p.Y0 + i*p.OffsetY,
				W: p.W,
				H: p.H,
			}
		}
		return out, nil

	default:
		return nil, errInvalidLayoutParams
	}
}
