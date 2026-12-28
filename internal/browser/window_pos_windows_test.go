//go:build windows

package browser

import (
	"os/exec"
	"strconv"
	"testing"
	"time"
	"unsafe"
)

func TestWin32MoveAndMinimizeWindow(t *testing.T) {
	cmd := exec.Command("winver.exe")
	if err := cmd.Start(); err != nil {
		t.Skipf("winver unavailable: %v", err)
	}
	pid := cmd.Process.Pid
	defer func() {
		_ = exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T", "/F").Run()
	}()

	var hwnd uintptr
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		m := topWindowByPID([]int{pid})
		if m[pid] != 0 {
			hwnd = m[pid]
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if hwnd == 0 {
		t.Fatal("winver main window handle not found")
	}

	// Move and resize to a known rect in the visible desktop area.
	target := WindowRect{X: 120, Y: 140, W: 640, H: 480}
	if moved := MoveWindowsByPID([]int{pid}, []WindowRect{target}); moved != 1 {
		t.Fatalf("MoveWindowsByPID moved = %d, want 1", moved)
	}
	rc := readWindowRect(hwnd)
	// DWM invisible borders can offset reported bounds slightly; allow tolerance.
	if absInt(int(rc.Left)-target.X) > 20 || absInt(int(rc.Top)-target.Y) > 20 ||
		absInt(int(rc.Right-rc.Left)-target.W) > 24 || absInt(int(rc.Bottom-rc.Top)-target.H) > 24 {
		t.Errorf("window rect after move = %+v, want approx %+v", rc, target)
	}

	// Minimize then move again -> must restore from minimized state.
	if n := MinimizeWindowsByPID([]int{pid}); n != 1 {
		t.Fatalf("MinimizeWindowsByPID n = %d, want 1", n)
	}
	time.Sleep(100 * time.Millisecond)
	if r, _, _ := procIsIconic.Call(hwnd); r == 0 {
		t.Fatal("expected window to be minimized")
	}
	target2 := WindowRect{X: 260, Y: 180, W: 700, H: 500}
	if moved := MoveWindowsByPID([]int{pid}, []WindowRect{target2}); moved != 1 {
		t.Fatalf("second MoveWindowsByPID moved = %d, want 1", moved)
	}
	if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
		t.Fatal("expected window to be restored after move")
	}
}

func readWindowRect(hwnd uintptr) windowRectWin {
	var rc windowRectWin
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	return rc
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
