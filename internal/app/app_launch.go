package app

import (
	"context"
	"fg-b/internal/apitypes"
	"fg-b/locales"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

func launchChoiceString(cfg apitypes.LaunchConfig) string {
	switch cfg.ProxyMode {
	case "system":
		return "system"
	case "proxy":
		return "proxy:" + strconv.FormatInt(cfg.ProxyID, 10)
	default:
		return "off"
	}
}

func parseLaunchChoice(v string) (mode string, id int64) {
	switch {
	case v == "system":
		return "system", 0
	case strings.HasPrefix(v, "proxy:"):
		if n, err := strconv.ParseInt(strings.TrimPrefix(v, "proxy:"), 10, 64); err == nil {
			return "proxy", n
		}
		return "off", 0
	default:
		return "off", 0
	}
}

func validStartURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func (a *App) launchProxyOptions() []string {
	out := []string{"off", "system"}
	for _, p := range a.proxies.Get() {
		out = append(out, "proxy:"+strconv.FormatInt(p.ID, 10))
	}
	return out
}

func (a *App) launchProxyOptionName(v string) string {
	switch {
	case v == "off":
		return locales.LaunchProxyForwardOff()
	case v == "system":
		return locales.LaunchProxyForwardSystem()
	case strings.HasPrefix(v, "proxy:"):
		id, _ := strconv.ParseInt(strings.TrimPrefix(v, "proxy:"), 10, 64)
		for _, p := range a.proxies.Get() {
			if p.ID == id {
				return p.Name + " (" + p.Type + "://" + net.JoinHostPort(p.Host, strconv.Itoa(p.Port)) + ")"
			}
		}
		return locales.LaunchProxyDeleted()
	}
	return v
}

func (a *App) openLaunchDialog() {
	cfg := a.launchCfg.Peek()
	a.lProxyChoice.Set(launchChoiceString(cfg))
	a.lDisableImages.Set(cfg.DisableImages)
	a.lStartURL.Set(cfg.StartURL)
	a.launchError.Set("")
	a.showLaunchDialog.Set(true)
}

func (a *App) cancelLaunchDialog() {
	a.showLaunchDialog.Set(false)
	a.launchSwitch.Set(a.launchCfg.Peek().Enabled)
}

// onLaunchSwitchChanged runs when the user toggles the toolbar switch: turning
// it on opens the config dialog, turning it off saves the disabled state.
func (a *App) onLaunchSwitchChanged(c *ui.Context) {
	if a.launchSwitch.Peek() {
		a.openLaunchDialog()
		return
	}
	cfg := a.launchCfg.Peek()
	cfg.Enabled = false
	api := a.api
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		u, err := api.UpdateLaunchConfig(ctx, cfg)
		if err != nil {
			msg := friendlyErr(err)
			c.Post(func() {
				a.launchSwitch.Set(a.launchCfg.Peek().Enabled)
				c.Toast(locales.ToastLaunchConfigFailed(msg))
			})
			return
		}
		c.Post(func() {
			a.applyUser(u)
			c.Toast(locales.ToastLaunchConfigOff())
		})
	})
}

func (a *App) saveLaunchDialog(c *ui.Context) {
	cfg := a.launchCfg.Peek()
	mode, id := parseLaunchChoice(a.lProxyChoice.Peek())
	cfg.Enabled = true
	cfg.ProxyMode = mode
	cfg.ProxyID = id
	cfg.DisableImages = a.lDisableImages.Peek()
	cfg.StartURL = strings.TrimSpace(a.lStartURL.Peek())
	if cfg.StartURL != "" && !validStartURL(cfg.StartURL) {
		a.launchError.Set(locales.LaunchErrURL())
		return
	}
	if mode == "proxy" && id <= 0 {
		a.launchError.Set(locales.LaunchProxyMissing())
		return
	}
	a.launchError.Set("")
	api := a.api
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		u, err := api.UpdateLaunchConfig(ctx, cfg)
		if err != nil {
			msg := friendlyErr(err)
			c.Post(func() {
				a.launchError.Set(msg)
				a.launchSwitch.Set(a.launchCfg.Peek().Enabled)
			})
			return
		}
		c.Post(func() {
			a.showLaunchDialog.Set(false)
			a.applyUser(u)
			c.Toast(locales.ToastLaunchConfigSaved())
		})
	})
}

// --- settings ---

func (a *App) saveSettings(c *ui.Context) {
	if a.busy.Peek() {
		return
	}
	// The settings page no longer offers the commercial Local API mode:
	// saving always keeps the CLI integration.
	mode := "cli"
	key := strings.TrimSpace(a.ysKey.Peek())
	path := strings.TrimSpace(a.ysPath.Peek())
	dir := strings.TrimSpace(a.profilesDir.Peek())
	api := a.api
	a.settingsError.Set("")
	a.busy.Set(true)
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		u, err := api.UpdateSettings(ctx, mode, key, path, dir)
		if err != nil {
			msg := friendlyErr(err)
			c.Post(func() {
				a.busy.Set(false)
				a.settingsError.Set(msg)
			})
			return
		}
		c.Post(func() {
			a.applyUser(u)
			a.settingsError.Set("")
			c.Toast(locales.SettingsSaved())
			// busy stays set until refreshData finishes.
			a.refreshData(c)
		})
	})
}

// stopAllProcesses kills every CLI browser launched by this desktop instance.
func (a *App) stopAllProcesses() {
	for _, id := range a.procs.IDs() {
		_ = a.stopProcessTree(id)
	}
	if a.relays != nil {
		a.relays.CloseAll()
	}
}
