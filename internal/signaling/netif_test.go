package signaling

import (
	"net"
	"testing"
)

func TestIsOverlayIP(t *testing.T) {
	cases := []struct {
		ip   string
		want bool
	}{
		{"100.64.0.1", true},
		{"100.114.57.103", true},
		{"100.127.255.254", true},
		{"100.63.255.255", false},
		{"100.128.0.1", false},
		{"10.0.0.101", false},
		{"192.168.1.10", false},
		{"8.8.8.8", false},
		{"fd7a:115c:a1e0::2f01:d039", true},
		{"fc00::1", true},
		{"2405:8180:303:67b3::1", false},
		{"fe80::1", false},
	}
	for _, tc := range cases {
		got := IsOverlayIP(net.ParseIP(tc.ip))
		if got != tc.want {
			t.Errorf("IsOverlayIP(%s) = %v, want %v", tc.ip, got, tc.want)
		}
	}
}

func TestIsVirtualBridge(t *testing.T) {
	if !isVirtualBridge("docker0") || !isVirtualBridge("br-a42691646772") || !isVirtualBridge("veth4d0d288") {
		t.Fatal("expected docker/br-/veth interfaces to be classified as virtual bridges")
	}
	if isVirtualBridge("wlp0s20f3") || isVirtualBridge("tailscale0") || isVirtualBridge("wg0") {
		t.Fatal("real or overlay interfaces should not be classified as virtual bridges")
	}
}

func TestRankDirectIPsAndTicketRoundTrip(t *testing.T) {
	entries := []DirectIP{
		{IP: net.ParseIP("fd7a:115c:a1e0::2f01:d039"), Kind: DirectIPOverlayV6, Interface: "tailscale0"},
		{IP: net.ParseIP("100.126.208.54"), Kind: DirectIPOverlayV4, Interface: "tailscale0"},
		{IP: net.ParseIP("10.0.0.101"), Kind: DirectIPLAN, Interface: "wlp0s20f3"},
		{IP: net.ParseIP("10.0.0.101"), Kind: DirectIPLAN, Interface: "eth0"},
	}
	ranked := rankDirectIPs(entries, 8)
	if len(ranked) != 3 {
		t.Fatalf("expected 3 deduplicated entries, got %d", len(ranked))
	}
	if ranked[0].Kind != DirectIPLAN || ranked[1].Kind != DirectIPOverlayV4 || ranked[2].Kind != DirectIPOverlayV6 {
		t.Fatalf("unexpected ranking order: %+v", ranked)
	}

	offer := &Offer{
		Version:     TicketVersion,
		Token:       "AAAAAAAAAAA",
		Fingerprint: "BBBBBBBBBBBBBBBBBBBBBB",
		Direct: []string{
			"10.0.0.101:41234",
			"100.126.208.54:41234",
			"[fd7a:115c:a1e0::2f01:d039]:41234",
		},
	}
	enc, err := EncodeOffer(offer)
	if err != nil {
		t.Fatalf("EncodeOffer: %v", err)
	}
	dec, err := DecodeOffer(enc)
	if err != nil {
		t.Fatalf("DecodeOffer: %v", err)
	}
	if len(dec.Direct) != 3 || dec.Direct[2] != "[fd7a:115c:a1e0::2f01:d039]:41234" {
		t.Fatalf("unexpected decoded direct addrs: %+v", dec.Direct)
	}
}

func TestSetDirectIPsProvider(t *testing.T) {
	defer SetDirectIPsProvider(nil)
	SetDirectIPsProvider(func() []DirectIP {
		return []DirectIP{
			{IP: net.ParseIP("100.64.0.9"), Kind: DirectIPOverlayV4, Interface: "tun0"},
			{IP: net.ParseIP("192.168.1.50"), Kind: DirectIPLAN, Interface: "wlan0"},
			{IP: net.ParseIP("fd7a:115c:a1e0::1"), Kind: DirectIPOverlayV6, Interface: "tun0"},
		}
	})
	got := DirectIPs()
	if len(got) != 3 {
		t.Fatalf("expected 3 IPs, got %d", len(got))
	}
	if got[0].Kind != DirectIPLAN || got[1].Kind != DirectIPOverlayV4 || got[2].Kind != DirectIPOverlayV6 {
		t.Fatalf("unexpected ranking order: %+v", got)
	}
}

func TestClassifyP2PAndRejectLinkLocal(t *testing.T) {
	if kind, ok := classifyInterfaceIP(net.ParseIP("192.168.49.1"), "p2p-wlan0-0"); !ok || kind != NetP2P {
		t.Fatalf("expected p2p-wlan0-0 192.168.49.1 to be NetP2P, got %v %v", kind, ok)
	}
	if kind, ok := classifyInterfaceIP(net.ParseIP("192.168.49.42"), "wlan0"); !ok || kind != NetP2P {
		t.Fatalf("expected 192.168.49.42 to be NetP2P, got %v %v", kind, ok)
	}
	if kind, ok := classifyInterfaceIP(net.ParseIP("192.168.137.1"), "Microsoft Wi-Fi Direct Virtual Adapter"); !ok || kind != NetP2P {
		t.Fatalf("expected Windows Wi-Fi Direct adapter to be NetP2P, got %v %v", kind, ok)
	}
	if _, ok := classifyInterfaceIP(net.ParseIP("169.254.10.20"), "p2p0"); ok {
		t.Fatal("link-local IPv4 must be rejected even on p2p interface")
	}
	if _, ok := classifyInterfaceIP(net.ParseIP("fe80::1"), "p2p-wlan0-0"); ok {
		t.Fatal("link-local IPv6 must be rejected even on p2p interface")
	}
	ranked := rankDirectIPs([]DirectIP{
		{IP: net.ParseIP("10.0.0.5"), Kind: DirectIPLAN, Interface: "wlan0"},
		{IP: net.ParseIP("192.168.49.1"), Kind: DirectIPP2P, Interface: "p2p-wlan0-0"},
	}, 8)
	if len(ranked) != 2 || ranked[0].Kind != DirectIPP2P {
		t.Fatalf("expected DirectIPP2P ranked first, got %+v", ranked)
	}
}

func TestDirectIPsForRelayExcludesP2PAndLinkLocal(t *testing.T) {
	defer SetDirectIPsProvider(nil)
	SetDirectIPsProvider(func() []DirectIP {
		return []DirectIP{
			{IP: net.ParseIP("192.168.49.1"), Kind: DirectIPP2P, Interface: "p2p-wlan0-0"},
			{IP: net.ParseIP("169.254.1.2"), Kind: DirectIPLAN, Interface: "eth0"},
			{IP: net.ParseIP("192.168.1.42"), Kind: DirectIPLAN, Interface: "wlan0"},
			{IP: net.ParseIP("100.64.0.10"), Kind: DirectIPOverlayV4, Interface: "tailscale0"},
		}
	})
	got := DirectIPsForRelay()
	if len(got) != 2 {
		t.Fatalf("expected 2 relay-safe IPs, got %d: %+v", len(got), got)
	}
	for _, e := range got {
		if IsP2PIP(e.IP) || e.Kind == DirectIPP2P || e.IP.IsLinkLocalUnicast() {
			t.Fatalf("relay IPs must exclude P2P and link-local: %+v", e)
		}
	}
}
