package daemon

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"fto/internal/config"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"fto/internal/peers"
)

type IPCInfo struct {
	Unix  string `json:"unix,omitempty"`
	Addr  string `json:"addr,omitempty"`
	Token string `json:"token"`
}

type StatusResponse struct {
	Running           bool      `json:"running"`
	Version           string    `json:"version,omitempty"`
	PeerID            string    `json:"peer_id"`
	ShortID           string    `json:"short_id"`
	DeviceName        string    `json:"device_name"`
	ListenAddr        string    `json:"listen_addr"`
	LANEnabled        bool      `json:"lan_enabled"`
	BLEEnabled        bool      `json:"ble_enabled,omitempty"`
	BLEAvailable      bool      `json:"ble_available,omitempty"`
	BLEStatus         string    `json:"ble_status,omitempty"`
	SignalURL         string    `json:"signal_url,omitempty"`
	SignalWSConnected bool      `json:"signal_ws_connected"`
	OnlinePeers       int       `json:"online_peers"`
	InboxCount        int       `json:"inbox_count"`
	StartedAt         time.Time `json:"started_at"`
}

type PeerView struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Fingerprint string    `json:"fingerprint"`
	PublicKey   string    `json:"public_key,omitempty"`
	Addrs       []string  `json:"addrs,omitempty"`
	Source      string    `json:"source"`
	Trusted     bool      `json:"trusted"`
	AutoAccept  bool      `json:"auto_accept"`
	TrustTier   string    `json:"trust_tier,omitempty"`
	TrustState  string    `json:"trust_state,omitempty"`
	Online      bool      `json:"online"`
	LastSeen    time.Time `json:"last_seen"`
}

type TrustRequest struct {
	IDOrName   string `json:"id_or_name,omitempty"`
	Ticket     string `json:"ticket,omitempty"`
	Name       string `json:"name,omitempty"`
	AutoAccept bool   `json:"auto_accept,omitempty"`
	TrustTier  string `json:"trust_tier,omitempty"`
}

type SetTrustTierRequest struct {
	IDOrName string `json:"id_or_name"`
	Tier     string `json:"tier"`
}

type RespondTrustRequest struct {
	PeerID string `json:"peer_id"`
	Accept bool   `json:"accept"`
}

type SendTextRequest struct {
	To    string `json:"to"`
	Text  string `json:"text"`
	IsURL bool   `json:"is_url,omitempty"`
}

type SendRequest struct {
	To       string   `json:"to"`
	Paths    []string `json:"paths"`
	Compress bool     `json:"compress,omitempty"`
}

type SendResponse struct {
	TransferID string `json:"transfer_id,omitempty"`
	PeerName   string `json:"peer_name"`
	PathType   string `json:"path_type"`
	BytesSent  int64  `json:"bytes_sent"`
	SHA256     string `json:"sha256"`
	DurationMs int64  `json:"duration_ms"`
}

type InboxItem struct {
	ID          string    `json:"id"`
	PeerID      string    `json:"peer_id"`
	PeerName    string    `json:"peer_name"`
	Name        string    `json:"name"`
	TotalSize   int64     `json:"total_size"`
	IsArchive   bool      `json:"is_archive"`
	EntryCount  int       `json:"entry_count,omitempty"`
	PayloadType   string    `json:"payload_type,omitempty"`
	MIMEType      string    `json:"mime_type,omitempty"`
	InlineText    string    `json:"inline_text,omitempty"`
	ThumbnailB64  string    `json:"thumbnail_b64,omitempty"`
	ThumbnailMIME string    `json:"thumbnail_mime,omitempty"`
	ReceivedAt    time.Time `json:"received_at"`
}

func ipcInfoPath(configDir string) string {
	return filepath.Join(configDir, "ipc.json")
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func startIPCServer(configDir string, handler http.Handler) (net.Listener, IPCInfo, error) {
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		return nil, IPCInfo{}, err
	}
	token, err := newToken()
	if err != nil {
		return nil, IPCInfo{}, err
	}

	var ln net.Listener
	info := IPCInfo{Token: token}
	if runtime.GOOS != "windows" {
		sockPath := filepath.Join(configDir, "daemon.sock")
		_ = os.Remove(sockPath)
		ln, err = net.Listen("unix", sockPath)
		if err != nil {
			return nil, IPCInfo{}, err
		}
		_ = os.Chmod(sockPath, 0o600)
		info.Unix = sockPath
	} else {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, IPCInfo{}, err
		}
		info.Addr = ln.Addr().String()
	}

	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		_ = ln.Close()
		return nil, IPCInfo{}, err
	}
	data = append(data, '\n')
	if err := os.WriteFile(ipcInfoPath(configDir), data, 0o600); err != nil {
		_ = ln.Close()
		return nil, IPCInfo{}, err
	}

	authHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		want := "Bearer " + token
		if r.Header.Get("Authorization") != want {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	})
	srv := &http.Server{Handler: authHandler, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	return ln, info, nil
}

func removeIPCFiles(configDir string, info IPCInfo) {
	_ = os.Remove(ipcInfoPath(configDir))
	if info.Unix != "" {
		_ = os.Remove(info.Unix)
	}
}

