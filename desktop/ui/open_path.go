package desktopui

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func openLocalPath(target string) error {
	p := strings.TrimSpace(target)
	if p == "" {
		return errors.New("empty path")
	}
	abs, err := filepath.Abs(p)
	if err == nil {
		p = abs
	}
	if _, err := os.Stat(p); err != nil {
		parent := filepath.Dir(p)
		if _, perr := os.Stat(parent); perr == nil {
			p = parent
		} else {
			return err
		}
	}
	switch runtime.GOOS {
	case "windows":
		return exec.Command("cmd", "/c", "start", "", p).Start()
	case "darwin":
		return exec.Command("open", p).Start()
	default:
		return exec.Command("xdg-open", p).Start()
	}
}
