//go:build windows

package main

import (
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	winUser32                  = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows            = winUser32.NewProc("EnumWindows")
	procGetWindowThreadProcess = winUser32.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible        = winUser32.NewProc("IsWindowVisible")
	procIsIconic               = winUser32.NewProc("IsIconic")
	procGetWindow              = winUser32.NewProc("GetWindow")
	procGetWindowRect          = winUser32.NewProc("GetWindowRect")
	procShowWindow             = winUser32.NewProc("ShowWindow")
	procSetWindowPos           = winUser32.NewProc("SetWindowPos")
	procSystemParametersInfoW  = winUser32.NewProc("SystemParametersInfoW")
)

const (
	swRestore          = 9
	swMinimize         = 6
	swpNoZOrder        = 0x0004
	swpNoActivate      = 0x0010
	gwOwner            = 4
	spiGetWorkArea     = 0x0030
)

// Serializes enumeration since the single registered callback below shares
// package-level scratch state (windows.NewCallback cannot be freed).
var (
	winEnumMu   sync.Mutex
	winEnumPIDs map[uint32]bool
	winEnumBest map[uint32]winCandidate
	winEnumCb   = windows.NewCallback(winEnumCallback)
)

type winCandidate struct {
	hwnd uintptr
	area int
}

func winEnumCallback(hwnd uintptr, _ uintptr) uintptr {
	var pid uint32
	procGetWindowThreadProcess.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || !winEnumPIDs[pid] {
		return 1
	}
	if r, _, _ := procIsWindowVisible.Call(hwnd); r == 0 {
		return 1
	}
	// Skip owned windows (tooltips, popups, child dialogs).
	if r, _, _ := procGetWindow.Call(hwnd, gwOwner); r != 0 {
		return 1
	}
	var rc windowRectWin
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	w, h := rc.Right-rc.Left, rc.Bottom-rc.Top
	if w <= 0 || h <= 0 {
		return 1
	}
	area := int(w * h)
	// Keep the largest unowned visible window for this process (main window).
	if cur, ok := winEnumBest[pid]; !ok || area > cur.area {
		winEnumBest[pid] = winCandidate{hwnd: hwnd, area: area}
	}
	return 1
}

type windowRectWin struct {
	Left, Top, Right, Bottom int32
}

// topWindowByPID maps each process ID to its largest visible top-level window.
func topWindowByPID(pids []int) map[int]uintptr {
	want := make(map[uint32]bool, len(pids))
	for _, p := range pids {
		if p > 0 {
			want[uint32(p)] = true
		}
	}
	out := make(map[int]uintptr, len(want))
	if len(want) == 0 {
		return out
	}
	winEnumMu.Lock()
	winEnumPIDs = want
	winEnumBest = make(map[uint32]winCandidate, len(want))
	procEnumWindows.Call(winEnumCb, 0)
	for pid, cand := range winEnumBest {
		out[int(pid)] = cand.hwnd
	}
	winEnumPIDs = nil
	winEnumBest = nil
	winEnumMu.Unlock()
	return out
}

// primaryWorkArea returns the primary monitor's work area (excludes taskbar).
func primaryWorkArea() windowRect {
	var rc windowRectWin
	procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&rc)), 0)
	w, h := int(rc.Right-rc.Left), int(rc.Bottom-rc.Top)
	if w <= 0 || h <= 0 {
		return windowRect{W: 1920, H: 1040}
	}
	return windowRect{X: int(rc.Left), Y: int(rc.Top), W: w, H: h}
}

// moveWindowsByPID restores minimized windows and places each by its PID in
// rects[i] order without stealing focus or changing z-order. Returns how many
// SetWindowPos calls succeeded.
func moveWindowsByPID(pids []int, rects []windowRect) int {
	return moveWindowsByPIDRetry(pids, rects, 0)
}

// moveWindowsByPIDRetry behaves like moveWindowsByPID, but keeps retrying for
// PIDs whose top-level window handle is not visible yet (Chromium's window often
// appears slightly after DevToolsActivePort, right after /api/browser/open
// returns) until maxWait elapses.
func moveWindowsByPIDRetry(pids []int, rects []windowRect, maxWait time.Duration) int {
	if len(pids) != len(rects) || len(pids) == 0 {
		return 0
	}
	deadline := time.Now().Add(maxWait)
	done := make([]bool, len(pids))
	moved := 0
	for {
		hwnds := topWindowByPID(pids)
		remaining := 0
		for i, hwnd := range hwndsList(pids, hwnds) {
			if done[i] {
				continue
			}
			if hwnd == 0 {
				remaining++
				continue
			}
			if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
				procShowWindow.Call(hwnd, swRestore)
			}
			rc := rects[i]
			r, _, _ := procSetWindowPos.Call(hwnd, 0, uintptr(rc.X), uintptr(rc.Y), uintptr(rc.W), uintptr(rc.H), swpNoZOrder|swpNoActivate)
			if r != 0 {
				done[i] = true
				moved++
			} else {
				remaining++
			}
		}
		if remaining == 0 || maxWait <= 0 || time.Now().After(deadline) {
			return moved
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func minimizeWindowsByPID(pids []int) int {
	hwnds := topWindowByPID(pids)
	n := 0
	for _, hwnd := range hwndsList(pids, hwnds) {
		if hwnd == 0 {
			continue
		}
		procShowWindow.Call(hwnd, swMinimize)
		n++
	}
	return n
}

func hwndsList(pids []int, m map[int]uintptr) []uintptr {
	out := make([]uintptr, len(pids))
	for i, pid := range pids {
		out[i] = m[pid]
	}
	return out
}
