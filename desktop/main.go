package main

import (
	"context"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"

	desktopui "fto/desktop/ui"
	"fto/internal/config"
	"fto/internal/updater"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type desktopChannelMeta struct {
	appName     string
	windowTitle string
	stateKey    string
	trayID      string
	openLabel   string
	quitLabel   string
}

func channelMeta() desktopChannelMeta {
	if config.IsDev() {
		return desktopChannelMeta{
			appName:     "FTO Dev",
			windowTitle: "FTO (dev)",
			stateKey:    "fto-dev-main",
			trayID:      "fto-dev-tray",
			openLabel:   "Open FTO (dev)",
			quitLabel:   "Quit FTO (dev)",
		}
	}
	return desktopChannelMeta{
		appName:     "FTO",
		windowTitle: "FTO",
		stateKey:    "fto-main",
		trayID:      "fto-tray",
		openLabel:   "Open FTO",
		quitLabel:   "Quit FTO",
	}
}

func uiDataDir(configDir string) string {
	return filepath.Join(configDir, "ui")
}

func main() {
	updater.CleanupOldAll()
	desktopui.RegisterFonts()

	configDir, err := config.ConfigDir()
	if err != nil {
		log.Fatalf("fto config dir: %v", err)
	}
	meta := channelMeta()
	mygo.App.SetName(meta.appName)
	mygo.App.SetPath(mygo.PathUserData, uiDataDir(configDir))

	rootCtx, rootCancel := context.WithCancel(context.Background())
	defer rootCancel()

	backend, err := desktopui.ConnectOrStart(rootCtx, configDir)
	if err != nil {
		log.Fatalf("fto backend init: %v", err)
	}
	appUI := desktopui.NewApp(backend)

	var quitting atomic.Bool
	appUI.SetRelaunchFunc(func() {
		exe, err := os.Executable()
		if err == nil && exe != "" {
			cmd := exec.Command(exe)
			_ = cmd.Start()
		}
		quitting.Store(true)
		mygo.App.Quit()
	})

	mygo.App.OnBeforeQuit(func(_ *mygo.QuitEvent) {
		quitting.Store(true)
		rootCancel()
		_ = backend.Close()
	})

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           meta.windowTitle,
			Width:           960,
			Height:          640,
			MinWidth:        820,
			MinHeight:       560,
			BackgroundColor: "#050507",
			TitleBarStyle:   mygo.TitleBarHidden,
			StateKey:        meta.stateKey,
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
				Label: meta.openLabel,
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					win.Show()
					win.Focus()
				},
			},
			mygo.Separator(),
			{
				Label: meta.quitLabel,
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					quitting.Store(true)
					mygo.App.Quit()
				},
			},
		})
		mygo.NewTray(mygo.TrayOptions{
			ID:      meta.trayID,
			Icon:    desktopui.BrandIconPNG(32),
			ToolTip: meta.windowTitle,
			Menu:    menu,
		})

		appUI.Start(rootCtx)
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
