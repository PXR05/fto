package desktopui

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"fto/internal/protocol"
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

func revealInFolder(target string) error {
	p := strings.TrimSpace(target)
	if p == "" {
		return errors.New("empty path")
	}
	abs, err := filepath.Abs(p)
	if err == nil {
		p = abs
	}
	switch runtime.GOOS {
	case "windows":
		return exec.Command("explorer", "/select,"+p).Start()
	case "darwin":
		return exec.Command("open", "-R", p).Start()
	default:
		parent := p
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			parent = filepath.Dir(p)
		}
		return exec.Command("xdg-open", parent).Start()
	}
}

func openSafeURL(raw string) error {
	u := strings.TrimSpace(raw)
	if !protocol.IsSafeWebURL(u) {
		return errors.New("only http and https URLs can be opened")
	}
	switch runtime.GOOS {
	case "windows":
		return exec.Command("cmd", "/c", "start", "", u).Start()
	case "darwin":
		return exec.Command("open", u).Start()
	default:
		return exec.Command("xdg-open", u).Start()
	}
}