type Client struct {
	configDir string
}

func NewClient(configDir string) *Client {
	return &Client{configDir: configDir}
}

func (c *Client) loadInfo() (IPCInfo, error) {
	data, err := os.ReadFile(ipcInfoPath(c.configDir))
	if err != nil {
		return IPCInfo{}, fmt.Errorf("daemon is not running: %w", err)
	}
	var info IPCInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return IPCInfo{}, fmt.Errorf("invalid ipc metadata: %w", err)
	}
	return info, nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, reqBody, out any) error {
	info, err := c.loadInfo()
	if err != nil {
		return err
	}
	var body io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}

	var baseURL string
	tr := &http.Transport{}
	if info.Unix != "" {
		baseURL = "http://daemon"
		tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", info.Unix)
		}
	} else if info.Addr != "" {
		baseURL = "http://" + info.Addr
	} else {
		return errors.New("daemon ipc endpoint missing")
	}

	hc := &http.Client{Transport: tr, Timeout: 30 * time.Second}
	if method == http.MethodPost && (path == "/send" || path == "/send-text") {
		hc.Timeout = 0
	}

	req, err := http.NewRequestWithContext(ctx, method, baseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+info.Token)
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("%s", strings.TrimSpace(string(msg)))
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

func (c *Client) Status(ctx context.Context) (*StatusResponse, error) {
	var resp StatusResponse
	if err := c.doJSON(ctx, http.MethodGet, "/status", nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) Peers(ctx context.Context) ([]PeerView, error) {
	var resp struct {
		Peers []PeerView `json:"peers"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/peers", nil, &resp); err != nil {
		return nil, err
	}
	return resp.Peers, nil
}

func (c *Client) TrustPeer(ctx context.Context, req TrustRequest) (*peers.Peer, error) {
	var p peers.Peer
	if err := c.doJSON(ctx, http.MethodPost, "/peers/trust", req, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (c *Client) RemovePeer(ctx context.Context, idOrName string) error {
	return c.doJSON(ctx, http.MethodDelete, "/peers/"+idOrName, nil, nil)
}

func (c *Client) Send(ctx context.Context, req SendRequest) (*SendResponse, error) {
	var resp SendResponse
	if err := c.doJSON(ctx, http.MethodPost, "/send", req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) Inbox(ctx context.Context) ([]InboxItem, error) {
	var resp struct {
		Items []InboxItem `json:"items"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/inbox", nil, &resp); err != nil {
		return nil, err
	}
	return resp.Items, nil
}

func (c *Client) RespondInbox(ctx context.Context, id string, accept bool, destDir string) error {
	action := "reject"
	if accept {
		action = "accept"
	}
	return c.doJSON(ctx, http.MethodPost, "/inbox/"+id+"/"+action, map[string]string{
		"dest_dir": destDir,
	}, nil)
}

func (c *Client) ReloadConfig(ctx context.Context, cfg config.DaemonConfig) error {
	return c.doJSON(ctx, http.MethodPost, "/config/reload", cfg, nil)
}

func (c *Client) Stop(ctx context.Context) error {
	return c.doJSON(ctx, http.MethodPost, "/stop", nil, nil)
}

func (c *Client) CancelTransfer(ctx context.Context, transferID string) error {
	return c.doJSON(ctx, http.MethodPost, "/transfers/"+transferID+"/cancel", nil, nil)
}

func (c *Client) SetTrustTier(ctx context.Context, idOrName, tier string) error {
	return c.doJSON(ctx, http.MethodPost, "/peers/trust-tier", SetTrustTierRequest{
		IDOrName: idOrName,
		Tier:     tier,
	}, nil)
}

func (c *Client) RespondTrust(ctx context.Context, peerID string, accept bool) error {
	return c.doJSON(ctx, http.MethodPost, "/peers/trust-respond", RespondTrustRequest{
		PeerID: peerID,
		Accept: accept,
	}, nil)
}

func (c *Client) SendText(ctx context.Context, req SendTextRequest) (*SendResponse, error) {
	var resp SendResponse
	if err := c.doJSON(ctx, http.MethodPost, "/send-text", req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) Prewarm(ctx context.Context) error {
	return c.doJSON(ctx, http.MethodPost, "/prewarm", nil, nil)
}

func (c *Client) SubscribeEvents(ctx context.Context) (<-chan Event, error) {
	info, err := c.loadInfo()
	if err != nil {
		return nil, err
	}
	var baseURL string
	tr := &http.Transport{}
	if info.Unix != "" {
		baseURL = "http://daemon"
		tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", info.Unix)
		}
	} else if info.Addr != "" {
		baseURL = "http://" + info.Addr
	} else {
		return nil, errors.New("daemon ipc endpoint missing")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/events", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+info.Token)
	req.Header.Set("Accept", "text/event-stream")

	hc := &http.Client{Transport: tr}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		_ = resp.Body.Close()
		return nil, fmt.Errorf("%s", strings.TrimSpace(string(msg)))
	}

	out := make(chan Event, 32)
	go func() {
		defer resp.Body.Close()
		defer close(out)
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			var ev Event
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
				continue
			}
			select {
			case out <- ev:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, nil
}
