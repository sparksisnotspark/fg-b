package main

import (
	"os"
	"path/filepath"
)

// bundledKernelPath returns the YSbrowser executable shipped next to the app
// by the installer, or "" when this build has no bundled kernel.
func bundledKernelPath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(exe)
	for _, rel := range []string{
		filepath.Join("Chrome-bin", "YSbrowser.exe"),
		filepath.Join("Chrome-bin", "chrome.exe"),
		filepath.Join("resources", "Chrome-bin", "YSbrowser.exe"),
		filepath.Join("resources", "Chrome-bin", "chrome.exe"),
	} {
		p := filepath.Join(dir, rel)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}
