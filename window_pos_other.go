//go:build !windows

package main

import "time"

// Window position control is implemented with Win32 APIs on Windows only.
func primaryWorkArea() windowRect {
	return windowRect{W: 1920, H: 1040}
}

func moveWindowsByPID(_ []int, _ []windowRect) int {
	return 0
}

func moveWindowsByPIDRetry(_ []int, _ []windowRect, _ time.Duration) int {
	return 0
}

func minimizeWindowsByPID(_ []int) int {
	return 0
}
