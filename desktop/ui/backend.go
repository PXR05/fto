package desktopui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"fto/internal/app"
	"fto/internal/config"
	"fto/internal/crypto"
	"fto/internal/daemon"
	"fto/internal/peers"
	"fto/internal/protocol"
	"fto/internal/service"
	"fto/internal/signaling"
	"fto/internal/transfer"
	"fto/internal/transport"
)

type OneOffHandle struct {
	TransferID string
	Code       string
	Ticket     string
	WaitFn     func(ctx context.Context) (*transfer.Result, error)
	CloseFn    func() error
}

func (h *OneOffHandle) Wait(ctx context.Context) (*transfer.Result, error) {
	if h == nil || h.WaitFn == nil {
		return nil, errors.New("one-off session not initialized")
	}
	return h.WaitFn(ctx)
}

func (h *OneOffHandle) Close() error {
	if h == nil || h.CloseFn == nil {
		return nil
	}
	return h.CloseFn()
}

type Backend interface {
	Mode() string
	Status(ctx context.Context) (app.StatusSnapshot, error)
	Peers(ctx context.Context) ([]app.PeerView, error)
	RefreshPeers(ctx context.Context) ([]app.PeerView, error)
	TrustPeer(ctx context.Context, req app.TrustRequest) error
	RemovePeer(ctx context.Context, idOrName string) error
	SetAutoAccept(ctx context.Context, idOrName string, enabled bool) error
	SetTrustTier(ctx context.Context, idOrName, tier string) error
	RespondTrustRequest(ctx context.Context, peerID string, accept bool) error
	SendText(ctx context.Context, req app.SendTextRequest) (*app.SendResult, error)
	Prewarm(ctx context.Context)
	PairTicket(ctx context.Context) (string, error)
	Inbox(ctx context.Context) ([]app.InboxItem, error)
	RespondInbox(ctx context.Context, id string, accept bool, destDir string) error
	SendToPeer(ctx context.Context, req app.SendRequest) (*app.SendResult, error)
	HostOneOff(ctx context.Context, paths []string, compress bool) (*OneOffHandle, error)
	HostWebShare(ctx context.Context, paths []string) (*OneOffHandle, error)
	JoinOneOff(ctx context.Context, codeOrTicket string, onProgress func(app.TransferProgressEvent)) (*app.ReceiveResult, error)
	CancelTransfer(ctx context.Context, transferID string) error
	Subscribe(ctx context.Context) (<-chan app.Event, func(), error)
	LoadConfig() (config.DaemonConfig, error)
	SaveConfig(cfg config.DaemonConfig) error
	AutostartEnabled() bool
	SetAutostart(enabled bool) error
	UIAutostartEnabled() bool
	SetUIAutostart(enabled bool) error
	RestartDaemon(ctx context.Context) error
	Close() error
}

func findDaemonBinary() (string, error) {
	name := "fto"
	if runtime.GOOS == "windows" {
		name = "fto.exe"
	}
	var candidates []string
	if selfExe, err := os.Executable(); err == nil && selfExe != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(selfExe), name))
		if resolved, err := filepath.EvalSymlinks(selfExe); err == nil && resolved != selfExe {
			candidates = append(candidates, filepath.Join(filepath.Dir(resolved), name))
		}
	}
	if runtime.GOOS == "darwin" {
		candidates = append(candidates, "/usr/local/bin/fto")
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, nil
		}
	}
	if p, err := exec.LookPath(name); err == nil && p != "" {
		return p, nil
	}
	return "", errors.New("fto binary not found")
}

func autostartEnabled() bool {
	return service.IsInstalled()
}

func setAutostart(enabled bool) error {
	if !enabled {
		return service.Uninstall()
	}
	bin, err := findDaemonBinary()
	if err != nil {
		return err
	}
	return service.Install(bin)
}

func uiAutostartEnabled() bool {
	return service.IsUIInstalled()
}

