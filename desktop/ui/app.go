package desktopui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"fto/internal/app"
	"fto/internal/config"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type App struct {
	backend Backend

	mu          sync.Mutex
	win         *mygo.Window
	uiCtx       *ui.Context
	rootCtx     context.Context
	onNotify    func(title, body string)
	seenInbox   map[string]struct{}
	activeOneOf *OneOffHandle
	noticeTimer *time.Timer

	tab         *ui.Signal[string]
	status      *ui.Signal[app.StatusSnapshot]
	backendMode *ui.Signal[string]
	noticeMsg   *ui.Signal[string]
	noticeKind  *ui.Signal[string]

	inbox     *ui.Signal[[]app.InboxItem]
	transfers *ui.Signal[[]app.TransferProgressEvent]
	peers     *ui.Signal[[]app.PeerView]

	selectedPaths *ui.Signal[[]string]
	dragHover     *ui.Signal[bool]
	targetPeer    *ui.Signal[string]
	compress      *ui.Signal[bool]
	sending       *ui.Signal[bool]
	oneOffActive  *ui.Signal[bool]
	oneOffCode    *ui.Signal[string]
	oneOffTicket  *ui.Signal[string]
	oneOffQR      *ui.Signal[*ui.Bitmap]

	receiveInput *ui.Signal[string]
	receiving    *ui.Signal[bool]

	pairTicket        *ui.Signal[string]
	pairQR            *ui.Signal[*ui.Bitmap]
	addPeerOpen       *ui.Signal[bool]
	addPeerTicket     *ui.Signal[string]
	addPeerName       *ui.Signal[string]
	addPeerAutoAccept *ui.Signal[bool]

	cfgDeviceName          *ui.Signal[string]
	cfgOutputDir           *ui.Signal[string]
	cfgPolicy              *ui.Signal[string]
	cfgSignalURL           *ui.Signal[string]
	cfgDiscoverable        *ui.Signal[bool]
	cfgEnableLAN           *ui.Signal[bool]
	cfgEnableNATMap        *ui.Signal[bool]
	cfgEnableBirthdayPunch *ui.Signal[bool]
}

func NewApp(backend Backend) *App {
	RegisterFonts()
	mode := "local"
	if backend != nil {
		mode = backend.Mode()
	}
	return &App{
		backend:                backend,
		seenInbox:              make(map[string]struct{}),
		tab:                    ui.NewSignal("send"),
		status:                 ui.NewSignal(app.StatusSnapshot{}),
		backendMode:            ui.NewSignal(mode),
		noticeMsg:              ui.NewSignal(""),
		noticeKind:             ui.NewSignal(""),
		inbox:                  ui.NewSignalFunc([]app.InboxItem(nil), nil),
		transfers:              ui.NewSignalFunc([]app.TransferProgressEvent(nil), nil),
		peers:                  ui.NewSignalFunc([]app.PeerView(nil), nil),
		selectedPaths:          ui.NewSignalFunc([]string(nil), nil),
		dragHover:              ui.NewSignal(false),
		targetPeer:             ui.NewSignal(""),
		compress:               ui.NewSignal(false),
		sending:                ui.NewSignal(false),
		oneOffActive:           ui.NewSignal(false),
		oneOffCode:             ui.NewSignal(""),
		oneOffTicket:           ui.NewSignal(""),
		oneOffQR:               ui.NewSignal[*ui.Bitmap](nil),
		receiveInput:           ui.NewSignal(""),
		receiving:              ui.NewSignal(false),
		pairTicket:             ui.NewSignal(""),
		pairQR:                 ui.NewSignal[*ui.Bitmap](nil),
		addPeerOpen:            ui.NewSignal(false),
		addPeerTicket:          ui.NewSignal(""),
		addPeerName:            ui.NewSignal(""),
		addPeerAutoAccept:      ui.NewSignal(false),
		cfgDeviceName:          ui.NewSignal(""),
		cfgOutputDir:           ui.NewSignal(""),
		cfgPolicy:              ui.NewSignal(config.PolicyAsk),
		cfgSignalURL:           ui.NewSignal(""),
		cfgDiscoverable:        ui.NewSignal(true),
		cfgEnableLAN:           ui.NewSignal(true),
		cfgEnableNATMap:        ui.NewSignal(true),
		cfgEnableBirthdayPunch: ui.NewSignal(true),
	}
}

