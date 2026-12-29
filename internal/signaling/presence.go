package signaling

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"fto/internal/crypto"
)

const (
	presenceTTL       = 45 * time.Second
	connectRequestTTL = 60 * time.Second
	maxClockSkew      = 60 * time.Second
)

type PresenceEntry struct {
	PeerID      string    `json:"peer_id"`
	Name        string    `json:"name"`
	Fingerprint string    `json:"fingerprint"`
	PublicKey   string    `json:"public_key"`
	Addrs       []string  `json:"addrs,omitempty"`
	Timestamp   int64     `json:"timestamp"`
	Signature   string    `json:"signature"`
	ExpiresAt   time.Time `json:"-"`
}

type ConnectRequest struct {
	FromPeerID string    `json:"from_peer_id"`
	Code       string    `json:"code"`
	Offer      *Offer    `json:"offer"`
	ExpiresAt  time.Time `json:"-"`
}

func PresenceSignPayload(peerID, fingerprint string, timestamp int64) []byte {
	return []byte(fmt.Sprintf("FTO-PRESENCE|%s|%s|%d", peerID, fingerprint, timestamp))
}

func InboxSignPayload(peerID string, timestamp int64) []byte {
	return []byte(fmt.Sprintf("FTO-INBOX|%s|%d", peerID, timestamp))
}

func (c *HTTPSignaler) RegisterPresence(ctx context.Context, id *crypto.Identity, name string, addrs []string) error {
	ts := time.Now().Unix()
	peerID := id.PeerID()
	fp := id.FingerprintBase64()
	sig := base64.RawURLEncoding.EncodeToString(id.Sign(PresenceSignPayload(peerID, fp, ts)))
	entry := PresenceEntry{
		PeerID:      peerID,
		Name:        name,
		Fingerprint: fp,
		PublicKey:   id.PublicKeyBase64(),
		Addrs:       addrs,
		Timestamp:   ts,
		Signature:   sig,
	}
	return c.postJSON(ctx, c.baseURL+"/v1/presence", entry)
}

func (c *HTTPSignaler) LookupPresence(ctx context.Context, ids []string) ([]PresenceEntry, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	q := url.Values{}
	q.Set("ids", strings.Join(ids, ","))
	var resp struct {
		Peers []PresenceEntry `json:"peers"`
	}
	if err := c.getJSON(ctx, c.baseURL+"/v1/presence?"+q.Encode(), &resp); err != nil {
		return nil, err
	}
	return resp.Peers, nil
}

func (c *HTTPSignaler) SendConnectRequest(ctx context.Context, targetPeerID string, req ConnectRequest) error {
	return c.postJSON(ctx, c.baseURL+"/v1/connect/"+url.PathEscape(targetPeerID), req)
}

