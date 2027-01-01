package transfer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/pion/webrtc/v4"

	"fto/internal/config"
)

func TestWebRTCFrameCryptoRoundTripAndTamper(t *testing.T) {
	key, keyB64, err := GenerateWebShareKey()
	if err != nil {
		t.Fatalf("GenerateWebShareKey: %v", err)
	}
	if len(key) != WebKeySize || keyB64 == "" {
		t.Fatalf("unexpected key output: len=%d b64=%q", len(key), keyB64)
	}

	plain := []byte("hello encrypted browser receiver")
	frame, err := EncryptWebFrame(key, WebDirSenderToBrowser, 42, WebFrameChunk, plain)
	if err != nil {
		t.Fatalf("EncryptWebFrame: %v", err)
	}
	ft, seq, got, err := DecryptWebFrame(key, WebDirSenderToBrowser, frame)
	if err != nil {
		t.Fatalf("DecryptWebFrame: %v", err)
	}
	if ft != WebFrameChunk || seq != 42 || !bytes.Equal(got, plain) {
		t.Fatalf("round-trip mismatch: type=%d seq=%d plain=%q", ft, seq, got)
	}

	if _, _, _, err := DecryptWebFrame(key, WebDirBrowserToSender, frame); err == nil {
		t.Fatal("expected wrong direction to fail decrypt")
	}

	bad := append([]byte(nil), frame...)
	bad[0] ^= 0xFF
	if _, _, _, err := DecryptWebFrame(key, WebDirSenderToBrowser, bad); err == nil {
		t.Fatal("expected tampered frame header to fail decrypt")
	}
}

func startLocalWebSignalRelay(t *testing.T) *httptest.Server {
	t.Helper()
	var (
		mu      sync.Mutex
		senders = make(map[string]*websocket.Conn)
		recvs   = make(map[string]*websocket.Conn)
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code := strings.TrimPrefix(r.URL.Path, "/v1/web/")
		role := r.URL.Query().Get("role")
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer ws.Close(websocket.StatusNormalClosure, "bye")

		mu.Lock()
		if role == "sender" {
			senders[code] = ws
			if recvs[code] != nil {
				_ = ws.Write(r.Context(), websocket.MessageText, []byte(`{"type":"peer_joined"}`))
			}
		} else {
			recvs[code] = ws
			if senders[code] != nil {
				_ = senders[code].Write(r.Context(), websocket.MessageText, []byte(`{"type":"peer_joined"}`))
			}
		}
		mu.Unlock()

		for {
			typ, data, rerr := ws.Read(r.Context())
			if rerr != nil {
				return
			}
			mu.Lock()
			var target *websocket.Conn
			if role == "sender" {
				target = recvs[code]
			} else {
				target = senders[code]
			}
			mu.Unlock()
			if target != nil {
				_ = target.Write(r.Context(), typ, data)
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestHostWebShareLoopbackTransfer(t *testing.T) {
	relay := startLocalWebSignalRelay(t)
	cfg := config.Default()
	cfg.SignalURL = relay.URL
	cfg.STUNServers = nil

	payload := bytes.Repeat([]byte("FTO-WEBRTC-TEST-BLOCK-"), 2048)
	wantSum := sha256.Sum256(payload)
	wantSHA := hex.EncodeToString(wantSum[:])
	src := NewTextSource(string(payload), false)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	sess, err := HostWebShareWithBaseURL(ctx, cfg, "https://fto.pxr0.dev/r/", "test-host", []FileSource{src}, nil)
	if err != nil {
		t.Fatalf("HostWebShare: %v", err)
	}
	defer sess.Close()
	if !strings.HasPrefix(sess.URL, "https://fto.pxr0.dev/r/#"+sess.Code+".") {
		t.Fatalf("unexpected share URL: %s", sess.URL)
	}

	recvDone := make(chan error, 1)
	var receivedBytes bytes.Buffer
	go func() {
		wsURL := strings.Replace(relay.URL, "http://", "ws://", 1) + "/v1/web/" + strings.ToLower(sess.Code) + "?role=receiver"
		ws, _, err := websocket.Dial(ctx, wsURL, nil)
		if err != nil {
			recvDone <- err
			return
		}
		defer ws.Close(websocket.StatusNormalClosure, "done")

		pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
		if err != nil {
			recvDone <- err
			return
		}
		defer pc.Close()

		var seq uint64
		pc.OnICECandidate(func(c *webrtc.ICECandidate) {
			if c == nil {
				return
			}
			init := c.ToJSON()
			b, _ := json.Marshal(webSignalMsg{Type: "candidate", Candidate: &init})
			_ = ws.Write(ctx, websocket.MessageText, b)
		})
		pc.OnDataChannel(func(dc *webrtc.DataChannel) {
			dc.OnMessage(func(msg webrtc.DataChannelMessage) {
				ft, _, plain, derr := DecryptWebFrame(sess.key, WebDirSenderToBrowser, msg.Data)
				if derr != nil {
					recvDone <- derr
					return
				}
				switch ft {
				case WebFrameMeta:
					seq++
					acc, _ := json.Marshal(WebShareAccept{Accepted: true})
					frame, _ := EncryptWebFrame(sess.key, WebDirBrowserToSender, seq, WebFrameAccept, acc)
					_ = dc.Send(frame)
				case WebFrameChunk:
					if len(plain) > 4 && binary.BigEndian.Uint32(plain[:4]) == 0 {
						receivedBytes.Write(plain[4:])
					}
				case WebFrameFileDone:
					var doneMsg WebShareFileDone
					_ = json.Unmarshal(plain, &doneMsg)
					gotSum := sha256.Sum256(receivedBytes.Bytes())
					verified := hex.EncodeToString(gotSum[:]) == doneMsg.SHA256
					seq++
					comp, _ := json.Marshal(WebShareComplete{OK: true, Verified: verified})
					frame, _ := EncryptWebFrame(sess.key, WebDirBrowserToSender, seq, WebFrameComplete, comp)
					_ = dc.Send(frame)
					recvDone <- nil
				}
			})
		})

		for {
			_, raw, rerr := ws.Read(ctx)
			if rerr != nil {
				return
			}
			var msg webSignalMsg
			if json.Unmarshal(raw, &msg) != nil {
				continue
			}
			switch msg.Type {
			case "offer":
				if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: msg.SDP}); err != nil {
					recvDone <- err
					return
				}
				ans, err := pc.CreateAnswer(nil)
				if err != nil {
					recvDone <- err
					return
				}
				if err := pc.SetLocalDescription(ans); err != nil {
					recvDone <- err
					return
				}
				b, _ := json.Marshal(webSignalMsg{Type: "answer", SDP: ans.SDP})
				_ = ws.Write(ctx, websocket.MessageText, b)
			case "candidate":
				if msg.Candidate != nil {
					_ = pc.AddICECandidate(*msg.Candidate)
				}
			}
		}
	}()

	res, err := sess.Wait(ctx)
	if err != nil {
		t.Fatalf("sess.Wait: %v", err)
	}
	if err := <-recvDone; err != nil {
		t.Fatalf("receiver error: %v", err)
	}
	if res.SHA256 != wantSHA {
		t.Fatalf("SHA mismatch: got %s, want %s", res.SHA256, wantSHA)
	}
	if !bytes.Equal(receivedBytes.Bytes(), payload) {
		t.Fatalf("received payload mismatch: got %d bytes, want %d", receivedBytes.Len(), len(payload))
	}
}
