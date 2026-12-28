package legacyys

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// Launch starts YSBrowser in the background with the tenant's API key. The
// service keeps running after the desktop app exits.
func Launch(exePath, apiKey string) error {
	exePath = strings.TrimSpace(exePath)
	apiKey = strings.TrimSpace(apiKey)
	if exePath == "" {
		return errors.New("未配置 YSBrowser.exe 路径，请在设置中填写")
	}
	if apiKey == "" {
		return errors.New("未配置 YSBrowser API Key，请在设置中填写")
	}
	cmd := exec.Command(exePath, "--api-key="+apiKey)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// EnsureRunning returns nil once the local YSBrowser API answers /api/status.
// If it is unreachable and exePath is configured, it launches YSBrowser and
// waits up to timeout for the service to come up.
func EnsureRunning(ctx context.Context, c *Client, exePath string, timeout time.Duration) error {
	if _, err := c.Status(ctx); err == nil {
		return nil
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if err := Launch(exePath, c.APIKey); err != nil {
		return err
	}
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		if _, err := c.Status(ctx); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			return lastErr
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}