func (c *HTTPSignaler) PollConnectRequests(ctx context.Context, id *crypto.Identity) ([]ConnectRequest, error) {
	ts := time.Now().Unix()
	peerID := id.PeerID()
	sig := base64.RawURLEncoding.EncodeToString(id.Sign(InboxSignPayload(peerID, ts)))

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/inbox/"+url.PathEscape(peerID), nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("X-FTO-Peer-ID", peerID)
	httpReq.Header.Set("X-FTO-Public-Key", id.PublicKeyBase64())
	httpReq.Header.Set("X-FTO-Timestamp", strconv.FormatInt(ts, 10))
	httpReq.Header.Set("X-FTO-Signature", sig)

	resp, err := c.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("signaling server returned %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var out struct {
		Requests []ConnectRequest `json:"requests"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxSignalBodyBytes)).Decode(&out); err != nil {
		return nil, err
	}
	return out.Requests, nil
}

func (s *SignalServer) handlePresence(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		var entry PresenceEntry
		if err := json.NewDecoder(io.LimitReader(r.Body, maxSignalBodyBytes)).Decode(&entry); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if entry.PeerID == "" || entry.Fingerprint == "" || entry.PublicKey == "" {
			http.Error(w, "missing peer fields", http.StatusBadRequest)
			return
		}
		now := time.Now()
		ts := time.Unix(entry.Timestamp, 0)
		if now.Sub(ts) > maxClockSkew || ts.Sub(now) > maxClockSkew {
			http.Error(w, "stale timestamp", http.StatusBadRequest)
			return
		}
		pubBytes, err := base64.RawURLEncoding.DecodeString(entry.PublicKey)
		if err != nil || len(pubBytes) != ed25519.PublicKeySize {
			http.Error(w, "invalid public key", http.StatusBadRequest)
			return
		}
		sigBytes, err := base64.RawURLEncoding.DecodeString(entry.Signature)
		if err != nil || !crypto.VerifySignature(ed25519.PublicKey(pubBytes), PresenceSignPayload(entry.PeerID, entry.Fingerprint, entry.Timestamp), sigBytes) {
			http.Error(w, "invalid signature", http.StatusUnauthorized)
			return
		}
		entry.ExpiresAt = now.Add(presenceTTL)
		s.mu.Lock()
		s.presence[entry.PeerID] = &entry
		s.mu.Unlock()
		w.WriteHeader(http.StatusOK)

	case http.MethodGet:
		idsParam := strings.TrimSpace(r.URL.Query().Get("ids"))
		if idsParam == "" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"peers":[]}`))
			return
		}
		now := time.Now()
		want := strings.Split(idsParam, ",")
		out := make([]PresenceEntry, 0, len(want))
		s.mu.RLock()
		for _, id := range want {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			if subs := s.peerSubs[id]; len(subs) > 0 {
				out = append(out, subs[len(subs)-1].presence)
				continue
			}
			if e, ok := s.presence[id]; ok && now.Before(e.ExpiresAt) {
				out = append(out, *e)
			}
		}
		s.mu.RUnlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"peers": out})

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *SignalServer) handleConnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	targetID := strings.TrimPrefix(r.URL.Path, "/v1/connect/")
	if targetID == "" || strings.Contains(targetID, "/") {
		http.Error(w, "invalid target peer id", http.StatusBadRequest)
		return
	}
	var req ConnectRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, maxSignalBodyBytes)).Decode(&req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	if req.FromPeerID == "" || req.Offer == nil {
		http.Error(w, "missing from_peer_id or offer", http.StatusBadRequest)
		return
	}
	if err := validateOffer(req.Offer); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	req.ExpiresAt = time.Now().Add(connectRequestTTL)
	s.mu.RLock()
	subs := append([]*peerWSConn(nil), s.peerSubs[targetID]...)
	s.mu.RUnlock()
	delivered := false
	if len(subs) > 0 {
		if raw, merr := json.Marshal(&req); merr == nil {
			for _, sub := range subs {
				wctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
				werr := sub.conn.Write(wctx, websocket.MessageText, raw)
				cancel()
				if werr == nil {
					delivered = true
				}
			}
		}
	}
	if !delivered {
		s.mu.Lock()
		s.inbox[targetID] = append(s.inbox[targetID], &req)
		s.mu.Unlock()
	}
	w.WriteHeader(http.StatusCreated)
}

func verifyInboxAuth(r *http.Request, peerID string) (string, int, string) {
	hdrPeer := r.Header.Get("X-FTO-Peer-ID")
	hdrPub := r.Header.Get("X-FTO-Public-Key")
	hdrTS := r.Header.Get("X-FTO-Timestamp")
	hdrSig := r.Header.Get("X-FTO-Signature")
	if hdrPeer != peerID || hdrPub == "" || hdrTS == "" || hdrSig == "" {
		return "", http.StatusUnauthorized, "unauthorized"
	}
	tsInt, err := strconv.ParseInt(hdrTS, 10, 64)
	if err != nil {
		return "", http.StatusBadRequest, "invalid timestamp"
	}
	now := time.Now()
	ts := time.Unix(tsInt, 0)
	if now.Sub(ts) > maxClockSkew || ts.Sub(now) > maxClockSkew {
		return "", http.StatusUnauthorized, "stale timestamp"
	}
	pubBytes, err := base64.RawURLEncoding.DecodeString(hdrPub)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return "", http.StatusUnauthorized, "invalid public key"
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(hdrSig)
	if err != nil || !crypto.VerifySignature(ed25519.PublicKey(pubBytes), InboxSignPayload(peerID, tsInt), sigBytes) {
		return "", http.StatusUnauthorized, "invalid signature"
	}
	return hdrPub, http.StatusOK, ""
}