func (a *App) BindWindow(win *mygo.Window) {
	a.mu.Lock()
	a.win = win
	a.mu.Unlock()
}

func (a *App) SetNotifyFunc(fn func(title, body string)) {
	a.mu.Lock()
	a.onNotify = fn
	a.mu.Unlock()
}

func (a *App) post(fn func()) {
	a.mu.Lock()
	ctx := a.uiCtx
	a.mu.Unlock()
	if ctx != nil {
		ctx.Post(fn)
		return
	}
	fn()
}

func (a *App) setNotice(kind, msg string) {
	a.mu.Lock()
	if a.noticeTimer != nil {
		a.noticeTimer.Stop()
	}
	a.noticeTimer = time.AfterFunc(3*time.Second, func() {
		a.post(func() {
			if a.noticeMsg.Peek() == msg {
				a.noticeMsg.Set("")
			}
		})
	})
	a.mu.Unlock()

	a.post(func() {
		a.noticeKind.Set(kind)
		a.noticeMsg.Set(msg)
	})
}

func (a *App) ctx() context.Context {
	a.mu.Lock()
	c := a.rootCtx
	a.mu.Unlock()
	if c != nil {
		return c
	}
	return context.Background()
}

func (a *App) Start(ctx context.Context) {
	a.mu.Lock()
	a.rootCtx = ctx
	a.mu.Unlock()
	if a.backend == nil {
		return
	}
	a.loadInitial(ctx)
	go a.runEventLoop(ctx)
}

func (a *App) loadInitial(ctx context.Context) {
	if st, err := a.backend.Status(ctx); err == nil {
		a.post(func() { a.status.Set(st) })
	}
	if ps, err := a.backend.Peers(ctx); err == nil {
		a.post(func() {
			a.peers.Set(ps)
			if a.targetPeer.Peek() == "" && len(ps) > 0 {
				a.targetPeer.Set(ps[0].Name)
			}
		})
	}
	if items, err := a.backend.Inbox(ctx); err == nil {
		a.applyInbox(items, false)
	}
	if cfg, err := a.backend.LoadConfig(); err == nil {
		a.applyConfigToSignals(cfg)
	}
	if ticket, err := a.backend.PairTicket(ctx); err == nil && ticket != "" {
		bmp, _ := renderQRBitmap(ticket, 240)
		a.post(func() {
			a.pairTicket.Set(ticket)
			a.pairQR.Set(bmp)
		})
	}
}

func (a *App) applyConfigToSignals(cfg config.DaemonConfig) {
	a.post(func() {
		a.cfgDeviceName.Set(cfg.DeviceName)
		a.cfgOutputDir.Set(cfg.OutputDir)
		a.cfgPolicy.Set(cfg.Policy)
		a.cfgSignalURL.Set(cfg.SignalURL)
		a.cfgDiscoverable.Set(cfg.Discoverable)
		a.cfgEnableLAN.Set(cfg.EnableLAN)
		a.cfgEnableNATMap.Set(cfg.EnableNATMap)
		a.cfgEnableBirthdayPunch.Set(cfg.EnableBirthdayPunch)
	})
}

func (a *App) runEventLoop(ctx context.Context) {
	ch, unsub, err := a.backend.Subscribe(ctx)
	if err != nil {
		return
	}
	defer unsub()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			a.handleEvent(ev)
		}
	}
}

func (a *App) handleEvent(ev app.Event) {
	switch ev.Type {
	case app.EventTransferProgress:
		if tp, ok := decodeEventPayload[app.TransferProgressEvent](ev.Data); ok {
			a.upsertTransfer(tp)
		}
	case app.EventInboxUpdated:
		if payload, ok := decodeEventPayload[app.InboxUpdatedEvent](ev.Data); ok {
			a.applyInbox(payload.Items, true)
		}
	case app.EventPeersUpdated:
		if payload, ok := decodeEventPayload[app.PeersUpdatedEvent](ev.Data); ok {
			a.post(func() {
				a.peers.Set(payload.Peers)
				if a.targetPeer.Peek() == "" && len(payload.Peers) > 0 {
					a.targetPeer.Set(payload.Peers[0].Name)
				}
			})
		}
	case app.EventDaemonStatus:
		if st, ok := decodeEventPayload[app.StatusSnapshot](ev.Data); ok {
			a.post(func() { a.status.Set(st) })
		}
	case app.EventError:
		if payload, ok := decodeEventPayload[app.ErrorEvent](ev.Data); ok {
			a.setNotice("err", payload.Message)
		}
	}
}

