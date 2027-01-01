//go:build linux && !android

package discovery

import (
	"context"
	"os"
	"path/filepath"
)

type linuxBLEAdapter struct {
	available bool
	reason    string
}

func newPlatformBLEAdapter() BLEAdapter {
	matches, err := filepath.Glob("/sys/class/bluetooth/hci*")
	if err != nil || len(matches) == 0 {
		return &linuxBLEAdapter{available: false, reason: "No Bluetooth adapter detected"}
	}
	if _, err := os.Stat("/run/dbus/system_bus_socket"); err != nil {
		return &linuxBLEAdapter{available: false, reason: "BlueZ D-Bus unavailable"}
	}
	return &linuxBLEAdapter{available: true, reason: "Ready (" + filepath.Base(matches[0]) + ")"}
}

func (a *linuxBLEAdapter) Available() (bool, string) {
	return a.available, a.reason
}

func (a *linuxBLEAdapter) StartAdvertise(_ context.Context, _ string, _ []byte) error { return nil }
func (a *linuxBLEAdapter) StopAdvertise() error                                       { return nil }
func (a *linuxBLEAdapter) StartScan(_ context.Context, _ string, _ func([]byte, string)) error {
	return nil
}
func (a *linuxBLEAdapter) Close() error { return nil }
