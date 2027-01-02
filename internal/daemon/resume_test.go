package daemon

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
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
	"fto/internal/protocol"
	"fto/internal/transfer"
	"fto/internal/transport"
)

func (d *Daemon) closeActiveSessionsForTest() int {
	d.mu.Lock()
	sessions := make([]transport.Session, 0, len(d.activeSessions))
	for _, s := range d.activeSessions {
		sessions = append(sessions, s)
	}
	d.mu.Unlock()
	for _, s := range sessions {
		_ = s.Close()
	}
	return len(sessions)
}

func makeResumeTestDaemon(t *testing.T, name, policy string) (*Daemon, string, string) {
	t.Helper()
	dir := t.TempDir()
	out := filepath.Join(dir, "downloads")
	cfg := config.DaemonConfig{
		DeviceName:   name,
		ListenHost:   "127.0.0.1",
		ListenPort:   0,
		OutputDir:    out,
		Policy:       policy,
		Discoverable: false,
		EnableLAN:    false,
		EnableNATMap: false,
	}
	d, err := New(dir, cfg)
	if err != nil {
		t.Fatalf("New %s: %v", name, err)
	}
	d.resumeBackoffBase = 50 * time.Millisecond
	d.resumeMaxAttempts = 5
	d.resumeGraceWindow = 15 * time.Second
	if err := d.Start(t.Context()); err != nil {
		t.Fatalf("Start %s: %v", name, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d, dir, out
}

func mutualPair(t *testing.T, a, b *Daemon, autoAcceptOnB bool) {
	t.Helper()
	_, portBStr, _ := net.SplitHostPort(b.ListenAddr())
	addrB := net.JoinHostPort("127.0.0.1", portBStr)
	ticketB, err := peers.EncodePairTicket(peers.PairTicket{
		Name:        b.Config().DeviceName,
		Fingerprint: b.Identity().FingerprintBase64(),
		PublicKey:   b.Identity().PublicKeyBase64(),
		Addrs:       []string{addrB},
	})
	if err != nil {
		t.Fatal(err)
	}
	ticketA, err := peers.EncodePairTicket(peers.PairTicket{
		Name:        a.Config().DeviceName,
		Fingerprint: a.Identity().FingerprintBase64(),
		PublicKey:   a.Identity().PublicKeyBase64(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.TrustPeer(TrustRequest{Ticket: ticketB}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.TrustPeer(TrustRequest{Ticket: ticketA, AutoAccept: autoAcceptOnB}); err != nil {
		t.Fatal(err)
	}
}

func TestTransferAutoResumeAfterMidStreamDrop(t *testing.T) {
	dA, dirA, _ := makeResumeTestDaemon(t, "sender-a", config.PolicyAsk)
	dB, _, outB := makeResumeTestDaemon(t, "receiver-b", config.PolicyAsk)
	mutualPair(t, dA, dB, false)

	data := bytes.Repeat([]byte("auto-resume-payload-0123456789ab"), 512*1024)
	wantSum := sha256.Sum256(data)
	wantHex := hex.EncodeToString(wantSum[:])
	srcPath := filepath.Join(dirA, "big_resume.bin")
	if err := os.WriteFile(srcPath, data, 0o644); err != nil {
		t.Fatal(err)
	}

	evB, unsubB := dB.Subscribe()
	defer unsubB()
	evA, unsubA := dA.Subscribe()
	defer unsubA()

	var (
		inboxPrompts atomic.Int32
		sawReconnect atomic.Bool
		sawResuming  atomic.Bool
		dropped      atomic.Bool
	)

	go func() {
		for ev := range evA {
			if ev.Type != EventTransferProgress {
				continue
			}
			tp, ok := ev.Data.(TransferProgressEvent)
			if !ok {
				continue
			}
			if tp.State == "reconnecting" {
				sawReconnect.Store(true)
			}
			if tp.State == "resuming" {
				sawResuming.Store(true)
			}
		}
	}()

	go func() {
		for ev := range evB {
			switch ev.Type {
			case EventInboxUpdated:
				payload, ok := ev.Data.(InboxUpdatedEvent)
				if !ok {
					continue
				}
				for _, it := range payload.Items {
					inboxPrompts.Add(1)
					_ = dB.RespondInbox(it.ID, true, outB)
				}
			case EventTransferProgress:
				tp, ok := ev.Data.(TransferProgressEvent)
				if !ok {
					continue
				}
				if tp.State == "transferring" && tp.BytesTransferred > 0 && dropped.CompareAndSwap(false, true) {
					dB.closeActiveSessionsForTest()
				}
			}
		}
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	resp, err := dA.SendToPeer(ctx, SendRequest{To: "receiver-b", Paths: []string{srcPath}})
	if err != nil {
		t.Fatalf("SendToPeer failed: %v", err)
	}
	if resp.SHA256 != wantHex {
		t.Fatalf("SHA-256 mismatch: got %s want %s", resp.SHA256, wantHex)
	}
	if gotPrompts := inboxPrompts.Load(); gotPrompts != 1 {
		t.Fatalf("expected exactly 1 inbox prompt (no duplicate on resume), got %d", gotPrompts)
	}
	if !dropped.Load() {
		t.Fatalf("expected mid-stream drop to have triggered")
	}
	if !sawReconnect.Load() {
		t.Fatalf("expected sender to emit reconnecting state")
	}
	if !sawResuming.Load() {
		t.Fatalf("expected sender to emit resuming state")
	}

	gotData, err := os.ReadFile(filepath.Join(outB, "big_resume.bin"))
	if err != nil {
		t.Fatalf("read saved file: %v", err)
	}
	gotSum := sha256.Sum256(gotData)
	if hex.EncodeToString(gotSum[:]) != wantHex {
		t.Fatalf("saved file SHA-256 mismatch")
	}

	matches, _ := filepath.Glob(filepath.Join(outB, "*.fto.part"))
	if len(matches) != 0 {
		t.Fatalf("expected .fto.part to be removed after completion, found %v", matches)
	}
}

func TestTransferCancelDoesNotAutoResume(t *testing.T) {
	dA, dirA, _ := makeResumeTestDaemon(t, "sender-cancel", config.PolicyAsk)
	dB, _, outB := makeResumeTestDaemon(t, "receiver-cancel", config.PolicyTrusted)
	mutualPair(t, dA, dB, true)

	data := bytes.Repeat([]byte("cancel-me-0123456789abcdef012345"), 512*1024)
	srcPath := filepath.Join(dirA, "cancel.bin")
	if err := os.WriteFile(srcPath, data, 0o644); err != nil {
		t.Fatal(err)
	}

	evA, unsubA := dA.Subscribe()
	defer unsubA()

	txCtx, txCancel := context.WithCancel(t.Context())
	defer txCancel()

	var (
		canceled     atomic.Bool
		sawReconnect atomic.Bool
	)
	go func() {
		for ev := range evA {
			if ev.Type != EventTransferProgress {
				continue
			}
			tp, ok := ev.Data.(TransferProgressEvent)
			if !ok {
				continue
			}
			if tp.State == "reconnecting" {
				sawReconnect.Store(true)
			}
			if tp.State == "transferring" && tp.BytesTransferred > 0 && canceled.CompareAndSwap(false, true) {
				txCancel()
			}
		}
	}()

	_, err := dA.SendToPeer(txCtx, SendRequest{To: "receiver-cancel", Paths: []string{srcPath}})
	if !errors.Is(err, context.Canceled) {
		if err == nil && !canceled.Load() {
			t.Skip("transfer completed before cancel could fire on fast loopback")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	}
	if sawReconnect.Load() {
		t.Fatalf("explicit cancel must not enter reconnecting loop")
	}

	deadline := time.Now().Add(2 * time.Second)
	var slots int
	var matches []string
	for time.Now().Before(deadline) {
		dB.mu.Lock()
		slots = len(dB.resumeSlots)
		dB.mu.Unlock()
		matches, _ = filepath.Glob(filepath.Join(outB, "sender-cancel", "*.fto.part"))
		if slots == 0 && len(matches) == 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if slots != 0 {
		t.Fatalf("expected 0 resume slots after cancel, got %d", slots)
	}
	if len(matches) != 0 {
		t.Fatalf("expected .fto.part to be removed on cancel, found %v", matches)
	}
}

func TestAutoResumeRejectsDifferentPeerFingerprint(t *testing.T) {
	dA, _, _ := makeResumeTestDaemon(t, "legit-sender", config.PolicyAsk)
	dB, _, outB := makeResumeTestDaemon(t, "receiver-guard", config.PolicyAsk)
	dC, _, _ := makeResumeTestDaemon(t, "imposter-peer", config.PolicyAsk)

	mutualPair(t, dA, dB, false)
	mutualPair(t, dC, dB, false)

	tid := "deadbeef01234567"
	destDir := filepath.Join(outB, "legit")
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		t.Fatal(err)
	}
	partPath := protocol.PartPath(destDir, "secret.bin", tid)
	if err := os.WriteFile(partPath, []byte("partial-data"), 0o644); err != nil {
		t.Fatal(err)
	}

	dB.parkResumeSlot(tid, dA.Identity().FingerprintBase64(), destDir, "rx-ui-1", "legit-sender", peers.TierAsk, transfer.Progress{})

	_, portBStr, _ := net.SplitHostPort(dB.ListenAddr())
	addrB := net.JoinHostPort("127.0.0.1", portBStr)
	bFP, err := crypto.DecodeFingerprint(dB.Identity().FingerprintBase64())
	if err != nil {
		t.Fatal(err)
	}
	cliTLS, err := dC.Identity().ClientTLSConfig(bFP)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	conn, err := quic.DialAddr(ctx, addrB, cliTLS, transport.DefaultQUICConfig(false, 10*time.Second))
	if err != nil {
		t.Fatalf("dC dial dB: %v", err)
	}
	defer conn.CloseWithError(0, "done")
	ctrl, err := conn.OpenStreamSync(ctx)
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer ctrl.Close()

	hello := protocol.HelloPayload{
		Manifest: protocol.Manifest{
			TransferID: tid,
			Name:       "secret.bin",
			TotalSize:  1024,
			EntryCount: 1,
			Resumable:  true,
			ChunkSize:  64 * 1024,
		},
	}
	if err := protocol.WriteFrame(ctrl, protocol.MsgHello, hello); err != nil {
		t.Fatalf("write hello: %v", err)
	}
	env, err := protocol.ReadFrame(ctrl)
	if err == nil && env.Type == protocol.MsgAccept {
		t.Fatalf("imposter peer must NOT be auto-approved for dA's resume slot")
	}

	slot, found, mismatch := dB.matchResumeSlot(tid, dA.Identity().FingerprintBase64())
	if !found || mismatch || slot == nil {
		t.Fatalf("expected legitimate resume slot to remain intact for dA (found=%v mismatch=%v)", found, mismatch)
	}
	if !strings.EqualFold(slot.destDir, destDir) {
		t.Fatalf("unexpected slot destDir: %q", slot.destDir)
	}
}
