package app

import (
	"fg-b/locales"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) settingsView(c *ui.Context) {
	ui.ScrollView().Style(s.Grow(1), s.Padding(18, 22), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Gap(14), s.Width(s.Fill)).Children(func() {
			a.languageSettingsCard()
			ui.Column().Style(panelCardStyle).Children(func() {
				ui.Text(locales.SettingsTitle()).Style(s.FontSize(16), s.FontWeight(s.Bold))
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
