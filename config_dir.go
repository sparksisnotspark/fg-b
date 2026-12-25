package main

import (
	"os"
	"path/filepath"
)

// sessionDirOverride lets tests keep local data in a temp directory.
var sessionDirOverride string

// appConfigDir returns the per-user config/data directory for desktop storage.
func appConfigDir() (string, error) {
	if sessionDirOverride != "" {
		return sessionDirOverride, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "fg-b"), nil
}
