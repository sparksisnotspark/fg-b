package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"fg-b/internal/browser"
	"fg-b/locales"
)

func (a *App) arrangeDialog(c *ui.Context) {
	ui.Dialog(a.showArrangeDialog, func(panel ui.Element) {
		panel.Style(s.Width(540))
		ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.Text(locales.ArrTitle()).Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Spacer()
				ui.Button("×").Style(linkBtnStyle).OnClick(func() { a.showArrangeDialog.Set(false) })
			})

			ui.SelectNamed(a.arrMode, arrModeOptions, a.arrModeLabel).
				Label(locales.ArrModeLabel()).Style(s.Width(s.Fill))

			ui.Show(func() bool { return a.arrMode.Get() != browser.WinLayoutAutoGrid }, func() {
				ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
					ui.Row().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
						arrHalfField(locales.ArrPosX(), a.arrX0, "20")
						arrHalfField(locales.ArrPosY(), a.arrY0, "20")
					})
					ui.Row().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
						arrHalfField(locales.ArrWidth(), a.arrW, "800")
						arrHalfField(locales.ArrHeight(), a.arrH, "600")
					})
				})
			})

			ui.Show(func() bool { return a.arrMode.Get() == browser.WinLayoutGrid }, func() {
				ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
					field(locales.ArrCols(), a.arrCols, "3", false)
					ui.Row().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
						arrHalfField(locales.ArrGapX(), a.arrGapX, "20")
						arrHalfField(locales.ArrGapY(), a.arrGapY, "20")
					})
				})
			})

			ui.Show(func() bool { return a.arrMode.Get() == browser.WinLayoutDiagonal }, func() {
				ui.Row().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
					arrHalfField(locales.ArrOffsetX(), a.arrOffsetX, "60")
					arrHalfField(locales.ArrOffsetY(), a.arrOffsetY, "50")
				})
			})

			ui.Text(locales.ArrHint()).Style(s.FontSize(12), s.TextColor(colMuted))
			errorText(a.arrError)

			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				ui.Button(locales.ArrMinimizeSelected()).Style(ghostBtnStyle).
					OnClick(func() { a.minimizeSelectedWindows(c) })
				ui.Spacer()
				ui.Button(locales.CommonCancel()).Style(ghostBtnStyle).
					OnClick(func() { a.showArrangeDialog.Set(false) })
				ui.PrimaryButton(locales.ArrStart()).Style(primaryBtnStyle).
					OnClick(func() { a.applyWindowLayout(c) })
			})
		})
	})
}

func arrHalfField(label string, sig *ui.Signal[string], placeholder string) {
	ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
		field(label, sig, placeholder, false)
	})
}