func setUIAutostart(enabled bool) error {
	if !enabled {
		return service.UninstallUI()
	}
	exe, err := service.ExecutablePath()
	if err != nil {
		return err
	}
	return service.InstallUI(exe)
}

func ConnectOrStart(ctx context.Context, configDir string) (Backend, error) {
	if configDir == "" {
		var err error
		configDir, err = config.ConfigDir()
		if err != nil {
			return nil, err
		}
	}
	client := daemon.NewClient(configDir)
	checkCtx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	if st, err := client.Status(checkCtx); err == nil && st != nil && st.Running {
		return &ipcBackend{
			configDir: configDir,
			client:    client,
			active:    make(map[string]context.CancelFunc),
		}, nil
	}

	cfg, err := config.LoadDaemonConfig(configDir)
	if err != nil {
		cfg = config.DefaultDaemonConfig()
	}
	eng, err := app.NewEngine(configDir, "", cfg)
	if err != nil {
		return nil, err
	}
	if err := eng.Start(ctx); err != nil {
		return nil, err
	}
	return &localBackend{
		configDir: configDir,
		engine:    eng,
	}, nil
}

type localBackend struct {
	configDir string
	engine    *app.Engine
}

func (b *localBackend) Mode() string { return "local" }

func (b *localBackend) Status(_ context.Context) (app.StatusSnapshot, error) {
	return b.engine.Status(), nil
}

func (b *localBackend) Peers(_ context.Context) ([]app.PeerView, error) {
	return b.engine.Peers(), nil
}

func (b *localBackend) RefreshPeers(ctx context.Context) ([]app.PeerView, error) {
	return b.engine.RefreshPeers(ctx), nil
}

func (b *localBackend) TrustPeer(_ context.Context, req app.TrustRequest) error {
	_, err := b.engine.TrustPeer(req)
	return err
}

func (b *localBackend) RemovePeer(_ context.Context, idOrName string) error {
	return b.engine.RemovePeer(idOrName)
}

func (b *localBackend) SetAutoAccept(_ context.Context, idOrName string, enabled bool) error {
	return b.engine.SetAutoAccept(idOrName, enabled)
}

func (b *localBackend) SetTrustTier(_ context.Context, idOrName, tier string) error {
	return b.engine.SetTrustTier(idOrName, tier)
}

func (b *localBackend) RespondTrustRequest(_ context.Context, peerID string, accept bool) error {
	return b.engine.RespondTrustRequest(peerID, accept)
}

func (b *localBackend) SendText(ctx context.Context, req app.SendTextRequest) (*app.SendResult, error) {
	return b.engine.SendText(ctx, req)
}

func (b *localBackend) Prewarm(ctx context.Context) {
	b.engine.Prewarm(ctx)
}

func (b *localBackend) PairTicket(_ context.Context) (string, error) {
	return b.engine.PairTicket()
}

func (b *localBackend) Inbox(_ context.Context) ([]app.InboxItem, error) {
	return b.engine.Inbox(), nil
}

func (b *localBackend) RespondInbox(_ context.Context, id string, accept bool, destDir string) error {
	return b.engine.RespondInbox(id, accept, destDir)
}

func (b *localBackend) SendToPeer(ctx context.Context, req app.SendRequest) (*app.SendResult, error) {
	return b.engine.SendToPeer(ctx, req)
}

func (b *localBackend) HostOneOff(ctx context.Context, paths []string, compress bool) (*OneOffHandle, error) {
	sources, err := buildPathSources(paths)
	if err != nil {
		return nil, err
	}
	sess, err := b.engine.HostOneOff(ctx, sources, compress)
	if err != nil {
		return nil, err
	}
	return &OneOffHandle{
		TransferID: sess.TransferID,
		Code:       sess.Code,
		Ticket:     sess.Ticket,
		WaitFn:     sess.Wait,
		CloseFn:    sess.Close,
	}, nil
}

