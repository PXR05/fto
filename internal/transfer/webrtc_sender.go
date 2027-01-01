package transfer

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/pion/webrtc/v4"

	"fto/internal/config"
	"fto/internal/protocol"
	"fto/internal/signaling"
)

const (
	DefaultWebReceiverBaseURL = "https://fto.pxr0.dev/r/"
	webChunkSize              = 64 * 1024
	webBufLowThreshold        = 512 * 1024
	webBufHighWaterMark       = 1 << 20
)

type WebShareFileMeta struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type WebShareMeta struct {
	SenderName string             `json:"senderName"`
	Files      []WebShareFileMeta `json:"files"`
	TotalBytes int64              `json:"totalBytes"`
}

type WebShareAccept struct {
	Accepted bool `json:"accepted"`
}

type WebShareFileDone struct {
	FileIndex int    `json:"fileIndex"`
	SHA256    string `json:"sha256"`
}

type WebShareComplete struct {
	OK       bool `json:"ok"`
	Verified bool `json:"verified"`
}

type webSignalMsg struct {
	Type      string                   `json:"type"`
	SDP       string                   `json:"sdp,omitempty"`
	Candidate *webrtc.ICECandidateInit `json:"candidate,omitempty"`
}

type WebShareSession struct {
	Code string
	URL  string

	key        []byte
	deviceName string
	sources    []FileSource
	reporter   Reporter
	ws         *websocket.Conn
	pc         *webrtc.PeerConnection

	closeOnce sync.Once
	closed    chan struct{}
	sendSeq   atomic.Uint64
}

func toWebSocketSignalURL(base string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasPrefix(b, "https://") {
		return "wss://" + strings.TrimPrefix(b, "https://")
	}
	if strings.HasPrefix(b, "http://") {
		return "ws://" + strings.TrimPrefix(b, "http://")
	}
	return b
}

func HostWebShare(
	ctx context.Context,
	cfg config.Config,
	deviceName string,
	sources []FileSource,
	reporter Reporter,
) (*WebShareSession, error) {
	return HostWebShareWithBaseURL(ctx, cfg, DefaultWebReceiverBaseURL, deviceName, sources, reporter)
}

func HostWebShareWithBaseURL(
	ctx context.Context,
	cfg config.Config,
	receiverBaseURL string,
	deviceName string,
	sources []FileSource,
	reporter Reporter,
) (*WebShareSession, error) {
	if len(sources) == 0 {
		return nil, errors.New("no files selected")
	}
	if strings.TrimSpace(cfg.SignalURL) == "" {
		return nil, errors.New("signal URL is required for web link sharing")
	}
	code := signaling.GenerateCode()
	key, keyB64, err := GenerateWebShareKey()
	if err != nil {
		return nil, err
	}

	wsURL := fmt.Sprintf("%s/v1/web/%s?role=sender", toWebSocketSignalURL(cfg.SignalURL), strings.ToLower(code))
	dialCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(dialCtx, wsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("connect web signaling: %w", err)
	}
	ws.SetReadLimit(64 * 1024)

	var iceServers []webrtc.ICEServer
	if len(cfg.STUNServers) > 0 {
		iceServers = append(iceServers, webrtc.ICEServer{URLs: cfg.STUNServers})
	} else {
		iceServers = append(iceServers, webrtc.ICEServer{URLs: []string{"stun:stun.l.google.com:19302"}})
	}
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{ICEServers: iceServers})
	if err != nil {
		_ = ws.Close(websocket.StatusInternalError, "webrtc init failed")
		return nil, fmt.Errorf("create peer connection: %w", err)
	}

	base := strings.TrimSpace(receiverBaseURL)
	if base == "" {
		base = DefaultWebReceiverBaseURL
	}
	shareURL := base + "#" + code + "." + keyB64

	return &WebShareSession{
		Code:       code,
		URL:        shareURL,
		key:        key,
		deviceName: deviceName,
		sources:    sources,
		reporter:   reporter,
		ws:         ws,
		pc:         pc,
		closed:     make(chan struct{}),
	}, nil
}

