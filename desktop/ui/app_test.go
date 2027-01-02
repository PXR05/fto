package desktopui

import (
	"context"
	"sync"
	"testing"
	"time"

	"fto/internal/app"
	"fto/internal/config"
	"fto/internal/transfer"

	"github.com/egoist/mygo/ui"
)

type fakeBackend struct {
	mu             sync.Mutex
	status         app.StatusSnapshot
	peers          []app.PeerView
	inbox          []app.InboxItem
	cfg            config.DaemonConfig
	events         chan app.Event
	savedCfg       *config.DaemonConfig
	respondedID    string
	respondedAllow bool
	hostedPaths    []string
	sentReq        *app.SendRequest
	sentTextReq    *app.SendTextRequest
	autostart        bool
	autostartCalls   []bool
	uiAutostart      bool
	uiAutostartCalls []bool
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{
		status: app.StatusSnapshot{
			Running:    true,
			DeviceName: "workstation",
			PeerID:     "peer-local-1",
			ShortID:    "peer-loc",
		},
		peers: []app.PeerView{
			{
				ID:          "peer-2",
				Name:        "pixel-9",
				Fingerprint: "abcdef1234567890abcdef1234567890",
				Source:      "lan",
				Trusted:     true,
				Online:      true,
			},
		},
		cfg: config.DaemonConfig{
			DeviceName:          "workstation",
			OutputDir:           "/tmp/fto-downloads",
			Policy:              config.PolicyAsk,
			SignalURL:           "https://signal.example.com",
			Discoverable:        true,
			EnableLAN:           true,
			EnableNATMap:        true,
			EnableBirthdayPunch: true,
			OnboardingCompleted: true,
		},
		events: make(chan app.Event, 16),
	}
}

func (f *fakeBackend) Mode() string { return "local" }

func (f *fakeBackend) Status(_ context.Context) (app.StatusSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status, nil
}

func (f *fakeBackend) Peers(_ context.Context) ([]app.PeerView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]app.PeerView, len(f.peers))
	copy(out, f.peers)
	return out, nil
}

func (f *fakeBackend) RefreshPeers(ctx context.Context) ([]app.PeerView, error) {
	return f.Peers(ctx)
}

func (f *fakeBackend) TrustPeer(_ context.Context, _ app.TrustRequest) error         { return nil }
func (f *fakeBackend) RemovePeer(_ context.Context, _ string) error                  { return nil }
func (f *fakeBackend) SetTrustTier(_ context.Context, _ string, _ string) error      { return nil }
func (f *fakeBackend) RespondTrustRequest(_ context.Context, _ string, _ bool) error { return nil }
func (f *fakeBackend) SendText(_ context.Context, req app.SendTextRequest) (*app.SendResult, error) {
	f.mu.Lock()
	cp := req
	f.sentTextReq = &cp
	f.mu.Unlock()
	return &app.SendResult{PeerName: req.To, BytesSent: int64(len(req.Text))}, nil
}
func (f *fakeBackend) Prewarm(_ context.Context) {}
func (f *fakeBackend) SetAutoAccept(_ context.Context, _ string, _ bool) error {
	return nil
}

func (f *fakeBackend) PairTicket(_ context.Context) (string, error) {
	return "ftp:eyJ2IjoxLCJuIjoiZGV2aWNlIn0", nil
}

func (f *fakeBackend) Inbox(_ context.Context) ([]app.InboxItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]app.InboxItem, len(f.inbox))
	copy(out, f.inbox)
	return out, nil
}

func (f *fakeBackend) RespondInbox(_ context.Context, id string, accept bool, _ string) error {
	f.mu.Lock()
	f.respondedID = id
	f.respondedAllow = accept
	f.inbox = nil
	f.mu.Unlock()
	return nil
}

func (f *fakeBackend) SendToPeer(_ context.Context, req app.SendRequest) (*app.SendResult, error) {
	f.mu.Lock()
	cp := req
	f.sentReq = &cp
	f.mu.Unlock()
	return &app.SendResult{
		TransferID: "tx-1",
		PeerName:   req.To,
		PathType:   "Direct LAN",
		BytesSent:  4096,
		SHA256:     "0123456789abcdef0123456789abcdef",
	}, nil
}

