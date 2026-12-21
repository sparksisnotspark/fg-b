package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type sessionFile struct {
	ServerURL string `json:"serverUrl"`
	Token     string `json:"token"`
}

// sessionDirOverride lets tests keep session files in a temp directory.
var sessionDirOverride string

func sessionPath() (string, error) {
	if sessionDirOverride != "" {
		return filepath.Join(sessionDirOverride, "session.json"), nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "fg-b", "session.json"), nil
}

func loadSession() (sessionFile, error) {
	p, err := sessionPath()
	if err != nil {
		return sessionFile{}, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return sessionFile{}, err
	}
	var sf sessionFile
	if err := json.Unmarshal(b, &sf); err != nil {
		return sessionFile{}, err
	}
	return sf, nil
}

func saveSession(sf sessionFile) error {
	p, err := sessionPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func clearSession() error {
	p, err := sessionPath()
	if err != nil {
		return err
	}
	err = os.Remove(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
