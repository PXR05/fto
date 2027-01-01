package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	desktopui "fto/desktop/ui"
	"fto/internal/app"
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

func parseSendArgs(args []string) []string {
	var out []string
	collecting := false
	for _, a := range args {
		if a == "--send" {
			collecting = true
			continue
		}
		if strings.HasPrefix(a, "--send=") {
			v := strings.TrimPrefix(a, "--send=")
			if v != "" {
				out = append(out, v)
			}
			collecting = true
			continue
		}
		if collecting && !strings.HasPrefix(a, "-") && a != "" {
			out = append(out, a)
		}
	}
	return out
}

func parseStartHidden(args []string) bool {
	for _, a := range args {
		if a == "--tray" || a == "--hidden" {
			return true
		}
	}
	return false
}

func uiIPCFile(configDir string) string {
	return filepath.Join(configDir, "ui-ipc.json")
}

type uiIPCInfo struct {
	Addr string `json:"addr"`
}

func tryForwardToRunningInstance(configDir string, paths []string) bool {
	raw, err := os.ReadFile(uiIPCFile(configDir))
	if err != nil {
		return false
	}
	var info uiIPCInfo
	if err := json.Unmarshal(raw, &info); err != nil || info.Addr == "" {
		return false
	}
	endpoint := "/send"
	payload := map[string][]string{"paths": paths}
	if len(paths) == 0 {
		endpoint = "/focus"
		payload = map[string][]string{}
	}
	body, _ := json.Marshal(payload)
	cli := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := cli.Post("http://"+info.Addr+endpoint, "application/json", bytes.NewReader(body))
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300 && resp.Header.Get("X-FTO-UI") == "1"
}

func tryPingRunningInstance(configDir string) bool {
	raw, err := os.ReadFile(uiIPCFile(configDir))
	if err != nil {
		return false
	}
	var info uiIPCInfo
	if err := json.Unmarshal(raw, &info); err != nil || info.Addr == "" {
		return false
	}
	cli := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := cli.Get("http://" + info.Addr + "/ping")
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300 && resp.Header.Get("X-FTO-UI") == "1"
}

