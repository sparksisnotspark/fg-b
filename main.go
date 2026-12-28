package main

import (
	_ "embed"
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"fg-b/internal/app"
	"fg-b/locales"
)

// appIconPNG is the desktop app icon, also rendered into the Windows
// executable and installers by `go tool mygo build`.
//
//go:embed resources/icon.png
var appIconPNG []byte

func main() {
	app.SetBrandIcon(appIconPNG)
	a := app.NewApp()
	a.EnableBuiltinAPIDefaultOn()
	if err := a.InitLocalBackend(); err != nil {
		log.Fatalf("open local data: %v", err)
	}
	defer func() {
		a.StopBuiltinAPIServer()
		a.StopAllProcesses()
		a.CloseLocalBackend()
	}()
	mygo.App.WhenReady(func() {
		a.InitLocale(mygo.App.SetLocale, mygo.App.ChosenLocale())
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:    locales.AppTitle(),
			Width:    1120,
			Height:   780,
			MinWidth: 900, MinHeight: 600,
			TitleBarStyle: mygo.TitleBarHidden,
			Content:       ui.View(a.View),
		})
		if err := win.SetIcon(appIconPNG); err != nil {
			log.Printf("set window icon: %v", err)
		}
		mygo.App.OnLocaleChanged(func(string) {
			win.SetTitle(locales.AppTitle())
			a.OnLocaleChanged()
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