func (a *App) applyInbox(items []app.InboxItem, notifyNew bool) {
	var fresh []app.InboxItem
	a.mu.Lock()
	nextSeen := make(map[string]struct{}, len(items))
	for _, it := range items {
		nextSeen[it.ID] = struct{}{}
		if notifyNew {
			if _, ok := a.seenInbox[it.ID]; !ok {
				fresh = append(fresh, it)
			}
		}
	}
	a.seenInbox = nextSeen
	notifyFn := a.onNotify
	a.mu.Unlock()

	a.post(func() {
		a.inbox.Set(items)
	})
	if notifyFn != nil {
		for _, it := range fresh {
			notifyFn(
				"Incoming from "+it.PeerName,
				fmt.Sprintf("%s (%s)", it.Name, formatBytes(it.TotalSize)),
			)
		}
	}
}

func (a *App) upsertTransfer(ev app.TransferProgressEvent) {
	a.post(func() {
		cur := a.transfers.Peek()
		next := make([]app.TransferProgressEvent, len(cur))
		copy(next, cur)
		found := false
		for i := range next {
			if next[i].ID == ev.ID {
				next[i] = ev
				found = true
				break
			}
		}
		if !found {
			next = append([]app.TransferProgressEvent{ev}, next...)
		}
		if len(next) > 20 {
			next = next[:20]
		}
		a.transfers.Set(next)
	})
}

func (a *App) addPaths(paths []string) {
	if len(paths) == 0 {
		return
	}
	a.post(func() {
		cur := a.selectedPaths.Peek()
		seen := make(map[string]struct{}, len(cur)+len(paths))
		next := make([]string, 0, len(cur)+len(paths))
		for _, p := range cur {
			seen[p] = struct{}{}
			next = append(next, p)
		}
		for _, p := range paths {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if _, ok := seen[p]; !ok {
				seen[p] = struct{}{}
				next = append(next, p)
			}
		}
		a.selectedPaths.Set(next)
	})
}

func (a *App) removePath(target string) {
	a.post(func() {
		cur := a.selectedPaths.Peek()
		next := make([]string, 0, len(cur))
		for _, p := range cur {
			if p != target {
				next = append(next, p)
			}
		}
		a.selectedPaths.Set(next)
	})
}

func (a *App) copyText(text, label string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	mygo.Clipboard.WriteText(text)
	a.setNotice("ok", label+" copied")
}

func (a *App) respondInbox(id string, accept bool, destDir string) {
	if a.backend == nil {
		return
	}
	go func() {
		if err := a.backend.RespondInbox(a.ctx(), id, accept, destDir); err != nil {
			a.setNotice("err", err.Error())
			return
		}
		if items, err := a.backend.Inbox(a.ctx()); err == nil {
			a.applyInbox(items, false)
		}
		if accept {
			a.setNotice("ok", "Accepted")
		} else {
			a.setNotice("info", "Rejected")
		}
	}()
}

func (a *App) acceptInboxWithFolder(id string) {
	a.mu.Lock()
	win := a.win
	a.mu.Unlock()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    win,
			Title:     "Choose destination folder",
			Directory: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.respondInbox(id, true, paths[0])
	}()
}

