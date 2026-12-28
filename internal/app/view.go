package app

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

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
		a.mainView(c)
		a.dialogs(c)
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

	})
}

func (a *App) homeView(c *ui.Context) {
	ui.ScrollView().Style(s.Grow(1), s.Padding(18, 22), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Gap(14), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(locales.HomeWelcome()).Style(s.FontSize(18), s.FontWeight(s.Bold))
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