func (f *fakeBackend) HostOneOff(_ context.Context, paths []string, _ bool) (*OneOffHandle, error) {
	f.mu.Lock()
	f.hostedPaths = append([]string(nil), paths...)
	f.mu.Unlock()
	done := make(chan struct{})
	return &OneOffHandle{
		TransferID: "oneoff-1",
		Code:       "ABCD-2345",
		Ticket:     "fto:testticket123",
		WaitFn: func(ctx context.Context) (*transfer.Result, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-done:
				return nil, context.Canceled
			}
		},
		CloseFn: func() error {
			select {
			case <-done:
			default:
				close(done)
			}
			return nil
		},
	}, nil
}

func (f *fakeBackend) HostWebShare(ctx context.Context, paths []string) (*OneOffHandle, error) {
	return f.HostOneOff(ctx, paths, false)
}

func (f *fakeBackend) JoinOneOff(_ context.Context, _ string, _ func(app.TransferProgressEvent)) (*app.ReceiveResult, error) {
	return &app.ReceiveResult{
		TransferID:       "rx-1",
		Name:             "photo.png",
		BytesTransferred: 2048,
		SHA256:           "fedcba9876543210fedcba9876543210",
		SavedPath:        "/tmp/fto-downloads/photo.png",
		PathType:         "Direct LAN",
	}, nil
}

func (f *fakeBackend) CancelTransfer(_ context.Context, _ string) error { return nil }

func (f *fakeBackend) Subscribe(_ context.Context) (<-chan app.Event, func(), error) {
	return f.events, func() {}, nil
}

func (f *fakeBackend) LoadConfig() (config.DaemonConfig, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cfg, nil
}

func (f *fakeBackend) SaveConfig(cfg config.DaemonConfig) error {
	f.mu.Lock()
	cp := cfg
	f.savedCfg = &cp
	f.cfg = cfg
	f.mu.Unlock()
	return nil
}

func (f *fakeBackend) AutostartEnabled() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.autostart
}

func (f *fakeBackend) SetAutostart(enabled bool) error {
	f.mu.Lock()
	f.autostart = enabled
	f.autostartCalls = append(f.autostartCalls, enabled)
	f.mu.Unlock()
	return nil
}

func (f *fakeBackend) UIAutostartEnabled() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.uiAutostart
}

func (f *fakeBackend) SetUIAutostart(enabled bool) error {
	f.mu.Lock()
	f.uiAutostart = enabled
	f.uiAutostartCalls = append(f.uiAutostartCalls, enabled)
	f.mu.Unlock()
	return nil
}
func (f *fakeBackend) RestartDaemon(_ context.Context) error { return nil }

func (f *fakeBackend) Close() error { return nil }

func TestDesktopNavigationAndViews(t *testing.T) {
	fb := newFakeBackend()
	a := NewApp(fb)
	tt := ui.NewTester(a.View, 980, 680)
	defer tt.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.Start(ctx)
	tt.Frame()

	if _, ok := tt.Find("FTO"); !ok {
		t.Fatalf("expected FTO brand mark in rail, got %v", tt.Texts())
	}
	if !tt.HasText("Drop files here") {
		t.Fatalf("expected Send view by default, got %v", tt.Texts())
	}

	if err := tt.Click("Receive"); err != nil {
		t.Fatalf("click Receive: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Paste") {
		t.Fatalf("expected Receive view, got %v", tt.Texts())
	}

	if err := tt.Click("Peers"); err != nil {
		t.Fatalf("click Peers: %v", err)
	}
	tt.Frame()
	if !tt.HasText("pixel-9") {
		t.Fatalf("expected peer pixel-9 in Peers view, got %v", tt.Texts())
	}

	if err := tt.Click("Settings"); err != nil {
		t.Fatalf("click Settings: %v", err)
	}
	tt.Frame()
	if !tt.HasText("General") {
		t.Fatalf("expected Settings view, got %v", tt.Texts())
	}
	if tt.HasText("Save") {
		t.Fatalf("did not expect Save button in Settings view, got %v", tt.Texts())
	}
	if err := tt.Click("Trusted"); err != nil {
		t.Fatalf("click Trusted policy: %v", err)
	}
	tt.Frame()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		fb.mu.Lock()
		saved := fb.savedCfg != nil
		fb.mu.Unlock()
		if saved {
			break
		}
		time.Sleep(15 * time.Millisecond)
		tt.Frame()
	}
	fb.mu.Lock()
	if fb.savedCfg == nil || fb.savedCfg.DeviceName != "workstation" || fb.savedCfg.Policy != config.PolicyTrusted {
		got := fb.savedCfg
		fb.mu.Unlock()
		t.Fatalf("expected autosave to persist workstation + trusted policy, got %+v", got)
	}
	fb.mu.Unlock()
}

