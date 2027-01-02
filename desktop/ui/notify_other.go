//go:build !windows && !linux

package desktopui

func notifyIncomingOffer(_, _, _, _ string) bool {
	return false
}

func notifyTransferComplete(_, _, _ string) bool {
	return false
}
