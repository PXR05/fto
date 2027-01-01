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

func uiDesktopName() string {
	if config.IsDev() {
		return "fto-ui-dev.desktop"
	}
	return "fto-ui.desktop"
}

func uiDesktopPath() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfgDir, "autostart", uiDesktopName()), nil
}

func InstallUI(exePath string) error {
	path, err := uiDesktopPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	name := "FTO"
	if config.IsDev() {
		name = "FTO (dev)"
	}
	content := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=%s
Comment=Direct P2P file transfer and Quick Drop
Exec="%s" --tray
Terminal=false
X-GNOME-Autostart-enabled=true
`, name, exePath)
	return os.WriteFile(path, []byte(content), 0o644)
}

func UninstallUI() error {
	path, err := uiDesktopPath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func IsUIInstalled() bool {
	path, err := uiDesktopPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}
