package app

import (
	"fg-b/internal/apitypes"
	"fg-b/locales"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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
