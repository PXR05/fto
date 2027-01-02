package desktopui

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	"strings"
	"sync"
	"time"

	"fto/internal/app"
	"fto/internal/config"
	"fto/internal/protocol"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/webp"
)

type App struct {
	backend Backend

	mu                 sync.Mutex
	win                *mygo.Window
	quickDropWin       *mygo.Window
	uiCtx              *ui.Context
	rootCtx            context.Context
	onNotify           func(title, body string)
	onRelaunch         func()
	onTrayChanged      func(app.StatusSnapshot, []app.PeerView)
	onQuickDropDismiss func()
	readClipboard      func() (string, error)
	seenInbox          map[string]struct{}
	inboxThumbs        map[string]*ui.Bitmap
	notifiedDone       map[string]struct{}
	activeOneOf    *OneOffHandle
	oneOffGen      uint64
	noticeTimer    *time.Timer
	saveTimer      *time.Timer
	applyingConfig bool

	tab         *ui.Signal[string]
	status      *ui.Signal[app.StatusSnapshot]
	backendMode *ui.Signal[string]
	noticeMsg   *ui.Signal[string]
	noticeKind  *ui.Signal[string]

	inbox        *ui.Signal[[]app.InboxItem]
	transfers    *ui.Signal[[]app.TransferProgressEvent]
	transferIDs  *ui.Signal[[]string]
	transferByID map[string]*ui.Signal[app.TransferProgressEvent]
	peers        *ui.Signal[[]app.PeerView]

	selectedPaths    *ui.Signal[[]string]
	dragHover        *ui.Signal[bool]
	targetPeer       *ui.Signal[string]
	compress         *ui.Signal[bool]
	sending          *ui.Signal[bool]
	oneOffActive     *ui.Signal[bool]
	oneOffCode       *ui.Signal[string]
	oneOffTicket     *ui.Signal[string]
	oneOffQR         *ui.Signal[*ui.Bitmap]
	oneOffTransferID *ui.Signal[string]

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
	cfgEnableBLE           *ui.Signal[bool]
	cfgEnableNATMap        *ui.Signal[bool]
	cfgEnableBirthdayPunch *ui.Signal[bool]
	cfgAutostart           *ui.Signal[bool]
	cfgUIAutostart         *ui.Signal[bool]

	updateState    *ui.Signal[string]
	updateLatest   *ui.Signal[string]
	updateProgress *ui.Signal[float64]
	updateMessage  *ui.Signal[string]

	onboardingOpen          *ui.Signal[bool]
	onboardingStep          *ui.Signal[int]
	onboardingSignalEnabled *ui.Signal[bool]
	onboardingSignalURL     *ui.Signal[string]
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
		inboxThumbs:            make(map[string]*ui.Bitmap),
		notifiedDone:           make(map[string]struct{}),
		tab:                    ui.NewSignal("send"),
		status:                 ui.NewSignal(app.StatusSnapshot{}),
		backendMode:            ui.NewSignal(mode),
		noticeMsg:              ui.NewSignal(""),
		noticeKind:             ui.NewSignal(""),
		inbox:                  ui.NewSignalFunc([]app.InboxItem(nil), inboxEqual),
		transfers:              ui.NewSignalFunc([]app.TransferProgressEvent(nil), nil),
		transferIDs:            ui.NewSignalFunc([]string(nil), stringsEqual),
		transferByID:           make(map[string]*ui.Signal[app.TransferProgressEvent]),
		peers:                  ui.NewSignalFunc([]app.PeerView(nil), peersEqual),
		selectedPaths:          ui.NewSignalFunc([]string(nil), stringsEqual),
		dragHover:              ui.NewSignal(false),
		targetPeer:             ui.NewSignal(""),
		compress:               ui.NewSignal(false),
		sending:                ui.NewSignal(false),
		oneOffActive:           ui.NewSignal(false),
		oneOffCode:             ui.NewSignal(""),
		oneOffTicket:           ui.NewSignal(""),
		oneOffQR:               ui.NewSignal[*ui.Bitmap](nil),
		oneOffTransferID:       ui.NewSignal(""),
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
		cfgEnableBLE:           ui.NewSignal(false),
		cfgEnableNATMap:        ui.NewSignal(true),
		cfgEnableBirthdayPunch: ui.NewSignal(true),
		cfgAutostart:           ui.NewSignal(false),
		cfgUIAutostart:         ui.NewSignal(false),
		updateState:            ui.NewSignal("idle"),
		updateLatest:           ui.NewSignal(""),
		updateProgress:         ui.NewSignal(0.0),
		updateMessage:          ui.NewSignal(""),
		onboardingOpen:          ui.NewSignal(false),
		onboardingStep:          ui.NewSignal(0),
		onboardingSignalEnabled: ui.NewSignal(true),
		onboardingSignalURL:     ui.NewSignal(config.DefaultSignalURL),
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
	a.prewarm()
	go a.runEventLoop(ctx)
	if !config.IsDev() {
		a.checkForUpdates(true)
	}
}

