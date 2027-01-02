package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"fto/internal/config"
	"fto/internal/daemon"
	"fto/internal/peers"
	"fto/internal/signaling"
	"fto/internal/transfer"
	"fto/internal/transport"
)

type StatusSnapshot = daemon.StatusResponse
type PeerView = daemon.PeerView
type TrustRequest = daemon.TrustRequest
type SendRequest = daemon.SendRequest
type SendTextRequest = daemon.SendTextRequest
type SendResult = daemon.SendResponse
type InboxItem = daemon.InboxItem

type ReceiveResult struct {
	TransferID       string `json:"transfer_id"`
	Name             string `json:"name"`
	BytesTransferred int64  `json:"bytes_transferred"`
	ResumedFrom      int64  `json:"resumed_from,omitempty"`
	SHA256           string `json:"sha256"`
	SavedPath        string `json:"saved_path"`
	PathType         string `json:"path_type"`
	DurationMs       int64  `json:"duration_ms"`
}

type OneOffSession struct {
	TransferID string
	Code       string
	Ticket     string

	engine   *Engine
	host     *transport.PendingHost
	sources  []transfer.FileSource
	compress bool
	ctx      context.Context
	cancel   context.CancelFunc
}

func (s *OneOffSession) Wait(ctx context.Context) (*transfer.Result, error) {
	defer func() {
		s.engine.daemon.UnregisterTransfer(s.TransferID)
		s.cancel()
		_ = s.host.Close()
	}()

	waitCtx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	go func() {
		select {
		case <-ctx.Done():
			cancel()
		case <-waitCtx.Done():
		}
	}()

	sess, token, err := s.host.Wait(waitCtx)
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
			s.engine.daemon.PublishEvent(daemon.ProgressToEvent(s.TransferID, "send", "", p))
		}
	}()
	defer func() {
		close(ch)
		<-done
	}()

	tcfg := s.engine.transferConfig(s.compress)
	return transfer.NewSender(tcfg, rep).SendSources(waitCtx, sess, token, s.sources)
}

func (s *OneOffSession) Close() error {
	s.engine.daemon.UnregisterTransfer(s.TransferID)
	s.cancel()
	return s.host.Close()
}

type WebShareHandle struct {
	TransferID string
	Code       string
	URL        string

	engine    *Engine
	session   *transfer.WebShareSession
	ctx       context.Context
	cancel    context.CancelFunc
	closeCh   func()
	closeOnce sync.Once
}

func (h *WebShareHandle) cleanup() {
	h.closeOnce.Do(func() {
		h.engine.daemon.UnregisterTransfer(h.TransferID)
		h.cancel()
		_ = h.session.Close()
		if h.closeCh != nil {
			h.closeCh()
		}
	})
}

func (h *WebShareHandle) Wait(ctx context.Context) (*transfer.Result, error) {
	defer h.cleanup()
	waitCtx, cancel := context.WithCancel(h.ctx)
	defer cancel()
	go func() {
		select {
		case <-ctx.Done():
			cancel()
		case <-waitCtx.Done():
		}
	}()
	return h.session.Wait(waitCtx)
}

func (h *WebShareHandle) Close() error {
	h.cleanup()
	return nil
}

func (e *Engine) HostWebShare(ctx context.Context, sources []transfer.FileSource) (*WebShareHandle, error) {
	if len(sources) == 0 {
		return nil, errors.New("no sources provided")
	}
	txID := e.daemon.NextTransferID("web")
	ch := make(chan transfer.Progress, 32)
	rep := transfer.NewChannelReporter(ch)
	var chOnce sync.Once
	closeCh := func() { chOnce.Do(func() { close(ch) }) }
	go func() {
		for p := range ch {
			e.daemon.PublishEvent(daemon.ProgressToEvent(txID, "send", "browser", p))
		}
	}()
	tcfg := e.transferConfig(false)
	sess, err := transfer.HostWebShare(ctx, tcfg, e.cfg.DeviceName, sources, rep)
	if err != nil {
		closeCh()
		return nil, err
	}
	hCtx, hCancel := context.WithCancel(ctx)
	e.daemon.RegisterTransfer(txID, hCancel)
	return &WebShareHandle{
		TransferID: txID,
		Code:       sess.Code,
		URL:        sess.URL,
		engine:     e,
		session:    sess,
		ctx:        hCtx,
		cancel:     hCancel,
		closeCh:    closeCh,
	}, nil
}