func (b *localBackend) HostWebShare(ctx context.Context, paths []string) (*OneOffHandle, error) {
	sources, err := buildPathSources(paths)
	if err != nil {
		return nil, err
	}
	h, err := b.engine.HostWebShare(ctx, sources)
	if err != nil {
		return nil, err
	}
	return &OneOffHandle{
		TransferID: h.TransferID,
		Code:       h.Code,
		Ticket:     h.URL,
		WaitFn:     h.Wait,
		CloseFn:    h.Close,
	}, nil
}

func (b *localBackend) JoinOneOff(ctx context.Context, codeOrTicket string, _ func(app.TransferProgressEvent)) (*app.ReceiveResult, error) {
	approve := func(_ context.Context, _ protocol.Manifest, _ string, _ transport.PathType, _ int64) (string, bool, error) {
		return "", true, nil
	}
	return b.engine.JoinOneOff(ctx, codeOrTicket, approve)
}

func (b *localBackend) CancelTransfer(_ context.Context, transferID string) error {
	return b.engine.CancelTransfer(transferID)
}

func (b *localBackend) Subscribe(_ context.Context) (<-chan app.Event, func(), error) {
	ch, unsub := b.engine.Subscribe()
	return ch, unsub, nil
}

func (b *localBackend) LoadConfig() (config.DaemonConfig, error) {
	return config.LoadDaemonConfig(b.configDir)
}

func (b *localBackend) SaveConfig(cfg config.DaemonConfig) error {
	return b.engine.ReloadConfig(cfg)
}

func (b *localBackend) AutostartEnabled() bool {
	return autostartEnabled()
}

func (b *localBackend) SetAutostart(enabled bool) error {
	return setAutostart(enabled)
}

func (b *localBackend) UIAutostartEnabled() bool {
	return uiAutostartEnabled()
}

func (b *localBackend) SetUIAutostart(enabled bool) error {
	return setUIAutostart(enabled)
}

func (b *localBackend) RestartDaemon(_ context.Context) error {
	return nil
}

func (b *localBackend) Close() error {
	return b.engine.Stop()
}

type ipcBackend struct {
	configDir string
	client    *daemon.Client
	mu        sync.Mutex
	active    map[string]context.CancelFunc
	seq       uint64
}

func (b *ipcBackend) Mode() string { return "daemon" }

func (b *ipcBackend) Status(ctx context.Context) (app.StatusSnapshot, error) {
	st, err := b.client.Status(ctx)
	if err != nil {
		return app.StatusSnapshot{}, err
	}
	return *st, nil
}

func (b *ipcBackend) Peers(ctx context.Context) ([]app.PeerView, error) {
	return b.client.Peers(ctx)
}

func (b *ipcBackend) RefreshPeers(ctx context.Context) ([]app.PeerView, error) {
	return b.client.Peers(ctx)
}

func (b *ipcBackend) TrustPeer(ctx context.Context, req app.TrustRequest) error {
	_, err := b.client.TrustPeer(ctx, req)
	return err
}

func (b *ipcBackend) RemovePeer(ctx context.Context, idOrName string) error {
	return b.client.RemovePeer(ctx, idOrName)
}

func (b *ipcBackend) SetAutoAccept(ctx context.Context, idOrName string, enabled bool) error {
	_, err := b.client.TrustPeer(ctx, app.TrustRequest{
		IDOrName:   idOrName,
		AutoAccept: enabled,
	})
	if err != nil {
		store, openErr := peers.Open(filepath.Join(b.configDir, "peers.json"))
		if openErr != nil {
			return err
		}
		return store.SetAutoAccept(idOrName, enabled)
	}
	return nil
}

