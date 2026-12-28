package main

import (
	"context"
	"log"
	"sync/atomic"

	desktopui "fto/desktop/ui"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func main() {
	desktopui.RegisterFonts()

	rootCtx, rootCancel := context.WithCancel(context.Background())
	defer rootCancel()

	backend, err := desktopui.ConnectOrStart(rootCtx, "")
	if err != nil {
		log.Fatalf("fto backend init: %v", err)
	}
	appUI := desktopui.NewApp(backend)

	var quitting atomic.Bool

	mygo.App.SetName("FTO")
	mygo.App.OnBeforeQuit(func(_ *mygo.QuitEvent) {
		quitting.Store(true)
		rootCancel()
		_ = backend.Close()
	})

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           "FTO",
			Width:           960,
			Height:          640,
			MinWidth:        820,
			MinHeight:       560,
			BackgroundColor: "#050507",
			TitleBarStyle:   mygo.TitleBarHidden,
			StateKey:        "fto-main",
			Content:         ui.View(appUI.View),
		})
		appUI.BindWindow(win)

		win.OnClose(func(e *mygo.CloseEvent) {
			if !quitting.Load() {
				e.PreventDefault()
				win.Hide()
			}
		})

		appUI.SetNotifyFunc(func(title, body string) {
			n := mygo.NewNotification(mygo.NotificationOptions{
				Title: title,
				Body:  body,
			})
			n.OnClick(func() {
				win.Show()
				win.Focus()
			})
			n.Show()
		})

		menu := mygo.NewMenu([]*mygo.MenuItem{
			{
				Label: "Open FTO",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					win.Show()
					win.Focus()
				},
			},
			mygo.Separator(),
			{
				Label: "Quit FTO",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					quitting.Store(true)
					mygo.App.Quit()
				},
			},
		})
		mygo.NewTray(mygo.TrayOptions{
			ID:      "fto-tray",
			Icon:    desktopui.BrandIconPNG(32),
			ToolTip: "FTO",
			Menu:    menu,
		})

		appUI.Start(rootCtx)
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
