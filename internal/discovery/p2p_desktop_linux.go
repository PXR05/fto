//go:build linux && !android

package discovery

import (
	"context"
	"os/exec"
)

type linuxP2PBootstrap struct{}

func newPlatformP2PBootstrap() P2PBootstrap { return &linuxP2PBootstrap{} }

func (p *linuxP2PBootstrap) Available() (bool, string) {
	if hasActiveP2PSubnet() {
		return true, "Wi-Fi Direct active"
	}
	if _, err := exec.LookPath("wpa_cli"); err == nil {
		return true, "wpa_cli ready"
	}
	return false, "wpa_cli unavailable"
}

func (p *linuxP2PBootstrap) TryConnect(ctx context.Context, peerFP string, quicPort int, provider *BLEProvider) error {
	return tryConnectActiveP2PSubnet(ctx, peerFP, quicPort, provider)
}