func (b *ipcBackend) PairTicket(ctx context.Context) (string, error) {
	cfg, err := config.LoadDaemonConfig(b.configDir)
	if err != nil {
		cfg = config.DefaultDaemonConfig()
	}
	id, err := crypto.LoadOrCreateIdentity(filepath.Join(b.configDir, "identity.key"))
	if err != nil {
		return "", err
	}
	var addrs []string
	if st, err := b.client.Status(ctx); err == nil && st != nil && st.ListenAddr != "" {
		addrs = append(addrs, st.ListenAddr)
	}
	return peers.EncodePairTicket(peers.PairTicket{
		Version:     peers.PairVersion,
		Name:        cfg.DeviceName,
		Fingerprint: id.FingerprintBase64(),
		PublicKey:   id.PublicKeyBase64(),
		Addrs:       addrs,
		SignalURL:   cfg.SignalURL,
	})
}

func (b *ipcBackend) Inbox(ctx context.Context) ([]app.InboxItem, error) {
	return b.client.Inbox(ctx)
}

func (b *ipcBackend) RespondInbox(ctx context.Context, id string, accept bool, destDir string) error {
	return b.client.RespondInbox(ctx, id, accept, destDir)
}

func (b *ipcBackend) SetTrustTier(ctx context.Context, idOrName, tier string) error {
	return b.client.SetTrustTier(ctx, idOrName, tier)
}

func (b *ipcBackend) RespondTrustRequest(ctx context.Context, peerID string, accept bool) error {
	return b.client.RespondTrust(ctx, peerID, accept)
}

func (b *ipcBackend) SendToPeer(ctx context.Context, req app.SendRequest) (*app.SendResult, error) {
	return b.client.Send(ctx, req)
}

func (b *ipcBackend) SendText(ctx context.Context, req app.SendTextRequest) (*app.SendResult, error) {
	return b.client.SendText(ctx, req)
}

func (b *ipcBackend) Prewarm(ctx context.Context) {
	_ = b.client.Prewarm(ctx)
}

func (b *ipcBackend) transferCfg(compress bool) config.Config {
	dcfg, err := config.LoadDaemonConfig(b.configDir)
	if err != nil {
		dcfg = config.DefaultDaemonConfig()
	}
	tcfg := config.Default()
	tcfg.SignalURL = dcfg.SignalURL
	tcfg.OutputDir = dcfg.OutputDir
	tcfg.EnableLAN = dcfg.EnableLAN
	tcfg.LANDiscoveryPort = dcfg.LANDiscoveryPort
	tcfg.EnableNATMap = dcfg.EnableNATMap
	tcfg.EnableBirthdayPunch = dcfg.EnableBirthdayPunch
	if dcfg.BirthdaySockets > 0 {
		tcfg.BirthdaySockets = dcfg.BirthdaySockets
	}
	tcfg.Compress = compress
	return tcfg
}

func (b *ipcBackend) nextID(prefix string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seq++
	return fmt.Sprintf("%s-%d", prefix, b.seq)
}

func (b *ipcBackend) HostOneOff(ctx context.Context, paths []string, compress bool) (*OneOffHandle, error) {
	sources, err := buildPathSources(paths)
	if err != nil {
		return nil, err
	}
	tcfg := b.transferCfg(compress)
	tcfg.IncludeLoopback = true
	conn := transport.NewPeerConnector(tcfg, nil)
	host, err := conn.HostSession(ctx)
	if err != nil {
		return nil, err
	}
	ticket, err := signaling.EncodeOffer(host.Offer)
	if err != nil {
		_ = host.Close()
		return nil, err
	}
	tid := b.nextID("oneoff-tx")
	txCtx, txCancel := context.WithCancel(ctx)
	b.mu.Lock()
	b.active[tid] = txCancel
	b.mu.Unlock()

	return &OneOffHandle{
		TransferID: tid,
		Code:       host.Code,
		Ticket:     ticket,
		WaitFn: func(wctx context.Context) (*transfer.Result, error) {
			defer func() {
				b.mu.Lock()
				delete(b.active, tid)
				b.mu.Unlock()
				txCancel()
				_ = host.Close()
			}()
			mergedCtx, cancel := context.WithCancel(txCtx)
			defer cancel()
			go func() {
				select {
				case <-wctx.Done():
					cancel()
				case <-mergedCtx.Done():
				}
			}()
			sess, tok, err := host.Wait(mergedCtx)
			if err != nil {
				return nil, err
			}
			defer sess.Close()
			return transfer.NewSender(tcfg, nil).SendSources(mergedCtx, sess, tok, sources)
		},
		CloseFn: func() error {
			b.mu.Lock()
			delete(b.active, tid)
			b.mu.Unlock()
			txCancel()
			return host.Close()
		},
	}, nil
}

