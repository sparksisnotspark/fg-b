package app

import (
	"fg-b/internal/apitypes"
	"fg-b/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) dialogs(c *ui.Context) {
	a.arrangeDialog(c)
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
			ui.Text(locales.ProxyAuthRelayNote()).Style(mutedStyle)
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
