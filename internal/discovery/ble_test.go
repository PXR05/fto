package discovery

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"sync"
	"testing"
	"time"

	"fto/internal/crypto"
)

type mockBLEAdapter struct {
	mu          sync.Mutex
	available   bool
	reason      string
	advPayloads [][]byte
	advUUIDs    []string
	onScan      func([]byte, string)
}

func (m *mockBLEAdapter) Available() (bool, string) { return m.available, m.reason }

func (m *mockBLEAdapter) StartAdvertise(_ context.Context, uuid string, payload []byte) error {
	m.mu.Lock()
	cp := make([]byte, len(payload))
	copy(cp, payload)
	m.advUUIDs = append(m.advUUIDs, uuid)
	m.advPayloads = append(m.advPayloads, cp)
	m.mu.Unlock()
	return nil
}

func (m *mockBLEAdapter) StopAdvertise() error { return nil }

func (m *mockBLEAdapter) StartScan(_ context.Context, _ string, onData func([]byte, string)) error {
	m.mu.Lock()
	m.onScan = onData
	m.mu.Unlock()
	return nil
}

func (m *mockBLEAdapter) Close() error { return nil }

type mockP2PBootstrap struct {
	mu        sync.Mutex
	connected []string
}

func (m *mockP2PBootstrap) Available() (bool, string) { return true, "mock" }

func (m *mockP2PBootstrap) TryConnect(_ context.Context, peerFP string, quicPort int, prov *BLEProvider) error {
	m.mu.Lock()
	m.connected = append(m.connected, peerFP)
	m.mu.Unlock()
	prov.InjectEndpoint(peerFP, AndroidWifiDirectGOIP, quicPort, "p2p")
	return nil
}

func TestBLEBeaconPayloadParityAndDecode(t *testing.T) {
	if BLEServiceUUID != "0000f700-0000-1000-8000-00805f9b34fb" {
		t.Fatalf("BLEServiceUUID mismatch: %s", BLEServiceUUID)
	}
	fp := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	now := time.Unix(1700000100, 0)
	payload := EncodeBLEBeaconPayload(fp, now)
	if len(payload) != 8 {
		t.Fatalf("expected 8-byte beacon payload, got %d", len(payload))
	}
	tok, ok := DecodeBLEBeaconPayload(payload)
	if !ok {
		t.Fatal("DecodeBLEBeaconPayload failed")
	}
	want := crypto.ComputeBLEBeacon(fp, now)
	if tok != want {
		t.Fatalf("beacon mismatch: got %s, want %s", hex.EncodeToString(tok[:]), hex.EncodeToString(want[:]))
	}
	if _, ok := DecodeBLEBeaconPayload([]byte{1, 2, 3}); ok {
		t.Fatal("short payload must fail DecodeBLEBeaconPayload")
	}
}

func TestBLEManagerAdvertiseRotateScanAndP2P(t *testing.T) {
	localFP := []byte{10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25}
	peerFP := []byte{31, 32, 33, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 46}
	peerFPB64 := base64.RawURLEncoding.EncodeToString(peerFP)

	seenCh := make(chan PeerInfo, 4)
	prov := NewBLEProvider(BLEProviderOptions{
		Enabled:          true,
		LocalFingerprint: localFP,
		SavedFingerprints: func() []string {
			return []string{peerFPB64}
		},
		QUICPort: 45872,
		OnPeerSeen: func(info PeerInfo) {
			seenCh <- info
		},
	})

	adapter := &mockBLEAdapter{available: true, reason: "Ready"}
	p2p := &mockP2PBootstrap{}
	mgr := NewBLEManager(adapter, p2p, prov)
	mgr.rotate = 30 * time.Millisecond

	now := time.Unix(1700000000, 0)
	mgr.nowFunc = func() time.Time { return now }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := mgr.Start(ctx); err != nil {
		t.Fatalf("mgr.Start: %v", err)
	}
	defer mgr.Close()

	now = now.Add(16 * time.Minute)
	time.Sleep(60 * time.Millisecond)

	adapter.mu.Lock()
	advCount := len(adapter.advPayloads)
	onScan := adapter.onScan
	adapter.mu.Unlock()
	if advCount < 2 {
		t.Fatalf("expected rotated advertisement, got %d payloads", advCount)
	}
	if onScan == nil {
		t.Fatal("scan callback not registered")
	}

	peerBeacon := EncodeBLEBeaconPayload(peerFP, now)
	onScan(peerBeacon, "AA:BB:CC:DD:EE:FF")

	var gotBLE, gotP2P bool
	deadline := time.After(2 * time.Second)
	for !(gotBLE && gotP2P) {
		select {
		case info := <-seenCh:
			if info.Fingerprint != peerFPB64 {
				t.Fatalf("unexpected peer FP: %s", info.Fingerprint)
			}
			if info.Source == "ble" {
				gotBLE = true
			}
			if info.Source == "p2p" {
				gotP2P = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for ble/p2p peer events (gotBLE=%v gotP2P=%v)", gotBLE, gotP2P)
		}
	}
}