func TestDesktopFileDropAndOneOff(t *testing.T) {
	fb := newFakeBackend()
	a := NewApp(fb)
	tt := ui.NewTester(a.View, 980, 680)
	defer tt.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.Start(ctx)
	tt.Frame()

	rect, ok := tt.Find("Drop files here")
	if !ok {
		t.Fatalf("drop zone not found")
	}
	center := ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2}
	if !tt.DropFiles(center, "/tmp/demo-report.pdf") {
		t.Fatalf("expected drop zone to accept file drop")
	}
	tt.Frame()
	if !tt.HasText("demo-report.pdf") {
		t.Fatalf("expected dropped file in queue, got %v", tt.Texts())
	}

	if err := tt.Click("Create transfer code"); err != nil {
		t.Fatalf("click Generate Code: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if tt.HasText("ABCD-2345") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !tt.HasText("ABCD-2345") {
		t.Fatalf("expected one-off code ABCD-2345, got %v", tt.Texts())
	}
	a.cancelOneOffHost()
}

func TestDesktopInboxBannerAccept(t *testing.T) {
	fb := newFakeBackend()
	a := NewApp(fb)
	tt := ui.NewTester(a.View, 980, 680)
	defer tt.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.Start(ctx)
	tt.Frame()

	fb.events <- app.Event{
		Type: app.EventInboxUpdated,
		Data: app.InboxUpdatedEvent{
			Items: []app.InboxItem{
				{
					ID:        "in-1",
					PeerName:  "pixel-9",
					Name:      "archive.tar.zst",
					TotalSize: 1024 * 1024,
				},
			},
		},
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if tt.HasText("archive.tar.zst from pixel-9") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !tt.HasText("archive.tar.zst from pixel-9") {
		t.Fatalf("expected inbox banner, got %v", tt.Texts())
	}

	if err := tt.Click("Accept"); err != nil {
		t.Fatalf("click Accept: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		fb.mu.Lock()
		got := fb.respondedID
		allow := fb.respondedAllow
		fb.mu.Unlock()
		if got == "in-1" && allow {
			return
		}
		time.Sleep(15 * time.Millisecond)
		tt.Frame()
	}
	t.Fatalf("expected RespondInbox(in-1, true)")
}

func TestDesktopPeersInlineQRAndNoUntrackedReads(t *testing.T) {
	fb := newFakeBackend()
	a := NewApp(fb)
	tt := ui.NewTester(a.View, 980, 680)
	defer tt.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.Start(ctx)
	tt.Frame()

	if err := tt.Click("Peers"); err != nil {
		t.Fatalf("click Peers: %v", err)
	}
	tt.Frame()
	if tt.HasText("This device") {
		t.Fatalf("expected This device pair code to live inside Add peer dialog, not main Peers view, got %v", tt.Texts())
	}
	if err := tt.Click("Add peer"); err != nil {
		t.Fatalf("click Add peer: %v", err)
	}
	tt.Frame()
	if !tt.HasText("This device") || !tt.HasText("Copy pair ticket") {
		t.Fatalf("expected This device pair code inside Add peer dialog, got %v", tt.Texts())
	}
	if tt.HasText("Pair QR") {
		t.Fatalf("did not expect redundant Pair QR button, got %v", tt.Texts())
	}

	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", untracked)
	}
}

func TestDesktopReceiveClearActivityNoStrayCard(t *testing.T) {
	fb := newFakeBackend()
	a := NewApp(fb)
	tt := ui.NewTester(a.View, 980, 680)
	defer tt.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.Start(ctx)
	tt.Frame()

	if err := tt.Click("Receive"); err != nil {
		t.Fatalf("click Receive: %v", err)
	}
	tt.Frame()

	a.receiveInput.Set("ABCD-2345")
	a.startReceive()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if tt.HasText("photo.png") && tt.HasText("Activity") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !tt.HasText("photo.png") {
		t.Fatalf("expected completed receive in Activity, got %v", tt.Texts())
	}

	if err := tt.Click("Clear"); err != nil {
		t.Fatalf("click Clear: %v", err)
	}
	tt.Frame()
	if tt.HasText("Activity") || tt.HasText("Direct LAN") || len(a.transfers.Peek()) != 0 {
		t.Fatalf("expected no stray card after Clear, got %v", tt.Texts())
	}
}

func TestDesktopCancelOneOffNoErrorNotice(t *testing.T) {
	fb := newFakeBackend()
	a := NewApp(fb)
	tt := ui.NewTester(a.View, 960, 640)
	defer tt.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.Start(ctx)
	tt.Frame()

	a.addPaths([]string{"/tmp/architecture-notes.pdf"})
	tt.Frame()
	if err := tt.Click("Create transfer code"); err != nil {
		t.Fatalf("click Create transfer code: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if tt.HasText("ABCD-2345") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tt.HasText("ABCD-2345") {
		t.Fatalf("expected transfer code, got %v", tt.Texts())
	}

	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("click Cancel: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	tt.Frame()

	if msg := a.noticeMsg.Peek(); msg != "" {
		t.Fatalf("expected no error notice after canceling transfer code, got %q", msg)
	}
}

func TestDesktopIncomingToastAndReceiveTabOnly(t *testing.T) {
	fb := newFakeBackend()
	a := NewApp(fb)
	tt := ui.NewTester(a.View, 960, 640)
	defer tt.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.Start(ctx)
	tt.Frame()

	fb.events <- app.Event{
		Type: app.EventInboxUpdated,
		Data: app.InboxUpdatedEvent{
			Items: []app.InboxItem{
				{
					ID:        "in-2",
					PeerName:  "pixel-9",
					Name:      "studio-backup.zip",
					TotalSize: 48 * 1024 * 1024,
				},
			},
		},
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if tt.HasText("studio-backup.zip from pixel-9") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !tt.HasText("studio-backup.zip from pixel-9") || !tt.HasText("View") {
		t.Fatalf("expected floating incoming toast on Send tab, got %v", tt.Texts())
	}
	if tt.HasText("Incoming") {
		t.Fatalf("did not expect Incoming tile on Send tab, got %v", tt.Texts())
	}

	if err := tt.Click("Peers"); err != nil {
		t.Fatalf("click Peers: %v", err)
	}
	tt.Frame()
	if tt.HasText("Incoming") {
		t.Fatalf("did not expect Incoming tile on Peers tab, got %v", tt.Texts())
	}
	if !tt.HasText("View") {
		t.Fatalf("expected floating incoming toast on Peers tab, got %v", tt.Texts())
	}

	if err := tt.Click("View"); err != nil {
		t.Fatalf("click View: %v", err)
	}
	tt.Frame()
	if a.tab.Peek() != "receive" {
		t.Fatalf("expected View button to switch to receive tab, got %q", a.tab.Peek())
	}
	if !tt.HasText("Incoming") {
		t.Fatalf("expected Incoming tile on Receive tab, got %v", tt.Texts())
	}
}

func TestOnboardingOpensWhenNotCompleted(t *testing.T) {
	fb := newFakeBackend()
	fb.cfg.OnboardingCompleted = false
	a := NewApp(fb)
	tt := ui.NewTester(a.View, 1120, 720)
	defer tt.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.Start(ctx)
	tt.Frame()

	if !a.onboardingOpen.Peek() {
		t.Fatalf("expected onboarding to open when OnboardingCompleted is false")
	}
	if a.onboardingStep.Peek() != 0 {
		t.Fatalf("expected initial onboarding step 0, got %d", a.onboardingStep.Peek())
	}
	if !tt.HasText("Direct file transfers between your devices.") {
		t.Fatalf("expected intro text, got %v", tt.Texts())
	}
}

func TestOnboardingDisableSignalingAndPair(t *testing.T) {
	fb := newFakeBackend()
	fb.cfg.OnboardingCompleted = false
	a := NewApp(fb)
	tt := ui.NewTester(a.View, 1120, 720)
	defer tt.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.Start(ctx)
	tt.Frame()

	a.onboardingSignalEnabled.Set(false)
	a.cfgDeviceName.Set("my-laptop")
	a.cfgAutostart.Set(true)
	a.cfgUIAutostart.Set(true)
	a.finishOnboarding(true)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		fb.mu.Lock()
		saved := fb.savedCfg
		auto := fb.autostart
		uiAuto := fb.uiAutostart
		fb.mu.Unlock()
		if saved != nil && auto && uiAuto {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	tt.Frame()

	fb.mu.Lock()
	saved := fb.savedCfg
	auto := fb.autostart
	uiAuto := fb.uiAutostart
	fb.mu.Unlock()
	if saved == nil {
		t.Fatalf("expected SaveConfig to be called")
	}
	if !auto {
		t.Fatalf("expected autostart to be enabled")
	}
	if !uiAuto {
		t.Fatalf("expected UI autostart to be enabled")
	}
	if saved.SignalURL != "" {
		t.Fatalf("expected empty SignalURL when turned off, got %q", saved.SignalURL)
	}
	if saved.DeviceName != "my-laptop" {
		t.Fatalf("expected DeviceName my-laptop, got %q", saved.DeviceName)
	}
	if !saved.OnboardingCompleted {
		t.Fatalf("expected OnboardingCompleted to be true")
	}
	if a.onboardingOpen.Peek() {
		t.Fatalf("expected onboarding to close after finish")
	}
	if a.tab.Peek() != "peers" {
		t.Fatalf("expected tab to switch to peers, got %q", a.tab.Peek())
	}
	if !a.addPeerOpen.Peek() {
		t.Fatalf("expected addPeerOpen to be true")
	}
}

func TestApplyUIAutostart(t *testing.T) {
	fb := newFakeBackend()
	a := NewApp(fb)
	a.applyUIAutostart(true)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		fb.mu.Lock()
		enabled := fb.uiAutostart
		calls := len(fb.uiAutostartCalls)
		fb.mu.Unlock()
		if enabled && calls == 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	fb.mu.Lock()
	enabled := fb.uiAutostart
	calls := append([]bool(nil), fb.uiAutostartCalls...)
	fb.mu.Unlock()
	if !enabled || len(calls) != 1 || !calls[0] {
		t.Fatalf("expected SetUIAutostart(true) to be called once, got enabled=%v calls=%v", enabled, calls)
	}

	a.applyUIAutostart(false)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		fb.mu.Lock()
		enabled = fb.uiAutostart
		calls = append([]bool(nil), fb.uiAutostartCalls...)
		fb.mu.Unlock()
		if !enabled && len(calls) == 2 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if enabled || len(calls) != 2 || calls[1] {
		t.Fatalf("expected SetUIAutostart(false) to be called, got enabled=%v calls=%v", enabled, calls)
	}
}

func TestRankTrayPeers(t *testing.T) {
	input := []app.PeerView{
		{ID: "offline", Name: "alpha", Trusted: true, Online: false, TrustTier: "self"},
		{ID: "untrusted", Name: "beta", Trusted: false, Online: true, TrustTier: "self"},
		{ID: "ask1", Name: "zoe", Trusted: true, Online: true, TrustTier: "ask"},
		{ID: "tr2", Name: "macbook", Trusted: true, Online: true, TrustTier: "trusted"},
		{ID: "tr1", Name: "desktop", Trusted: true, Online: true, TrustTier: "trusted"},
		{ID: "s2", Name: "phone", Trusted: true, Online: true, TrustTier: "self"},
		{ID: "s1", Name: "ipad", Trusted: true, Online: true, TrustTier: "self"},
		{ID: "tr3", Name: "server", Trusted: true, Online: true, TrustTier: "trusted"},
	}
	got := RankTrayPeers(input, 5)
	if len(got) != 5 {
		t.Fatalf("expected 5 peers, got %d", len(got))
	}
	wantIDs := []string{"s1", "s2", "tr1", "tr2", "tr3"}
	for i, want := range wantIDs {
		if got[i].ID != want {
			t.Fatalf("rank[%d] = %q, want %q", i, got[i].ID, want)
		}
	}
}

func TestSendClipboardToPeer(t *testing.T) {
	fb := newFakeBackend()
	a := NewApp(fb)

	a.readClipboard = func() (string, error) { return "hello world", nil }
	if err := a.SendClipboardToPeer("peer-2"); err != nil {
		t.Fatalf("plain text clipboard send failed: %v", err)
	}
	fb.mu.Lock()
	got := fb.sentTextReq
	fb.mu.Unlock()
	if got == nil || got.Text != "hello world" || got.IsURL {
		t.Fatalf("unexpected plain text request: %+v", got)
	}

	a.readClipboard = func() (string, error) { return "https://fto.pxr0.dev", nil }
	if err := a.SendClipboardToPeer("peer-2"); err != nil {
		t.Fatalf("url clipboard send failed: %v", err)
	}
	fb.mu.Lock()
	got = fb.sentTextReq
	fb.mu.Unlock()
	if got == nil || got.Text != "https://fto.pxr0.dev" || !got.IsURL {
		t.Fatalf("unexpected url request: %+v", got)
	}

	a.readClipboard = func() (string, error) { return "javascript:alert(1)", nil }
	if err := a.SendClipboardToPeer("peer-2"); err != nil {
		t.Fatalf("javascript clipboard send failed: %v", err)
	}
	fb.mu.Lock()
	got = fb.sentTextReq
	fb.mu.Unlock()
	if got == nil || got.IsURL {
		t.Fatalf("non-http(s) scheme must not be flagged as URL: %+v", got)
	}
}

func TestQuickDropDispatchesAndDismisses(t *testing.T) {
	fb := newFakeBackend()
	a := NewApp(fb)
	tt := ui.NewTester(a.ViewQuickDrop, 340, 240)
	defer tt.Close()
	a.setPeers([]app.PeerView{
		{ID: "peer-self", Name: "pixel-9", Trusted: true, Online: true, TrustTier: "self"},
	})
	tt.Frame()

	dismissed := false
	a.SetOnQuickDropDismiss(func() { dismissed = true })
	a.handleQuickDropFiles("peer-self", []string{"/tmp/report.pdf"})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		fb.mu.Lock()
		req := fb.sentReq
		fb.mu.Unlock()
		if req != nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	fb.mu.Lock()
	req := fb.sentReq
	fb.mu.Unlock()
	if req == nil || req.To != "peer-self" || len(req.Paths) != 1 || req.Paths[0] != "/tmp/report.pdf" {
		t.Fatalf("unexpected quick-drop request: %+v", req)
	}
	if !dismissed {
		t.Fatal("expected quick drop window to dismiss after drop")
	}
}

func TestRenderBrandImageDevVsRelease(t *testing.T) {
	orig := config.BuildChannel
	defer func() { config.BuildChannel = orig }()

	config.BuildChannel = "dev"
	devImg := renderBrandImage(64)
	if got := devImg.RGBAAt(2, 2); got.R != 0xd9 || got.G != 0xff || got.B != 0x4d {
		t.Fatalf("expected lime dev background, got %+v", got)
	}
	if got := devImg.RGBAAt(16, 16); got.R != 0x09 || got.G != 0x0a || got.B != 0x0c {
		t.Fatalf("expected dark dev F stroke, got %+v", got)
	}
	if got := devImg.RGBAAt(48, 48); got.R != 0xd9 || got.G != 0xff || got.B != 0x4d {
		t.Fatalf("expected no dot in dev icon (background lime at 48,48), got %+v", got)
	}

	config.BuildChannel = "release"
	relImg := renderBrandImage(64)
	if got := relImg.RGBAAt(2, 2); got.R != 0x09 || got.G != 0x0a || got.B != 0x0c {
		t.Fatalf("expected dark release background, got %+v", got)
	}
	if got := relImg.RGBAAt(48, 48); got.R != 0xd9 || got.G != 0xff || got.B != 0x4d {
		t.Fatalf("expected lime dot in release icon at 48,48, got %+v", got)
	}
}
