package app

import (
	"fg-b/internal/apitypes"
	"fg-b/locales"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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
				ui.Text(locales.EnvTabsSecurityNote()).Style(mutedStyle)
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
			ui.Text(locales.EnvExtraArgsSecurityNote()).Style(mutedStyle)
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
