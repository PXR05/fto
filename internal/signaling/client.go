package signaling

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"fto/internal/crypto"
)

func (c *HTTPSignaler) setPeerAuthHeaders(req *http.Request, id *crypto.Identity) {
	ts := time.Now().Unix()
	peerID := id.PeerID()
	sig := base64.RawURLEncoding.EncodeToString(id.Sign(InboxSignPayload(peerID, ts)))
	req.Header.Set("X-FTO-Peer-ID", peerID)
	req.Header.Set("X-FTO-Public-Key", id.PublicKeyBase64())
	req.Header.Set("X-FTO-Timestamp", strconv.FormatInt(ts, 10))
	req.Header.Set("X-FTO-Signature", sig)
}

func (c *HTTPSignaler) RegisterPushEndpoint(ctx context.Context, id *crypto.Identity, provider, endpoint string) error {
	body, err := json.Marshal(map[string]string{
		"provider": strings.TrimSpace(provider),
		"endpoint": strings.TrimSpace(endpoint),
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/push/register", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	c.setPeerAuthHeaders(req, id)
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusNoContent {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("signaling server returned %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

func (c *HTTPSignaler) UnregisterPushEndpoint(ctx context.Context, id *crypto.Identity) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.baseURL+"/v1/push/register", nil)
	if err != nil {
		return err
	}
	c.setPeerAuthHeaders(req, id)
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusNotFound {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("signaling server returned %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}
