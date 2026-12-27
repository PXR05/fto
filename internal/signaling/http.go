package signaling

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	maxSignalBodyBytes     = 64 * 1024
	defaultWaitAnswerDelay = 2 * time.Second
	defaultWSPingInterval  = 55 * time.Second
)

type HTTPSignaler struct {
	baseURL         string
	client          *http.Client
	waitAnswerDelay time.Duration
	wsPingInterval  time.Duration
}

func NewHTTPSignaler(baseURL string) *HTTPSignaler {
	return &HTTPSignaler{
		baseURL:         strings.TrimRight(baseURL, "/"),
		client:          &http.Client{Timeout: 10 * time.Second},
		waitAnswerDelay: defaultWaitAnswerDelay,
		wsPingInterval:  defaultWSPingInterval,
	}
}

func (c *HTTPSignaler) sessionURL(code, kind string) string {
	return c.baseURL + "/sessions/" + NormalizeCode(code) + "/" + kind
}

func (c *HTTPSignaler) PublishOffer(ctx context.Context, code string, offer *Offer) error {
	return c.postJSON(ctx, c.sessionURL(code, "offer"), offer)
}

func (c *HTTPSignaler) FetchOffer(ctx context.Context, code string) (*Offer, error) {
	var offer Offer
	if err := c.getJSON(ctx, c.sessionURL(code, "offer"), &offer); err != nil {
		return nil, err
	}
	return &offer, nil
}

func (c *HTTPSignaler) PublishAnswer(ctx context.Context, code string, answer *Answer) error {
	return c.postJSON(ctx, c.sessionURL(code, "answer"), answer)
}

