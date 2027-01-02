//go:build linux

package desktopui

import (
	"os/exec"
	"strings"
)

func notifyIncomingOffer(_, _, _, _ string) bool {
	return false
}

func notifyTransferComplete(title, body, savedPath string) bool {
	if _, err := exec.LookPath("notify-send"); err != nil {
		return false
	}
	args := []string{"-a", "FTO"}
	if savedPath != "" {
		args = append(args, "-A", "open=Open", "-A", "folder=Show in Folder")
	}
	args = append(args, title, body)
	go func() {
		out, err := exec.Command("notify-send", args...).Output()
		if err != nil {
			return
		}
		switch strings.TrimSpace(string(out)) {
		case "open":
			_ = openLocalPath(savedPath)
		case "folder":
			_ = revealInFolder(savedPath)
		}
	}()
	return true
}
