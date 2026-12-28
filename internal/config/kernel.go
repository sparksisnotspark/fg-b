package config

import (
	"os"
	"path/filepath"
)

// BundledKernelPath returns the YSbrowser executable shipped next to the app
// (Chrome-bin/YSbrowser.exe or chrome.exe) when present, or "".
func BundledKernelPath() string {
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
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}