func (a *App) loadInitial(ctx context.Context) {
	if st, err := a.backend.Status(ctx); err == nil {
		a.post(func() {
			a.status.Set(st)
			a.notifyTrayChanged()
		})
	}
	if ps, err := a.backend.Peers(ctx); err == nil {
		a.setPeers(ps)
	}
	if items, err := a.backend.Inbox(ctx); err == nil {
		a.applyInbox(items, false)
	}
	if cfg, err := a.backend.LoadConfig(); err == nil {
		a.applyConfigToSignals(cfg)
		auto := a.backend.AutostartEnabled()
		uiAuto := a.backend.UIAutostartEnabled()
		a.post(func() {
			a.applyingConfig = true
			defer func() { a.applyingConfig = false }()
			a.cfgAutostart.Set(auto)
			a.cfgUIAutostart.Set(uiAuto)
		})
		if !cfg.OnboardingCompleted {
			a.openOnboarding(cfg)
		}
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
		a.applyingConfig = true
		defer func() { a.applyingConfig = false }()
		a.cfgDeviceName.Set(cfg.DeviceName)
		a.cfgOutputDir.Set(cfg.OutputDir)
		a.cfgPolicy.Set(cfg.Policy)
		a.cfgSignalURL.Set(cfg.SignalURL)
		a.cfgDiscoverable.Set(cfg.Discoverable)
		a.cfgEnableLAN.Set(cfg.EnableLAN)
		a.cfgEnableBLE.Set(cfg.EnableBLE)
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
			a.onTransferCompleted(tp)
		}
	case app.EventTrustRequest:
		if tr, ok := decodeEventPayload[app.TrustRequestEvent](ev.Data); ok {
			a.setNotice("info", "Trust request from "+tr.Name)
			a.mu.Lock()
			nf := a.onNotify
			a.mu.Unlock()
			if !notifyTransferComplete("Trust request from "+tr.Name, "Open Peers to accept or decline", "") && nf != nil {
				nf("Trust request from "+tr.Name, "Open Peers to accept or decline")
			}
		}
	case app.EventInboxUpdated:
		if payload, ok := decodeEventPayload[app.InboxUpdatedEvent](ev.Data); ok {
			a.applyInbox(payload.Items, true)
		}
	case app.EventPeersUpdated:
		if payload, ok := decodeEventPayload[app.PeersUpdatedEvent](ev.Data); ok {
			a.setPeers(payload.Peers)
		}
	case app.EventDaemonStatus:
		if st, ok := decodeEventPayload[app.StatusSnapshot](ev.Data); ok {
			a.post(func() {
				a.status.Set(st)
				a.notifyTrayChanged()
			})
		}
	case app.EventError:
		if payload, ok := decodeEventPayload[app.ErrorEvent](ev.Data); ok {
			a.setNotice("err", payload.Message)
		}
	}
}

func decodeThumbnailBitmap(b64, mimeType string) *ui.Bitmap {
	raw, _, err := protocol.ValidateThumbnail(b64, mimeType)
	if err != nil || len(raw) == 0 {
		return nil
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 512 || cfg.Height > 512 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	return ui.NewBitmap(img)
}

func (a *App) inboxThumb(id string) *ui.Bitmap {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.inboxThumbs == nil {
		return nil
	}
	return a.inboxThumbs[id]
}

func (a *App) applyInbox(items []app.InboxItem, notifyNew bool) {
	var fresh []app.InboxItem
	a.mu.Lock()
	nextSeen := make(map[string]struct{}, len(items))
	nextThumbs := make(map[string]*ui.Bitmap, len(items))
	for _, it := range items {
		nextSeen[it.ID] = struct{}{}
		if it.ThumbnailB64 != "" {
			if existing, ok := a.inboxThumbs[it.ID]; ok && existing != nil {
				nextThumbs[it.ID] = existing
			} else if bmp := decodeThumbnailBitmap(it.ThumbnailB64, it.ThumbnailMIME); bmp != nil {
				nextThumbs[it.ID] = bmp
			}
		}
		if notifyNew {
			if _, ok := a.seenInbox[it.ID]; !ok {
				fresh = append(fresh, it)
			}
		}
	}
	a.seenInbox = nextSeen
	a.inboxThumbs = nextThumbs
	notifyFn := a.onNotify
	a.mu.Unlock()

	a.post(func() {
		a.inbox.Set(items)
	})
	for _, it := range fresh {
		title := "Incoming from " + it.PeerName
		body := fmt.Sprintf("%s (%s)", it.Name, formatBytes(it.TotalSize))
		if !notifyIncomingOffer(title, body, it.ThumbnailB64, it.ThumbnailMIME) && notifyFn != nil {
			notifyFn(title, body)
		}
	}
}

func stringsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func peersEqual(a, b []app.PeerView) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID ||
			a[i].Name != b[i].Name ||
			a[i].Fingerprint != b[i].Fingerprint ||
			a[i].Source != b[i].Source ||
			a[i].Trusted != b[i].Trusted ||
			a[i].AutoAccept != b[i].AutoAccept ||
			a[i].TrustTier != b[i].TrustTier ||
			a[i].TrustState != b[i].TrustState ||
			a[i].Online != b[i].Online {
			return false
		}
	}
	return true
}

