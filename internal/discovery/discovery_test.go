package discovery

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"fto/internal/crypto"
	"fto/internal/signaling"
)

func TestBeaconSignVerifyAndRejectTampered(t *testing.T) {
	id, err := crypto.NewIdentity()
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	pkt, err := BuildBeacon(id, "laptop", 45872)
	if err != nil {
		t.Fatalf("BuildBeacon: %v", err)
	}
	b, err := ParseAndVerifyBeacon(pkt, time.Now())
	if err != nil {
		t.Fatalf("ParseAndVerifyBeacon: %v", err)
	}
	if b.Name != "laptop" || b.QUICPort != 45872 || b.Fingerprint != id.FingerprintBase64() {
		t.Fatalf("unexpected beacon: %+v", b)
	}
	if _, err := ParseAndVerifyBeacon(pkt, time.Now().Add(2*time.Minute)); err == nil {
		t.Fatal("expected stale beacon to be rejected")
	}
	tampered := append([]byte{}, pkt...)
	tampered[len(tampered)-2] ^= 0xff
	if _, err := ParseAndVerifyBeacon(tampered, time.Now()); err == nil {
		t.Fatal("expected tampered beacon to be rejected")
	}
}

func TestLANDiscoveryLoopbackTwoNodes(t *testing.T) {
	idA, _ := crypto.NewIdentity()
	idB, _ := crypto.NewIdentity()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	probe, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	port := probe.LocalAddr().(*net.UDPAddr).Port
	_ = probe.Close()

	nodeA := NewLANDiscovery(LANDiscoveryOptions{
		Port:              port,
		Identity:          idA,
		DeviceName:        "node-a",
		QUICPort:          50001,
		Discoverable:      true,
		BroadcastInterval: 150 * time.Millisecond,
		BindAddr:          "127.0.0.1:0",
	})
	if err := nodeA.Start(ctx); err != nil {
		t.Fatalf("nodeA start: %v", err)
	}
	defer nodeA.Close()

	nodeB := NewLANDiscovery(LANDiscoveryOptions{
		Port:              nodeA.LocalAddr().Port,
		Identity:          idB,
		DeviceName:        "node-b",
		QUICPort:          50002,
		Discoverable:      true,
		BroadcastInterval: 150 * time.Millisecond,
		BindAddr:          "127.0.0.1:0",
	})
	if err := nodeB.Start(ctx); err != nil {
		t.Fatalf("nodeB start: %v", err)
	}
	defer nodeB.Close()

	pkt, err := BuildBeacon(idB, "node-b", 50002)
	if err != nil {
		t.Fatalf("BuildBeacon: %v", err)
	}
	if _, err := nodeB.conn.WriteToUDP(pkt, nodeA.LocalAddr()); err != nil {
		t.Fatalf("WriteToUDP: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		peers := nodeA.Peers()
		if len(peers) == 1 && peers[0].Name == "node-b" {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("nodeA did not discover nodeB, got peers: %+v", nodeA.Peers())
}

func TestSignalProviderOnDemandOnly(t *testing.T) {
	var hits atomic.Int64
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/v1/presence" && r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"peers": []signaling.PresenceEntry{
					{
						PeerID:      "peer-1",
						Name:        "remote-one",
						Fingerprint: "peer-1",
						Addrs:       []string{"203.0.113.5:45872"},
					},
				},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()

	sp := NewSignalProvider(SignalProviderOptions{SignalURL: ts.URL})
	ctx := t.Context()

	if err := sp.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer sp.Close()

	time.Sleep(150 * time.Millisecond)
	if hits.Load() != 0 {
		t.Fatalf("expected 0 background requests, got %d", hits.Load())
	}

	found, err := sp.Lookup(ctx, []string{"peer-1"})
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if len(found) != 1 || found[0].Name != "remote-one" {
		t.Fatalf("unexpected lookup result: %+v", found)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected exactly 1 request after Lookup, got %d", hits.Load())
	}
	if len(sp.Peers()) != 1 {
		t.Fatalf("expected cached peer in Peers(), got %+v", sp.Peers())
	}
}

func TestBeaconAdvertisesAndMergesValidatedDirectAddrs(t *testing.T) {
	idA, _ := crypto.NewIdentity()
	idB, _ := crypto.NewIdentity()

	origProvider := func() []signaling.DirectIP {
		return []signaling.DirectIP{
			{IP: net.ParseIP("10.0.0.6"), Kind: signaling.DirectIPLAN, Interface: "wlan0"},
			{IP: net.ParseIP("100.93.143.22"), Kind: signaling.DirectIPOverlayV4, Interface: "tun1"},
			{IP: net.ParseIP("127.0.0.1"), Kind: signaling.DirectIPLAN, Interface: "lo"},
		}
	}
	signaling.SetDirectIPsProvider(origProvider)
	defer signaling.SetDirectIPsProvider(nil)

	pkt, err := BuildBeacon(idB, "node-b", 45972)
	if err != nil {
		t.Fatalf("BuildBeacon: %v", err)
	}
	b, err := ParseAndVerifyBeacon(pkt, time.Now())
	if err != nil {
		t.Fatalf("ParseAndVerifyBeacon: %v", err)
	}
	if len(b.Addrs) != 2 || b.Addrs[0] != "10.0.0.6:45972" || b.Addrs[1] != "100.93.143.22:45972" {
		t.Fatalf("unexpected beacon addrs: %v", b.Addrs)
	}

	got := validateBeaconAddrs([]string{
		"100.93.143.22:45972",
		"127.0.0.1:45972",
		"0.0.0.0:45972",
		"not-an-addr",
		"10.0.0.6:99999",
		"169.254.1.2:45972",
		"10.0.0.6:45972",
	})
	if len(got) != 2 || got[0] != "100.93.143.22:45972" || got[1] != "10.0.0.6:45972" {
		t.Fatalf("unexpected validated beacon addrs: %v", got)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	nodeA := NewLANDiscovery(LANDiscoveryOptions{
		Port:              0,
		Identity:          idA,
		DeviceName:        "node-a",
		QUICPort:          50001,
		Discoverable:      false,
		BroadcastInterval: 150 * time.Millisecond,
		BindAddr:          "127.0.0.1:0",
	})
	if err := nodeA.Start(ctx); err != nil {
		t.Fatalf("nodeA start: %v", err)
	}
	defer nodeA.Close()

	sender, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("sender: %v", err)
	}
	defer sender.Close()

	if _, err := sender.WriteToUDP(pkt, nodeA.LocalAddr()); err != nil {
		t.Fatalf("WriteToUDP: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		peers := nodeA.Peers()
		if len(peers) == 1 && peers[0].Name == "node-b" {
			addrs := peers[0].Addrs
			if len(addrs) != 3 || addrs[0] != "127.0.0.1:45972" || addrs[1] != "10.0.0.6:45972" || addrs[2] != "100.93.143.22:45972" {
				t.Fatalf("unexpected merged peer addrs: %v", addrs)
			}
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("nodeA did not discover nodeB, got peers: %+v", nodeA.Peers())
}
