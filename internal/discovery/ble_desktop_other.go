//go:build !windows && !(linux && !android) && !(darwin && !fto_ble)

package discovery

import "context"

type noopBLEAdapter struct{}

func newPlatformBLEAdapter() BLEAdapter { return &noopBLEAdapter{} }

func (a *noopBLEAdapter) Available() (bool, string) {
	return false, "Bluetooth unavailable on this platform"
}
func (a *noopBLEAdapter) StartAdvertise(_ context.Context, _ string, _ []byte) error { return nil }
func (a *noopBLEAdapter) StopAdvertise() error                                       { return nil }
func (a *noopBLEAdapter) StartScan(_ context.Context, _ string, _ func([]byte, string)) error {
	return nil
}
func (a *noopBLEAdapter) Close() error { return nil }