func inboxEqual(a, b []app.InboxItem) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID ||
			a[i].PeerName != b[i].PeerName ||
			a[i].Name != b[i].Name ||
			a[i].TotalSize != b[i].TotalSize ||
			a[i].ThumbnailB64 != b[i].ThumbnailB64 {
			return false
		}
	}
	return true
}

func normalizePeers(ps []app.PeerView) []app.PeerView {
	if len(ps) == 0 {
		return nil
	}
	out := make([]app.PeerView, len(ps))
	for i, p := range ps {
		p.LastSeen = time.Time{}
		p.Addrs = nil
		out[i] = p
	}
	return out
}

func (a *App) setPeers(ps []app.PeerView) {
	norm := normalizePeers(ps)
	a.post(func() {
		a.peers.Set(norm)
		if a.targetPeer.Peek() == "" && len(norm) > 0 {
			a.targetPeer.Set(norm[0].ID)
		}
		a.notifyTrayChanged()
	})
}

func (a *App) transferSignal(id string) *ui.Signal[app.TransferProgressEvent] {
	sig, ok := a.transferByID[id]
	if !ok {
		sig = ui.NewSignal(app.TransferProgressEvent{ID: id})
		a.transferByID[id] = sig
	}
	return sig
}

func (a *App) clearTransfers() {
	a.transfers.Set(nil)
	a.transferIDs.Set(nil)
	clear(a.transferByID)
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
			for _, dropped := range next[20:] {
				delete(a.transferByID, dropped.ID)
			}
			next = next[:20]
		}
		a.transferSignal(ev.ID).Set(ev)
		a.transfers.Set(next)
		ids := make([]string, len(next))
		for i, tr := range next {
			ids[i] = tr.ID
		}
		a.transferIDs.Set(ids)
		if ev.State == "transferring" || ev.State == "verifying" || ev.State == "completed" {
			if ev.Direction == "send" && a.sending.Peek() {
				a.sending.Set(false)
			}
			if ev.Direction == "receive" && a.receiving.Peek() {
				a.receiving.Set(false)
			}
		}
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
		if len(next) == len(cur) {
			return
		}
		a.selectedPaths.Set(next)
		if a.oneOffActive.Peek() {
			a.restartOneOffHost()
		}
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
		if len(next) == len(cur) {
			return
		}
		a.selectedPaths.Set(next)
		if a.oneOffActive.Peek() {
			if len(next) == 0 {
				a.cancelOneOffHost()
			} else {
				a.restartOneOffHost()
			}
		}
	})
}

func (a *App) clearPaths() {
	a.post(func() {
		a.selectedPaths.Set(nil)
		if a.oneOffActive.Peek() {
			a.cancelOneOffHost()
		}
	})
}

func (a *App) prewarm() {
	if a.backend == nil {
		return
	}
	go a.backend.Prewarm(a.ctx())
}

func (a *App) AddIncomingPaths(paths []string) {
	if len(paths) == 0 {
		return
	}
	a.addPaths(paths)
	a.post(func() {
		a.tab.Set("send")
	})
	a.prewarm()
}

func (a *App) onTransferCompleted(tp app.TransferProgressEvent) {
	if tp.Direction != "receive" || tp.State != "completed" {
		return
	}
	a.mu.Lock()
	if a.notifiedDone == nil {
		a.notifiedDone = make(map[string]struct{})
	}
	if _, seen := a.notifiedDone[tp.ID]; seen {
		a.mu.Unlock()
		return
	}
	a.notifiedDone[tp.ID] = struct{}{}
	nf := a.onNotify
	a.mu.Unlock()

	if tp.PayloadType == "text" && tp.PeerTrustTier == "self" && tp.TextContent != "" {
		mygo.Clipboard.WriteText(tp.TextContent)
		a.setNotice("ok", "Copied text from "+tp.PeerName)
	}

	title := "Received from " + tp.PeerName
	if tp.PeerName == "" {
		title = "Transfer received"
	}
	body := tp.FileName
	if body == "" {
		body = formatBytes(tp.BytesTransferred)
	}
	if !notifyTransferComplete(title, body, tp.SavedPath) && nf != nil {
		nf(title, body)
	}
}

func (a *App) openPath(target string) {
	go func() {
		if err := openLocalPath(target); err != nil {
			a.setNotice("err", err.Error())
		}
	}()
}

func (a *App) revealPath(target string) {
	go func() {
		if err := revealInFolder(target); err != nil {
			a.setNotice("err", err.Error())
		}
	}()
}

func (a *App) openURL(raw string) {
	go func() {
		if err := openSafeURL(raw); err != nil {
			a.setNotice("err", err.Error())
		}
	}()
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
				s.PaddingLeft(12),
				s.PaddingRight(12),
				s.PaddingBottom(12),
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
									s.FontSize(13),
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
		a.viewOnboarding()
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
