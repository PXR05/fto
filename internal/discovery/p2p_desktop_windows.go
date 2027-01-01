//go:build windows

package discovery

import "context"

type windowsP2PBootstrap struct{}

func newPlatformP2PBootstrap() P2PBootstrap { return &windowsP2PBootstrap{} }

func (p *windowsP2PBootstrap) Available() (bool, string) {
	if hasActiveP2PSubnet() {
		return true, "Wi-Fi Direct active"
	}
	return false, "No Wi-Fi Direct group active"
}

func (p *windowsP2PBootstrap) TryConnect(ctx context.Context, peerFP string, quicPort int, provider *BLEProvider) error {
	return tryConnectActiveP2PSubnet(ctx, peerFP, quicPort, provider)
}
