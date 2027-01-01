package discovery

import (
	"context"
	"net"
	"strconv"
	"time"

	"fto/internal/signaling"
)

func hasActiveP2PSubnet() bool {
	ifaces, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			if signaling.IsP2PIP(ipNet.IP) {
				return true
			}
		}
	}
	return false
}

func tryConnectActiveP2PSubnet(ctx context.Context, peerFP string, quicPort int, provider *BLEProvider) error {
	if provider == nil || quicPort <= 0 || !hasActiveP2PSubnet() {
		return nil
	}
	target := net.JoinHostPort(AndroidWifiDirectGOIP, strconv.Itoa(quicPort))
	d := net.Dialer{Timeout: 800 * time.Millisecond}
	if conn, err := d.DialContext(ctx, "udp", target); err == nil {
		_ = conn.Close()
		provider.InjectEndpoint(peerFP, AndroidWifiDirectGOIP, quicPort, "p2p")
	}
	return nil
}
