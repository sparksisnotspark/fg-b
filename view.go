package main

import (
	"fmt"
	"net"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"fg-b/internal/apitypes"
	"fg-b/locales"
)

// Colors follow the light blue-and-white look of BitBrowser.
var (
	colPageBg      = s.Hex("#F2F6FD")
	colWhite       = s.Hex("#FFFFFF")
	colBorder      = s.Hex("#E4EBF5")
	colText        = s.Hex("#1D2939")
	colMuted       = s.Hex("#8A93A6")
	colPrimary     = s.Hex("#3B7CFF")
	colPrimaryDark = s.Hex("#2F6BFF")
	colPrimarySoft = s.Hex("#E1EDFF")
	colSelected    = s.Hex("#D9E9FF")
	colHoverBg     = s.Hex("#F6F9FF")
	colHeaderBg    = s.Hex("#F7F9FC")
	colDanger      = s.Hex("#F04438")
	colDangerSoft  = s.Hex("#FEECEC")
	colSuccess     = s.Hex("#12B76A")
	colWarning     = s.Hex("#F79009")
)

// pageGradient fills the app behind the panels: a soft blue-lavender-mint
// diagonal wash. Gradients are compared by identity, so make it once.
var pageGradient = ui.LinearGradient{
	Stops: []ui.GradientStop{
		{Color: s.Hex("#E8F1FF"), At: 0},
		{Color: s.Hex("#F3EDFF"), At: 0.5},
		{Color: s.Hex("#E4F8F0"), At: 1},
	},
	Angle: 135,
}

// Stroked 24×24 icons drawn in currentColor.
func iconSVG(shapes string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`))
}

var (
	icHome    = iconSVG(`<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>`)
	icWindow  = iconSVG(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 9h18M8 4v5"/>`)
	icGlobe   = iconSVG(`<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18"/>`)
	icGear    = iconSVG(`<circle cx="12" cy="12" r="3"/><path d="M12 2v3M12 19v3M4.2 4.2l2.1 2.1M17.7 17.7l2.1 2.1M2 12h3M19 12h3M4.2 19.8l2.1-2.1M17.7 6.3l2.1-2.1"/>`)
	icRefresh = iconSVG(`<path d="M21 12a9 9 0 1 1-2.6-6.4"/><path d="M21 3v6h-6"/>`)
	icPlus    = iconSVG(`<path d="M12 5v14M5 12h14"/>`)
	icPlay    = iconSVG(`<path d="M7 4.5v15l12-7.5z"/>`)
	icStop    = iconSVG(`<rect x="6" y="6" width="12" height="12" rx="1.5"/>`)
	icEdit    = iconSVG(`<path d="M15 5l4 4M4 20l1-4.5L16.5 4a2.1 2.1 0 0 1 3 3L8 18.5z"/>`)
	icTrash   = iconSVG(`<path d="M3 6h18M8 6V4h8v2M6 6l1 14h10l1-14M10 11v6M14 11v6"/>`)
	icShield  = iconSVG(`<path d="M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z"/><path d="m9 12 2 2 4-4"/>`)
	icUsers   = iconSVG(`<circle cx="9" cy="8" r="3"/><path d="M3 20a6 6 0 0 1 12 0M16 5.5a3 3 0 0 1 0 5M18 20a6 6 0 0 0-3-5.2"/>`)
	icFolder  = iconSVG(`<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`)
)

var (
	rootStyle = s.Of(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Background(colPageBg), ui.GradientFill(pageGradient), s.TextColor(colText),
	)
	cardStyle = s.Of(
		s.Width(400), s.Padding(28), s.Gap(12), s.Radius(16),
		s.Background(colWhite), s.BorderWidth(1), s.BorderColor(colBorder),
	)
	sidebarStyle = s.Of(
		s.Width(212), s.Height(s.Fill), s.PaddingTop(10), s.PaddingBottom(10),
		s.PaddingLeft(10), s.PaddingRight(10), s.Gap(4),
		s.Background(s.Transparent), s.NoShrink(true),
	)
	navItemStyle = s.Of(
		s.Width(s.Fill), s.Padding(9, 12), s.Radius(9), s.Gap(10), s.Align(s.Center),
	)
	topBarStyle = s.Of(
		s.Width(s.Fill), s.Height(58), s.PaddingLeft(14), s.PaddingRight(14),
		s.Gap(10), s.Align(s.Center),
	)
	contentShellStyle = s.Of(
		s.Width(s.Fill), s.Grow(1), s.MinHeight(0),
		s.PaddingRight(12), s.PaddingBottom(12),
	)
	whitePanelStyle = s.Of(
		s.Width(s.Fill), s.Grow(1), s.MinHeight(0),
		s.Background(colWhite), s.Radius(14),
		s.BorderWidth(1), s.BorderColor(colBorder), s.Overflow(s.Clip),
	)
	pagePaneStyle = s.Of(
		s.Grow(1), s.Padding(16, 20), s.Gap(12), s.MinHeight(0),
	)
	rowStyle = s.Of(
		s.Padding(10, 10), s.Gap(8), s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(colBorder),
	)
	tableHeaderStyle = s.Of(
		s.Padding(9, 10), s.Gap(8), s.Align(s.Center),
		s.Background(colHeaderBg),
		s.BorderWidth(1, 0, 1, 0), s.BorderColor(colBorder),
	)
	homeCardStyle = s.Of(
		s.Grow(1), s.MinWidth(0), s.Padding(18), s.Gap(10), s.Radius(14),
		s.Background(colWhite), s.BorderWidth(1), s.BorderColor(colBorder),
	)
	panelCardStyle = s.Of(
		s.Width(s.Fill), s.MaxWidth(760), s.Padding(20), s.Gap(12), s.Radius(12),
		s.Background(colWhite), s.BorderWidth(1), s.BorderColor(colBorder),
	)
	dialogCardStyle = s.Of(
		s.Width(s.Fill), s.Padding(14), s.Gap(10), s.Radius(10),
		s.Background(s.Hex("#FBFCFF")), s.BorderWidth(1), s.BorderColor(colBorder),
	)
	mutedStyle = s.Of(s.FontSize(12), s.TextColor(colMuted))
	errStyle   = s.Of(s.FontSize(13), s.TextColor(colDanger))
	labelStyle = s.Of(s.FontSize(12), s.TextColor(colMuted))

	primaryBtnStyle = s.Of(
		s.Background(colPrimary), s.TextColor(colWhite), s.Radius(8),
		s.Padding(7, 14), s.BorderWidth(0), s.FontSize(13), s.FontWeight(s.Semibold),
		s.Hover(s.Background(colPrimaryDark)),
	)
	ghostBtnStyle = s.Of(
		s.Background(colWhite), s.TextColor(colText), s.Radius(8),
		s.Padding(6, 12), s.BorderWidth(1), s.BorderColor(colBorder), s.FontSize(12),
		s.Hover(s.Background(colHoverBg)),
	)
	softBtnStyle = s.Of(
		s.Background(colPrimarySoft), s.TextColor(colPrimary), s.Radius(8),
		s.Padding(6, 12), s.BorderWidth(0), s.FontSize(12), s.FontWeight(s.Semibold),
		s.Hover(s.Background(colSelected)),
	)
	linkBtnStyle = s.Of(
		s.Background(s.Transparent), s.TextColor(colPrimary), s.Radius(6),
		s.Padding(4, 6), s.BorderWidth(0), s.FontSize(12),
		s.Hover(s.Background(colPrimarySoft)),
	)
	dangerBtnStyle = s.Of(
		s.Background(s.Transparent), s.TextColor(colDanger), s.Radius(6),
		s.Padding(4, 6), s.BorderWidth(0), s.FontSize(12),
		s.Hover(s.Background(colDangerSoft)),
	)
)

func osLabel(name, ver int) string {
	switch name {
	case 0:
		if ver == 0 {
			return "Windows"
		}
		return fmt.Sprintf("Windows %d", ver)
	case 1:
		if ver == 0 {
			return "Android"
		}
		return fmt.Sprintf("Android %d", ver)
	case 2:
		return "macOS"
	default:
		if ver == 0 {
			return fmt.Sprintf("OS %d", name)
		}
		return fmt.Sprintf("OS %d.%d", name, ver)
	}
}

func field(label string, sig *ui.Signal[string], placeholder string, password bool) {
	ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
		ui.Text(label).Style(labelStyle)
		input := ui.TextInput(sig).Placeholder(placeholder)
		if password {
			input = input.Password(true)
		}
		input.Label(label).Style(s.Width(s.Fill))
	})
}

// pathField is a labeled TextInput with a browse button that opens a native
// file or directory dialog and fills the input with the chosen path.
func (a *App) pathField(c *ui.Context, label string, sig *ui.Signal[string], placeholder, browseLabel string, opts func() mygo.OpenDialogOptions) {
	ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
		ui.Text(label).Style(labelStyle)
		ui.Row().Style(s.Gap(8), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.TextInput(sig).Placeholder(placeholder).Label(label).Style(s.Grow(1), s.MinWidth(0))
			ui.Button(browseLabel).OnClick(func() { a.pickPath(c, sig, opts) }).Style(ghostBtnStyle).Label(browseLabel)
		})
	})
}

// envReadOnlyField renders a labeled, non-editable field matching TextInput.
func envReadOnlyField(label, value string) {
	ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
		ui.Text(label).Style(labelStyle)
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(9, 10), s.Radius(8),
			s.BorderWidth(1), s.BorderColor(colBorder), s.Background(s.Hex("#F8FAFC")),
		).Children(func() {
			ui.Text(value).Style(s.Of(s.FontSize(13), s.TextColor(colMuted)))
		})
	})
}

// envDeviceChip displays a device option; only the active PC chip is usable
// because the CLI kernel does not provide Android/iOS fingerprints.
func envDeviceChip(label string, active, disabled bool) {
	bg, border, fg := colWhite, colBorder, colMuted
	if active {
		bg, border, fg = colPrimarySoft, colPrimary, colPrimary
	}
	if disabled {
		bg, border, fg = s.Hex("#F8FAFC"), s.Hex("#EEF2F7"), s.Hex("#B4BDCC")
	}
	ui.Row().Style(
		s.Padding(6, 12), s.Radius(7), s.BorderWidth(1), s.BorderColor(border), s.Background(bg),
		s.Align(s.Center), s.Justify(s.Center),
	).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(fg))
	})
}

// hostOSLabel names the desktop OS the browser kernel reports.
func hostOSLabel() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows"
	case "darwin":
		return "macOS"
	case "linux":
		return "Linux"
	default:
		return runtime.GOOS
	}
}

// envUserAgentPreview mirrors the User-Agent YSbrowser derives from the host
// platform and --chrome-version (empty means the bundled kernel version 154).
func envUserAgentPreview(chromeVersion string) string {
	version := strings.TrimSpace(chromeVersion)
	if version == "" {
		version = "154.0.0.0"
	}
	parts := strings.Split(version, ".")
	for len(parts) < 4 {
		parts = append(parts, "0")
	}
	if len(parts) > 4 {
		parts = parts[:4]
	}
	version = strings.Join(parts, ".")
	platform := "(X11; Linux x86_64)"
	switch runtime.GOOS {
	case "windows":
		if runtime.GOARCH == "arm64" {
			platform = "(Windows NT 10.0; ARM64)"
		} else {
			platform = "(Windows NT 10.0; Win64; x64)"
		}
	case "darwin":
		platform = "(Macintosh; Intel Mac OS X 10_15_7)"
	}
	return fmt.Sprintf("Mozilla/5.0 %s AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s Safari/537.36", platform, version)
}

func errorText(sig *ui.Signal[string]) {
	ui.Show(func() bool { return strings.TrimSpace(sig.Get()) != "" }, func() {
		ui.Text(sig).Style(errStyle)
	})
}