func (s *WebShareSession) Close() error {
	var firstErr error
	s.closeOnce.Do(func() {
		close(s.closed)
		if s.pc != nil {
			if err := s.pc.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if s.ws != nil {
			if err := s.ws.Close(websocket.StatusNormalClosure, "closed"); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	})
	return firstErr
}

func (s *WebShareSession) sendSignal(ctx context.Context, msg webSignalMsg) error {
	raw, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return s.ws.Write(ctx, websocket.MessageText, raw)
}

func (s *WebShareSession) Wait(ctx context.Context) (*Result, error) {
	defer s.Close()

	ordered := true
	dc, err := s.pc.CreateDataChannel("fto-transfer", &webrtc.DataChannelInit{Ordered: &ordered})
	if err != nil {
		return nil, err
	}
	dc.SetBufferedAmountLowThreshold(webBufLowThreshold)

	dcOpen := make(chan struct{})
	var dcOpenOnce sync.Once
	dc.OnOpen(func() {
		dcOpenOnce.Do(func() { close(dcOpen) })
	})

	lowCh := make(chan struct{}, 1)
	dc.OnBufferedAmountLow(func() {
		select {
		case lowCh <- struct{}{}:
		default:
		}
	})

	type incomingFrame struct {
		ftype byte
		data  []byte
		err   error
	}
	frameCh := make(chan incomingFrame, 16)
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		if len(msg.Data) == 0 {
			return
		}
		ftype, _, plain, derr := DecryptWebFrame(s.key, WebDirBrowserToSender, msg.Data)
		if derr != nil {
			frameCh <- incomingFrame{err: derr}
			return
		}
		frameCh <- incomingFrame{ftype: ftype, data: plain}
	})

	var offerSent atomic.Bool
	s.pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil || !offerSent.Load() {
			return
		}
		init := c.ToJSON()
		_ = s.sendSignal(ctx, webSignalMsg{Type: "candidate", Candidate: &init})
	})

	sigErr := make(chan error, 1)
	go func() {
		for {
			_, raw, rerr := s.ws.Read(ctx)
			if rerr != nil {
				select {
				case <-dcOpen:
					return
				default:
					sigErr <- rerr
					return
				}
			}
			var msg webSignalMsg
			if json.Unmarshal(raw, &msg) != nil {
				continue
			}
			switch msg.Type {
			case "peer_joined":
				if offerSent.CompareAndSwap(false, true) {
					offer, oerr := s.pc.CreateOffer(nil)
					if oerr != nil {
						sigErr <- oerr
						return
					}
					if serr := s.pc.SetLocalDescription(offer); serr != nil {
						sigErr <- serr
						return
					}
					if serr := s.sendSignal(ctx, webSignalMsg{Type: "offer", SDP: offer.SDP}); serr != nil {
						sigErr <- serr
						return
					}
				}
			case "answer":
				if msg.SDP != "" {
					if serr := s.pc.SetRemoteDescription(webrtc.SessionDescription{
						Type: webrtc.SDPTypeAnswer,
						SDP:  msg.SDP,
					}); serr != nil {
						sigErr <- serr
						return
					}
				}
			case "candidate":
				if msg.Candidate != nil {
					_ = s.pc.AddICECandidate(*msg.Candidate)
				}
			case "bye":
				sigErr <- errors.New("browser receiver closed session")
				return
			}
		}
	}()

	select {
	case <-dcOpen:
	case err := <-sigErr:
		return nil, err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.closed:
		return nil, context.Canceled
	}

	var totalBytes int64
	meta := WebShareMeta{
		SenderName: s.deviceName,
		Files:      make([]WebShareFileMeta, 0, len(s.sources)),
	}
	for _, src := range s.sources {
		totalBytes += src.Size()
		meta.Files = append(meta.Files, WebShareFileMeta{Name: src.RelPath(), Size: src.Size()})
	}
	meta.TotalBytes = totalBytes
	manifest := protocol.Manifest{
		Name:      meta.Files[0].Name,
		TotalSize: totalBytes,
	}
	if len(meta.Files) > 1 {
		manifest.Name = fmt.Sprintf("%d files", len(meta.Files))
	}

	if err := s.sendEncrypted(dc, WebFrameMeta, mustJSON(meta)); err != nil {
		return nil, err
	}
	if s.reporter != nil {
		s.reporter.Report(Progress{
			State:      StateWaitingApproval,
			TotalBytes: totalBytes,
			Manifest:   &manifest,
		})
	}

	select {
	case f := <-frameCh:
		if f.err != nil {
			return nil, fmt.Errorf("invalid receiver frame: %w", f.err)
		}
		if f.ftype != WebFrameAccept {
			return nil, errors.New("unexpected receiver response")
		}
		var acc WebShareAccept
		if err := json.Unmarshal(f.data, &acc); err != nil {
			return nil, err
		}
		if !acc.Accepted {
			if s.reporter != nil {
				s.reporter.Report(Progress{State: StateRejected, TotalBytes: totalBytes, Manifest: &manifest})
			}
			return nil, ErrTransferRejected
		}
	case <-ctx.Done():
		if s.reporter != nil {
			s.reporter.Report(Progress{State: StateCancelled, TotalBytes: totalBytes, Manifest: &manifest})
		}
		return nil, ctx.Err()
	case <-s.closed:
		if s.reporter != nil {
			s.reporter.Report(Progress{State: StateCancelled, TotalBytes: totalBytes, Manifest: &manifest})
		}
		return nil, context.Canceled
	}

	startedAt := time.Now()
	tracker := NewSpeedTracker(0)
	var sentBytes int64
	var lastSHA string
	buf := make([]byte, 4+webChunkSize)

	for fileIdx, src := range s.sources {
		rc, err := src.Open()
		if err != nil {
			return nil, err
		}
		h := sha256.New()
		binary.BigEndian.PutUint32(buf[0:4], uint32(fileIdx))
		for {
			n, rerr := rc.Read(buf[4:])
			if n > 0 {
				if err := s.waitBackpressure(ctx, dc, lowCh); err != nil {
					_ = rc.Close()
					return nil, err
				}
				if err := s.sendEncrypted(dc, WebFrameChunk, buf[:4+n]); err != nil {
					_ = rc.Close()
					return nil, err
				}
				h.Write(buf[4 : 4+n])
				sentBytes += int64(n)
				if s.reporter != nil {
					speed, eta := tracker.Update(sentBytes, totalBytes)
					s.reporter.Report(Progress{
						State:            StateTransferring,
						BytesTransferred: sentBytes,
						TotalBytes:       totalBytes,
						SpeedBytesPerSec: speed,
						ETA:              eta,
						Manifest:         &manifest,
					})
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				_ = rc.Close()
				return nil, rerr
			}
		}
		_ = rc.Close()
		lastSHA = hex.EncodeToString(h.Sum(nil))
		if err := s.sendEncrypted(dc, WebFrameFileDone, mustJSON(WebShareFileDone{
			FileIndex: fileIdx,
			SHA256:    lastSHA,
		})); err != nil {
			return nil, err
		}
	}

	if s.reporter != nil {
		s.reporter.Report(Progress{
			State:            StateVerifying,
			BytesTransferred: sentBytes,
			TotalBytes:       totalBytes,
			Manifest:         &manifest,
		})
	}

	select {
	case f := <-frameCh:
		if f.err != nil {
			return nil, f.err
		}
		if f.ftype == WebFrameError {
			return nil, fmt.Errorf("receiver error: %s", string(f.data))
		}
		if f.ftype == WebFrameComplete {
			var comp WebShareComplete
			if err := json.Unmarshal(f.data, &comp); err == nil && !comp.Verified {
				return nil, ErrChecksumMismatch
			}
		}
	case <-time.After(15 * time.Second):
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	dur := time.Since(startedAt)
	if s.reporter != nil {
		s.reporter.Report(Progress{
			State:            StateCompleted,
			BytesTransferred: sentBytes,
			TotalBytes:       totalBytes,
			SHA256:           lastSHA,
			Manifest:         &manifest,
		})
	}
	return &Result{
		Manifest:         manifest,
		BytesTransferred: sentBytes,
		SHA256:           lastSHA,
		Duration:         dur,
	}, nil
}

func (s *WebShareSession) sendEncrypted(dc *webrtc.DataChannel, frameType byte, plain []byte) error {
	seq := s.sendSeq.Add(1)
	frame, err := EncryptWebFrame(s.key, WebDirSenderToBrowser, seq, frameType, plain)
	if err != nil {
		return err
	}
	return dc.Send(frame)
}

func (s *WebShareSession) waitBackpressure(ctx context.Context, dc *webrtc.DataChannel, lowCh <-chan struct{}) error {
	for dc.BufferedAmount() > webBufHighWaterMark {
		select {
		case <-lowCh:
		case <-time.After(50 * time.Millisecond):
		case <-ctx.Done():
			return ctx.Err()
		case <-s.closed:
			return context.Canceled
		}
	}
	return nil
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