func (a *App) View() {
	a.mu.Lock()
	a.uiCtx = ui.Current()
	a.mu.Unlock()

	bar := ui.Current().TitleBar()
	ui.Themed(ftoTheme()).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Box().Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Background(colorBg),
			s.Position(s.Relative),
		).Children(func() {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Height(s.Fill),
				s.PaddingLeft(16),
				s.PaddingRight(16),
				s.PaddingBottom(16),
				s.Gap(12),
				s.Position(s.Relative),
				s.Dynamic(func() s.Attr {
					b := bar.Get()
					top := float32(16)
					if b.Bottom > 0 && b.Bottom+4 > top {
						top = b.Bottom + 4
					}
					return s.PaddingTop(top)
				}),
			).Children(func() {
				a.viewRail()

				ui.Box().Style(
					s.Grow(1),
					s.Height(s.Fill),
				).Children(func() {
					ui.DynamicOn(a.tab.Get, func(active string) {
						switch active {
						case "receive":
							a.viewReceive()
						case "peers":
							a.viewPeers()
						case "settings":
							a.viewSettings()
						default:
							a.viewSend()
						}
					})
				})

				ui.Show(func() bool {
					return a.noticeMsg.Get() != "" || (len(a.inbox.Get()) > 0 && a.tab.Get() != "receive")
				}, func() {
					ui.Column().Style(
						s.Position(s.Absolute),
						s.Right(28),
						s.Bottom(28),
						s.ZIndex(50),
						s.Align(s.End),
						s.Gap(8),
					).Children(func() {
						ui.Show(func() bool {
							return len(a.inbox.Get()) > 0 && a.tab.Get() != "receive"
						}, func() {
							a.viewIncomingToast()
						})

						ui.Show(func() bool { return a.noticeMsg.Get() != "" }, func() {
							ui.Box().Style(
								s.Background(colorSurface2),
								s.BorderWidth(1),
								s.BorderColor(func() s.Color {
									switch a.noticeKind.Get() {
									case "err":
										return colorDanger
									case "ok":
										return colorGood
									default:
										return colorLineStrong
									}
								}),
								s.Radius(8),
								s.PaddingX(12),
								s.PaddingY(8),
								styleItemMotion,
							).Children(func() {
								ui.Text(a.noticeMsg.Get).Style(
									s.Font(fontMono),
									s.FontSize(12),
									s.NoWrap(true),
									s.TextColor(func() s.Color {
										switch a.noticeKind.Get() {
										case "err":
											return colorDanger
										case "ok":
											return colorGood
										default:
											return colorInk
										}
									}),
								)
							})
						})
					})
				})
			})

			ui.Box().DragWindow().Style(
				s.Position(s.Absolute),
				s.Top(0),
				s.ZIndex(40),
				s.Dynamic(func() s.Attr {
					b := bar.Get()
					h := float32(18)
					if b.Height > h {
						h = b.Height
					}
					return s.Of(s.Left(b.Left), s.Right(b.Right), s.Height(h))
				}),
			)
		})

		a.viewAddPeerDialog()
	})
}

func (a *App) viewIncomingToast() {
	items := a.inbox.Get()
	if len(items) == 0 {
		return
	}
	it := items[0]
	ui.Row().Style(
		s.Background(colorSurface2),
		s.BorderWidth(1),
		s.BorderColor(colorLineStrong),
		s.Radius(10),
		s.PaddingX(12),
		s.PaddingY(8),
		s.Align(s.Center),
		s.Gap(10),
		styleItemMotion,
	).Children(func() {
		ui.Box().Style(
			s.Width(6),
			s.Height(6),
			s.Radius(999),
			s.Background(colorAccent),
			s.NoShrink(true),
		)
		ui.Text(fmt.Sprintf("%s from %s", it.Name, it.PeerName)).Style(
			s.Font(fontDisplay),
			s.FontSize(12),
			s.FontWeight(s.Semibold),
			s.TextColor(colorInk),
			s.NoWrap(true),
		)
		ui.Text(formatBytes(it.TotalSize)).Style(styleMonoDim, s.NoWrap(true), s.NoShrink(true))
		if len(items) > 1 {
			ui.Text(fmt.Sprintf("+%d", len(items)-1)).Style(styleMonoDim, s.NoWrap(true), s.NoShrink(true))
		}
		ui.ButtonBase().OnClick(func() {
			a.respondInbox(it.ID, true, "")
		}).Style(stylePrimaryBtn, s.PaddingX(10), s.PaddingY(5), s.NoShrink(true)).Children(func() {
			ui.Icon(iconCheck).Style(s.Width(12), s.Height(12))
			ui.Text("Accept")
		})
		ui.ButtonBase().OnClick(func() {
			a.tab.Set("receive")
		}).Style(styleSecondaryBtn, s.PaddingX(10), s.PaddingY(5), s.NoShrink(true)).Children(func() {
			ui.Text("View")
		})
		ui.ButtonBase().OnClick(func() {
			a.respondInbox(it.ID, false, "")
		}).Style(styleGhostIconBtn, s.NoShrink(true)).Children(func() {
			ui.Icon(iconClose).Style(s.Width(13), s.Height(13))
		})
	})
}