func (b *ipcBackend) HostWebShare(ctx context.Context, paths []string) (*OneOffHandle, error) {
	sources, err := buildPathSources(paths)
	if err != nil {
		return nil, err
	}
	dcfg, err := config.LoadDaemonConfig(b.configDir)
	if err != nil {
		dcfg = config.DefaultDaemonConfig()
	}
	tcfg := b.transferCfg(false)
	tid := b.nextID("web-tx")
	txCtx, txCancel := context.WithCancel(ctx)
	sess, err := transfer.HostWebShare(txCtx, tcfg, dcfg.DeviceName, sources, nil)
	if err != nil {
		txCancel()
		return nil, err
	}
	b.mu.Lock()
	b.active[tid] = txCancel
	b.mu.Unlock()
	return &OneOffHandle{
		TransferID: tid,
		Code:       sess.Code,
		Ticket:     sess.URL,
		WaitFn: func(wctx context.Context) (*transfer.Result, error) {
			defer func() {
				b.mu.Lock()
				delete(b.active, tid)
				b.mu.Unlock()
				txCancel()
				_ = sess.Close()
			}()
			mergedCtx, cancel := context.WithCancel(txCtx)
			defer cancel()
			go func() {
				select {
				case <-wctx.Done():
					cancel()
				case <-mergedCtx.Done():
				}
			}()
			return sess.Wait(mergedCtx)
		},
		CloseFn: func() error {
			b.mu.Lock()
			delete(b.active, tid)
			b.mu.Unlock()
			txCancel()
			return sess.Close()
		},
	}, nil
}

func (b *ipcBackend) JoinOneOff(ctx context.Context, codeOrTicket string, onProgress func(app.TransferProgressEvent)) (*app.ReceiveResult, error) {
	tcfg := b.transferCfg(false)
	tid := b.nextID("oneoff-rx")
	rxCtx, rxCancel := context.WithCancel(ctx)
	b.mu.Lock()
	b.active[tid] = rxCancel
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.active, tid)
		b.mu.Unlock()
		rxCancel()
	}()

	conn := transport.NewPeerConnector(tcfg, nil)
	sess, tok, err := conn.JoinSession(rxCtx, codeOrTicket, nil)
	if err != nil {
		return nil, err
	}
	defer sess.Close()

	ch := make(chan transfer.Progress, 32)
	rep := transfer.NewChannelReporter(ch)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for p := range ch {
			if onProgress != nil {
				ev := daemon.ProgressToEvent(tid, "receive", "", p)
				if tp, ok := ev.Data.(app.TransferProgressEvent); ok {
					onProgress(tp)
				}
			}
		}
	}()
	defer func() {
		close(ch)
		<-done
	}()

	approve := func(_ context.Context, _ protocol.Manifest, _ string, _ transport.PathType, _ int64) (string, bool, error) {
		return "", true, nil
	}
	res, err := transfer.NewReceiver(tcfg, approve, rep).Receive(rxCtx, sess, tok)
	if err != nil {
		return nil, err
	}
	return &app.ReceiveResult{
		TransferID:       tid,
		Name:             res.Manifest.Name,
		BytesTransferred: res.BytesTransferred,
		ResumedFrom:      res.ResumedFrom,
		SHA256:           res.SHA256,
		SavedPath:        res.SavedPath,
		PathType:         res.PathType.String(),
		DurationMs:       res.Duration.Milliseconds(),
	}, nil
}

