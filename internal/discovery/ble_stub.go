//go:build !fto_ble

package discovery

import "context"

func StartDesktopBLE(_ context.Context, _ *BLEProvider) error {
	return nil
}
