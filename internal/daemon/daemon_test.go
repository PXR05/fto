package daemon

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/quic-go/quic-go"

	"fto/internal/config"
	"fto/internal/crypto"
	"fto/internal/peers"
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