func selectField(label string, sel *ui.Signal[string], opts *ui.Signal[[]string], emptyHint string, name ...func(string) string) {
	ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
		ui.Text(label).Style(labelStyle)
		ui.Show(func() bool { return len(opts.Get()) > 0 }, func() {
			if len(name) > 0 && name[0] != nil {
				ui.SelectNamed(sel, opts, name[0]).Label(label).Style(s.Width(s.Fill))
			} else {
				ui.Select(sel, opts).Label(label).Style(s.Width(s.Fill))
			}
		}, func() {
			ui.Text(emptyHint).Style(s.Of(s.FontSize(12), s.TextColor(colWarning)))
		})
	})
}

func (a *App) view() {
	c := ui.Current()
	a.setUIContext(c)
	ui.Watch(func() string { return a.languageChoice.Get() }, func(tag, prev string) {
		if tag == prev {
			return
		}
		a.applyLanguageChoice(tag)
	})
	a.restore(c)
	ui.Column().Style(rootStyle).Children(func() {
		ui.Show(func() bool { return a.loggedIn.Get() }, func() {
			a.mainView(c)
		}, func() {
			a.authView(c)
		})
		a.dialogs(c)
	})
}

func (a *App) authView(c *ui.Context) {
	ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Align(s.Center), s.Justify(s.Center), s.Padding(24),
	).Children(func() {
		ui.Column().Style(cardStyle).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
				ui.SelectNamed(a.languageChoice, languageOptions, a.languageOptionLabel).
					Label(locales.LanguageTitle()).Style(s.Width(150))
			})
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Image(brandIcon).Style(s.Width(44), s.Height(44))
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text(locales.AppTitle()).Style(s.FontSize(19), s.FontWeight(s.Bold))
					ui.Text(locales.AppTaglineAuth()).Style(mutedStyle)
				})
			})
			field(locales.AuthServer(), a.serverURL, "http://127.0.0.1:8080", false)
			ui.Show(func() bool { return a.authMode.Get() == "register" }, func() {
				field(locales.AuthTenant(), a.tenantName, locales.AuthTenantPlaceholder(), false)
			})
			field(locales.AuthEmail(), a.email, "you@example.com", false)
			field(locales.AuthPassword(), a.password, locales.AuthPasswordPlaceholder(), true)
			errorText(a.authError)
			ui.PrimaryButton(func() string {
				if a.authBusy.Get() {
					return locales.AuthBusy()
				}
				if a.authMode.Get() == "register" {
					return locales.AuthRegister()
				}
				return locales.AuthLogin()
			}).Disabled(func() bool { return a.authBusy.Get() }).OnClick(func() {
				a.submitAuth(c)
			}).Style(s.Width(s.Fill), primaryBtnStyle)
			ui.Button(func() string {
				if a.authMode.Get() == "register" {
					return locales.AuthToLogin()
				}
				return locales.AuthToRegister()
			}).Disabled(func() bool { return a.authBusy.Get() }).OnClick(func() {
				if a.authMode.Peek() == "register" {
					a.authMode.Set("login")
				} else {
					a.authMode.Set("register")
				}
				a.authError.Set("")
			}).Style(s.Width(s.Fill), ghostBtnStyle)
		})
	})
}

func (a *App) mainView(c *ui.Context) {
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.sidebarView(c)
		ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.MinWidth(0)).Children(func() {
			a.topBarView(c)
			ui.Column().Style(contentShellStyle).Children(func() {
				ui.Column().Style(whitePanelStyle).Children(func() {
					ui.Show(func() bool { return a.tab.Get() == 3 }, func() { a.homeView(c) })
					ui.Show(func() bool { return a.tab.Get() == 0 }, func() { a.envsView(c) })
					ui.Show(func() bool { return a.tab.Get() == 4 }, func() { a.groupsView(c) })
					ui.Show(func() bool { return a.tab.Get() == 5 }, func() { a.accountsView(c) })
					ui.Show(func() bool { return a.tab.Get() == 1 }, func() { a.proxiesView(c) })
					ui.Show(func() bool { return a.tab.Get() == 2 }, func() { a.settingsView(c) })
				})
			})
		})
	})
}

func (a *App) sidebarView(c *ui.Context) {
	ui.Column().Style(sidebarStyle).Children(func() {
		// Brand header.
		ui.Row().DragWindow().Style(s.Padding(6, 8), s.Gap(8), s.Align(s.Center), s.Height(52)).Children(func() {
			ui.Image(brandIcon).Style(s.Width(34), s.Height(34))
			ui.Text(locales.AppBrand()).Style(s.FontSize(14), s.FontWeight(s.Bold), s.NoWrap(true))
		})
		ui.Text(locales.NavSectionMain()).Style(s.Of(s.FontSize(11), s.TextColor(colMuted), s.PaddingLeft(12), s.PaddingTop(8), s.PaddingBottom(4)))

		a.navItem(locales.NavHome(), icHome, 3, nil)
		a.navItem(locales.NavEnvs(), icWindow, 0, func() string { return strconv.Itoa(len(a.envs.Get())) })
		a.navItem(locales.NavGroups(), icFolder, 4, func() string { return strconv.Itoa(len(a.appGroups.Get())) })
		a.navItem(locales.NavAccounts(), icUsers, 5, func() string { return strconv.Itoa(len(a.accounts.Get())) })
		a.navItem(locales.NavProxies(), icGlobe, 1, func() string { return strconv.Itoa(len(a.proxies.Get())) })

		ui.Text(locales.NavSectionOther()).Style(s.Of(s.FontSize(11), s.TextColor(colMuted), s.PaddingLeft(12), s.PaddingTop(12), s.PaddingBottom(4)))
		a.navItem(locales.NavSettings(), icGear, 2, nil)

		ui.Spacer()

		// Bottom summary card, echoing BitBrowser's quota panel.
		ui.Column().Style(
			s.Padding(12), s.Gap(7), s.Radius(10),
			s.Background(colWhite), s.BorderWidth(1), s.BorderColor(colBorder),
		).Children(func() {
			a.sideStat(locales.NavEnvs(), func() string { return strconv.Itoa(len(a.envs.Get())) })
			a.sideStat(locales.SideStatRunning(), func() string {
				n := 0
				for _, r := range a.envs.Get() {
					if r.Status == 1 {
						n++
					}
				}
				return strconv.Itoa(n)
			})
			a.sideStat(locales.SideStatGroups(), func() string { return strconv.Itoa(len(a.appGroups.Get())) })
			a.sideStat(locales.SideStatProxies(), func() string { return strconv.Itoa(len(a.proxies.Get())) })
		})
	})
}

func (a *App) navItem(label string, ic *ui.SVG, target int, count func() string) {
	active := func() bool { return a.tab.Get() == target }
	ui.Row().Style(
		navItemStyle,
		s.Cursor(s.CursorPointer),
		s.Dynamic(func() s.Attr {
			if active() {
				return s.Background(colSelected)
			}
			return s.Background(s.Transparent)
		}),
		s.Hover(s.Background(colSelected)),
	).OnClick(func() { a.tab.Set(target) }).Children(func() {
		ui.Icon(ic).Style(s.FontSize(15), s.NoShrink(true), s.Dynamic(func() s.Attr {
			if active() {
				return s.TextColor(colPrimary)
			}
			return s.TextColor(colMuted)
		}))
		ui.Text(label).Style(s.FontSize(13), s.Dynamic(func() s.Attr {
			if active() {
				return s.Of(s.TextColor(colPrimary), s.FontWeight(s.Semibold))
			}
			return s.TextColor(colText)
		}))
		if count != nil {
			ui.Spacer()
			ui.Text(count).Style(s.Of(s.FontSize(11), s.TextColor(colMuted)))
		}
	})
}

func (a *App) sideStat(label string, value func() string) {
	ui.Row().Style(s.Width(s.Fill)).Children(func() {
		ui.Text(label).Style(s.Of(s.FontSize(11), s.TextColor(colMuted)))
		ui.Spacer()
		ui.Text(value).Style(s.Of(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(colText)))
	})
}

func (a *App) topBarView(c *ui.Context) {
	bar := c.TitleBar()
	ui.Row().DragWindow().Style(topBarStyle, s.Dynamic(func() s.Attr {
		// Keep clear of the window controls the hidden title bar leaves
		// over the top-right corner (Windows and Linux).
		return s.PaddingRight(max(14, bar.Get().Right))
	})).Children(func() {
		ui.Text(func() string {
			switch a.tab.Get() {
			case 3:
				return locales.NavHome()
			case 0:
				return locales.NavEnvs()
			case 4:
				return locales.NavGroups()
			case 5:
				return locales.NavAccounts()
			case 1:
				return locales.NavProxies()
			case 2:
				return locales.NavSettings()
			}
			return ""
		}).Style(s.FontSize(14), s.FontWeight(s.Semibold))

		ui.Badge(func() string {
			if a.modeIndex.Get() == 1 {
				return locales.ModeApi()
			}
			return locales.ModeCli()
		})
		ui.Show(func() bool { return a.builtinAPIRunning.Get() }, func() {
			ui.Badge(locales.BuiltinBadge())
		})
		ui.Show(func() bool { return a.busy.Get() }, func() {
			ui.Text(locales.TopbarBusy()).Style(mutedStyle)
		})
		ui.Spacer()

		ui.Button(locales.CommonRefresh()).Disabled(func() bool { return a.busy.Get() }).OnClick(func() {
			a.refreshData(c)
		}).Style(ghostBtnStyle)

		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				if a.ysOnline.Get() {
					return "●"
				}
				return "○"
			}).Style(s.Dynamic(func() s.Attr {
				if a.ysOnline.Get() {
					return s.TextColor(colSuccess)
				}
				return s.TextColor(colMuted)
			}))
			ui.Text(func() string {
				if msg := a.ysMessage.Get(); msg != "" {
					return msg
				}
				if a.modeIndex.Get() == 1 {
					return locales.YsNotConnected()
				}
				return locales.YsNotConfigured()
			}).Style(s.Of(s.FontSize(12), s.TextColor(colMuted)))
		})

		ui.Show(func() bool { return a.user.Get() != nil }, func() {
			ui.Row().Style(
				s.Padding(4, 10), s.Radius(16), s.Gap(7), s.Align(s.Center),
				s.Background(colWhite), s.BorderWidth(1), s.BorderColor(colBorder),
			).Children(func() {
				ui.Row().Style(
					s.Width(22), s.Height(22), s.Radius(11), s.Background(colPrimary),
					s.Align(s.Center), s.Justify(s.Center),
				).Children(func() {
					ui.Text(func() string {
						u := a.user.Get()
						if u == nil {
							return "U"
						}
						r := []rune(strings.TrimSpace(u.Email))
						if len(r) == 0 {
							return "U"
						}
						return strings.ToUpper(string(r[0]))
					}).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(colWhite))
				})
				ui.Text(func() string {
					if u := a.user.Get(); u != nil {
						return u.TenantName + " · " + u.Email
					}
					return ""
				}).Style(s.FontSize(12))
			})
		})

		ui.Show(func() bool { return !a.localMode }, func() {
			ui.Button(locales.TopbarLogout()).Disabled(func() bool { return a.busy.Get() }).OnClick(func() {
				a.logout(c)
			}).Style(ghostBtnStyle)
		})
	})
}

