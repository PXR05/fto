package signaling

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"fto/internal/crypto"
)

var ErrWebSocketUnsupported = errors.New("websocket not supported by signaling server")

type peerWSConn struct {
	conn     *websocket.Conn
	presence PresenceEntry
}

func httpToWSURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	switch strings.ToLower(u.Scheme) {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	case "ws", "wss":
	default:
		return "", errors.New("unsupported signaling url scheme")
	}
	return u.String(), nil
}

func (c *HTTPSignaler) SetWaitAnswerDelay(d time.Duration) {
	c.waitAnswerDelay = d
}

func (c *HTTPSignaler) SetWSPingInterval(d time.Duration) {
	c.wsPingInterval = d
}

func (c *HTTPSignaler) waitAnswerWS(ctx context.Context, code string) (*Answer, error) {
	wsURL, err := httpToWSURL(c.sessionURL(code, "ws"))
	if err != nil {
		return nil, err
	}
	conn, resp, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		if resp != nil && (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusUpgradeRequired || resp.StatusCode == http.StatusNotImplemented) {
			return nil, ErrWebSocketUnsupported
		}
		return nil, err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(maxSignalBodyBytes)

	pingDone := make(chan struct{})
	defer close(pingDone)
	if c.wsPingInterval > 0 {
		go func() {
			t := time.NewTicker(c.wsPingInterval)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-pingDone:
					return
				case <-t.C:
					wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
					werr := conn.Write(wctx, websocket.MessageText, []byte("ping"))
					cancel()
					if werr != nil {
						return
					}
				}
			}
		}()
	}

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return nil, err
		}
		if string(data) == "pong" {
			continue
		}
		var ans Answer
		if err := json.Unmarshal(data, &ans); err != nil {
			return nil, err
		}
		_ = conn.Close(websocket.StatusNormalClosure, "ok")
		return &ans, nil
	}
}

func (c *HTTPSignaler) WatchPeer(ctx context.Context, id *crypto.Identity, name string, addrs []string, onConnect func(ConnectRequest)) error {
	return c.WatchPeerWithTrust(ctx, id, name, addrs, onConnect, nil)
}

func (c *HTTPSignaler) WatchPeerWithTrust(ctx context.Context, id *crypto.Identity, name string, addrs []string, onConnect func(ConnectRequest), onTrust func(TrustEvent)) error {
	peerID := id.PeerID()
	ts := time.Now().Unix()
	sig := base64.RawURLEncoding.EncodeToString(id.Sign(InboxSignPayload(peerID, ts)))

	wsURL, err := httpToWSURL(c.baseURL + "/v1/ws/" + url.PathEscape(peerID))
	if err != nil {
		return err
	}
	headers := http.Header{}
	headers.Set("X-FTO-Peer-ID", peerID)
	headers.Set("X-FTO-Public-Key", id.PublicKeyBase64())
	headers.Set("X-FTO-Timestamp", strconv.FormatInt(ts, 10))
	headers.Set("X-FTO-Signature", sig)
	headers.Set("X-FTO-Fingerprint", id.FingerprintBase64())
	if name != "" {
		headers.Set("X-FTO-Device-Name", name)
	}
	if len(addrs) > 0 {
		headers.Set("X-FTO-Addrs", strings.Join(addrs, ","))
	}

	conn, resp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: headers,
	})
	if err != nil {
		if resp != nil && (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusUpgradeRequired || resp.StatusCode == http.StatusNotImplemented) {
			return ErrWebSocketUnsupported
		}
		return err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(maxSignalBodyBytes)

	pingDone := make(chan struct{})
	defer close(pingDone)
	if c.wsPingInterval > 0 {
		go func() {
			t := time.NewTicker(c.wsPingInterval)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-pingDone:
					return
				case <-t.C:
					wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
					werr := conn.Write(wctx, websocket.MessageText, []byte("ping"))
					cancel()
					if werr != nil {
						return
					}
				}
			}
		}()
	}

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		if string(data) == "pong" {
			continue
		}
		var env struct {
			Kind       string      `json:"kind"`
			TrustEvent *TrustEvent `json:"trust_event"`
		}
		if err := json.Unmarshal(data, &env); err == nil && env.Kind == "trust_event" && env.TrustEvent != nil {
			if onTrust != nil {
				onTrust(*env.TrustEvent)
			}
			continue
		}
		var req ConnectRequest
		if err := json.Unmarshal(data, &req); err != nil {
			continue
		}
		if req.FromPeerID != "" && req.Offer != nil && onConnect != nil {
			onConnect(req)
		}
	}
}