func (a *App) viewRail() {
	ui.Column().Style(
		styleBentoTile,
		s.Width(64),
		s.Height(s.Fill),
		s.PaddingY(16),
		s.PaddingX(10),
		s.Align(s.Center),
		s.Gap(8),
		s.NoShrink(true),
	).Children(func() {
		ui.Box().
			Label("FTO").
			Tooltip("FTO").
			Style(s.Width(32), s.Height(32), s.Align(s.Center), s.Justify(s.Center)).
			Children(func() {
				ui.Image(brandMarkBitmap()).Style(s.Width(28), s.Height(28), s.Radius(6))
			})

		ui.Box().Style(s.Width(28), s.Height(1), s.Background(colorLine), s.MarginY(4))

		a.railItem("send", "Send", iconSend)
		a.railItem("receive", "Receive", iconReceive)
		a.railItem("peers", "Peers", iconPeers)

		ui.Spacer()

		ui.Box().
			Tooltip(func() string {
				st := a.status.Get()
				name := st.DeviceName
				if name == "" {
					name = "FTO"
				}
				if st.Running {
					return name + " · online"
				}
				return name + " · starting"
			}).
			Style(s.Width(32), s.Height(32), s.Align(s.Center), s.Justify(s.Center)).
			Children(func() {
				ui.Box().Style(
					s.Width(8),
					s.Height(8),
					s.Radius(999),
					s.Background(func() s.Color {
						if a.status.Get().Running {
							return colorGood
						}
						return colorWarn
					}),
					ui.Animate(trFast),
				)
			})

		a.railItem("settings", "Settings", iconSettings)
	})
}

func (a *App) railItem(id, label string, ic *ui.SVG) {
	ui.ButtonBase().
		Label(label).
		Tooltip(label).
		OnClick(func() {
			a.tab.Set(id)
		}).
		Style(
			s.Width(42),
			s.Height(42),
			s.Radius(10),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Position(s.Relative),
			s.Cursor(s.CursorPointer),
			s.BorderWidth(1),
			s.Background(func() s.Color {
				if a.tab.Get() == id {
					return colorAccentTint
				}
				return s.Transparent
			}),
			s.BorderColor(func() s.Color {
				if a.tab.Get() == id {
					return colorAccent
				}
				return s.Transparent
			}),
			s.TextColor(func() s.Color {
				if a.tab.Get() == id {
					return colorAccent
				}
				return colorMuted
			}),
			s.Hover(s.Background(colorSurface2), s.TextColor(colorInk)),
			s.Pressed(s.Scale(0.96)),
			ui.Animate(trFast),
		).
		Children(func() {
			ui.Icon(ic).Style(s.Width(18), s.Height(18))
			if id == "receive" {
				ui.Show(func() bool { return len(a.inbox.Get()) > 0 }, func() {
					ui.Box().Style(
						s.Position(s.Absolute),
						s.Top(6),
						s.Right(6),
						s.Width(6),
						s.Height(6),
						s.Radius(999),
						s.Background(colorAccent),
					)
				})
			}
		})
}