type Engine struct {
	daemon *daemon.Daemon
	cfg    config.DaemonConfig
}

func NewEngine(configDir, outputDir string, cfg config.DaemonConfig) (*Engine, error) {
	if configDir == "" {
		return nil, errors.New("configDir is required")
	}
	if outputDir != "" {
		cfg.OutputDir = outputDir
	}
	d, err := daemon.New(configDir, cfg)
	if err != nil {
		return nil, err
	}
	return &Engine{
		daemon: d,
		cfg:    d.Config(),
	}, nil
}

func (e *Engine) Start(ctx context.Context) error {
	return e.daemon.Start(ctx)
}

func (e *Engine) Stop() error {
	return e.daemon.Close()
}

func (e *Engine) ReloadConfig(cfg config.DaemonConfig) error {
	if err := e.daemon.ReloadConfig(cfg); err != nil {
		return err
	}
	e.cfg = e.daemon.Config()
	return nil
}

func (e *Engine) Daemon() *daemon.Daemon {
	return e.daemon
}
func (e *Engine) SetFileSinkProvider(fn func() transfer.FileSink) {
	e.daemon.SetFileSinkProvider(fn)
}

func (e *Engine) Status() StatusSnapshot {
	return e.daemon.Status()
}

func (e *Engine) Peers() []PeerView {
	return e.daemon.Peers()
}

func (e *Engine) RefreshPeers(ctx context.Context) []PeerView {
	return e.daemon.RefreshPeers(ctx)
}

func (e *Engine) TrustPeer(req TrustRequest) (peers.Peer, error) {
	return e.daemon.TrustPeer(req)
}

func (e *Engine) RemovePeer(idOrName string) error {
	return e.daemon.RemovePeer(idOrName)
}

func (e *Engine) SetAutoAccept(idOrName string, enabled bool) error {
	return e.daemon.SetAutoAccept(idOrName, enabled)
}

func (e *Engine) SetTrustTier(idOrName, tier string) error {
	return e.daemon.SetTrustTier(idOrName, tier)
}

func (e *Engine) RespondTrustRequest(peerID string, accept bool) error {
	return e.daemon.RespondTrustRequest(peerID, accept)
}

func (e *Engine) SendText(ctx context.Context, req SendTextRequest) (*SendResult, error) {
	return e.daemon.SendText(ctx, req)
}

func (e *Engine) Prewarm(ctx context.Context) {
	e.daemon.Prewarm(ctx)
}

func (e *Engine) NotifyNetworkChange() {
	e.daemon.NotifyNetworkChange()
}

func (e *Engine) RegisterPushEndpoint(ctx context.Context, provider, endpoint string) error {
	return e.daemon.RegisterPushEndpoint(ctx, provider, endpoint)
}

func (e *Engine) UnregisterPushEndpoint(ctx context.Context) error {
	return e.daemon.UnregisterPushEndpoint(ctx)
}

func (e *Engine) WakeAndWait(ctx context.Context, idleTimeout time.Duration) error {
	return e.daemon.WakeAndWait(ctx, idleTimeout)
}

func (e *Engine) CurrentBLEBeaconHex() string {
	return e.daemon.CurrentBLEBeaconHex()
}

func (e *Engine) MatchBLEBeacon(hexToken string) string {
	return e.daemon.MatchBLEBeacon(hexToken)
}

func (e *Engine) InjectDiscoveredEndpoint(peerFP, ip string, port int, source string) error {
	return e.daemon.InjectDiscoveredEndpoint(peerFP, ip, port, source)
}

func (e *Engine) PairTicket() (string, error) {
	return e.daemon.PairTicket()
}