func (s *SignalServer) handleSessionWS(w http.ResponseWriter, r *http.Request, code string) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.mu.RLock()
	entry, ok := s.sessions[code]
	var existingAns *Answer
	if ok && time.Now().Before(entry.expiresAt) {
		existingAns = entry.answer
	}
	s.mu.RUnlock()
	if !ok || time.Now().After(entry.expiresAt) {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}

	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()

	if existingAns != nil {
		if raw, merr := json.Marshal(existingAns); merr == nil {
			wctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			_ = conn.Write(wctx, websocket.MessageText, raw)
			cancel()
		}
		_ = conn.Close(websocket.StatusNormalClosure, "answer delivered")
		return
	}

	s.mu.Lock()
	s.answerSubs[code] = append(s.answerSubs[code], conn)
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		subs := s.answerSubs[code]
		for i, c := range subs {
			if c == conn {
				s.answerSubs[code] = append(subs[:i], subs[i+1:]...)
				break
			}
		}
		if len(s.answerSubs[code]) == 0 {
			delete(s.answerSubs, code)
		}
		s.mu.Unlock()
	}()

	for {
		_, data, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		if string(data) == "ping" {
			wctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			_ = conn.Write(wctx, websocket.MessageText, []byte("pong"))
			cancel()
		}
	}
}

func (s *SignalServer) handlePeerWS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	peerID := strings.TrimPrefix(r.URL.Path, "/v1/ws/")
	if peerID == "" || strings.Contains(peerID, "/") {
		http.Error(w, "invalid peer id", http.StatusBadRequest)
		return
	}
	pubKey, status, errMsg := verifyInboxAuth(r, peerID)
	if errMsg != "" {
		http.Error(w, errMsg, status)
		return
	}

	fp := r.Header.Get("X-FTO-Fingerprint")
	if fp == "" {
		fp = peerID
	}
	name := r.Header.Get("X-FTO-Device-Name")
	var addrs []string
	if rawAddrs := r.Header.Get("X-FTO-Addrs"); rawAddrs != "" {
		for a := range strings.SplitSeq(rawAddrs, ",") {
			a = strings.TrimSpace(a)
			if a != "" {
				addrs = append(addrs, a)
			}
		}
	}

	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()

	sub := &peerWSConn{
		conn: conn,
		presence: PresenceEntry{
			PeerID:      peerID,
			Name:        name,
			Fingerprint: fp,
			PublicKey:   pubKey,
			Addrs:       addrs,
			Timestamp:   time.Now().Unix(),
		},
	}

	now := time.Now()
	s.mu.Lock()
	s.peerSubs[peerID] = append(s.peerSubs[peerID], sub)
	queued := s.inbox[peerID]
	delete(s.inbox, peerID)
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		subs := s.peerSubs[peerID]
		for i, c := range subs {
			if c == sub {
				s.peerSubs[peerID] = append(subs[:i], subs[i+1:]...)
				break
			}
		}
		if len(s.peerSubs[peerID]) == 0 {
			delete(s.peerSubs, peerID)
		}
		s.mu.Unlock()
	}()

	for _, q := range queued {
		if now.Before(q.ExpiresAt) {
			if raw, merr := json.Marshal(q); merr == nil {
				wctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
				werr := conn.Write(wctx, websocket.MessageText, raw)
				cancel()
				if werr != nil {
					break
				}
			}
		}
	}

	for {
		_, data, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		if string(data) == "ping" {
			wctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			_ = conn.Write(wctx, websocket.MessageText, []byte("pong"))
			cancel()
		}
	}
}
