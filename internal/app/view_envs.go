package app

import (
	"fg-b/locales"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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
				ui.Button(locales.ArrButton()).Style(ghostBtnStyle).OnClick(func() { a.openArrangeDialog() })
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
