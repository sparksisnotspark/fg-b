package app

import (
	"fg-b/locales"
	"net"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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
