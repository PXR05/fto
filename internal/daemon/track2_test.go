package daemon

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fto/internal/config"
	"fto/internal/crypto"
	"fto/internal/peers"
	"fto/internal/protocol"
	"fto/internal/signaling"
)

func startTestDaemon(t *testing.T, name string) (*Daemon, string, string) {
	t.Helper()
	dir := t.TempDir()
	out := t.TempDir()
	cfg := config.DefaultDaemonConfig()
	cfg.DeviceName = name
	cfg.ListenHost = "127.0.0.1"
	cfg.ListenPort = 0
	cfg.OutputDir = out
	cfg.EnableLAN = false
	cfg.EnableNATMap = false
	cfg.SignalURL = ""
	d, err := New(dir, cfg)
	if err != nil {
		t.Fatalf("New(%s): %v", name, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := d.Start(ctx); err != nil {
		t.Fatalf("Start(%s): %v", name, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d, dir, out
}

func loopbackAddr(d *Daemon) string {
	_, port, _ := net.SplitHostPort(d.ListenAddr())
	return net.JoinHostPort("127.0.0.1", port)
}

func pairTickets(t *testing.T, dA, dB *Daemon) (string, string) {
	t.Helper()
	tA, err := peers.EncodePairTicket(peers.PairTicket{
		Name:        dA.Config().DeviceName,
		Fingerprint: dA.Identity().FingerprintBase64(),
		PublicKey:   dA.Identity().PublicKeyBase64(),
		Addrs:       []string{loopbackAddr(dA)},
	})
	if err != nil {
		t.Fatalf("encode ticket A: %v", err)
	}
	tB, err := peers.EncodePairTicket(peers.PairTicket{
		Name:        dB.Config().DeviceName,
		Fingerprint: dB.Identity().FingerprintBase64(),
		PublicKey:   dB.Identity().PublicKeyBase64(),
		Addrs:       []string{loopbackAddr(dB)},
	})
	if err != nil {
		t.Fatalf("encode ticket B: %v", err)
	}
	return tA, tB
}

func TestTrack2TrustHandshakeAndTiers(t *testing.T) {
	dA, _, _ := startTestDaemon(t, "alice-pc")
	dB, _, _ := startTestDaemon(t, "bob-phone")

	reqEv := signaling.SignTrustEvent(dA.Identity(), protocol.TrustActionRequest, dB.Identity().PeerID(), "alice-pc")
	if !signaling.VerifyTrustEvent(reqEv) {
		t.Fatal("SignTrustEvent produced invalid signature")
	}
	dB.handleTrustEvent(reqEv)

	pB, ok := dB.store.Get(dA.Identity().PeerID())
	if !ok || pB.TrustState != peers.StatePendingInbound || pB.Trusted {
		t.Fatalf("expected pending_inbound untrusted peer on B, got %+v ok=%v", pB, ok)
	}

	if err := dB.RespondTrustRequest(dA.Identity().PeerID(), true); err != nil {
		t.Fatalf("RespondTrustRequest(accept): %v", err)
	}
	pB, _ = dB.store.Get(dA.Identity().PeerID())
	if pB.TrustState != peers.StateMutual || !pB.Trusted {
		t.Fatalf("expected mutual trusted peer on B after accept, got %+v", pB)
	}

	if err := dB.SetTrustTier(dA.Identity().PeerID(), "self"); err != nil {
		t.Fatalf("SetTrustTier(self): %v", err)
	}
	pB, _ = dB.store.Get(dA.Identity().PeerID())
	if pB.EffectiveTrustTier() != peers.TierSelf || !pB.AutoAccept {
		t.Fatalf("expected tier=self autoAccept=true, got %+v", pB)
	}

	revokeEv := signaling.SignTrustEvent(dA.Identity(), protocol.TrustActionRevoke, dB.Identity().PeerID(), "alice-pc")
	dB.handleTrustEvent(revokeEv)
	if _, ok := dB.store.Get(dA.Identity().PeerID()); ok {
		t.Fatal("expected peer to be removed on trust_revoke")
	}
}

func TestTrack2ContentAwareOptimisticAnd0RTTFallback(t *testing.T) {
	dA, dirA, _ := startTestDaemon(t, "sender-self")
	dB, dirB, outB := startTestDaemon(t, "receiver-self")

	tA, tB := pairTickets(t, dA, dB)
	cliA := NewClient(dirA)
	cliB := NewClient(dirB)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if _, err := cliA.TrustPeer(ctx, TrustRequest{Ticket: tB, TrustTier: "self"}); err != nil {
		t.Fatalf("A trust B: %v", err)
	}
	if _, err := cliB.TrustPeer(ctx, TrustRequest{Ticket: tA, TrustTier: "self"}); err != nil {
		t.Fatalf("B trust A: %v", err)
	}

	evCh, unsub := dB.Subscribe()
	defer unsub()

	if err := cliA.Prewarm(ctx); err != nil {
		t.Fatalf("Prewarm: %v", err)
	}
	time.Sleep(150 * time.Millisecond)

	wantText := "hello clipboard from self peer"
	respTxt, err := cliA.SendText(ctx, SendTextRequest{To: "receiver-self", Text: wantText, IsURL: false})
	if err != nil {
		t.Fatalf("SendText: %v", err)
	}
	if respTxt.BytesSent != int64(len(wantText)) {
		t.Fatalf("unexpected text bytes sent: %+v", respTxt)
	}

	gotTextEv := waitCompletedReceiveEvent(t, evCh, "text")
	if gotTextEv.TextContent != wantText || gotTextEv.PeerTrustTier != "self" {
		t.Fatalf("unexpected text receive event: %+v", gotTextEv)
	}
	if gotTextEv.SavedPath != "" {
		t.Fatalf("expected inline text not to write file, got SavedPath=%q", gotTextEv.SavedPath)
	}

	wantURL := "https://fto.pxr0.dev/docs"
	if _, err := cliA.SendText(ctx, SendTextRequest{To: "receiver-self", Text: wantURL, IsURL: true}); err != nil {
		t.Fatalf("SendText(url): %v", err)
	}
	gotURLEv := waitCompletedReceiveEvent(t, evCh, "url")
	if gotURLEv.TextContent != wantURL || !protocol.IsSafeWebURL(gotURLEv.TextContent) {
		t.Fatalf("unexpected url receive event: %+v", gotURLEv)
	}
	if protocol.IsSafeWebURL("javascript:alert(1)") || protocol.IsSafeWebURL("file:///etc/passwd") {
		t.Fatal("IsSafeWebURL accepted unsafe scheme")
	}

	f1 := filepath.Join(dirA, "one.txt")
	f2 := filepath.Join(dirA, "two.txt")
	_ = os.WriteFile(f1, []byte("alpha"), 0o644)
	_ = os.WriteFile(f2, []byte("beta"), 0o644)
	if _, err := cliA.Send(ctx, SendRequest{To: "receiver-self", Paths: []string{f1, f2}}); err != nil {
		t.Fatalf("Send bundle: %v", err)
	}
	gotBundleEv := waitCompletedReceiveEvent(t, evCh, "bundle")
	todayPrefix := time.Now().Format("2006-01-02") + "_"
	if !strings.Contains(filepath.Base(gotBundleEv.SavedPath), todayPrefix) {
		t.Fatalf("expected dated bundle subfolder (%s...), got %q", todayPrefix, gotBundleEv.SavedPath)
	}
	if b1, err := os.ReadFile(filepath.Join(gotBundleEv.SavedPath, "one.txt")); err != nil || string(b1) != "alpha" {
		t.Fatalf("bundle file one.txt mismatch: %q err=%v", b1, err)
	}

	if err := cliB.SetTrustTier(ctx, dA.Identity().PeerID(), "trusted"); err != nil {
		t.Fatalf("B set tier trusted: %v", err)
	}
	f3 := filepath.Join(dirA, "fallback.bin")
	_ = os.WriteFile(f3, []byte("fallback payload ok"), 0o644)
	if _, err := cliA.Send(ctx, SendRequest{To: "receiver-self", Paths: []string{f3}}); err != nil {
		t.Fatalf("Send after optimistic downgrade failed: %v", err)
	}
	if b3, err := os.ReadFile(filepath.Join(outB, "sender-self", "fallback.bin")); err != nil || string(b3) != "fallback payload ok" {
		t.Fatalf("fallback file mismatch: %q err=%v", b3, err)
	}

	if !dB.recordTransferID("tx-replay-1") {
		t.Fatal("first TransferID should be accepted")
	}
	if dB.recordTransferID("tx-replay-1") {
		t.Fatal("duplicate TransferID within 5m should be rejected")
	}
}

func waitCompletedReceiveEvent(t *testing.T, ch <-chan Event, wantPayloadType string) TransferProgressEvent {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-ch:
			if ev.Type != EventTransferProgress {
				continue
			}
			tp, ok := ev.Data.(TransferProgressEvent)
			if !ok {
				continue
			}
			if tp.Direction == "receive" && tp.State == "completed" && tp.PayloadType == wantPayloadType {
				return tp
			}
		case <-deadline:
			t.Fatalf("timed out waiting for completed receive event of payload_type=%q", wantPayloadType)
		}
	}
}

func TestTrack2DirectQUICTrustNoSignaler(t *testing.T) {
	a, _, _ := startTestDaemon(t, "DirectA")
	b, _, _ := startTestDaemon(t, "DirectB")

	_, ticketB := pairTickets(t, a, b)

	subB, unsubB := b.Subscribe()
	defer unsubB()

	if _, err := a.TrustPeer(TrustRequest{Ticket: ticketB, Name: "DirectB"}); err != nil {
		t.Fatalf("TrustPeer direct: %v", err)
	}

	gotTrustReq := false
	deadline := time.After(5 * time.Second)
	for !gotTrustReq {
		select {
		case ev := <-subB:
			if ev.Type == EventTrustRequest {
				gotTrustReq = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for direct QUIC EventTrustRequest on B")
		}
	}

	if err := b.RespondTrustRequest(a.identity.PeerID(), true); err != nil {
		t.Fatalf("RespondTrustRequest: %v", err)
	}

	end := time.Now().Add(5 * time.Second)
	for time.Now().Before(end) {
		pa, oka := a.store.Get(b.identity.PeerID())
		pb, okb := b.store.Get(a.identity.PeerID())
		if oka && okb && pa.TrustState == peers.StateMutual && pb.TrustState == peers.StateMutual {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	pa, _ := a.store.Get(b.identity.PeerID())
	pb, _ := b.store.Get(a.identity.PeerID())
	t.Fatalf("peers did not become mutual over direct QUIC: A=%q B=%q", pa.TrustState, pb.TrustState)
}

func TestSendTrustEventDirectRacesDeadAddrs(t *testing.T) {
	a, _, _ := startTestDaemon(t, "RaceA")
	b, _, _ := startTestDaemon(t, "RaceB")

	subB, unsubB := b.Subscribe()
	defer unsubB()

	ev := signaling.SignTrustEvent(a.Identity(), protocol.TrustActionRequest, b.Identity().PeerID(), "RaceA")
	ev.FromAddrs = []string{loopbackAddr(a)}

	addrs := []string{
		"192.0.2.1:45872",
		"192.0.2.2:45872",
		"192.0.2.3:45872",
		loopbackAddr(b),
	}

	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.sendTrustEventDirect(ctx, b.Identity().PeerID(), addrs, ev); err != nil {
		t.Fatalf("sendTrustEventDirect with dead prefix addrs failed: %v", err)
	}
	if elapsed := time.Since(start); elapsed >= 2*time.Second {
		t.Fatalf("sendTrustEventDirect took too long (%v); expected parallel race <2s", elapsed)
	}

	select {
	case got := <-subB:
		if got.Type != EventTrustRequest {
			deadline := time.After(2 * time.Second)
			for got.Type != EventTrustRequest {
				select {
				case got = <-subB:
				case <-deadline:
					t.Fatal("timed out waiting for EventTrustRequest")
				}
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for event on B")
	}
}

func TestHandleTrustEventDeduplicatesPendingInbound(t *testing.T) {
	dA, _, _ := startTestDaemon(t, "DupA")
	dB, _, _ := startTestDaemon(t, "DupB")

	subB, unsubB := dB.Subscribe()
	defer unsubB()

	req1 := signaling.SignTrustEvent(dA.Identity(), protocol.TrustActionRequest, dB.Identity().PeerID(), "DupA")
	req1.FromAddrs = []string{"10.0.0.1:45872"}
	dB.handleTrustEvent(req1)

	req2 := signaling.SignTrustEvent(dA.Identity(), protocol.TrustActionRequest, dB.Identity().PeerID(), "DupA")
	req2.FromAddrs = []string{"10.0.0.2:45872"}
	dB.handleTrustEvent(req2)

	count := 0
	timeout := time.After(250 * time.Millisecond)
loop:
	for {
		select {
		case ev := <-subB:
			if ev.Type == EventTrustRequest {
				count++
			}
		case <-timeout:
			break loop
		}
	}
	if count != 1 {
		t.Fatalf("expected exactly 1 EventTrustRequest for repeated pending_inbound, got %d", count)
	}
	p, ok := dB.store.Get(dA.Identity().PeerID())
	if !ok || p.TrustState != peers.StatePendingInbound {
		t.Fatalf("expected pending_inbound peer, got %+v ok=%v", p, ok)
	}
	if len(p.LastAddrs) == 0 || p.LastAddrs[0] != "10.0.0.2:45872" {
		t.Fatalf("expected updated LastAddrs to prioritize latest addr, got %v", p.LastAddrs)
	}
}

func TestDialDirectRaceMultiAddrDisablesEarly0RTT(t *testing.T) {
	a, _, _ := startTestDaemon(t, "EarlyA")
	b, _, _ := startTestDaemon(t, "EarlyB")

	tA, tB := pairTickets(t, a, b)
	if _, err := a.TrustPeer(TrustRequest{Ticket: tB, TrustTier: "self"}); err != nil {
		t.Fatalf("A trust B: %v", err)
	}
	if _, err := b.TrustPeer(TrustRequest{Ticket: tA, TrustTier: "self"}); err != nil {
		t.Fatalf("B trust A: %v", err)
	}

	peerFP, err := crypto.DecodeFingerprint(b.Identity().FingerprintBase64())
	if err != nil {
		t.Fatalf("DecodeFingerprint: %v", err)
	}
	cliTLS, err := a.Identity().ClientTLSConfig(peerFP)
	if err != nil {
		t.Fatalf("ClientTLSConfig: %v", err)
	}

	ctx1, cancel1 := context.WithTimeout(context.Background(), 3*time.Second)
	sess1, err := a.dialDirectRace(ctx1, []string{loopbackAddr(b)}, cliTLS, true)
	cancel1()
	if err != nil {
		t.Fatalf("priming dialDirectRace failed: %v", err)
	}
	_ = sess1.Close()

	ctx2, cancel2 := context.WithTimeout(context.Background(), 4*time.Second)
	sess2, err := a.dialDirectRace(ctx2, []string{"192.0.2.1:45872", "192.0.2.2:45872", loopbackAddr(b)}, cliTLS, true)
	cancel2()
	if err != nil {
		t.Fatalf("multi-addr dialDirectRace failed: %v", err)
	}
	defer sess2.Close()

	gotAddr := sess2.RemoteAddr()
	if !strings.HasPrefix(gotAddr, "127.0.0.1:") {
		t.Fatalf("expected live loopback winner, got %q", gotAddr)
	}
}