func (a *App) viewActivityTile(slot *ui.Transition, _ bool) {
	ui.Column().Style(styleBentoTile, s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(12), ui.Animate(slot)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text("Activity").Style(styleTileTitle)
			ui.Box().DragWindow().Style(s.Grow(1), s.Height(22))
			ui.ButtonBase().OnClick(func() {
				a.transfers.Set(nil)
			}).Style(styleGhostIconBtn).Children(func() {
				ui.Text("Clear").Style(styleMonoDim)
			})
		})

		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.For(a.transfers, func(tr app.TransferProgressEvent) string { return tr.ID }, func(tr app.TransferProgressEvent) {
					ui.Column().Style(styleTileInner, s.Width(s.Fill), s.Gap(6), styleItemMotion).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							if tr.State == "completed" {
								ui.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(colorGood), s.NoShrink(true))
							}
							name := tr.FileName
							if name == "" {
								name = tr.ID
							}
							ui.Text(name).Style(
								s.Font(fontDisplay),
								s.FontSize(13),
								s.FontWeight(s.Semibold),
								s.TextColor(colorInk),
								s.Grow(1),
								s.SingleLine(true),
							)
							if tr.PathType != "" {
								ui.Text(tr.PathType).Style(styleMonoGood, s.NoWrap(true), s.NoShrink(true))
							}
							if tr.State == "transferring" || tr.State == "connecting" || tr.State == "waiting_for_peer" || tr.State == "handshaking" {
								id := tr.ID
								ui.ButtonBase().OnClick(func() {
									if a.backend != nil {
										go func() {
											_ = a.backend.CancelTransfer(a.ctx(), id)
										}()
									}
								}).Style(styleGhostIconBtn, s.NoShrink(true)).Children(func() {
									ui.Icon(iconClose).Style(s.Width(13), s.Height(13))
								})
							}
						})

						if tr.State != "completed" {
							pct := 0.0
							if tr.TotalBytes > 0 {
								pct = float64(tr.BytesTransferred) / float64(tr.TotalBytes)
								if pct > 1 {
									pct = 1
								}
							} else if tr.State == "connecting" || tr.State == "handshaking" || tr.State == "waiting_for_peer" {
								pct = -1
							}
							ui.ProgressBar(pct).Style(
								s.Width(s.Fill),
								s.Height(4),
								s.Background(colorLine),
								s.TextColor(colorAccent),
							)
						}

						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
							if tr.State == "completed" {
								ui.Text(formatBytes(tr.BytesTransferred)).Style(styleMonoDim, s.NoWrap(true), s.NoShrink(true))
							} else {
								ui.Text(fmt.Sprintf("%s / %s", formatBytes(tr.BytesTransferred), formatBytes(tr.TotalBytes))).Style(styleMonoDim, s.NoWrap(true), s.NoShrink(true))
								if tr.SpeedBps > 0 {
									ui.Text(formatSpeed(tr.SpeedBps)).Style(styleMonoDim, s.NoWrap(true), s.NoShrink(true))
								}
							}
							ui.Spacer()
							if tr.SHA256 != "" {
								ui.Text(shortHash(tr.SHA256)).Style(styleMonoGood, s.NoWrap(true), s.NoShrink(true))
							} else if tr.Error != "" {
								ui.Text(tr.Error).Style(s.Font(fontDisplay), s.FontSize(11), s.TextColor(colorDanger), s.SingleLine(true))
							}
						})
					})
				})
			})
		})
	})
}

func (a *App) viewInboxTile(slot *ui.Transition) {
	ui.Column().Style(styleBentoTile, s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.BorderColor(colorLineStrong), s.Gap(12), ui.Animate(slot)).Children(func() {
		ui.Text("Incoming").Style(styleTileTitle)

		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.For(a.inbox, func(it app.InboxItem) string { return it.ID }, func(it app.InboxItem) {
					ui.Column().Style(styleTileInner, s.Width(s.Fill), s.Gap(8), styleItemMotion).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Text(fmt.Sprintf("%s from %s", it.Name, it.PeerName)).Style(s.Font(fontDisplay), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colorInk), s.Grow(1), s.SingleLine(true))
							ui.Text(formatBytes(it.TotalSize)).Style(styleMonoDim, s.NoWrap(true), s.NoShrink(true))
						})
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
							ui.ButtonBase().OnClick(func() {
								a.respondInbox(it.ID, true, "")
							}).Style(stylePrimaryBtn, s.Grow(1), s.PaddingX(10), s.PaddingY(6)).Children(func() {
								ui.Icon(iconCheck).Style(s.Width(13), s.Height(13))
								ui.Text("Accept")
							})
							ui.ButtonBase().OnClick(func() {
								a.acceptInboxWithFolder(it.ID)
							}).Style(styleSecondaryBtn, s.PaddingX(10), s.PaddingY(6)).Children(func() {
								ui.Icon(iconFolder).Style(s.Width(13), s.Height(13))
							})
							ui.ButtonBase().OnClick(func() {
								a.respondInbox(it.ID, false, "")
							}).Style(styleDangerBtn, s.PaddingX(10), s.PaddingY(6)).Children(func() {
								ui.Text("Reject")
							})
						})
					})
				})
			})
		})
	})
}