func startSingleInstanceServer(configDir string, onBatch func([]string), onFocus func()) func() {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return func() {}
	}
	_ = os.MkdirAll(configDir, 0o700)
	meta, _ := json.Marshal(uiIPCInfo{Addr: ln.Addr().String()})
	_ = os.WriteFile(uiIPCFile(configDir), meta, 0o600)

	var (
		mu      sync.Mutex
		pending []string
		timer   *time.Timer
	)
	flush := func() {
		mu.Lock()
		batch := pending
		pending = nil
		timer = nil
		mu.Unlock()
		if len(batch) > 0 {
			onBatch(batch)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/send", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("X-FTO-UI", "1")
		var payload struct {
			Paths []string `json:"paths"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if len(payload.Paths) == 0 {
			if onFocus != nil {
				onFocus()
			}
			w.WriteHeader(http.StatusAccepted)
			return
		}
		mu.Lock()
		pending = append(pending, payload.Paths...)
		if timer != nil {
			timer.Stop()
		}
		timer = time.AfterFunc(300*time.Millisecond, flush)
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	})
	mux.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("X-FTO-UI", "1")
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/focus", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("X-FTO-UI", "1")
		w.WriteHeader(http.StatusAccepted)
		if onFocus != nil {
			onFocus()
		}
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 3 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	var once sync.Once
	return func() {
		once.Do(func() {
			_ = srv.Close()
			_ = os.Remove(uiIPCFile(configDir))
		})
	}
}

func main() {
	updater.CleanupOldAll()
	desktopui.RegisterFonts()

	configDir, err := config.ConfigDir()
	if err != nil {
		log.Fatalf("fto config dir: %v", err)
	}

	initialSendPaths := parseSendArgs(os.Args[1:])
	startHidden := parseStartHidden(os.Args[1:])
	if len(initialSendPaths) == 0 && startHidden {
		if tryPingRunningInstance(configDir) {
			return
		}
	} else if tryForwardToRunningInstance(configDir, initialSendPaths) {
		return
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

	var (
		winMu   sync.Mutex
		mainWin *mygo.Window
	)
	showMainWindow := func() {
		winMu.Lock()
		w := mainWin
		winMu.Unlock()
		if w != nil {
			if w.IsMinimized() {
				w.Restore()
			}
			w.Show()
			w.Focus()
			mygo.App.Focus()
		}
	}
	stopIPC := startSingleInstanceServer(configDir, func(paths []string) {
		appUI.AddIncomingPaths(paths)
		showMainWindow()
	}, showMainWindow)

	mygo.App.OnActivate(func(_ bool) {
		showMainWindow()
	})
	mygo.App.OnOpenFiles(func(paths []string) {
		appUI.AddIncomingPaths(paths)
		showMainWindow()
	})
	mygo.App.OnOpenFile(func(path string) {
		appUI.AddIncomingPaths([]string{path})
		showMainWindow()
	})

	var quitting atomic.Bool
	appUI.SetRelaunchFunc(func() {
		stopIPC()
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
		stopIPC()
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
			Hidden:          startHidden && len(initialSendPaths) == 0,
			StateKey:        meta.stateKey,
			Content:         ui.View(appUI.View),
		})
		winMu.Lock()
		mainWin = win
		winMu.Unlock()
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
				showMainWindow()
			})
			n.Show()
		})

		quickDropWin := mygo.NewWindow(mygo.WindowOptions{
			Title:           meta.windowTitle + " Quick Drop",
			Width:           340,
			Height:          240,
			MinWidth:        300,
			MinHeight:       180,
			Frameless:       true,
			Panel:           true,
			Hidden:          true,
			BackgroundColor: "#050507",
			Content:         ui.View(appUI.ViewQuickDrop),
		})
		appUI.BindQuickDropWindow(quickDropWin)
		quickDropWin.OnClose(func(e *mygo.CloseEvent) {
			if !quitting.Load() {
				e.PreventDefault()
				quickDropWin.Hide()
			}
		})

		buildTrayMenu := func(st app.StatusSnapshot, ps []app.PeerView) *mygo.Menu {
			ranked := desktopui.RankTrayPeers(ps, 5)
			statusLabel := "Offline"
			if st.Running {
				statusLabel = fmt.Sprintf("Online · %d peers", st.OnlinePeers)
			}
			items := []*mygo.MenuItem{
				{
					Label:    statusLabel,
					Disabled: true,
				},
				{
					Label: "Quick Drop…",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						appUI.ToggleQuickDrop()
					},
				},
				mygo.Separator(),
			}
			for _, p := range ranked {
				peer := p
				items = append(items, &mygo.MenuItem{
					Label: peer.Name,
					Submenu: []*mygo.MenuItem{
						{
							Label: "Send clipboard to " + peer.Name,
							Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
								appUI.SendClipboardToPeerAsync(peer.ID)
							},
						},
						{
							Label: "Send files to " + peer.Name + "…",
							Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
								appUI.SendFilesDialogToPeer(peer.ID)
							},
						},
					},
				})
			}
			if len(ranked) > 0 {
				items = append(items, mygo.Separator())
			}
			items = append(items,
				&mygo.MenuItem{
					Label: meta.openLabel,
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						showMainWindow()
					},
				},
				mygo.Separator(),
				&mygo.MenuItem{
					Label: meta.quitLabel,
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						quitting.Store(true)
						mygo.App.Quit()
					},
				},
			)
			return mygo.NewMenu(items)
		}

		tray, trayErr := mygo.NewTray(mygo.TrayOptions{
			ID:      meta.trayID,
			Icon:    desktopui.BrandIconPNG(32),
			ToolTip: meta.windowTitle,
			Menu:    buildTrayMenu(app.StatusSnapshot{}, nil),
		})
		if trayErr != nil {
			log.Printf("tray init: %v", trayErr)
		} else {
			tray.OnClick(func() {
				appUI.ToggleQuickDrop()
			})
			tray.SetFileDropEnabled(true)
			tray.OnFileDrop(func(files []string) {
				appUI.AddIncomingPaths(files)
				showMainWindow()
			})
			appUI.SetOnTrayChanged(func(st app.StatusSnapshot, ps []app.PeerView) {
				tray.SetMenu(buildTrayMenu(st, ps))
			})
		}

		appUI.Start(rootCtx)
		if len(initialSendPaths) > 0 {
			appUI.AddIncomingPaths(initialSendPaths)
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
