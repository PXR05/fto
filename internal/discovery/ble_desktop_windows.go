//go:build windows

package discovery

import (
	"context"
	"syscall"
	"unsafe"
)

var (
	modBluetoothAPIs            = syscall.NewLazyDLL("BluetoothAPIs.dll")
	procBluetoothFindFirstRadio = modBluetoothAPIs.NewProc("BluetoothFindFirstRadio")
	procBluetoothFindRadioClose = modBluetoothAPIs.NewProc("BluetoothFindRadioClose")
)

type btFindRadioParams struct {
	dwSize uint32
}

type windowsBLEAdapter struct {
	available bool
	reason    string
}

func newPlatformBLEAdapter() BLEAdapter {
	if err := procBluetoothFindFirstRadio.Find(); err != nil {
		return &windowsBLEAdapter{available: false, reason: "Bluetooth API unavailable"}
	}
	params := btFindRadioParams{dwSize: uint32(unsafe.Sizeof(btFindRadioParams{}))}
	var hRadio uintptr
	hFind, _, _ := procBluetoothFindFirstRadio.Call(
		uintptr(unsafe.Pointer(&params)),
		uintptr(unsafe.Pointer(&hRadio)),
	)
	if hFind == 0 {
		return &windowsBLEAdapter{available: false, reason: "No Bluetooth radio detected"}
	}
	if hRadio != 0 {
		_ = syscall.CloseHandle(syscall.Handle(hRadio))
	}
	_, _, _ = procBluetoothFindRadioClose.Call(hFind)
	return &windowsBLEAdapter{
		available: true,
		reason:    "Ready",
	}
}

func (a *windowsBLEAdapter) Available() (bool, string) {
	return a.available, a.reason
}

func (a *windowsBLEAdapter) StartAdvertise(_ context.Context, _ string, _ []byte) error {
	return nil
}

func (a *windowsBLEAdapter) StopAdvertise() error { return nil }

func (a *windowsBLEAdapter) StartScan(_ context.Context, _ string, _ func([]byte, string)) error {
	return nil
}

func (a *windowsBLEAdapter) Close() error { return nil }
