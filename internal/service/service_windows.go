//go:build windows

package service

import (
	"fmt"
	"os/exec"
	"syscall"

	"fto/internal/config"
)

func taskName() string {
	if config.IsDev() {
		return "fto-daemon-dev"
	}
	return "fto-daemon"
}

func ServiceName() string {
	return taskName()
}

func Install(exePath string) error {
	tr := fmt.Sprintf(`"%s" daemon run`, exePath)
	cmd := exec.Command("schtasks", "/Create", "/F", "/SC", "ONLOGON", "/TN", taskName(), "/TR", tr)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("register login task %s: %w (%s)", taskName(), err, string(out))
	}
	return nil
}

func Uninstall() error {
	cmd := exec.Command("schtasks", "/Delete", "/F", "/TN", taskName())
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("remove login task %s: %w (%s)", taskName(), err, string(out))
	}
	return nil
}

func IsInstalled() bool {
	return exec.Command("schtasks", "/Query", "/TN", taskName()).Run() == nil
}

func SpawnBackground(exePath string) (int, error) {
	cmd := exec.Command(exePath, "daemon", "run")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000 | 0x00000200,
	}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	return pid, nil
}
