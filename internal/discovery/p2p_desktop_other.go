//go:build !windows && !(linux && !android)

package discovery

import "context"

type noopP2PBootstrap struct{}

func newPlatformP2PBootstrap() P2PBootstrap { return &noopP2PBootstrap{} }

func (p *noopP2PBootstrap) Available() (bool, string) {
	return false, "Wi-Fi Direct unavailable on this platform"
}

func (p *noopP2PBootstrap) TryConnect(_ context.Context, _ string, _ int, _ *BLEProvider) error {
	return nil
}