func (e *Engine) Inbox() []InboxItem {
	return e.daemon.Inbox()
}

func (e *Engine) RespondInbox(id string, accept bool, destDir string) error {
	return e.daemon.RespondInbox(id, accept, destDir)
}

func (e *Engine) CancelTransfer(transferID string) error {
	return e.daemon.CancelTransfer(transferID)
}

func (e *Engine) SendToPeer(ctx context.Context, req SendRequest) (*SendResult, error) {
	return e.daemon.SendToPeer(ctx, req)
}

func (e *Engine) SendSourcesToPeer(ctx context.Context, to string, sources []transfer.FileSource, compress bool) (*SendResult, error) {
	return e.daemon.SendSourcesToPeer(ctx, to, sources, compress)
}

func (e *Engine) Subscribe() (<-chan Event, func()) {
	return e.daemon.Subscribe()
}

func (e *Engine) transferConfig(compress bool) config.Config {
	tcfg := config.Default()
	tcfg.SignalURL = e.cfg.SignalURL
	tcfg.OutputDir = e.cfg.OutputDir
	tcfg.EnableLAN = e.cfg.EnableLAN
	tcfg.LANDiscoveryPort = e.cfg.LANDiscoveryPort
	tcfg.EnableNATMap = e.cfg.EnableNATMap
	tcfg.EnableBirthdayPunch = e.cfg.EnableBirthdayPunch
	if e.cfg.BirthdaySockets > 0 {
		tcfg.BirthdaySockets = e.cfg.BirthdaySockets
	}
	tcfg.Compress = compress
	return tcfg
}

func (e *Engine) HostOneOff(ctx context.Context, sources []transfer.FileSource, compress bool) (*OneOffSession, error) {
	if len(sources) == 0 {
		return nil, errors.New("no sources provided")
	}
	tcfg := e.transferConfig(compress)
	tcfg.IncludeLoopback = true
	conn := transport.NewPeerConnector(tcfg, e.daemon.Mapper())
	host, err := conn.HostSession(ctx)
	if err != nil {
		return nil, err
	}
	ticket, err := signaling.EncodeOffer(host.Offer)
	if err != nil {
		_ = host.Close()
		return nil, fmt.Errorf("encode offer: %w", err)
	}
	transferID := e.daemon.NextTransferID("oneoff-tx")
	txCtx, txCancel := context.WithCancel(ctx)
	e.daemon.RegisterTransfer(transferID, txCancel)
	return &OneOffSession{
		TransferID: transferID,
		Code:       host.Code,
		Ticket:     ticket,
		engine:     e,
		host:       host,
		sources:    sources,
		compress:   compress,
		ctx:        txCtx,
		cancel:     txCancel,
	}, nil
}

func (e *Engine) JoinOneOff(ctx context.Context, codeOrTicket string, approve transfer.ApproveFunc) (*ReceiveResult, error) {
	transferID := e.daemon.NextTransferID("oneoff-rx")
	rxCtx, rxCancel := context.WithCancel(ctx)
	e.daemon.RegisterTransfer(transferID, rxCancel)
	defer func() {
		e.daemon.UnregisterTransfer(transferID)
		rxCancel()
	}()

	tcfg := e.transferConfig(false)
	conn := transport.NewPeerConnector(tcfg, e.daemon.Mapper())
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
			e.daemon.PublishEvent(daemon.ProgressToEvent(transferID, "receive", "", p))
		}
	}()
	defer func() {
		close(ch)
		<-done
	}()

	res, err := transfer.NewReceiver(tcfg, approve, rep).WithFileSink(e.daemon.FileSink()).Receive(rxCtx, sess, tok)
	if err != nil {
		return nil, err
	}
	return &ReceiveResult{
		TransferID:       transferID,
		Name:             res.Manifest.Name,
		BytesTransferred: res.BytesTransferred,
		ResumedFrom:      res.ResumedFrom,
		SHA256:           res.SHA256,
		SavedPath:        res.SavedPath,
		PathType:         res.PathType.String(),
		DurationMs:       res.Duration.Milliseconds(),
	}, nil
}