func (b *ipcBackend) CancelTransfer(ctx context.Context, transferID string) error {
	b.mu.Lock()
	cancel, ok := b.active[transferID]
	b.mu.Unlock()
	if ok {
		cancel()
		return nil
	}
	return b.client.CancelTransfer(ctx, transferID)
}

func (b *ipcBackend) Subscribe(ctx context.Context) (<-chan app.Event, func(), error) {
	subCtx, cancel := context.WithCancel(ctx)
	ch, err := b.client.SubscribeEvents(subCtx)
	if err != nil {
		cancel()
		return nil, func() {}, err
	}
	return ch, cancel, nil
}

func (b *ipcBackend) LoadConfig() (config.DaemonConfig, error) {
	return config.LoadDaemonConfig(b.configDir)
}

func (b *ipcBackend) SaveConfig(cfg config.DaemonConfig) error {
	if err := config.SaveDaemonConfig(b.configDir, cfg); err != nil {
		return err
	}
	_ = b.client.ReloadConfig(context.Background(), cfg)
	return nil
}

func (b *ipcBackend) AutostartEnabled() bool {
	return autostartEnabled()
}

func (b *ipcBackend) SetAutostart(enabled bool) error {
	return setAutostart(enabled)
}

func (b *ipcBackend) UIAutostartEnabled() bool {
	return uiAutostartEnabled()
}

func (b *ipcBackend) SetUIAutostart(enabled bool) error {
	return setUIAutostart(enabled)
}

func (b *ipcBackend) RestartDaemon(ctx context.Context) error {
	_ = b.client.Stop(ctx)
	time.Sleep(400 * time.Millisecond)
	bin, err := findDaemonBinary()
	if err != nil {
		return err
	}
	if err := exec.Command(bin, "daemon", "start").Run(); err != nil {
		return fmt.Errorf("start daemon: %w", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		st, serr := b.client.Status(cctx)
		cancel()
		if serr == nil && st != nil && st.Running {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return errors.New("daemon did not come back up")
}

func (b *ipcBackend) Close() error {
	b.mu.Lock()
	for _, cancel := range b.active {
		cancel()
	}
	b.active = make(map[string]context.CancelFunc)
	b.mu.Unlock()
	return nil
}

func buildPathSources(paths []string) ([]transfer.FileSource, error) {
	if len(paths) == 0 {
		return nil, errors.New("no files selected")
	}
	sources := make([]transfer.FileSource, 0, len(paths))
	for _, p := range paths {
		src, err := transfer.NewPathFileSource(p, "")
		if err != nil {
			return nil, err
		}
		sources = append(sources, src)
	}
	return sources, nil
}

func decodeEventPayload[T any](raw any) (T, bool) {
	var zero T
	if v, ok := raw.(T); ok {
		return v, true
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return zero, false
	}
	var out T
	if err := json.Unmarshal(b, &out); err != nil {
		return zero, false
	}
	return out, true
}

func formatBytes(n int64) string {
	if n < 0 {
		return "0 B"
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func formatSpeed(bps float64) string {
	if bps <= 0 {
		return "0 B/s"
	}
	return formatBytes(int64(bps)) + "/s"
}

func formatETA(ms int64) string {
	if ms <= 0 {
		return "--"
	}
	d := (time.Duration(ms) * time.Millisecond).Round(time.Second)
	if d < time.Second {
		return "<1s"
	}
	return d.String()
}

func shortHash(h string) string {
	h = strings.TrimSpace(h)
	if len(h) <= 16 {
		return h
	}
	return h[:8] + "..." + h[len(h)-8:]
}
