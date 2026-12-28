//go:build !windows

package browser

import "time"

// Window position control is implemented with Win32 APIs on Windows only.
func PrimaryWorkArea() WindowRect {
	return WindowRect{W: 1920, H: 1040}
}

func MoveWindowsByPID(_ []int, _ []WindowRect) int {
	return 0
}

func MoveWindowsByPIDRetry(_ []int, _ []WindowRect, _ time.Duration) int {
	return 0
}

func MinimizeWindowsByPID(_ []int) int {
	return 0
}