func (a *App) homeView(c *ui.Context) {
	ui.ScrollView().Style(s.Grow(1), s.Padding(18, 22), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Gap(14), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(func() string {
					if u := a.user.Get(); u != nil && u.TenantName != "" {
						return locales.HomeWelcomeUser(u.TenantName)
					}
					return locales.HomeWelcome()
				}).Style(s.FontSize(18), s.FontWeight(s.Bold))
				ui.Badge(locales.HomeMainAccount())
			})
			ui.Text(locales.AppTaglineHome()).Style(mutedStyle)

			ui.Row().Style(s.Gap(14), s.Width(s.Fill), s.Align(s.Start)).Children(func() {
				// Environment overview card.
				ui.Column().Style(homeCardStyle).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Icon(icWindow).Style(s.FontSize(16), s.TextColor(colPrimary))
						ui.Text(locales.NavEnvs()).Style(s.FontSize(14), s.FontWeight(s.Semibold))
						ui.Spacer()
						ui.Text(func() string {
							return locales.HomeTotal(len(a.envs.Get()))
						}).Style(mutedStyle)
					})
					ui.ProgressBar(func() float64 {
						total := len(a.envs.Get())
						if total == 0 {
							return 0
						}
						run := 0
						for _, r := range a.envs.Get() {
							if r.Status == 1 {
								run++
							}
						}
						return float64(run) / float64(total)
					}).Style(s.Width(s.Fill))
					ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
						a.homeMetric(locales.HomeTotalEnvs(), func() string { return strconv.Itoa(len(a.envs.Get())) }, colText)
						a.homeMetric(locales.SideStatRunning(), func() string {
							n := 0
							for _, r := range a.envs.Get() {
								if r.Status == 1 {
									n++
								}
							}
							return strconv.Itoa(n)
						}, colSuccess)
						a.homeMetric(locales.HomeNotStarted(), func() string {
							n := 0
							for _, r := range a.envs.Get() {
								if r.Status != 1 {
									n++
								}
							}
							return strconv.Itoa(n)
						}, colWarning)
					})
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.PrimaryButton(locales.EnvCreate()).Disabled(func() bool { return a.busy.Get() }).OnClick(func() {
							a.tab.Set(0)
							a.openNewEnvDialog()
						}).Style(primaryBtnStyle)
						ui.Button(locales.HomeOpenEnvs()).OnClick(func() { a.tab.Set(0) }).Style(ghostBtnStyle)
					})
				})

				// Proxy overview card.
				ui.Column().Style(homeCardStyle).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Icon(icGlobe).Style(s.FontSize(16), s.TextColor(colPrimary))
						ui.Text(locales.NavProxies()).Style(s.FontSize(14), s.FontWeight(s.Semibold))
						ui.Spacer()
						ui.Text(func() string {
							return locales.HomeProxyCount(len(a.proxies.Get()))
						}).Style(mutedStyle)
					})
					ui.Column().Style(s.Gap(6), s.PaddingTop(6)).Children(func() {
						a.homeLine(locales.HomeHttpProxy(), func() string { return strconv.Itoa(countProxyType(a.proxies.Get(), "http")) })
						a.homeLine(locales.HomeSocksProxy(), func() string { return strconv.Itoa(countProxyType(a.proxies.Get(), "socks5")) })
					})
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.PrimaryButton(locales.HomeAddProxy()).OnClick(func() {
							a.tab.Set(1)
							a.openNewProxyDialog()
						}).Style(primaryBtnStyle)
						ui.Button(locales.HomeManageProxies()).OnClick(func() { a.tab.Set(1) }).Style(ghostBtnStyle)
					})
				})
			})

			// System status card.
			ui.Row().Style(
				s.Width(s.Fill), s.Padding(16), s.Gap(12), s.Align(s.Center),
				s.Radius(14), s.Background(colWhite), s.BorderWidth(1), s.BorderColor(colBorder),
			).Children(func() {
				ui.Row().Style(
					s.Width(36), s.Height(36), s.Radius(10), s.Background(colPrimarySoft),
					s.Align(s.Center), s.Justify(s.Center),
				).Children(func() {
					ui.Icon(icShield).Style(s.FontSize(18), s.TextColor(colPrimary))
				})
				ui.Column().Style(s.Grow(1), s.Gap(3), s.MinWidth(0)).Children(func() {
					ui.Text(locales.HomeYsStatus()).Style(s.FontSize(13), s.FontWeight(s.Semibold))
					ui.Text(func() string {
						if msg := a.ysMessage.Get(); msg != "" {
							return msg
						}
						if a.modeIndex.Get() == 1 {
							return locales.YsNotConnected()
						}
						return locales.HomeYsNoPath()
					}).Style(mutedStyle)
				})
				ui.Button(locales.NavSettings()).OnClick(func() { a.tab.Set(2) }).Style(ghostBtnStyle)
			})

			// Account card.
			ui.Row().Style(
				s.Width(s.Fill), s.Padding(16), s.Gap(12), s.Align(s.Center),
				s.Radius(14), s.Background(colWhite), s.BorderWidth(1), s.BorderColor(colBorder),
			).Children(func() {
				ui.Row().Style(
					s.Width(36), s.Height(36), s.Radius(10), s.Background(colPrimarySoft),
					s.Align(s.Center), s.Justify(s.Center),
				).Children(func() {
					ui.Icon(icUsers).Style(s.FontSize(18), s.TextColor(colPrimary))
				})
				ui.Column().Style(s.Grow(1), s.Gap(3), s.MinWidth(0)).Children(func() {
					ui.Text(locales.HomeCurrentTenant()).Style(s.FontSize(13), s.FontWeight(s.Semibold))
					ui.Text(func() string {
						if u := a.user.Get(); u != nil {
							return locales.HomeTenantInfo(u.TenantName, u.Email)
						}
						return ""
					}).Style(mutedStyle)
				})
				ui.Show(func() bool { return !a.localMode }, func() {
					ui.Button(locales.TopbarLogout()).Disabled(func() bool { return a.busy.Get() }).OnClick(func() {
						a.logout(c)
					}).Style(ghostBtnStyle)
				})
			})
		})
	})
}

func countProxyType(ps []apitypesProxyAlias, typ string) int {
	n := 0
	for _, p := range ps {
		if p.Type == typ {
			n++
		}
	}
	return n
}

func (a *App) homeMetric(label string, value func() string, color s.Color) {
	ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
		ui.Text(label).Style(s.Of(s.FontSize(11), s.TextColor(colMuted)))
		ui.Text(value).Style(s.Of(s.FontSize(20), s.FontWeight(s.Bold), s.TextColor(color)))
	})
}

func (a *App) homeLine(label string, value func() string) {
	ui.Row().Style(s.Width(s.Fill)).Children(func() {
		ui.Text(label).Style(s.Of(s.FontSize(12), s.TextColor(colMuted)))
		ui.Spacer()
		ui.Text(value).Style(s.Of(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colText)))
	})
}

func (a *App) envsView(c *ui.Context) {
	a.watchEnvSelection()
	ui.Column().Style(pagePaneStyle).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.PrimaryButton(locales.EnvCreate()).Style(primaryBtnStyle).Disabled(func() bool { return a.busy.Get() }).OnClick(func() {
				a.openNewEnvDialog()
			})
			ui.Button(locales.CommonRefresh()).Style(ghostBtnStyle).Disabled(func() bool { return a.busy.Get() }).OnClick(func() {
				a.refreshData(c)
			})
			ui.Switch(a.launchSwitch, locales.LaunchGlobalConfig()).OnChange(func() {
				a.onLaunchSwitchChanged(c)
			})
			ui.Button(locales.LaunchConfigEdit()).Style(linkBtnStyle).OnClick(func() {
				a.openLaunchDialog()
			})
			ui.Spacer()
			ui.SelectNamed(a.envGroupFilter, a.envGroupFilterOpts, a.envGroupFilterName).
				Label(locales.EnvGroupFilterLabel()).Style(s.Width(156))
			ui.SearchField(a.envQuery).Placeholder(locales.EnvSearchPlaceholder()).Label(locales.EnvSearchLabel()).Style(s.Width(250))
		})

		ui.Row().Style(s.Gap(16), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			a.envFilterTab(locales.EnvTabAll(), "all", func() int { return len(a.envs.Get()) })
			a.envFilterTab(locales.EnvTabRunning(), "running", func() int {
				n := 0
				for _, r := range a.envs.Get() {
					if r.Status == 1 {
						n++
					}
				}
				return n
			})
			a.envFilterTab(locales.EnvTabStopped(), "stopped", func() int {
				n := 0
				for _, r := range a.envs.Get() {
					if r.Status != 1 {
						n++
					}
				}
				return n
			})
			ui.Spacer()
			ui.Text(func() string {
				return locales.EnvCount(len(a.visibleEnvs.Get()))
			}).Style(mutedStyle)
		})

		ui.Show(func() bool { return a.selectedEnvCount() > 0 }, func() {
			ui.Row().Style(
				s.Width(s.Fill), s.Padding(8, 10), s.Radius(8), s.Gap(8), s.Align(s.Center),
				s.Background(colPrimarySoft),
			).Children(func() {
				ui.Text(func() string {
					return locales.EnvSelectedCount(a.selectedEnvCount())
				}).Style(s.FontSize(12), s.TextColor(colPrimary), s.FontWeight(s.Semibold))
				ui.Spacer()
				ui.PrimaryButton(locales.EnvBatchStart()).Style(primaryBtnStyle).
					Disabled(func() bool { return !a.ysOnline.Get() || a.busy.Get() }).
					OnClick(func() { a.batchStartSelected(c) })
				ui.Button(locales.EnvBatchClose()).Style(ghostBtnStyle).OnClick(func() { a.batchCloseSelected(c) })
				ui.Button(locales.EnvBatchDelete()).Style(dangerBtnStyle).OnClick(func() { a.askDeleteSelectedEnvs() })
				ui.Button(locales.EnvClearSelection()).Style(linkBtnStyle).OnClick(func() { a.clearEnvSelection() })
			})
		})

		ui.Show(func() bool { return !a.ysOnline.Get() }, func() {
			ui.Column().Style(
				s.Padding(12), s.Gap(4), s.Radius(9),
				s.Background(s.Hex("#FFFAEB")), s.BorderWidth(1), s.BorderColor(s.Hex("#FEDF89")),
			).Children(func() {
				ui.Text(func() string {
					if a.modeIndex.Get() == 1 {
						return locales.EnvApiServiceDownTitle()
					}
					return locales.EnvCliExeMissingTitle()
				}).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#B54708")))
				ui.Text(func() string {
					if a.modeIndex.Get() == 1 {
						return locales.EnvApiServiceDownDesc()
					}
					return locales.EnvCliExeMissingDesc()
				}).Style(s.Of(s.FontSize(12), s.TextColor(s.Hex("#B54708"))))
			})
		})

		a.envTableHeader()

		ui.Show(func() bool { return len(a.visibleEnvs.Get()) == 0 }, func() {
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).Children(func() {
				ui.Icon(icWindow).Style(s.FontSize(30), s.TextColor(s.Hex("#C4D4EE")))
				ui.Text(func() string {
					if strings.TrimSpace(a.envQuery.Get()) != "" {
						return locales.EnvNoMatch()
					}
					if a.envFilter.Get() != "all" || a.envGroupFilter.Get() != envGroupFilterAll {
						return locales.EnvFilterEmpty()
					}
					return locales.EnvEmpty()
				}).Style(mutedStyle)
			})
		})

		ui.Show(func() bool { return len(a.visibleEnvs.Get()) > 0 }, func() {
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.For(a.visibleEnvs, func(r envRow) int64 { return r.RecordID }, func(r envRow) {
					a.envRowView(c, r)
				})
			})
		})
	})
}

