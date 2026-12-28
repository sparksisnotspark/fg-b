package config

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
)

// Defaults for the built-in local HTTP API.
const (
	DefaultBuiltinAPIHost = "127.0.0.1"
	DefaultBuiltinAPIPort = 54033
)

// BuiltinAPIConfig is the persisted configuration of the built-in API server.
type BuiltinAPIConfig struct {
	Enabled     bool   `json:"enabled"`
	AllowRemote bool   `json:"allowRemote,omitempty"`
	Host        string `json:"host,omitempty"`
	Port        int    `json:"port"`
	APIKey      string `json:"apiKey"`
}

// DefaultBuiltinAPIConfig returns the default loopback-only API config.
func DefaultBuiltinAPIConfig() BuiltinAPIConfig {
	return BuiltinAPIConfig{Host: DefaultBuiltinAPIHost, Port: DefaultBuiltinAPIPort}
}

// NormalizeBuiltinAPIConfig repairs missing or invalid fields.
func NormalizeBuiltinAPIConfig(cfg BuiltinAPIConfig) BuiltinAPIConfig {
	cfg.Host = NormalizeBindHost(cfg.Host)
	if !ValidBindHost(cfg.Host) {
		cfg.Host = DefaultBuiltinAPIHost
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		cfg.Port = DefaultBuiltinAPIPort
	}
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	return cfg
}

// EffectiveHost is the address the API actually listens on: non-loopback
// binding is only used when remote access is explicitly on.
func (c BuiltinAPIConfig) EffectiveHost() string {
	if !c.AllowRemote {
		return DefaultBuiltinAPIHost
	}
	host := NormalizeBindHost(c.Host)
	if !ValidBindHost(host) {
		return DefaultBuiltinAPIHost
	}
	return host
}

// NormalizeBindHost trims a listen host and falls back to loopback when empty.
func NormalizeBindHost(host string) string {
	host = strings.TrimSpace(host)
	if host == "" {
		return DefaultBuiltinAPIHost
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	return host
}

// ValidBindHost accepts IP literals and simple hostnames such as localhost.
func ValidBindHost(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	if strings.ContainsAny(host, " \t\r\n/\\:@[]") {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return false
			}
		}
	}
	return true
}

// IsLoopbackHost reports whether host refers to the local machine.
func IsLoopbackHost(host string) bool {
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// IsUnspecifiedHost reports whether host is a wildcard bind address.
func IsUnspecifiedHost(host string) bool {
	ip := net.ParseIP(strings.Trim(strings.TrimSpace(host), "[]"))
	return ip != nil && ip.IsUnspecified()
}

// HostOnly strips a trailing port from an HTTP Host header value.
func HostOnly(hostport string) string {
	hostport = strings.TrimSpace(hostport)
	if hostport == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(hostport); err == nil {
		return strings.Trim(host, "[]")
	}
	return strings.Trim(strings.TrimPrefix(hostport, "["), "]")
}

// CDPExposedHost picks the host clients should use for a relayed CDP endpoint.
// Prefer the address the client used to reach the API when the relay listens
// on a wildcard address.
func CDPExposedHost(bindHost, requestHost string) string {
	bindHost = NormalizeBindHost(bindHost)
	if IsLoopbackHost(bindHost) {
		return DefaultBuiltinAPIHost
	}
	if h := HostOnly(requestHost); h != "" && ValidBindHost(h) && !IsUnspecifiedHost(h) {
		return h
	}
	if !IsUnspecifiedHost(bindHost) {
		return bindHost
	}
	return DefaultBuiltinAPIHost
}

// BuiltinAPIConfigPath keeps the local API settings in the app config dir.
func BuiltinAPIConfigPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "builtin-api.json"), nil
}

// LoadBuiltinAPIConfig reads and normalizes the persisted API config.
func LoadBuiltinAPIConfig() (BuiltinAPIConfig, error) {
	cfg := DefaultBuiltinAPIConfig()
	p, err := BuiltinAPIConfigPath()
	if err != nil {
		return cfg, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return DefaultBuiltinAPIConfig(), err
	}
	return NormalizeBuiltinAPIConfig(cfg), nil
}

// SaveBuiltinAPIConfig writes the API config atomically with owner-only
// permissions.
func SaveBuiltinAPIConfig(cfg BuiltinAPIConfig) error {
	p, err := BuiltinAPIConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