func (s *SignalServer) handleInbox(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	peerID := strings.TrimPrefix(r.URL.Path, "/v1/inbox/")
	if peerID == "" || strings.Contains(peerID, "/") {
		http.Error(w, "invalid peer id", http.StatusBadRequest)
		return
	}
	if _, status, errMsg := verifyInboxAuth(r, peerID); errMsg != "" {
		http.Error(w, errMsg, status)
		return
	}
	now := time.Now()

	s.mu.Lock()
	queued := s.inbox[peerID]
	delete(s.inbox, peerID)
	s.mu.Unlock()

	out := make([]ConnectRequest, 0, len(queued))
	for _, q := range queued {
		if now.Before(q.ExpiresAt) {
			out = append(out, *q)
		}
	}
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(map[string]any{"requests": out}); err != nil {
		http.Error(w, "encode error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(buf.Bytes())
}

type TrustEvent struct {
	Action        string   `json:"action"`
	FromPeerID    string   `json:"from_peer_id"`
	FromName      string   `json:"from_name,omitempty"`
	FromPublicKey string   `json:"from_public_key,omitempty"`
	FromAddrs     []string `json:"from_addrs,omitempty"`
	ToPeerID      string   `json:"to_peer_id"`
	Timestamp     int64    `json:"timestamp"`
	Signature     string   `json:"signature"`
}

func TrustEventSignPayload(ev TrustEvent) []byte {
	return []byte(fmt.Sprintf("fto-trust-v1|%s|%s|%s|%s|%d", ev.Action, ev.FromPeerID, ev.ToPeerID, ev.FromName, ev.Timestamp))
}

func SignTrustEvent(id *crypto.Identity, action, toPeerID, fromName string) TrustEvent {
	ev := TrustEvent{
		Action:        action,
		FromPeerID:    id.PeerID(),
		FromName:      fromName,
		FromPublicKey: id.PublicKeyBase64(),
		ToPeerID:      toPeerID,
		Timestamp:     time.Now().Unix(),
	}
	ev.Signature = base64.RawURLEncoding.EncodeToString(id.Sign(TrustEventSignPayload(ev)))
	return ev
}

func VerifyTrustEvent(ev TrustEvent) bool {
	pubBytes, err := base64.RawURLEncoding.DecodeString(ev.FromPublicKey)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return false
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(ev.Signature)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return false
	}
	return crypto.VerifySignature(ed25519.PublicKey(pubBytes), TrustEventSignPayload(ev), sigBytes)
}

func (c *HTTPSignaler) SendTrustEvent(ctx context.Context, ev TrustEvent) error {
	return c.postJSON(ctx, c.baseURL+"/v1/trust/send", ev)
}

func (c *HTTPSignaler) PollTrustEvents(ctx context.Context, id *crypto.Identity) ([]TrustEvent, error) {
	ts := time.Now().Unix()
	peerID := id.PeerID()
	sig := base64.RawURLEncoding.EncodeToString(id.Sign(InboxSignPayload(peerID, ts)))

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/trust/inbox/"+url.PathEscape(peerID), nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("X-FTO-Peer-ID", peerID)
	httpReq.Header.Set("X-FTO-Public-Key", id.PublicKeyBase64())
	httpReq.Header.Set("X-FTO-Timestamp", strconv.FormatInt(ts, 10))
	httpReq.Header.Set("X-FTO-Signature", sig)

	resp, err := c.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("signaling server returned %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var out struct {
		Events []TrustEvent `json:"events"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxSignalBodyBytes)).Decode(&out); err != nil {
		return nil, err
	}
	return out.Events, nil
}
