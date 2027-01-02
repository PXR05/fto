package mobile

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"fto/internal/app"
	"fto/internal/config"
	"fto/internal/peers"
	"fto/internal/protocol"
	"fto/internal/signaling"
	"fto/internal/transfer"
	"fto/internal/transport"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	offerBinaryMagic             = "fto\x00"
	defaultMobileBirthdaySockets = 64
)

type EventListener interface {
	OnEvent(payloadJSON string)
}
type FileSinkTarget struct {
	FD          int
	DisplayPath string
}
type FileSinkProvider interface {
	OpenSingleFile(name string, size int64) (*FileSinkTarget, error)
	OpenSingleFileTyped(name, payloadType, mimeType string, size int64) (*FileSinkTarget, error)
	CommitSingleFile(displayPath string) error
	AbortSingleFile(displayPath string) error
}
type fdFileSink struct {
	provider FileSinkProvider
	mu       sync.Mutex
	paths    map[io.WriteCloser]string
}

func newFDFileSink(provider FileSinkProvider) *fdFileSink {
	return &fdFileSink{
		provider: provider,
		paths:    make(map[io.WriteCloser]string),
	}
}

var _ transfer.TypedFileSink = (*fdFileSink)(nil)

func (s *fdFileSink) OpenTemp(relPath string, size int64) (io.WriteCloser, int64, error) {
	return s.OpenTempTyped(relPath, size, protocol.PayloadFile, "")
}

func (s *fdFileSink) OpenTempTyped(relPath string, size int64, payloadType, mimeType string) (io.WriteCloser, int64, error) {
	if s.provider == nil {
		return nil, 0, errors.New("file sink provider not set")
	}
	target, err := s.provider.OpenSingleFileTyped(relPath, payloadType, mimeType, size)
	if err != nil {
		return nil, 0, err
	}
	if target == nil || target.FD < 0 {
		return nil, 0, errors.New("invalid sink file descriptor")
	}
	f := os.NewFile(uintptr(target.FD), relPath)
	if f == nil {
		return nil, 0, errors.New("failed to wrap sink file descriptor")
	}
	s.mu.Lock()
	s.paths[f] = target.DisplayPath
	s.mu.Unlock()
	return f, 0, nil
}
func (s *fdFileSink) Commit(_ string, tempWriter io.WriteCloser) (string, error) {
	s.mu.Lock()
	displayPath := s.paths[tempWriter]
	delete(s.paths, tempWriter)
	s.mu.Unlock()
	if tempWriter != nil {
		if err := tempWriter.Close(); err != nil {
			_ = s.provider.AbortSingleFile(displayPath)
			return "", err
		}
	}
	if err := s.provider.CommitSingleFile(displayPath); err != nil {
		return "", err
	}
	return displayPath, nil
}
func (s *fdFileSink) Abort(_ string, tempWriter io.WriteCloser) error {
	s.mu.Lock()
	displayPath := s.paths[tempWriter]
	delete(s.paths, tempWriter)
	s.mu.Unlock()
	if tempWriter != nil {
		_ = tempWriter.Close()
	}
	if displayPath != "" && s.provider != nil {
		return s.provider.AbortSingleFile(displayPath)
	}
	return nil
}

type TransferBatch struct {
	mu      sync.Mutex
	sources []*transfer.FDFileSource
}

func NewTransferBatch() *TransferBatch {
	return &TransferBatch{}
}
func (b *TransferBatch) AddFD(fd int, relPath string, size int64) error {
	src, err := transfer.NewFDFileSource(fd, relPath, size)
	if err != nil {
		return err
	}
	b.mu.Lock()
	b.sources = append(b.sources, src)
	b.mu.Unlock()
	return nil
}
func (b *TransferBatch) SetThumbnail(b64, mimeType string) error {
	if _, normMIME, err := protocol.ValidateThumbnail(b64, mimeType); err != nil {
		return err
	} else {
		b.mu.Lock()
		if len(b.sources) > 0 {
			b.sources[0].SetThumbnail(b64, normMIME)
		}
		b.mu.Unlock()
	}
	return nil
}
func (b *TransferBatch) Count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.sources)
}
func (b *TransferBatch) Close() error {
	b.mu.Lock()
	sources := b.sources
	b.sources = nil
	b.mu.Unlock()
	var firstErr error
	for _, src := range sources {
		if err := src.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
func (b *TransferBatch) snapshot() []transfer.FileSource {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]transfer.FileSource, len(b.sources))
	for i, s := range b.sources {
		out[i] = s
	}
	return out
}

