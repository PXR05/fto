package daemon

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/quic-go/quic-go"

	"fto/internal/config"
	"fto/internal/crypto"
	"fto/internal/peers"
	"fto/internal/signaling"
)

func TestDaemonPairingAutoAcceptInboxAndRejectUntrusted(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()
	outB := filepath.Join(dirB, "downloads")

	cfgA := config.DaemonConfig{
		DeviceName:   "sender-a",
		ListenPort:   0,
		OutputDir:    filepath.Join(dirA, "downloads"),
		Policy:       config.PolicyAsk,
		Discoverable: false,
		EnableLAN:    false,
		EnableNATMap: false,
	}
	cfgB := config.DaemonConfig{
		DeviceName:   "receiver-b",
		ListenPort:   0,
		OutputDir:    outB,
		Policy:       config.PolicyAsk,
		Discoverable: false,
		EnableLAN:    false,
		EnableNATMap: false,
	}

	dA, err := New(dirA, cfgA)
	if err != nil {
		t.Fatalf("New dA: %v", err)
	}
	dB, err := New(dirB, cfgB)
	if err != nil {
		t.Fatalf("New dB: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := dA.Start(ctx); err != nil {
		t.Fatalf("dA Start: %v", err)
	}
	defer dA.Close()
	if err := dB.Start(ctx); err != nil {
		t.Fatalf("dB Start: %v", err)
	}
	defer dB.Close()

	cliA := NewClient(dirA)
	cliB := NewClient(dirB)

	stB, err := cliB.Status(ctx)
	if err != nil {
		t.Fatalf("cliB Status: %v", err)
	}
	if !stB.Running || stB.DeviceName != "receiver-b" {
		t.Fatalf("unexpected status: %+v", stB)
	}

	_, portBStr, _ := net.SplitHostPort(dB.ListenAddr())
	addrB := net.JoinHostPort("127.0.0.1", portBStr)

	ticketB, err := peers.EncodePairTicket(peers.PairTicket{
		Name:        "receiver-b",
		Fingerprint: dB.Identity().FingerprintBase64(),
		PublicKey:   dB.Identity().PublicKeyBase64(),
		Addrs:       []string{addrB},
	})
	if err != nil {
		t.Fatalf("EncodePairTicket B: %v", err)
	}
	ticketA, err := peers.EncodePairTicket(peers.PairTicket{
		Name:        "sender-a",
		Fingerprint: dA.Identity().FingerprintBase64(),
		PublicKey:   dA.Identity().PublicKeyBase64(),
	})
	if err != nil {
		t.Fatalf("EncodePairTicket A: %v", err)
	}

	if _, err := cliA.TrustPeer(ctx, TrustRequest{Ticket: ticketB}); err != nil {
		t.Fatalf("cliA TrustPeer: %v", err)
	}
	if _, err := cliB.TrustPeer(ctx, TrustRequest{Ticket: ticketA, AutoAccept: true}); err != nil {
		t.Fatalf("cliB TrustPeer: %v", err)
	}

	srcFile := filepath.Join(dirA, "hello.txt")
	wantContent := []byte("hello from daemon A over QUIC")
	if err := os.WriteFile(srcFile, wantContent, 0o644); err != nil {
		t.Fatal(err)
	}

	sendResp, err := cliA.Send(ctx, SendRequest{To: "receiver-b", Paths: []string{srcFile}})
	if err != nil {
		t.Fatalf("Send (auto-accept): %v", err)
	}
	if sendResp.BytesSent != int64(len(wantContent)) {
		t.Fatalf("unexpected BytesSent: %+v", sendResp)
	}
	gotContent, err := os.ReadFile(filepath.Join(outB, "sender-a", "hello.txt"))
	if err != nil || string(gotContent) != string(wantContent) {
		t.Fatalf("saved file mismatch: got %q err %v", gotContent, err)
	}

	if _, err := cliB.TrustPeer(ctx, TrustRequest{Ticket: ticketA, AutoAccept: false}); err != nil {
		t.Fatalf("cliB update auto_accept=false: %v", err)
	}
	srcFile2 := filepath.Join(dirA, "ask.txt")
	wantContent2 := []byte("manual approval payload")
	if err := os.WriteFile(srcFile2, wantContent2, 0o644); err != nil {
		t.Fatal(err)
	}

	sendDone := make(chan error, 1)
	go func() {
		_, err := cliA.Send(ctx, SendRequest{To: "receiver-b", Paths: []string{srcFile2}})
		sendDone <- err
	}()

	var item InboxItem
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		items, err := cliB.Inbox(ctx)
		if err == nil && len(items) == 1 {
			item = items[0]
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if item.ID == "" || item.Name != "ask.txt" {
		t.Fatalf("expected pending inbox item for ask.txt, got %+v", item)
	}

	if err := cliB.RespondInbox(ctx, item.ID, true, outB); err != nil {
		t.Fatalf("RespondInbox: %v", err)
	}
	if err := <-sendDone; err != nil {
		t.Fatalf("Send (manual): %v", err)
	}
	gotContent2, err := os.ReadFile(filepath.Join(outB, "ask.txt"))
	if err != nil || string(gotContent2) != string(wantContent2) {
		t.Fatalf("saved manual file mismatch: got %q err %v", gotContent2, err)
	}

	rogueID, err := crypto.NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	rogueTLS, err := rogueID.ClientTLSConfig(dB.Identity().Fingerprint[:])
	if err != nil {
		t.Fatal(err)
	}
	dialCtx, dialCancel := context.WithTimeout(ctx, 2*time.Second)
	defer dialCancel()
	conn, err := quic.DialAddr(dialCtx, addrB, rogueTLS, &quic.Config{MaxIdleTimeout: 2 * time.Second})
	if err == nil {
		defer conn.CloseWithError(0, "done")
		select {
		case <-conn.Context().Done():
		case <-dialCtx.Done():
			t.Fatal("expected untrusted peer connection to be closed by server")
		}
	}
}

func TestDaemonZeroSignalRequestsWhenNoSavedPeers(t *testing.T) {
	sigSrv := signaling.NewSignalServer(":0", 10*time.Second)
	defer sigSrv.Shutdown(context.Background())

	var totalHits atomic.Int64
	var wsHits atomic.Int64
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		totalHits.Add(1)
		if strings.HasPrefix(r.URL.Path, "/v1/ws/") {
			wsHits.Add(1)
		}
		sigSrv.Handler().ServeHTTP(w, r)
	}))
	defer ts.Close()

	dir := t.TempDir()
	cfg := config.DaemonConfig{
		DeviceName:   "idle-node",
		ListenPort:   0,
		OutputDir:    filepath.Join(dir, "downloads"),
		Policy:       config.PolicyAsk,
		Discoverable: false,
		EnableLAN:    false,
		EnableNATMap: false,
		SignalURL:    ts.URL,
	}

	d, err := New(dir, cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := d.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer d.Close()

	time.Sleep(400 * time.Millisecond)
	if totalHits.Load() != 0 {
		t.Fatalf("expected 0 signal requests with empty peers.json, got %d", totalHits.Load())
	}

	remoteID, err := crypto.NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ticket, err := peers.EncodePairTicket(peers.PairTicket{
		Name:        "remote-peer",
		Fingerprint: remoteID.FingerprintBase64(),
		PublicKey:   remoteID.PublicKeyBase64(),
	})
	if err != nil {
		t.Fatal(err)
	}
	cli := NewClient(dir)
	trusted, err := cli.TrustPeer(ctx, TrustRequest{Ticket: ticket})
	if err != nil {
		t.Fatalf("TrustPeer: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if wsHits.Load() >= 1 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if wsHits.Load() < 1 {
		t.Fatalf("expected daemon to open /v1/ws after trusting peer, got wsHits=%d totalHits=%d", wsHits.Load(), totalHits.Load())
	}

	if err := cli.RemovePeer(ctx, trusted.ID); err != nil {
		t.Fatalf("RemovePeer: %v", err)
	}
	time.Sleep(150 * time.Millisecond)
	before := totalHits.Load()
	time.Sleep(250 * time.Millisecond)
	if totalHits.Load() != before {
		t.Fatalf("expected no further signal requests after removing last peer")
	}
}

func TestDaemonOnDemandPresenceLookupOnPeersAndSend(t *testing.T) {
	sigSrv := signaling.NewSignalServer(":0", 10*time.Second)
	defer sigSrv.Shutdown(context.Background())

	var presenceGets atomic.Int64
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/presence" && r.Method == http.MethodGet {
			presenceGets.Add(1)
		}
		sigSrv.Handler().ServeHTTP(w, r)
	}))
	defer ts.Close()

	dir := t.TempDir()
	cfg := config.DaemonConfig{
		DeviceName:   "lookup-node",
		ListenPort:   0,
		OutputDir:    filepath.Join(dir, "downloads"),
		Policy:       config.PolicyAsk,
		Discoverable: false,
		EnableLAN:    false,
		EnableNATMap: false,
		SignalURL:    ts.URL,
	}

	d, err := New(dir, cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := d.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer d.Close()

	remoteID, err := crypto.NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ticket, err := peers.EncodePairTicket(peers.PairTicket{
		Name:        "remote-b",
		Fingerprint: remoteID.FingerprintBase64(),
		PublicKey:   remoteID.PublicKeyBase64(),
	})
	if err != nil {
		t.Fatal(err)
	}
	cli := NewClient(dir)
	if _, err := cli.TrustPeer(ctx, TrustRequest{Ticket: ticket}); err != nil {
		t.Fatalf("TrustPeer: %v", err)
	}

	time.Sleep(250 * time.Millisecond)
	if presenceGets.Load() != 0 {
		t.Fatalf("expected 0 background GET /v1/presence requests, got %d", presenceGets.Load())
	}

	if _, err := cli.Peers(ctx); err != nil {
		t.Fatalf("Peers: %v", err)
	}
	if presenceGets.Load() != 1 {
		t.Fatalf("expected 1 on-demand GET /v1/presence on Peers(), got %d", presenceGets.Load())
	}

	src := filepath.Join(dir, "x.txt")
	_ = os.WriteFile(src, []byte("hi"), 0o644)
	sendCtx, sendCancel := context.WithTimeout(ctx, 200*time.Millisecond)
	_, _ = cli.Send(sendCtx, SendRequest{To: "remote-b", Paths: []string{src}})
	sendCancel()
	if presenceGets.Load() < 2 {
		t.Fatalf("expected on-demand GET /v1/presence on SendToPeer, got %d", presenceGets.Load())
	}
}
