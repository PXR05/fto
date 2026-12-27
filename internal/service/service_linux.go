//go:build linux

package service

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"fto/internal/config"
)

func unitName() string {
	if config.IsDev() {
		return "fto-dev.service"
	}
	return "fto.service"
}

func ServiceName() string {
	return unitName()
}

func unitPath() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfgDir, "systemd", "user", unitName()), nil
}

func Install(exePath string) error {
	path, err := unitPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	desc := "fto background peer-to-peer file transfer daemon"
	if config.IsDev() {
		desc += " (dev)"
	}
	content := fmt.Sprintf(`[Unit]
Description=%s
After=network-online.target

[Service]
ExecStart="%s" daemon run
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
`, desc, exePath)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return err
	}
	_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
	if out, err := exec.Command("systemctl", "--user", "enable", "--now", unitName()).CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl enable %s: %w (%s)", unitName(), err, string(out))
	}
	return nil
}

func Uninstall() error {
	_ = exec.Command("systemctl", "--user", "disable", "--now", unitName()).Run()
	path, err := unitPath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
	return nil
}

func IsInstalled() bool {
	path, err := unitPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}
