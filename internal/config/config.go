// Package config owns the per-user config directory, default data paths and
// the persisted built-in API configuration.
package config

import (
	"os"
	"path/filepath"
)

// dirOverride lets tests redirect all config/data paths to a temp directory.
var dirOverride string

// SetDirOverride redirects config/data paths; an empty string restores the
// per-user config directory.
func SetDirOverride(dir string) {
	dirOverride = dir
}

// Dir returns the per-user config/data directory for desktop storage.
func Dir() (string, error) {
	if dirOverride != "" {
		return dirOverride, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "fg-b"), nil
}

// DBPath returns the path of the single-user SQLite database.
func DBPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "local.db"), nil
}

// DefaultProfilesDir returns the default browser profile root.
func DefaultProfilesDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return filepath.Join(".", "ysprofiles")
	}
	return filepath.Join(dir, "fg-b", "profiles")
}
