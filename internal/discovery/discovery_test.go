package discovery

import (
	"context"
	"net"
	"testing"
	"time"

	"fto/internal/crypto"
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