func (a *App) envFilterTab(label, value string, count func() int) {
	active := func() bool { return a.envFilter.Get() == value }
	ui.Row().Style(
		s.PaddingTop(4), s.PaddingBottom(4), s.PaddingLeft(2), s.PaddingRight(2),
		s.Gap(5), s.Align(s.Center), s.Cursor(s.CursorPointer),
		s.Dynamic(func() s.Attr {
			if active() {
				return s.BorderWidth(0, 0, 2, 0)
			}
			return s.BorderWidth(0)
		}),
		s.BorderColor(colPrimary),
	).OnClick(func() { a.envFilter.Set(value) }).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.Dynamic(func() s.Attr {
			if active() {
				return s.Of(s.TextColor(colPrimary), s.FontWeight(s.Semibold))
			}
			return s.TextColor(colMuted)
		}))
		ui.Text(func() string { return strconv.Itoa(count()) }).Style(s.Of(s.FontSize(11), s.TextColor(colMuted)))
	})
}

func (a *App) envTableHeader() {
	ui.Row().Style(tableHeaderStyle).Children(func() {
		ui.CheckboxState(a.envSelectAll, "").Label(locales.EnvSelectAll())
		ui.Text(locales.ColName()).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
		ui.Text(locales.ColGroup()).Style(s.Width(90), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
		ui.Text(locales.ColStatus()).Style(s.Width(68), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
		ui.Text(locales.ColProxy()).Style(s.Width(120), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
		ui.Text(locales.ColFingerprint()).Style(s.Width(130), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
		ui.Text(locales.ColLastIP()).Style(s.Width(112), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
		ui.Text(locales.ColActions()).Style(s.Width(145), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
	})
}

func (a *App) envRowView(c *ui.Context, r envRow) {
	ui.Row().Style(rowStyle, s.Hover(s.Background(colHoverBg))).Children(func() {
		ui.Checkbox(a.envCheckSignal(r.RecordID), "").Label(locales.EnvSelectRow(r.ProfileName))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Row().Style(
				s.Width(s.Fill), s.MinWidth(0), s.Gap(4), s.Align(s.Center),
				s.Cursor(s.CursorPointer), s.Hover(s.Background(colPrimarySoft)),
			).OnClick(func() { a.openEnvDetail(r) }).Children(func() {
				ui.Text(r.ProfileName).Style(s.Of(
					s.Grow(1), s.MinWidth(0), s.FontSize(13), s.FontWeight(s.Semibold),
					s.TextColor(colPrimary), s.MaxLines(1), s.Cursor(s.CursorPointer),
					s.Hover(s.Underline(true)),
				))
			})
			ui.Text(r.ProfileID).Style(s.Of(s.FontSize(11), s.TextColor(colMuted), s.MaxLines(1)))
			ui.Show(func() bool { return r.ProfileDir != "" }, func() {
				ui.Text(locales.EnvFolder(r.ProfileDir)).Style(s.Of(s.FontSize(11), s.TextColor(colMuted), s.MaxLines(1)))
			})
			ui.Show(func() bool { return len(a.envAccountLabels(r.AccountIDs)) > 0 }, func() {
				ui.Row().Style(
					s.Width(s.Fill), s.MinWidth(0), s.Gap(4), s.Align(s.Center),
					s.Cursor(s.CursorPointer), s.Hover(s.Background(colPrimarySoft)),
				).OnClick(func() { a.openEnvDetail(r) }).Children(func() {
					ui.Text(func() string {
						return locales.EnvAccountBound(strings.Join(a.envAccountLabels(r.AccountIDs), ", "))
					}).Style(s.Of(s.Grow(1), s.MinWidth(0), s.FontSize(11), s.TextColor(colPrimary), s.FontWeight(s.Semibold), s.MaxLines(1)))
				})
			})
		})

		ui.Text(func() string {
			if r.GroupName != "" {
				return r.GroupName
			}
			return locales.EnvUngrouped()
		}).Style(s.Of(s.Width(90), s.FontSize(12), s.MaxLines(1), s.Dynamic(func() s.Attr {
			if r.GroupName != "" {
				return s.TextColor(colText)
			}
			return s.TextColor(colMuted)
		})))

		ui.Row().Style(s.Width(68), s.Gap(5), s.Align(s.Center)).Children(func() {
			if r.Status == 1 {
				ui.Text("●").Style(s.FontSize(10), s.TextColor(colSuccess))
				ui.Text(locales.EnvRunning()).Style(s.FontSize(12), s.TextColor(colSuccess), s.FontWeight(s.Semibold))
			} else {
				ui.Text("○").Style(s.FontSize(10), s.TextColor(colMuted))
				ui.Text(locales.EnvStopped()).Style(s.FontSize(12), s.TextColor(colMuted))
			}
		})

		ui.Text(func() string {
			if r.ProxyName != "" {
				return locales.EnvProxyBound(r.ProxyName)
			}
			return locales.EnvProxyUnbound()
		}).Style(s.Of(s.Width(120), s.FontSize(12), s.MaxLines(1), s.TextColor(colText)))

		ui.Text(func() string {
			if r.Mode == "cli" || a.modeIndex.Get() == 0 {
				parts := []string{}
				if r.Timezone != "" {
					parts = append(parts, r.Timezone)
				}
				if r.FPSeed != "" {
					parts = append(parts, locales.EnvSeed(r.FPSeed))
				}
				if len(parts) == 0 {
					return "-"
				}
				return strings.Join(parts, " · ")
			}
			return locales.EnvIdLine(
				strconv.FormatInt(r.BrowserID, 10), osLabel(r.OSName, r.OSVersion),
				strconv.FormatInt(r.GroupID, 10), r.GroupName)
		}).Style(s.Of(s.Width(130), s.FontSize(12), s.MaxLines(2), s.TextColor(colMuted)))

		ui.Text(func() string {
			if r.LastIP != "" {
				return locales.EnvLastIP(r.LastIP)
			}
			return locales.EnvLastIPNone()
		}).Style(s.Of(s.Width(112), s.FontSize(12), s.MaxLines(2), s.TextColor(colText)))

		ui.Row().Style(s.Width(145), s.Gap(2), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool { return r.Status == 1 }, func() {
				ui.Button(locales.ActionClose()).Style(linkBtnStyle).OnClick(func() { a.closeEnvironment(c, r) })
			}, func() {
				ui.PrimaryButton(locales.ActionStart()).Style(softBtnStyle).Disabled(func() bool { return !a.ysOnline.Get() }).OnClick(func() {
					a.openEnvironment(c, r)
				})
			})
			ui.Show(func() bool { return a.modeIndex.Get() == 0 }, func() {
				ui.Button(locales.ActionEdit()).Style(linkBtnStyle).OnClick(func() { a.openEditEnvDialog(c, r) })
			})
			ui.Button(locales.ActionDelete()).Style(dangerBtnStyle).OnClick(func() { a.askDeleteEnv(r) })
		})
	})
}

func formatTimeLabel(ts string) string {
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(ts))
	if err != nil {
		return ts
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

func (a *App) groupsView(c *ui.Context) {
	ui.Column().Style(pagePaneStyle).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center)).Children(func() {
			ui.Row().Style(
				s.Padding(7, 16), s.Radius(8), s.Background(colPrimarySoft),
			).Children(func() {
				ui.Text(locales.GroupsTitle()).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colPrimary))
			})
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.PrimaryButton(locales.GroupsAdd()).Style(primaryBtnStyle).Disabled(func() bool { return a.busy.Get() }).OnClick(func() {
				a.openNewGroupDialog()
			})
			ui.Button(locales.CommonRefresh()).Style(ghostBtnStyle).Disabled(func() bool { return a.busy.Get() }).OnClick(func() {
				a.refreshData(c)
			})
			ui.Spacer()
			ui.SearchField(a.groupQuery).Placeholder(locales.GroupsSearchPlaceholder()).Label(locales.GroupsSearchLabel()).Style(s.Width(250))
			ui.Text(func() string {
				return locales.GroupsCount(len(a.visibleGroups.Get()))
			}).Style(mutedStyle)
		})

		a.groupTableHeader()

		ui.Show(func() bool { return len(a.visibleGroups.Get()) == 0 }, func() {
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).Children(func() {
				ui.Icon(icFolder).Style(s.FontSize(30), s.TextColor(s.Hex("#C4D4EE")))
				ui.Text(func() string {
					if strings.TrimSpace(a.groupQuery.Get()) != "" {
						return locales.GroupsNoMatch()
					}
					return locales.GroupsEmpty()
				}).Style(mutedStyle)
			})
		})

		ui.Show(func() bool { return len(a.visibleGroups.Get()) > 0 }, func() {
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.For(a.visibleGroups, func(g apitypes.Group) int64 { return g.ID }, func(g apitypes.Group) {
					a.groupRowView(c, g)
				})
			})
		})
	})
}

func (a *App) groupTableHeader() {
	ui.Row().Style(tableHeaderStyle).Children(func() {
		ui.Text(locales.ColGroupName()).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
		ui.Text(locales.ColSortAsc()).Style(s.Width(80), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
		ui.Text(locales.ColWindowCount()).Style(s.Width(110), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
		ui.Text(locales.ColOwner()).Style(s.Width(180), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
		ui.Text(locales.ColCreatedAt()).Style(s.Width(160), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
		ui.Text(locales.ColActions()).Style(s.Width(160), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
	})
}

func (a *App) groupRowView(c *ui.Context, g apitypes.Group) {
	ui.Row().Style(rowStyle, s.Hover(s.Background(colHoverBg))).Children(func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(icFolder).Style(s.FontSize(15), s.TextColor(colPrimary))
			ui.Text(g.Name).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.MaxLines(1))
		})
		ui.Text(strconv.Itoa(g.Sort)).Style(s.Of(s.Width(80), s.FontSize(12), s.TextColor(colText)))
		ui.Text(strconv.Itoa(g.WindowCount)).Style(s.Of(s.Width(110), s.FontSize(12), s.TextColor(colPrimary), s.FontWeight(s.Semibold)))
		ui.Text(func() string {
			if email := a.currentEmail(); email != "" {
				return email
			}
			return "-"
		}).Style(s.Of(s.Width(180), s.FontSize(12), s.TextColor(colMuted), s.MaxLines(1)))
		ui.Text(formatTimeLabel(g.CreatedAt)).Style(s.Of(s.Width(160), s.FontSize(12), s.TextColor(colMuted), s.MaxLines(1)))
		ui.Row().Style(s.Width(160), s.Gap(2), s.Align(s.Center)).Children(func() {
			ui.Button(locales.ActionEdit()).Style(linkBtnStyle).OnClick(func() { a.openEditGroupDialog(g) })
			ui.Button(locales.ActionDuplicate()).Style(linkBtnStyle).Disabled(func() bool { return a.busy.Get() }).OnClick(func() { a.duplicateGroup(c, g) })
			ui.Button(locales.ActionDelete()).Style(dangerBtnStyle).OnClick(func() { a.askDeleteGroup(g) })
		})
	})
}

func (a *App) accountsView(c *ui.Context) {
	ui.Column().Style(pagePaneStyle).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.PrimaryButton(locales.AccountsAdd()).Style(primaryBtnStyle).Disabled(func() bool { return a.busy.Get() }).OnClick(func() {
				a.openNewAccountDialog()
			})
			ui.Button(locales.CommonRefresh()).Style(ghostBtnStyle).Disabled(func() bool { return a.busy.Get() }).OnClick(func() {
				a.refreshData(c)
			})
			ui.Spacer()
			ui.SearchField(a.accountQuery).Placeholder(locales.AccountSearchPlaceholder()).Label(locales.AccountSearchLabel()).Style(s.Width(260))
			ui.Text(func() string {
				return locales.AccountsCount(len(a.visibleAccounts.Get()))
			}).Style(mutedStyle)
		})

		a.accountTableHeader()

		ui.Show(func() bool { return len(a.visibleAccounts.Get()) == 0 }, func() {
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).Children(func() {
				ui.Icon(icUsers).Style(s.FontSize(30), s.TextColor(s.Hex("#C4D4EE")))
				ui.Text(func() string {
					if strings.TrimSpace(a.accountQuery.Get()) != "" {
						return locales.AccountsNoMatch()
					}
					return locales.AccountsEmpty()
				}).Style(mutedStyle)
			})
		})

		ui.Show(func() bool { return len(a.visibleAccounts.Get()) > 0 }, func() {
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.For(a.visibleAccounts, func(ac apitypes.Account) int64 { return ac.ID }, func(ac apitypes.Account) {
					a.accountRowView(ac)
				})
			})
		})
	})
}