func (c *HTTPSignaler) WaitAnswer(ctx context.Context, code string) (*Answer, error) {
	if c.waitAnswerDelay > 0 {
		delayTimer := time.NewTimer(c.waitAnswerDelay)
		select {
		case <-ctx.Done():
			delayTimer.Stop()
			return nil, ctx.Err()
		case <-delayTimer.C:
		}
	}
	ans, err := c.waitAnswerWS(ctx, code)
	if err == nil {
		return ans, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return c.waitAnswerPoll(ctx, code)
}

func (c *HTTPSignaler) waitAnswerPoll(ctx context.Context, code string) (*Answer, error) {
	delay := 500 * time.Millisecond
	const maxDelay = 3 * time.Second
	timer := time.NewTimer(delay)
	defer timer.Stop()

	for {
		var answer Answer
		err := c.getJSON(ctx, c.sessionURL(code, "answer"), &answer)
		if err == nil {
			return &answer, nil
		}
		if err != ErrSessionNotFound {
			return nil, err
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(delay)
		if delay < maxDelay {
			delay *= 2
			if delay > maxDelay {
				delay = maxDelay
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

func (c *HTTPSignaler) Close() error {
	c.client.CloseIdleConnections()
	return nil
}

func (c *HTTPSignaler) postJSON(ctx context.Context, url string, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
		return nil
	case http.StatusConflict:
		return ErrSessionConflict
	case http.StatusNotFound:
		return ErrSessionNotFound
	default:
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("signaling server returned %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
}

func (c *HTTPSignaler) getJSON(ctx context.Context, url string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		return json.NewDecoder(io.LimitReader(resp.Body, maxSignalBodyBytes)).Decode(out)
	case http.StatusNotFound:
		return ErrSessionNotFound
	case http.StatusConflict:
		return ErrSessionConflict
	default:
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("signaling server returned %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
}

type signalEntry struct {
	offer     *Offer
	answer    *Answer
	expiresAt time.Time
}

type SignalServer struct {
	ttl        time.Duration
	mu         sync.RWMutex
	sessions   map[string]*signalEntry
	presence   map[string]*PresenceEntry
	inbox      map[string][]*ConnectRequest
	answerSubs map[string][]*websocket.Conn
	peerSubs   map[string][]*peerWSConn
	server     *http.Server
	stopOnce   sync.Once
	stopCh     chan struct{}
}

func NewSignalServer(addr string, ttl time.Duration) *SignalServer {
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	s := &SignalServer{
		ttl:        ttl,
		sessions:   make(map[string]*signalEntry),
		presence:   make(map[string]*PresenceEntry),
		inbox:      make(map[string][]*ConnectRequest),
		answerSubs: make(map[string][]*websocket.Conn),
		peerSubs:   make(map[string][]*peerWSConn),
		stopCh:     make(chan struct{}),
	}
	s.server = &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go s.sweepLoop()
	return s
}

func (s *SignalServer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("/sessions/", s.handleSession)
	mux.HandleFunc("/v1/presence", s.handlePresence)
	mux.HandleFunc("/v1/connect/", s.handleConnect)
	mux.HandleFunc("/v1/inbox/", s.handleInbox)
	mux.HandleFunc("/v1/ws/", s.handlePeerWS)
	return mux
}

func (s *SignalServer) ListenAndServe() error {
	return s.server.ListenAndServe()
}

func (s *SignalServer) Shutdown(ctx context.Context) error {
	s.stopOnce.Do(func() { close(s.stopCh) })
	return s.server.Shutdown(ctx)
}

func (s *SignalServer) sweepLoop() {
	interval := s.ttl / 2
	if interval > time.Minute {
		interval = time.Minute
	}
	if interval < 100*time.Millisecond {
		interval = 100 * time.Millisecond
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case now := <-t.C:
			s.mu.Lock()
			for k, v := range s.sessions {
				if now.After(v.expiresAt) {
					delete(s.sessions, k)
				}
			}
			for k, v := range s.presence {
				if now.After(v.ExpiresAt) {
					delete(s.presence, k)
				}
			}
			for k, list := range s.inbox {
				kept := list[:0]
				for _, item := range list {
					if now.Before(item.ExpiresAt) {
						kept = append(kept, item)
					}
				}
				if len(kept) == 0 {
					delete(s.inbox, k)
				} else {
					s.inbox[k] = kept
				}
			}
			s.mu.Unlock()
		}
	}
}

func (s *SignalServer) handleSession(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/sessions/"), "/")
	if len(parts) != 2 || parts[0] == "" {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	code := NormalizeCode(parts[0])
	kind := parts[1]

	switch kind {
	case "offer":
		s.handleOffer(w, r, code)
	case "answer":
		s.handleAnswer(w, r, code)
	case "ws":
		s.handleSessionWS(w, r, code)
	default:
		http.Error(w, "unknown resource", http.StatusNotFound)
	}
}

func (s *SignalServer) handleOffer(w http.ResponseWriter, r *http.Request, code string) {
	switch r.Method {
	case http.MethodPost:
		var offer Offer
		if err := json.NewDecoder(io.LimitReader(r.Body, maxSignalBodyBytes)).Decode(&offer); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if err := validateOffer(&offer); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		if existing, ok := s.sessions[code]; ok && time.Now().Before(existing.expiresAt) {
			s.mu.Unlock()
			http.Error(w, "session already exists", http.StatusConflict)
			return
		}
		s.sessions[code] = &signalEntry{
			offer:     &offer,
			expiresAt: time.Now().Add(s.ttl),
		}
		s.mu.Unlock()
		w.WriteHeader(http.StatusCreated)

	case http.MethodGet:
		s.mu.RLock()
		entry, ok := s.sessions[code]
		s.mu.RUnlock()
		if !ok || time.Now().After(entry.expiresAt) || entry.offer == nil {
			http.Error(w, "session not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(entry.offer)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *SignalServer) handleAnswer(w http.ResponseWriter, r *http.Request, code string) {
	switch r.Method {
	case http.MethodPost:
		var answer Answer
		if err := json.NewDecoder(io.LimitReader(r.Body, maxSignalBodyBytes)).Decode(&answer); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if err := validateAnswer(&answer); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		entry, ok := s.sessions[code]
		if !ok || time.Now().After(entry.expiresAt) {
			s.mu.Unlock()
			http.Error(w, "session not found", http.StatusNotFound)
			return
		}
		if entry.answer != nil {
			s.mu.Unlock()
			http.Error(w, "answer already submitted", http.StatusConflict)
			return
		}
		entry.answer = &answer
		subs := s.answerSubs[code]
		delete(s.answerSubs, code)
		s.mu.Unlock()
		if len(subs) > 0 {
			if raw, merr := json.Marshal(&answer); merr == nil {
				for _, conn := range subs {
					wctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
					_ = conn.Write(wctx, websocket.MessageText, raw)
					cancel()
					_ = conn.Close(websocket.StatusNormalClosure, "answer delivered")
				}
			}
		}
		w.WriteHeader(http.StatusCreated)

	case http.MethodGet:
		s.mu.RLock()
		entry, ok := s.sessions[code]
		s.mu.RUnlock()
		if !ok || time.Now().After(entry.expiresAt) || entry.answer == nil {
			http.Error(w, "answer not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(entry.answer)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
