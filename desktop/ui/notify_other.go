//go:build !windows && !linux

package desktopui

func notifyTransferComplete(_, _, _ string) bool {
	return false
}