func (a *App) accountTableHeader() {
	ui.Row().Style(tableHeaderStyle).Children(func() {
		ui.Text(locales.ColAccountType()).Style(s.Of(s.Width(90), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold)))
		ui.Text(locales.ColAccountUsername()).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
		ui.Text(locales.ColAccountEmail()).Style(s.Of(s.Width(140), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold)))
		ui.Text(locales.ColAccountPhone()).Style(s.Of(s.Width(110), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold)))
		ui.Text(locales.ColAccountPlatformUID()).Style(s.Of(s.Width(100), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold)))
		ui.Text(locales.ColAccountRemark()).Style(s.Of(s.Width(120), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold)))
		ui.Text(locales.ColActions()).Style(s.Of(s.Width(110), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold)))
	})
}

func (a *App) accountRowView(ac apitypes.Account) {
	orDash := func(v string) string {
		if strings.TrimSpace(v) == "" {
			return "-"
		}
		return v
	}
	ui.Row().Style(rowStyle, s.Hover(s.Background(colHoverBg))).Children(func() {
		ui.Text(ac.AccountType).Style(s.Of(s.Width(90), s.FontSize(12), s.TextColor(colPrimary), s.FontWeight(s.Semibold), s.MaxLines(1)))
		ui.Text(orDash(ac.Username)).Style(s.Of(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.FontWeight(s.Semibold), s.MaxLines(1)))
		ui.Text(orDash(ac.Email)).Style(s.Of(s.Width(140), s.FontSize(12), s.TextColor(colMuted), s.MaxLines(1)))
		ui.Text(orDash(ac.Phone)).Style(s.Of(s.Width(110), s.FontSize(12), s.TextColor(colMuted), s.MaxLines(1)))
		ui.Text(orDash(ac.PlatformUID)).Style(s.Of(s.Width(100), s.FontSize(12), s.TextColor(colMuted), s.MaxLines(1)))
		ui.Text(orDash(ac.Remark)).Style(s.Of(s.Width(120), s.FontSize(12), s.TextColor(colMuted), s.MaxLines(1)))
		ui.Row().Style(s.Width(110), s.Gap(2), s.Align(s.Center)).Children(func() {
			ui.Button(locales.ActionEdit()).Style(linkBtnStyle).OnClick(func() { a.openEditAccountDialog(ac) })
			ui.Button(locales.ActionDelete()).Style(dangerBtnStyle).OnClick(func() { a.askDeleteAccount(ac) })
		})
	})
}

func (a *App) proxiesView(c *ui.Context) {
	a.watchProxySelection()
	ui.Column().Style(pagePaneStyle).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.PrimaryButton(locales.HomeAddProxy()).Style(primaryBtnStyle).OnClick(func() { a.openNewProxyDialog() })
			ui.Button(locales.CommonRefresh()).Style(ghostBtnStyle).Disabled(func() bool { return a.busy.Get() }).OnClick(func() {
				a.refreshData(c)
			})
			ui.Spacer()
			ui.SearchField(a.proxyQuery).Placeholder(locales.ProxySearchPlaceholder()).Label(locales.ProxySearchLabel()).Style(s.Width(250))
			ui.Text(func() string {
				return locales.ProxyCount(len(a.visibleProxies.Get()))
			}).Style(mutedStyle)
		})

		ui.Show(func() bool { return a.selectedProxyCount() > 0 }, func() {
			ui.Row().Style(
				s.Width(s.Fill), s.Padding(8, 10), s.Radius(8), s.Gap(8), s.Align(s.Center),
				s.Background(colPrimarySoft),
			).Children(func() {
				ui.Text(func() string {
					return locales.ProxySelectedCount(a.selectedProxyCount())
				}).Style(s.FontSize(12), s.TextColor(colPrimary), s.FontWeight(s.Semibold))
				ui.Spacer()
				ui.PrimaryButton(locales.ProxyBatchTest()).Style(primaryBtnStyle).OnClick(func() {
					a.batchTestSelectedProxies(c)
				})
				ui.Button(locales.EnvClearSelection()).Style(linkBtnStyle).OnClick(func() {
					a.clearProxySelection()
				})
			})
		})

		ui.Show(func() bool { return a.proxyTestResult.Get() != "" }, func() {
			ui.Text(a.proxyTestResult).Style(s.Of(s.FontSize(12), s.TextColor(colText), s.PaddingLeft(2)))
		})

		a.proxyTableHeader()

		ui.Show(func() bool { return len(a.visibleProxies.Get()) == 0 }, func() {
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).Children(func() {
				ui.Icon(icGlobe).Style(s.FontSize(30), s.TextColor(s.Hex("#C4D4EE")))
				ui.Text(func() string {
					if strings.TrimSpace(a.proxyQuery.Get()) != "" {
						return locales.ProxiesNoMatch()
					}
					return locales.ProxiesEmpty()
				}).Style(mutedStyle)
			})
		})

		ui.Show(func() bool { return len(a.visibleProxies.Get()) > 0 }, func() {
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.For(a.visibleProxies, func(p apitypesProxyAlias) int64 { return p.ID }, func(p apitypesProxyAlias) {
					a.proxyRowView(c, p)
				})
			})
		})
	})
}

func (a *App) proxyTableHeader() {
	ui.Row().Style(tableHeaderStyle).Children(func() {
		ui.CheckboxState(a.proxySelectAll, "").Label(locales.ProxySelectAll())
		ui.Text(locales.ColProxyName()).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
		ui.Text(locales.ColType()).Style(s.Width(56), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
		ui.Text(locales.ColProxyAddr()).Style(s.Width(150), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
		ui.Text(locales.ColUsername()).Style(s.Width(80), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
		ui.Text(locales.ColRemark()).Style(s.Width(90), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
		ui.Text(locales.ColStatus()).Style(s.Width(140), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
		ui.Text(locales.ColActions()).Style(s.Width(130), s.FontSize(12), s.TextColor(colMuted), s.FontWeight(s.Semibold))
	})
}

func (a *App) proxyRowView(c *ui.Context, p apitypesProxyAlias) {
	ui.Row().Style(rowStyle, s.Hover(s.Background(colHoverBg))).Children(func() {
		ui.Checkbox(a.proxyCheckSignal(p.ID), "").Label(locales.ProxySelectRow(p.Name))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(p.Name).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.MaxLines(1))
		})
		ui.Text(p.Type).Style(s.Of(s.Width(56), s.FontSize(12), s.TextColor(colPrimary)))
		ui.Text(net.JoinHostPort(p.Host, strconv.Itoa(p.Port))).Style(s.Of(s.Width(150), s.FontSize(12), s.MaxLines(1)))
		ui.Text(func() string {
			if p.Username != "" {
				return p.Username
			}
			return "-"
		}).Style(s.Of(s.Width(80), s.FontSize(12), s.TextColor(colMuted), s.MaxLines(1)))
		ui.Text(func() string {
			if p.Remark != "" {
				return p.Remark
			}
			return "-"
		}).Style(s.Of(s.Width(90), s.FontSize(12), s.TextColor(colMuted), s.MaxLines(1)))
		ui.Text(func() string {
			return proxyStatusText(a.proxyTestStateSignal(p.ID).Get())
		}).Style(s.Of(s.Width(140), s.FontSize(12), s.MaxLines(1), s.Dynamic(func() s.Attr {
			return s.TextColor(proxyStatusColor(a.proxyTestStateSignal(p.ID).Get()))
		})))

		ui.Row().Style(s.Width(130), s.Gap(2), s.Align(s.Center)).Children(func() {
			ui.Button(locales.ActionTest()).Style(linkBtnStyle).OnClick(func() { a.testProxy(c, p) })
			ui.Button(locales.ActionEdit()).Style(linkBtnStyle).OnClick(func() { a.openEditProxyDialog(p) })
			ui.Button(locales.ActionDelete()).Style(dangerBtnStyle).OnClick(func() { a.askDeleteProxy(p) })
		})
	})
}

func (a *App) settingsView(c *ui.Context) {
	ui.ScrollView().Style(s.Grow(1), s.Padding(18, 22), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Gap(14), s.Width(s.Fill)).Children(func() {
			a.languageSettingsCard()
			ui.Column().Style(panelCardStyle).Children(func() {
				ui.Text(locales.SettingsTitle()).Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Text(func() string {
					return locales.SettingsServer(a.serverURL.Get())
				}).Style(mutedStyle)
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
					ui.Text(locales.SettingsModeCli()).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colText))
					ui.Text(locales.SettingsModeFixedNote()).Style(mutedStyle)
				})
				a.pathField(c, locales.SettingsExeLabel(), a.ysPath, locales.SettingsExePlaceholder(), locales.SettingsBrowseFile(), func() mygo.OpenDialogOptions {
					return mygo.OpenDialogOptions{
						Title:       locales.SettingsPickExeTitle(),
						DefaultPath: strings.TrimSpace(a.ysPath.Peek()),
						Filters:     []mygo.FileFilter{{Name: "YSbrowser", Extensions: []string{"exe"}}},
					}
				})
				a.pathField(c, locales.SettingsProfilesLabel(), a.profilesDir, defaultProfilesDir(), locales.SettingsBrowseDir(), func() mygo.OpenDialogOptions {
					start := strings.TrimSpace(a.profilesDir.Peek())
					if start == "" {
						start = defaultProfilesDir()
					}
					return mygo.OpenDialogOptions{
						Title:       locales.SettingsPickProfilesTitle(),
						DefaultPath: start,
						Directory:   true,
					}
				})
				ui.Text(locales.SettingsCliDesc()).Style(mutedStyle)
				errorText(a.settingsError)
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.PrimaryButton(locales.SettingsSaveRefresh()).Disabled(func() bool { return a.busy.Get() }).OnClick(func() {
						a.saveSettings(c)
					}).Style(primaryBtnStyle)
					ui.Button(locales.CommonRefresh()).Disabled(func() bool { return a.busy.Get() }).OnClick(func() {
						a.refreshData(c)
					}).Style(ghostBtnStyle)
					ui.Spacer()
					ui.Text(func() string {
						if a.ysOnline.Get() {
							return locales.SettingsReady()
						}
						return locales.SettingsNotReady()
					}).Style(s.Dynamic(func() s.Attr {
						if a.ysOnline.Get() {
							return s.TextColor(colSuccess)
						}
						return s.TextColor(colMuted)
					}))
				})
				ui.Text(a.ysMessage).Style(mutedStyle)
				ui.Divider()
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(locales.SettingsAccount()).Style(s.FontWeight(s.Semibold))
					ui.Spacer()
					ui.Show(func() bool { return !a.localMode }, func() {
						ui.Button(locales.TopbarLogout()).Disabled(func() bool { return a.busy.Get() }).OnClick(func() {
							a.logout(c)
						}).Style(ghostBtnStyle)
					})
				})
				ui.Text(func() string {
					if u := a.user.Get(); u != nil {
						return locales.HomeTenantInfo(u.TenantName, u.Email)
					}
					return ""
				}).Style(mutedStyle)
			})
			a.builtinAPISettingsCard(c)
		})
	})
}

func (a *App) languageSettingsCard() {
	ui.Column().Style(panelCardStyle).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Text(locales.LanguageTitle()).Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Text(locales.LanguageHint()).Style(mutedStyle)
			})
			ui.SelectNamed(a.languageChoice, languageOptions, a.languageOptionLabel).
				Label(locales.LanguageTitle()).Style(s.Width(170))
		})
	})
}

