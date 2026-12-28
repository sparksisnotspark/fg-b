package app

import (
	"errors"
	"testing"

	"fg-b/internal/browser"
)

type fakePIDProc struct{ pid int }

func (p *fakePIDProc) Wait() error { return nil }
func (p *fakePIDProc) Kill() error { return nil }
func (p *fakePIDProc) PID() int    { return p.pid }

type noPIDProc struct{}

func (p *noPIDProc) Wait() error { return nil }
func (p *noPIDProc) Kill() error { return nil }

func TestComputeWindowRectsAutoGrid(t *testing.T) {
	work := browser.WindowRect{X: 0, Y: 0, W: 1920, H: 1040}
	rects, err := browser.ComputeWindowRects(4, browser.LayoutParams{Mode: browser.WinLayoutAutoGrid}, work)
	if err != nil {
		t.Fatal(err)
	}
	want := []browser.WindowRect{
		{X: 0, Y: 0, W: 960, H: 520},
		{X: 960, Y: 0, W: 960, H: 520},
		{X: 0, Y: 520, W: 960, H: 520},
		{X: 960, Y: 520, W: 960, H: 520},
	}
	if len(rects) != len(want) {
		t.Fatalf("got %d rects, want %d", len(rects), len(want))
	}
	for i := range want {
		if rects[i] != want[i] {
			t.Errorf("rect[%d] = %+v, want %+v", i, rects[i], want[i])
		}
	}

	// 2 windows on a wide monitor go side by side (2x1).
	two, err := browser.ComputeWindowRects(2, browser.LayoutParams{Mode: browser.WinLayoutAutoGrid}, work)
	if err != nil {
		t.Fatal(err)
	}
	if two[0].Y != 0 || two[1].X != 960 || two[0].H != 1040 {
		t.Errorf("expected side-by-side 2x1 tiles, got %+v", two)
	}
}

func TestComputeWindowRectsGridAndDiagonal(t *testing.T) {
	grid := browser.LayoutParams{Mode: browser.WinLayoutGrid, X0: 20, Y0: 30, W: 400, H: 300, Cols: 2, GapX: 10, GapY: 15}
	rects, err := browser.ComputeWindowRects(3, grid, browser.WindowRect{W: 1920, H: 1040})
	if err != nil {
		t.Fatal(err)
	}
	wantGrid := []browser.WindowRect{
		{X: 20, Y: 30, W: 400, H: 300},
		{X: 430, Y: 30, W: 400, H: 300},
		{X: 20, Y: 345, W: 400, H: 300},
	}
	for i := range wantGrid {
		if rects[i] != wantGrid[i] {
			t.Errorf("grid rect[%d] = %+v, want %+v", i, rects[i], wantGrid[i])
		}
	}

	diag := browser.LayoutParams{Mode: browser.WinLayoutDiagonal, X0: 20, Y0: 20, W: 500, H: 400, OffsetX: 60, OffsetY: 50}
	drects, err := browser.ComputeWindowRects(3, diag, browser.WindowRect{W: 1920, H: 1040})
	if err != nil {
		t.Fatal(err)
	}
	if drects[2] != (browser.WindowRect{X: 140, Y: 120, W: 500, H: 400}) {
		t.Errorf("unexpected diagonal 3rd rect: %+v", drects[2])
	}
}

func TestComputeWindowRectsInvalidParams(t *testing.T) {
	work := browser.WindowRect{W: 1920, H: 1040}
	cases := []browser.LayoutParams{
		{Mode: "bogus"},
		{Mode: browser.WinLayoutGrid, W: 400, H: 300, Cols: 0},
		{Mode: browser.WinLayoutGrid, W: 100, H: 300, Cols: 2},
		{Mode: browser.WinLayoutGrid, W: 400, H: 50, Cols: 2},
		{Mode: browser.WinLayoutGrid, W: 400, H: 300, Cols: 2, GapX: -1},
		{Mode: browser.WinLayoutDiagonal, W: 400, H: 300, OffsetX: -10},
	}
	for i, p := range cases {
		if _, err := browser.ComputeWindowRects(2, p, work); !errors.Is(err, browser.ErrInvalidLayoutParams) {
			t.Errorf("case %d (%+v): expected invalid params error, got %v", i, p, err)
		}
	}
	// Auto grid clamps to minimum window size on a tiny work area rather than
	// producing zero-sized rectangles.
	tiny, err := browser.ComputeWindowRects(9, browser.LayoutParams{Mode: browser.WinLayoutAutoGrid}, browser.WindowRect{W: 300, H: 300})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range tiny {
		if r.W < browser.MinWindowWidth || r.H < browser.MinWindowHeight {
			t.Errorf("tiny screen produced sub-minimum window: %+v", r)
		}
	}
	empty, err := browser.ComputeWindowRects(0, browser.LayoutParams{Mode: browser.WinLayoutAutoGrid}, work)
	if err != nil || len(empty) != 0 {
		t.Errorf("n=0 should return empty result without error: %v %v", empty, err)
	}
}

func TestSelectedRunningWindowTargets(t *testing.T) {
	a := newTestApp()
	a.envs.Set([]envRow{
		{RecordID: 10, ProfileName: "r10"},
		{RecordID: 11, ProfileName: "r11"},
		{RecordID: 12, ProfileName: "r12"},
		{RecordID: 13, ProfileName: "r13"},
	})
	a.envCheckSignal(10).Set(true)
	a.envCheckSignal(11).Set(true)
	a.envCheckSignal(13).Set(true)
	// 10: checked & running with PID; 11: checked but not running;
	// 12: running but unchecked; 13: checked & running but process has no PID.
	a.procs.Set(10, &fakePIDProc{pid: 4321})
	a.procs.Set(12, &fakePIDProc{pid: 5678})
	a.procs.Set(13, &noPIDProc{})

	got := a.selectedRunningWindowTargets()
	if len(got) != 1 || got[0].RowID != 10 || got[0].PID != 4321 {
		t.Fatalf("expected only row 10 (PID 4321), got %+v", got)
	}
}