type OneOffHostHandle struct {
	TransferID string
	Code       string
	Ticket     string
	session    *app.OneOffSession
	ctx        context.Context
	batch      *TransferBatch
}
type OneOffSendSummary struct {
	TransferID string `json:"transfer_id"`
	Name       string `json:"name"`
	BytesSent  int64  `json:"bytes_sent"`
	SHA256     string `json:"sha256"`
	PathType   string `json:"path_type"`
	DurationMs int64  `json:"duration_ms"`
}

func (h *OneOffHostHandle) AwaitCompletion() (string, error) {
	if h == nil || h.session == nil {
		return "", errors.New("one-off session not initialized")
	}
	defer func() {
		if h.batch != nil {
			_ = h.batch.Close()
		}
	}()
	res, err := h.session.Wait(h.ctx)
	if err != nil {
		return "", err
	}
	summary := OneOffSendSummary{
		TransferID: h.TransferID,
		Name:       res.Manifest.Name,
		BytesSent:  res.BytesTransferred,
		SHA256:     res.SHA256,
		PathType:   res.PathType.String(),
		DurationMs: res.Duration.Milliseconds(),
	}
	raw, err := json.Marshal(summary)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
func (h *OneOffHostHandle) Close() error {
	if h == nil {
		return nil
	}
	var err error
	if h.session != nil {
		err = h.session.Close()
	}
	if h.batch != nil {
		_ = h.batch.Close()
	}
	return err
}

type localInterfaceEntry struct {
	IP        string `json:"ip"`
	Kind      string `json:"kind"`
	Interface string `json:"interface"`
}
type Engine struct {
	configDir   string
	stagingDir  string
	engine      *app.Engine
	listener    EventListener
	mu          sync.Mutex
	ctx         context.Context
	cancel      context.CancelFunc
	unsubEvents func()
	localIPs    []signaling.DirectIP
	started     bool
}

func NewEngine(configDir, stagingDir, configJSON string, listener EventListener) (*Engine, error) {
	if strings.TrimSpace(configDir) == "" {
		return nil, errors.New("configDir is required")
	}
	cfg, err := config.LoadDaemonConfig(configDir)
	if err != nil {
		cfg = config.DefaultDaemonConfig()
	}
	if cfg.BirthdaySockets == config.DefaultBirthdaySockets {
		cfg.BirthdaySockets = defaultMobileBirthdaySockets
	}
	if strings.TrimSpace(configJSON) != "" {
		if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
			return nil, fmt.Errorf("parse configJSON: %w", err)
		}
	}
	if strings.TrimSpace(stagingDir) != "" {
		cfg.OutputDir = stagingDir
	}
	cfg = cfg.WithDefaults()
	_ = config.SaveDaemonConfig(configDir, cfg)
	eng, err := app.NewEngine(configDir, cfg.OutputDir, cfg)
	if err != nil {
		return nil, err
	}
	return &Engine{
		configDir:  configDir,
		stagingDir: cfg.OutputDir,
		engine:     eng,
		listener:   listener,
	}, nil
}
func (e *Engine) SetFileSinkProvider(provider FileSinkProvider) {
	if provider == nil {
		e.engine.SetFileSinkProvider(nil)
		return
	}
	e.engine.SetFileSinkProvider(func() transfer.FileSink {
		return newFDFileSink(provider)
	})
}
func (e *Engine) Start() error {
	e.mu.Lock()
	if e.started {
		e.mu.Unlock()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.ctx = ctx
	e.cancel = cancel
	e.mu.Unlock()
	if err := e.engine.Start(ctx); err != nil {
		cancel()
		return err
	}
	ch, unsub := e.engine.Subscribe()
	e.mu.Lock()
	e.unsubEvents = unsub
	e.started = true
	e.mu.Unlock()
	go func() {
		for ev := range ch {
			if e.listener == nil {
				continue
			}
			raw, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			e.listener.OnEvent(string(raw))
		}
	}()
	return nil
}
func (e *Engine) Stop() error {
	e.mu.Lock()
	cancel := e.cancel
	unsub := e.unsubEvents
	e.cancel = nil
	e.unsubEvents = nil
	e.started = false
	e.mu.Unlock()
	signaling.SetDirectIPsProvider(nil)
	if unsub != nil {
		unsub()
	}
	if cancel != nil {
		cancel()
	}
	return e.engine.Stop()
}
func (e *Engine) SetLocalInterfaces(interfacesJSON string) error {
	var entries []localInterfaceEntry
	if strings.TrimSpace(interfacesJSON) != "" {
		if err := json.Unmarshal([]byte(interfacesJSON), &entries); err != nil {
			return fmt.Errorf("parse interfacesJSON: %w", err)
		}
	}
	parsed := make([]signaling.DirectIP, 0, len(entries))
	for _, item := range entries {
		ip := net.ParseIP(strings.TrimSpace(item.IP))
		if ip == nil {
			continue
		}
		if ip4 := ip.To4(); ip4 != nil {
			ip = ip4
		}
		var kind signaling.DirectIPKind
		switch strings.ToLower(strings.TrimSpace(item.Kind)) {
		case "p2p":
			kind = signaling.DirectIPP2P
		case "overlay_v4":
			kind = signaling.DirectIPOverlayV4
		case "overlay_v6":
			kind = signaling.DirectIPOverlayV6
		default:
			if ip.To4() == nil {
				kind = signaling.DirectIPOverlayV6
			} else if signaling.IsP2PIP(ip) {
				kind = signaling.DirectIPP2P
			} else if signaling.IsOverlayIP(ip) {
				kind = signaling.DirectIPOverlayV4
			} else {
				kind = signaling.DirectIPLAN
			}
		}
		parsed = append(parsed, signaling.DirectIP{
			IP:        ip,
			Kind:      kind,
			Interface: strings.TrimSpace(item.Interface),
		})
	}
	e.mu.Lock()
	e.localIPs = parsed
	e.mu.Unlock()
	signaling.SetDirectIPsProvider(func() []signaling.DirectIP {
		e.mu.Lock()
		defer e.mu.Unlock()
		out := make([]signaling.DirectIP, len(e.localIPs))
		copy(out, e.localIPs)
		return out
	})
	return nil
}
func (e *Engine) activeContext() context.Context {
	e.mu.Lock()
	ctx := e.ctx
	e.mu.Unlock()
	if ctx != nil {
		return ctx
	}
	return context.Background()
}
func (e *Engine) StatusJSON() string {
	raw, _ := json.Marshal(e.engine.Status())
	return string(raw)
}
func (e *Engine) PeersJSON() string {
	raw, _ := json.Marshal(e.engine.Peers())
	return string(raw)
}
func (e *Engine) RefreshPeersJSON() string {
	ctx, cancel := context.WithTimeout(e.activeContext(), 8*time.Second)
	defer cancel()
	raw, _ := json.Marshal(e.engine.RefreshPeers(ctx))
	return string(raw)
}
func (e *Engine) InboxJSON() string {
	raw, _ := json.Marshal(e.engine.Inbox())
	return string(raw)
}
func (e *Engine) TrustPeer(ticketOrID, name string, autoAccept bool) (string, error) {
	trimmed := strings.TrimSpace(ticketOrID)
	req := app.TrustRequest{
		Name:       strings.TrimSpace(name),
		AutoAccept: autoAccept,
	}
	if strings.HasPrefix(trimmed, peers.PairPrefix) || strings.HasPrefix(trimmed, peers.PairBinaryMagic) {
		req.Ticket = trimmed
	} else {
		req.IDOrName = trimmed
	}
	peer, err := e.engine.TrustPeer(req)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(peer)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
func (e *Engine) RemovePeer(idOrName string) error {
	return e.engine.RemovePeer(idOrName)
}
func (e *Engine) SetAutoAccept(idOrName string, enabled bool) error {
	return e.engine.SetAutoAccept(idOrName, enabled)
}

func (e *Engine) SetTrustTier(idOrName, tier string) error {
	return e.engine.SetTrustTier(idOrName, tier)
}

func (e *Engine) RespondTrustRequest(peerID string, accept bool) error {
	return e.engine.RespondTrustRequest(peerID, accept)
}

func (e *Engine) SendText(to, text string, isURL bool) (string, error) {
	res, err := e.engine.SendText(e.activeContext(), app.SendTextRequest{
		To:    to,
		Text:  text,
		IsURL: isURL,
	})
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func (e *Engine) Prewarm() {
	e.engine.Prewarm(e.activeContext())
}
func (e *Engine) NotifyNetworkChange() {
	e.engine.NotifyNetworkChange()
}

func (e *Engine) HostWebShare(batch *TransferBatch) (string, error) {
	if batch == nil || batch.Count() == 0 {
		return "", errors.New("no files in batch")
	}
	handle, err := e.engine.HostWebShare(e.activeContext(), batch.snapshot())
	if err != nil {
		return "", err
	}
	go func() {
		defer func() { _ = batch.Close() }()
		_, _ = handle.Wait(e.activeContext())
	}()
	raw, err := json.Marshal(map[string]string{
		"transfer_id": handle.TransferID,
		"code":        handle.Code,
		"url":         handle.URL,
	})
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func (e *Engine) RegisterPushEndpoint(provider, endpoint string) error {
	ctx, cancel := context.WithTimeout(e.activeContext(), 10*time.Second)
	defer cancel()
	return e.engine.RegisterPushEndpoint(ctx, provider, endpoint)
}

func (e *Engine) UnregisterPushEndpoint() error {
	ctx, cancel := context.WithTimeout(e.activeContext(), 10*time.Second)
	defer cancel()
	return e.engine.UnregisterPushEndpoint(ctx)
}

func (e *Engine) WakeAndWait(idleTimeoutSec int) error {
	if idleTimeoutSec <= 0 {
		idleTimeoutSec = 45
	}
	return e.engine.WakeAndWait(e.activeContext(), time.Duration(idleTimeoutSec)*time.Second)
}

func (e *Engine) CurrentBLEBeaconHex() string {
	return e.engine.CurrentBLEBeaconHex()
}

func (e *Engine) MatchBLEBeacon(hexToken string) string {
	return e.engine.MatchBLEBeacon(hexToken)
}

func (e *Engine) InjectDiscoveredEndpoint(peerFP, ip string, port int, source string) error {
	return e.engine.InjectDiscoveredEndpoint(peerFP, ip, port, source)
}
func (e *Engine) PairTicket() (string, error) {
	return e.engine.PairTicket()
}
func (e *Engine) SendBatch(to string, batch *TransferBatch, compress bool) (string, error) {
	if batch == nil {
		return "", errors.New("transfer batch is nil")
	}
	defer batch.Close()
	sources := batch.snapshot()
	if len(sources) == 0 {
		return "", errors.New("transfer batch is empty")
	}
	res, err := e.engine.SendSourcesToPeer(e.activeContext(), to, sources, compress)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
func (e *Engine) HostOneOffBatch(batch *TransferBatch, compress bool) (*OneOffHostHandle, error) {
	if batch == nil {
		return nil, errors.New("transfer batch is nil")
	}
	sources := batch.snapshot()
	if len(sources) == 0 {
		_ = batch.Close()
		return nil, errors.New("transfer batch is empty")
	}
	ctx := e.activeContext()
	sess, err := e.engine.HostOneOff(ctx, sources, compress)
	if err != nil {
		_ = batch.Close()
		return nil, err
	}
	return &OneOffHostHandle{
		TransferID: sess.TransferID,
		Code:       sess.Code,
		Ticket:     sess.Ticket,
		session:    sess,
		ctx:        ctx,
		batch:      batch,
	}, nil
}
func (e *Engine) JoinOneOff(codeOrTicket string) (string, error) {
	approve := func(_ context.Context, _ protocol.Manifest, _ string, _ transport.PathType, _ int64) (string, bool, error) {
		return e.stagingDir, true, nil
	}
	res, err := e.engine.JoinOneOff(e.activeContext(), codeOrTicket, approve)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
func (e *Engine) RespondInbox(id string, accept bool, destDir string) error {
	if strings.TrimSpace(destDir) == "" {
		destDir = e.stagingDir
	}
	return e.engine.RespondInbox(id, accept, destDir)
}
func (e *Engine) CancelTransfer(transferID string) error {
	return e.engine.CancelTransfer(transferID)
}
func (e *Engine) LoadConfigJSON() (string, error) {
	cfg, err := config.LoadDaemonConfig(e.configDir)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
func (e *Engine) SaveConfigJSON(configJSON string) error {
	cfg, err := config.LoadDaemonConfig(e.configDir)
	if err != nil {
		cfg = config.DefaultDaemonConfig()
	}
	if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
		return fmt.Errorf("parse configJSON: %w", err)
	}
	if e.stagingDir != "" {
		cfg.OutputDir = e.stagingDir
	}
	return e.engine.ReloadConfig(cfg.WithDefaults())
}
func EncodeCompactQRPayload(content string) []byte {
	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, peers.PairPrefix) {
		if t, err := peers.DecodePairTicket(trimmed); err == nil {
			if bin, err := peers.EncodePairTicketBinary(t); err == nil {
				return bin
			}
		}
	}
	if strings.HasPrefix(trimmed, signaling.OfferPrefix) {
		rawB64 := strings.TrimPrefix(trimmed, signaling.OfferPrefix)
		if dec, err := base64.RawURLEncoding.DecodeString(rawB64); err == nil && len(dec) > 0 {
			out := make([]byte, len(offerBinaryMagic)+len(dec))
			copy(out[:len(offerBinaryMagic)], offerBinaryMagic)
			copy(out[len(offerBinaryMagic):], dec)
			return out
		}
	}
	return []byte(trimmed)
}
func DecodeCompactQRPayload(raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", errors.New("empty qr payload")
	}
	if bytes.HasPrefix(raw, []byte(peers.PairBinaryMagic)) {
		t, err := peers.DecodePairTicketBinary(raw)
		if err != nil {
			return "", err
		}
		return peers.EncodePairTicket(t)
	}
	if bytes.HasPrefix(raw, []byte(offerBinaryMagic)) {
		payload := raw[len(offerBinaryMagic):]
		if len(payload) == 0 {
			return "", errors.New("empty binary offer payload")
		}
		ticket := signaling.OfferPrefix + base64.RawURLEncoding.EncodeToString(payload)
		if _, err := signaling.DecodeOffer(ticket); err != nil {
			return "", err
		}
		return ticket, nil
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return "", errors.New("empty qr text")
	}
	return text, nil
}

type ScannedPayload struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
	Name  string `json:"name,omitempty"`
}

func ClassifyScannedPayload(raw []byte) (string, error) {
	decoded, err := DecodeCompactQRPayload(raw)
	if err != nil {
		return "", err
	}
	res := ScannedPayload{Kind: "unknown", Value: decoded}
	if strings.HasPrefix(decoded, peers.PairPrefix) {
		t, err := peers.DecodePairTicket(decoded)
		if err != nil {
			return "", err
		}
		res.Kind = "pair"
		res.Name = t.Name
	} else if signaling.IsOfferTicket(decoded) {
		if _, err := signaling.DecodeOffer(decoded); err != nil {
			return "", err
		}
		res.Kind = "offer"
	} else if isLikelyOneOffCode(decoded) {
		res.Kind = "code"
		res.Value = strings.ToUpper(decoded)
	}
	out, err := json.Marshal(res)
	if err != nil {
		return "", err
	}
	return string(out), nil
}
func isLikelyOneOffCode(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) != 9 || s[4] != '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if i == 4 {
			continue
		}
		c := s[i]
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '2' && c <= '9')) {
			return false
		}
	}
	return true
}
