package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"fg-b/locales"
)

func main() {
	app := NewApp()
	app.builtinAPIDefaultOn = true
	localServer, err := startLocalAppServer(app)
	if err != nil {
		log.Fatalf("start local mode: %v", err)
	}
	defer func() {
		app.stopBuiltinAPIServer()
		app.stopAllProcesses()
		_ = localServer.Close()
	}()
	mygo.App.WhenReady(func() {
		app.localeSetter = mygo.App.SetLocale
		app.languageChoice.Set(mygo.App.ChosenLocale())
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:         locales.AppTitle(),
			Width:         1120,
			Height:        780,
			MinWidth:      900, MinHeight: 600,
			TitleBarStyle: mygo.TitleBarHidden,
			Content:       ui.View(app.view),
		})
		if err := win.SetIcon(appIconPNG); err != nil {
			log.Printf("set window icon: %v", err)
		}
		mygo.App.OnLocaleChanged(func(string) {
			win.SetTitle(locales.AppTitle())
			app.onLocaleChanged()
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
