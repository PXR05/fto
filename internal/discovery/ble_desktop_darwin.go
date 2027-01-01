//go:build darwin && !fto_ble

package discovery

import "context"

type darwinStubBLEAdapter struct{}

func newPlatformBLEAdapter() BLEAdapter { return &darwinStubBLEAdapter{} }

func (a *darwinStubBLEAdapter) Available() (bool, string) {
	return false, "BLE requires CoreBluetooth build (fto_ble)"
}

func (a *darwinStubBLEAdapter) StartAdvertise(_ context.Context, _ string, _ []byte) error {
	return nil
}
func (a *darwinStubBLEAdapter) StopAdvertise() error { return nil }
func (a *darwinStubBLEAdapter) StartScan(_ context.Context, _ string, _ func([]byte, string)) error {
	return nil
}
func (a *darwinStubBLEAdapter) Close() error { return nil }