func (a *App) builtinAPISettingsCard(c *ui.Context) {
	ui.Column().Style(panelCardStyle).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.Text(locales.BuiltinTitle()).Style(s.FontSize(16), s.FontWeight(s.Bold))
			ui.Text(locales.BuiltinSubtitle()).Style(mutedStyle)
			ui.Spacer()
			ui.Text(func() string {
				switch a.builtinAPIState.Get() {
				case builtinAPIStateRunning:
					if base := a.builtinAPIBase.Get(); base != "" {
						return "● " + locales.BuiltinStateRunning(base)
					}
					return "○ " + locales.BuiltinStateFailed()
				case builtinAPIStateFailed:
					return "○ " + locales.BuiltinStateFailed()
				default:
					return "○ " + locales.BuiltinStateStopped()
				}
			}).Style(s.FontSize(12), s.Dynamic(func() s.Attr {
				if a.builtinAPIRunning.Get() {
					return s.TextColor(colSuccess)
				}
				return s.TextColor(colMuted)
			}))
		})
		ui.Text(locales.BuiltinDesc()).Style(mutedStyle)
		ui.Text(locales.BuiltinDefaultNote()).Style(mutedStyle)
		ui.Divider()
		ui.Row().Style(s.Gap(12), s.Align(s.End), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Gap(4), s.Width(160)).Children(func() {
				ui.Text(locales.BuiltinHostLabel()).Style(labelStyle)
				ui.TextInput(a.builtinAPIHost).Placeholder("127.0.0.1").Label(locales.BuiltinHostAria()).Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(4), s.Width(130)).Children(func() {
				ui.Text(locales.BuiltinPortLabel()).Style(labelStyle)
				ui.TextInput(a.builtinAPIPort).Placeholder("54033").Label(locales.BuiltinPortAria()).Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(4), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text("API Key").Style(labelStyle)
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
					ui.TextInput(a.builtinAPIKey).Placeholder(locales.BuiltinKeyPlaceholder()).Label(locales.BuiltinKeyAria()).Style(s.Grow(1))
					ui.Button(locales.BuiltinGenerate()).Style(ghostBtnStyle).OnClick(func() {
						a.builtinAPIKey.Set(newBuiltinAPIKey())
						a.builtinAPIError.Set("")
					})
				})
			})
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.Switch(a.builtinAPIRemote, locales.BuiltinRemoteEnable())
		})
		ui.Text(locales.BuiltinRemoteHint()).Style(mutedStyle)
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.Switch(a.builtinAPIEnabled, locales.BuiltinEnable())
			ui.Spacer()
			ui.PrimaryButton(locales.BuiltinSave()).Style(primaryBtnStyle).OnClick(func() {
				a.saveBuiltinAPISettings(c)
			})
		})
		errorText(a.builtinAPIError)
		ui.Show(func() bool { return a.builtinAPIRunning.Get() }, func() {
			ui.Column().Style(
				s.Gap(4), s.Padding(10), s.Radius(8),
				s.Background(s.Hex("#F6F9FF")), s.BorderWidth(1), s.BorderColor(colBorder),
			).Children(func() {
				ui.Text(func() string {
					if base := a.builtinAPIBase.Get(); base != "" {
						return locales.BuiltinAddress(base)
					}
					return "—"
				}).Style(s.FontSize(12), s.TextColor(colText), s.FontWeight(s.Semibold))
				ui.Text(locales.BuiltinAuthHint()).Style(mutedStyle)
				ui.Text(locales.BuiltinEndpoints()).Style(mutedStyle)
			})
		})
		ui.Text(locales.BuiltinBindNote()).Style(mutedStyle)
	})
}

func (a *App) envSectionTitle(title string) {
	ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(3), s.Height(14), s.Radius(2), s.Background(colPrimary))
		ui.Text(title).Style(s.FontSize(14), s.FontWeight(s.Bold))
	})
}

func (a *App) envDialogRailItem(tab int, ic *ui.SVG, color s.Color, label string) {
	active := func() bool { return a.envDialogTab.Get() == tab }
	ui.Column().Style(
		s.Width(38), s.Height(38), s.Radius(9), s.Align(s.Center), s.Justify(s.Center),
		s.Cursor(s.CursorPointer),
		s.Dynamic(func() s.Attr {
			if active() {
				return s.Background(colPrimarySoft)
			}
			return s.Background(s.Transparent)
		}),
		s.Hover(s.Background(s.Hex("#EEF4FF"))),
	).Label(label).OnClick(func() { a.envDialogScrollToSection(tab) }).Children(func() {
		ui.Icon(ic).Style(s.FontSize(17), s.TextColor(color))
	})
}

// envDialogScrollToSection jumps within the single scrolling dialog page to
// the section's anchor, like a #fragment link in a web page.
func (a *App) envDialogScrollToSection(tab int) {
	if tab < 0 || tab >= len(a.envScrollSections) {
		return
	}
	a.envDialogTab.Set(tab)
	content := a.envScrollContent.LayoutBounds()
	section := a.envScrollSections[tab].LayoutBounds()
	if content.H <= 0 || section.H <= 0 {
		if tab == 0 {
			a.envDialogScroll.ScrollTo(0, 0)
		}
		return
	}
	target := section.Y - content.Y
	if target < 0 {
		target = 0
	}
	a.envDialogScroll.ScrollTo(0, target)
}

// envDialogScrollSpy highlights the rail item of the section currently under
// the top of the scrolling page.
func (a *App) envDialogScrollSpy() {
	ui.Watch(func() float32 { return a.envDialogScroll.Y() }, func(y, prev float32) {
		if y == prev {
			return
		}
		content := a.envScrollContent.LayoutBounds()
		if content.H <= 0 {
			return
		}
		active := 0
		for i := range a.envScrollSections {
			b := a.envScrollSections[i].LayoutBounds()
			if b.H <= 0 {
				continue
			}
			if y+24 >= b.Y-content.Y {
				active = i
			}
		}
		if a.envDialogScroll.MaxY() > 0 && y >= a.envDialogScroll.MaxY()-1 {
			active = len(a.envScrollSections) - 1
		}
		if a.envDialogTab.Peek() != active {
			a.envDialogTab.Set(active)
		}
	})
}

func (a *App) envDialogBasicTab() {
	a.envSectionTitle(locales.EnvTabBasic())
	ui.Column().Style(dialogCardStyle).Children(func() {
		ui.Row().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				field(locales.EnvNameLabel(), a.envName, locales.EnvNamePlaceholder(), false)
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				selectField(locales.EnvProxyLabel(), a.envProxy, a.ysProxyOpts, locales.EnvProxyEmptyHint(), a.proxyOptionLabel)
			})
		})
		ui.Show(func() bool { return a.modeIndex.Get() == 0 }, func() {
			ui.Row().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					selectField(locales.EnvGroupSelectLabel(), a.envGroup, a.groupOpts, locales.EnvGroupEmptyHint(), a.groupOptionLabel)
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					a.envAccountMultiSelectField()
				})
			})
		}, func() {
			selectField(locales.EnvGroupApiLabel(), a.envGroup, a.groupOpts, locales.EnvGroupApiHint(), a.groupOptionLabel)
			ui.Row().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					field(locales.EnvVersionLabel(), a.envVersion, locales.EnvVersionPlaceholder(), false)
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.EnvOsLabel()).Style(labelStyle)
					ui.Select(a.envOS, []string{"Windows 10", "Windows 11", "Android 13", "Android 14", "Android 15"}).
						Label(locales.EnvOsLabel()).Style(s.Width(s.Fill))
				})
			})
			field(locales.EnvDefaultTabsLabel(), a.envTabs, locales.EnvDefaultTabsPlaceholder(), false)
			ui.Text(locales.EnvBillingNote()).Style(s.Of(s.FontSize(12), s.TextColor(colWarning)))
		})
	})
}

func (a *App) envDialogFingerprintTab() {
	a.envSectionTitle(locales.EnvTabFingerprint())
	ui.Column().Style(dialogCardStyle).Children(func() {
		ui.Show(func() bool { return a.modeIndex.Get() == 0 }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(locales.EnvBrowserSystemTitle()).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colText))
			})
			ui.Row().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					envReadOnlyField(locales.EnvBrowserLabel(), locales.EnvBrowserFixed())
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					field(locales.EnvChromeVersionLabel(), a.envChromeVersion, locales.EnvChromeVersionPlaceholder(), false)
				})
			})
			ui.Row().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.EnvDeviceLabel()).Style(labelStyle)
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						envDeviceChip("PC", true, false)
						envDeviceChip("Android", false, true)
						envDeviceChip("iOS", false, true)
					})
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					envReadOnlyField(locales.EnvOsLabel(), hostOSLabel())
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					field(locales.EnvPlatformVersionLabel(), a.envPlatformVersion, locales.EnvPlatformVersionPlaceholder(), false)
				})
			})
			ui.Text(locales.EnvDeviceNote()).Style(mutedStyle)
			ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
				ui.Text(locales.EnvUserAgentLabel()).Style(labelStyle)
				ui.Row().Style(
					s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Padding(8, 10), s.Radius(8),
					s.BorderWidth(1), s.BorderColor(colBorder), s.Background(s.Hex("#F8FAFC")),
				).Children(func() {
					ui.Text(func() string {
						return envUserAgentPreview(a.envChromeVersion.Get())
					}).Style(s.Of(s.FontSize(12), s.TextColor(colText), s.Grow(1), s.MaxLines(2)))
					ui.Button(locales.EnvUAChange()).Style(linkBtnStyle).OnClick(func() {
						a.envChromeVersion.Set(randomChromeVersionExcept(a.envChromeVersion.Peek()))
					})
				})
			})
			ui.Text(locales.EnvUserAgentNote()).Style(mutedStyle)
			ui.Divider()
			field(locales.EnvFPSeedLabel(), a.envFPSeed, locales.EnvFPSeedPlaceholder(), false)
		}, func() {
			ui.Text(locales.EnvBillingNote()).Style(s.Of(s.FontSize(12), s.TextColor(colWarning)))
		})
	})
}

func (a *App) envDialogRegionTab() {
	a.envSectionTitle(locales.EnvTabRegion())
	ui.Column().Style(dialogCardStyle).Children(func() {
		ui.Show(func() bool { return a.modeIndex.Get() == 0 }, func() {
			ui.Row().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.EnvTimezoneLabel()).Style(labelStyle)
					ui.Select(a.envTimezone, envTimezoneOptions).Label(locales.EnvTimezoneLabel()).Style(s.Width(s.Fill))
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.EnvLangLabel()).Style(labelStyle)
					ui.Select(a.envLang, envLangOptions).Label(locales.EnvLangLabel()).Style(s.Width(s.Fill))
				})
			})
			ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
				ui.Text(locales.EnvTabsLabel()).Style(labelStyle)
				ui.TextArea(a.envTabs).Placeholder(locales.EnvTabsPlaceholder()).Lines(3, 6).Label(locales.EnvTabsLabel()).Style(s.Width(s.Fill))
			})
		}, func() {
			ui.Text(locales.EnvBillingNote()).Style(s.Of(s.FontSize(12), s.TextColor(colWarning)))
		})
	})
}

func (a *App) envDialogAdvancedTab() {
	a.envSectionTitle(locales.EnvTabAdvanced())
	ui.Column().Style(dialogCardStyle).Children(func() {
		ui.Show(func() bool { return a.modeIndex.Get() == 0 }, func() {
			field(locales.EnvExtraArgsLabel(), a.envExtraArgs, "--window-size=1280,800", false)
			ui.Text(locales.EnvWebRTCHint()).Style(mutedStyle)
			ui.Text(locales.EnvCliHint()).Style(mutedStyle)
		}, func() {
			ui.Text(locales.EnvBillingNote()).Style(s.Of(s.FontSize(12), s.TextColor(colWarning)))
		})
	})
}

