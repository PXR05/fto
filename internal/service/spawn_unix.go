//go:build !windows

package service

import (
	"os/exec"
	"syscall"
)

func SpawnBackground(exePath string) (int, error) {
	cmd := exec.Command(exePath, "daemon", "run")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid: true,
	}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	return pid, nil
}