// envAccountMultiSelectField is a multi-select dropdown over the tenant's
// platform accounts, styled like the other form fields in the env dialog.
func (a *App) envAccountMultiSelectField() {
	ui.Column().Style(s.Gap(4), s.Width(s.Fill), s.MinWidth(0)).Children(func() {
		ui.Text(locales.EnvAccountLabel()).Style(labelStyle)
		sel := ui.SelectBaseMultiple(a.envAccounts)
		sel.Trigger.Label(locales.EnvAccountLabel()).Style(
			s.Width(s.Fill), s.MinWidth(0), s.Padding(9, 10), s.Radius(8),
			s.BorderWidth(1), s.BorderColor(colBorder), s.Background(colWhite),
			s.Cursor(s.CursorPointer), s.Hover(s.BorderColor(colPrimary)),
		).Children(func() {
			ui.Text(func() string { return a.envAccountSelectionText() }).Style(
				s.Grow(1), s.MinWidth(0), s.FontSize(13), s.MaxLines(1),
				s.Dynamic(func() s.Attr {
					if len(a.envAccounts.Get()) == 0 {
						return s.TextColor(colMuted)
					}
					return s.TextColor(colText)
				}),
			)
			ui.Text("▾").Style(s.FontSize(11), s.TextColor(colMuted), s.NoShrink(true))
		})
		sel.Popup(func(panel ui.Element) {
			panel.Style(
				s.MinWidth(240), s.MaxWidth(360), s.Padding(4), s.Radius(8),
				s.Background(colWhite), s.BorderWidth(1), s.BorderColor(colBorder),
			)
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.Show(func() bool { return len(a.accounts.Get()) == 0 }, func() {
					ui.Text(locales.EnvAccountEmptyHint()).Style(s.Of(s.FontSize(12), s.TextColor(colMuted), s.Padding(6, 8)))
				})
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(240)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
						ui.For(a.accounts, func(ac apitypes.Account) int64 { return ac.ID }, func(ac apitypes.Account) {
							v := strconv.FormatInt(ac.ID, 10)
							label := accountBindingLabel(ac.AccountType, accountDisplayName(ac))
							item := sel.Item(v)
							item.Label(label).Style(
								s.Width(s.Fill), s.Padding(7, 8), s.Radius(6), s.Gap(6), s.Align(s.Center),
								s.Cursor(s.CursorPointer), s.Hover(s.Background(colHoverBg)),
							).Children(func() {
								ui.Text(func() string {
									if slices.Contains(a.envAccounts.Get(), v) {
										return "✓"
									}
									return ""
								}).Style(s.Width(12), s.FontSize(12), s.TextColor(colPrimary), s.NoShrink(true))
								ui.Text(label).Style(s.FontSize(13), s.TextColor(colText), s.MaxLines(1))
							})
						})
					})
				})
			})
		})
	})
}

// accountDetailRow renders a read-only label/value row in the account details
// dialog.
func accountDetailRow(label, value string) {
	if strings.TrimSpace(value) == "" {
		value = "-"
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Start)).Children(func() {
		ui.Text(label).Style(s.Of(s.Width(90), s.NoShrink(true), s.FontSize(12), s.TextColor(colMuted)))
		ui.Text(value).Style(s.Of(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(colText)))
	})
}

// accountFormField renders one labeled input row of the account dialog,
// matching the label-left / input-right layout.
func (a *App) accountFormField(label string, sig *ui.Signal[string], placeholder string, password bool) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.Of(s.Width(90), s.NoShrink(true), s.FontSize(13), s.TextColor(colText)))
		input := ui.TextInput(sig).Placeholder(placeholder)
		if password {
			input = input.Password(true)
		}
		input.Label(label).Style(s.Grow(1), s.MinWidth(0))
	})
}

func (a *App) dialogs(c *ui.Context) {
	ui.Dialog(a.showEnvDialog, func(panel ui.Element) {
		panel.Style(s.Width(780), s.MaxWidth(780), s.Height(680), s.Padding(0), s.BorderWidth(0), s.Background(colWhite))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(0)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(14, 20), s.Align(s.Center)).Children(func() {
				ui.Text(a.envDialogTitle).Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Spacer()
				ui.Button("×").Style(linkBtnStyle).OnClick(func() { a.showEnvDialog.Set(false) })
			})
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(colBorder))
			ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
				// Clickable left icon rail, like BitBrowser's create-window tabs.
				ui.Column().Style(
					s.Width(56), s.Height(s.Fill), s.Padding(10, 6), s.Gap(10), s.Align(s.Center),
					s.Background(s.Hex("#F8FAFF")), s.BorderWidth(0, 1, 0, 0), s.BorderColor(colBorder),
				).Children(func() {
					a.envDialogRailItem(0, icWindow, colPrimary, locales.EnvTabBasic())
					a.envDialogRailItem(1, icShield, s.Hex("#8B5CF6"), locales.EnvTabFingerprint())
					a.envDialogRailItem(2, icGlobe, s.Hex("#F59E0B"), locales.EnvTabRegion())
					a.envDialogRailItem(3, icGear, s.Hex("#10B981"), locales.EnvTabAdvanced())
				})

				ui.ScrollView().TrackScroll(a.envDialogScroll).Style(s.Grow(1), s.Height(s.Fill), s.MinHeight(0), s.Padding(14, 18), s.Align(s.Start), s.Justify(s.Start)).Children(func() {
					ui.Column().Ref(&a.envScrollContent).Style(s.Gap(14), s.Width(s.Fill), s.Align(s.Start), s.Justify(s.Start)).Children(func() {
						ui.Column().Ref(&a.envScrollSections[0]).Style(s.Width(s.Fill)).Children(func() { a.envDialogBasicTab() })
						ui.Column().Ref(&a.envScrollSections[1]).Style(s.Width(s.Fill)).Children(func() { a.envDialogFingerprintTab() })
						ui.Column().Ref(&a.envScrollSections[2]).Style(s.Width(s.Fill)).Children(func() { a.envDialogRegionTab() })
						ui.Column().Ref(&a.envScrollSections[3]).Style(s.Width(s.Fill)).Children(func() { a.envDialogAdvancedTab() })
						// Trailing room lets every anchor scroll its heading to the top.
						ui.Box().Style(s.Width(s.Fill), s.Height(420), s.NoShrink(true))
					})
				})
				a.envDialogScrollSpy()
			})
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(colBorder))
			ui.Column().Style(s.Width(s.Fill), s.Padding(12, 20), s.Gap(8)).Children(func() {
				errorText(a.envError)
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Show(func() bool { return a.modeIndex.Get() == 0 }, func() {
						ui.PrimaryButton(locales.EnvRandomFingerprint()).Style(primaryBtnStyle).OnClick(func() {
							a.randomizeEnvFingerprint()
						})
					})
					ui.Spacer()
					ui.Button(locales.CommonCancel()).Style(ghostBtnStyle).OnClick(func() { a.showEnvDialog.Set(false) })
					ui.PrimaryButton(func() string {
						if a.busy.Get() {
							if a.envEditing.Get() {
								return locales.EnvSaving()
							}
							return locales.EnvCreating()
						}
						if a.envEditing.Get() {
							return locales.EnvSaveChanges()
						}
						return locales.EnvSubmitCreate()
					}).Style(primaryBtnStyle).Disabled(func() bool { return a.busy.Get() }).OnClick(func() {
						a.createEnvironment(c)
					})
				})
			})
		})
	})
	ui.Dialog(a.showLaunchDialog, func(panel ui.Element) {
		panel.Style(s.Width(560))
		ui.Column().Style(s.Gap(14), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.Text(locales.LaunchDialogTitle()).Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Spacer()
				ui.Button("×").Style(linkBtnStyle).OnClick(func() { a.cancelLaunchDialog() })
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Text(locales.LaunchProxyForwardLabel()).Style(s.Of(s.Width(110), s.FontSize(13), s.TextColor(colText), s.NoShrink(true)))
				ui.SelectNamed(a.lProxyChoice, a.launchProxyOptions, a.launchProxyOptionName).
					Label(locales.LaunchProxyForwardLabel()).Style(s.Grow(1))
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Text(locales.LaunchDisableImages()).Style(s.Of(s.Width(110), s.FontSize(13), s.TextColor(colText), s.NoShrink(true)))
				ui.Switch(a.lDisableImages, "").Label(locales.LaunchDisableImages())
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Text(locales.LaunchStartURL()).Style(s.Of(s.Width(110), s.FontSize(13), s.TextColor(colText), s.NoShrink(true)))
				ui.TextInput(a.lStartURL).Placeholder(locales.LaunchStartURLPlaceholder()).
					Label(locales.LaunchStartURL()).Style(s.Grow(1))
			})
			errorText(a.launchError)
			ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Width(s.Fill)).Children(func() {
				ui.Button(locales.CommonCancel()).Style(ghostBtnStyle).OnClick(func() { a.cancelLaunchDialog() })
				ui.PrimaryButton(locales.CommonConfirm()).Style(primaryBtnStyle).OnClick(func() { a.saveLaunchDialog(c) })
			})
		})
	})
	ui.Dialog(a.showProxyDialog, func(panel ui.Element) {
		panel.Style(s.Width(580))
		ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.Text(a.proxyDialogTitle).Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Spacer()
				ui.Button("×").Style(linkBtnStyle).OnClick(func() { a.showProxyDialog.Set(false) })
			})
			ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
				ui.Text(locales.ProxyLinkLabel()).Style(labelStyle)
				ui.TextInput(a.pLink).Placeholder(locales.ProxyLinkPlaceholder()).Label(locales.ProxyLinkLabel()).OnChange(func() {
					a.applyProxyLink()
				}).Style(s.Width(s.Fill))
			})
			field(locales.ProxyNameLabel(), a.pName, locales.ProxyNamePlaceholder(), false)
			ui.Row().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.ProxyTypeLabel()).Style(labelStyle)
					ui.SelectNamed(a.pType, []string{"http", "socks5"}, func(v string) string {
						if v == "socks5" {
							return "Socks5"
						}
						return "HTTP"
					}).Label(locales.ProxyTypeLabel()).Style(s.Width(s.Fill))
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(120)).Children(func() {
					ui.Text(locales.ProxyModeLabel()).Style(labelStyle)
					ui.Text(locales.ProxyCustomInfo()).Style(s.Of(s.FontSize(13), s.TextColor(colMuted), s.PaddingTop(6)))
				})
			})
			ui.Row().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					field(locales.ProxyHostLabel(), a.pHost, locales.ProxyHostPlaceholder(), false)
				})
				ui.Column().Style(s.Width(140)).Children(func() {
					field(locales.ProxyPortLabel(), a.pPort, "8080", false)
				})
			})
			ui.Row().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					field(locales.ProxyUserLabel(), a.pUser, locales.ProxyUserPlaceholder(), false)
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					field(locales.ProxyPassLabel(), a.pPass, locales.ProxyPassPlaceholder(), true)
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Button(locales.ProxyTestButton()).Style(softBtnStyle).OnClick(func() { a.testProxyDraft(c) })
				ui.Show(func() bool { return a.proxyTestResult.Get() != "" }, func() {
					ui.Text(a.proxyTestResult).Style(s.Of(s.FontSize(12), s.TextColor(colPrimary), s.MaxLines(2)))
				})
			})
			field(locales.ProxyRemarkLabel(), a.pRemark, locales.ProxyRemarkPlaceholder(), false)
			ui.Checkbox(a.pCheckDup, locales.ProxyCheckDup()).Style(s.FontSize(12))
			errorText(a.proxyError)
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).Style(ghostBtnStyle).OnClick(func() { a.showProxyDialog.Set(false) })
				ui.PrimaryButton(locales.CommonConfirm()).Style(primaryBtnStyle).OnClick(func() { a.saveProxy(c) })
			})
		})
	})

	ui.Dialog(a.showGroupDialog, func(panel ui.Element) {
		panel.Style(s.Width(520))
		ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.Text(a.groupDialogTitle).Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Spacer()
				ui.Button("×").Style(linkBtnStyle).OnClick(func() { a.showGroupDialog.Set(false) })
			})
			field(locales.GroupNameLabel(), a.gName, locales.GroupNamePlaceholder(), false)
			ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
				field(locales.GroupSortLabel(), a.gSort, "0", false)
				ui.Text(locales.GroupSortHint()).Style(mutedStyle)
			})
			ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
				ui.Text(locales.GroupOwnerLabel()).Style(labelStyle)
				ui.Row().Style(
					s.Width(s.Fill), s.Padding(8, 10), s.Radius(8),
					s.Background(colHeaderBg), s.BorderWidth(1), s.BorderColor(colBorder),
					s.Align(s.Center), s.Gap(8),
				).Children(func() {
					ui.Icon(icUsers).Style(s.FontSize(14), s.TextColor(colMuted))
					ui.Text(func() string {
						if v := a.gOwner.Get(); v != "" {
							return v
						}
						return "-"
					}).Style(s.Of(s.FontSize(13), s.TextColor(colText), s.MaxLines(1)))
				})
			})
			ui.Row().Style(
				s.Width(s.Fill), s.Padding(9, 12), s.Radius(8), s.Gap(8), s.Align(s.Center),
				s.Background(s.Hex("#EEF4FF")), s.BorderWidth(1), s.BorderColor(s.Hex("#D6E4FF")),
			).Children(func() {
				ui.Text("ⓘ").Style(s.FontSize(13), s.TextColor(colPrimary))
				ui.Text(locales.GroupOwnerHint()).Style(s.Of(s.FontSize(12), s.TextColor(colPrimary), s.MaxLines(2)))
			})
			errorText(a.groupError)
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).Style(ghostBtnStyle).OnClick(func() { a.showGroupDialog.Set(false) })
				ui.PrimaryButton(locales.CommonConfirm()).Disabled(func() bool { return a.busy.Get() }).Style(primaryBtnStyle).OnClick(func() { a.saveGroup(c) })
			})
		})
	})

	ui.Dialog(a.showAccountDialog, func(panel ui.Element) {
		panel.Style(s.Width(660), s.MaxWidth(660), s.Height(650), s.Padding(0), s.BorderWidth(0), s.Background(colWhite))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(0)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(14, 20), s.Align(s.Center)).Children(func() {
				ui.Text(a.accountDialogTitle).Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Spacer()
				ui.Button("×").Style(linkBtnStyle).OnClick(func() { a.showAccountDialog.Set(false) })
			})
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(colBorder))
			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(14, 20), s.Align(s.Start)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(13), s.Align(s.Start)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
						ui.Text(locales.AccountTypeLabel()).Style(s.Of(s.Width(90), s.NoShrink(true), s.FontSize(13), s.TextColor(colText)))
						ui.SelectNamed(a.acType, a.accountTypeOptionValues(), a.accountTypeOptionLabel).
							Label(locales.AccountTypeLabel()).Style(s.Grow(1), s.MinWidth(0))
					})
					a.accountFormField(locales.AccountUsernameLabel(), a.acUsername, locales.AccountUsernamePlaceholder(), false)
					a.accountFormField(locales.AccountPasswordLabel(), a.acPassword, locales.AccountPasswordPlaceholder(), true)
					a.accountFormField(locales.AccountEmailLabel(), a.acEmail, locales.AccountEmailPlaceholder(), false)
					a.accountFormField(locales.AccountPhoneLabel(), a.acPhone, locales.AccountPhonePlaceholder(), false)
					a.accountFormField(locales.AccountPlatformUIDLabel(), a.acPlatformUID, locales.AccountPlatformUIDPlaceholder(), false)
					a.accountFormField(locales.AccountHomepageLabel(), a.acHomepage, locales.AccountHomepagePlaceholder(), false)
					a.accountFormField(locales.AccountTwoFALabel(), a.acTwoFA, locales.AccountTwoFAPlaceholder(), false)
					a.accountFormField(locales.AccountRecoveryEmailLabel(), a.acRecoveryEmail, locales.AccountRecoveryEmailPlaceholder(), false)
					ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Start)).Children(func() {
						ui.Text(locales.AccountRemarkLabel()).Style(s.Of(s.Width(90), s.NoShrink(true), s.FontSize(13), s.TextColor(colText), s.PaddingTop(7)))
						ui.TextArea(a.acRemark).Placeholder(locales.AccountRemarkPlaceholder()).Lines(3, 5).
							Label(locales.AccountRemarkLabel()).Style(s.Grow(1), s.MinWidth(0))
					})
				})
			})
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(colBorder))
			ui.Column().Style(s.Width(s.Fill), s.Padding(12, 20), s.Gap(8)).Children(func() {
				errorText(a.accountError)
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Justify(s.End)).Children(func() {
					ui.Button(locales.CommonCancel()).Style(ghostBtnStyle).OnClick(func() { a.showAccountDialog.Set(false) })
					ui.PrimaryButton(locales.CommonConfirm()).Style(primaryBtnStyle).Disabled(func() bool { return a.busy.Get() }).OnClick(func() {
						a.saveAccount(c)
					})
				})
			})
		})
	})

	ui.Dialog(a.showEnvDetail, func(panel ui.Element) {
		panel.Style(s.Width(640), s.MaxWidth(640), s.Height(620), s.Padding(0), s.BorderWidth(0), s.Background(colWhite))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(0)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(14, 20), s.Align(s.Center)).Children(func() {
				ui.Text(locales.EnvDetailTitle()).Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Spacer()
				ui.Button("×").Style(linkBtnStyle).OnClick(func() { a.showEnvDetail.Set(false) })
			})
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(colBorder))
			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(14, 20)).Children(func() {
				r := a.envDetailRow.Peek()
				if r == nil {
					return
				}
				detailAccounts := make([]apitypes.Account, 0, len(r.AccountIDs))
				for _, id := range r.AccountIDs {
					if ac, ok := a.accountByID(id); ok {
						detailAccounts = append(detailAccounts, ac)
					}
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
					ui.Text(locales.EnvDetailWindowSection()).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(colText))
					ui.Column().Style(dialogCardStyle, s.Gap(8)).Children(func() {
						accountDetailRow(locales.EnvNameLabel(), r.ProfileName)
						accountDetailRow(locales.ColStatus(), func() string {
							if r.Status == 1 {
								return locales.EnvRunning()
							}
							return locales.EnvStopped()
						}())
						accountDetailRow(locales.ColGroup(), func() string {
							if r.GroupName != "" {
								return r.GroupName
							}
							return locales.EnvUngrouped()
						}())
						accountDetailRow(locales.ColProxy(), r.ProxyName)
						accountDetailRow("Profile ID", r.ProfileID)
						accountDetailRow(locales.EnvDetailProfileDir(), r.ProfileDir)
						accountDetailRow(locales.EnvChromeVersionLabel(), r.BrowserVersion)
						accountDetailRow(locales.EnvPlatformVersionLabel(), r.PlatformVersion)
						accountDetailRow(locales.EnvOsLabel(), osLabel(r.OSName, r.OSVersion))
						accountDetailRow(locales.EnvFPSeedLabel(), r.FPSeed)
						accountDetailRow(locales.EnvTimezoneLabel(), r.Timezone)
						accountDetailRow(locales.EnvLangLabel(), r.Lang)
						accountDetailRow("Accept-Language", r.AcceptLang)
						accountDetailRow(locales.EnvTabsLabel(), r.Tabs)
						accountDetailRow(locales.EnvExtraArgsLabel(), r.ExtraArgs)
						accountDetailRow(locales.ColLastIP(), r.LastIP)
					})
					ui.Text(locales.EnvAccountLabel()).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(colText))
					ui.Show(func() bool { return len(detailAccounts) == 0 }, func() {
						ui.Text(locales.EnvDetailNoAccount()).Style(mutedStyle)
					})
					ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
						ui.For(detailAccounts, func(ac apitypes.Account) int64 { return ac.ID }, func(ac apitypes.Account) {
							ui.Column().Style(dialogCardStyle, s.Gap(8)).Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
									ui.Icon(icUsers).Style(s.FontSize(15), s.TextColor(colPrimary))
									ui.Text(accountBindingLabel(ac.AccountType, accountDisplayName(ac))).
										Style(s.Of(s.Grow(1), s.MinWidth(0), s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(colText), s.MaxLines(1)))
								})
								accountDetailRow(locales.AccountTypeLabel(), ac.AccountType)
								accountDetailRow(locales.AccountUsernameLabel(), ac.Username)
								accountDetailRow(locales.AccountPasswordLabel(), ac.Password)
								accountDetailRow(locales.AccountEmailLabel(), ac.Email)
								accountDetailRow(locales.AccountPhoneLabel(), ac.Phone)
								accountDetailRow(locales.AccountPlatformUIDLabel(), ac.PlatformUID)
								accountDetailRow(locales.AccountHomepageLabel(), ac.HomepageURL)
								accountDetailRow(locales.AccountTwoFALabel(), ac.TwoFASecret)
								accountDetailRow(locales.AccountRecoveryEmailLabel(), ac.RecoveryEmail)
								accountDetailRow(locales.AccountRemarkLabel(), ac.Remark)
							})
						})
					})
				})
			})
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(colBorder))
			ui.Row().Style(s.Width(s.Fill), s.Padding(12, 20), s.Gap(8), s.Align(s.Center), s.Justify(s.End)).Children(func() {
				r := a.envDetailRow.Peek()
				ui.Show(func() bool { return r != nil && (r.Mode == "cli" || a.modeIndex.Get() == 0) }, func() {
					ui.Button(locales.ActionEdit()).Style(ghostBtnStyle).OnClick(func() {
						if r == nil {
							return
						}
						a.showEnvDetail.Set(false)
						a.openEditEnvDialog(c, *r)
					})
				})
				ui.Button(locales.CommonClose()).Style(ghostBtnStyle).OnClick(func() { a.showEnvDetail.Set(false) })
			})
		})
	})

	ui.Dialog(a.showDeleteDialog, func(panel ui.Element) {
		panel.Style(s.Width(420))
		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.Text(locales.DeleteTitle()).Style(s.FontSize(16), s.FontWeight(s.Bold))
			ui.Text(func() string {
				switch a.deleteTarget.kind {
				case "env":
					if a.deleteTarget.env.Mode == "cli" || a.modeIndex.Get() == 0 {
						return locales.DeleteEnvCli(a.deleteTarget.env.ProfileName)
					}
					return locales.DeleteEnvApi(a.deleteTarget.env.ProfileName)
				case "env-batch":
					if a.modeIndex.Get() == 0 {
						return locales.DeleteEnvBatchCli(len(a.deleteTarget.envs))
					}
					return locales.DeleteEnvBatchApi(len(a.deleteTarget.envs))
				case "proxy":
					return locales.DeleteProxy(a.deleteTarget.proxy.Name)
				case "account":
					return locales.DeleteAccount(accountDisplayName(a.deleteTarget.account))
				case "group":
					if n := a.deleteTarget.group.WindowCount; n > 0 {
						return locales.DeleteGroupWithWindows(a.deleteTarget.group.Name, n)
					}
					return locales.DeleteGroup(a.deleteTarget.group.Name)
				}
				return ""
			})
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).Style(ghostBtnStyle).OnClick(func() { a.showDeleteDialog.Set(false) })
				ui.PrimaryButton(locales.DeleteConfirm()).Style(primaryBtnStyle).OnClick(func() { a.confirmDelete(c) })
			})
		})
	})
}
