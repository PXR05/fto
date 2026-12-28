package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"fto/internal/config"
)

func uiBinaryName(goos string) string {
	if goos == "windows" {
		return "fto-ui.exe"
	}
	return "fto-ui"
}

func findUIBinary(goos, selfExe string, lookPath func(string) (string, error)) (string, error) {
	name := uiBinaryName(goos)
	candidates := []string{}
	if selfExe != "" {
		dir := filepath.Dir(selfExe)
		candidates = append(candidates, filepath.Join(dir, name))
		if resolved, err := filepath.EvalSymlinks(selfExe); err == nil && resolved != selfExe {
			candidates = append(candidates, filepath.Join(filepath.Dir(resolved), name))
		}
	}
	if goos == "darwin" && !config.IsDev() {
		candidates = append(candidates,
			"/Applications/FTO.app/Contents/MacOS/FTO",
			"/Applications/FTO.app/Contents/MacOS/fto-ui",
		)
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, nil
		}
	}
	if lookPath != nil {
		if p, err := lookPath(name); err == nil && p != "" {
			return p, nil
		}
	}
	return "", errors.New("fto-ui binary not found")
}

func runUI(args []string) int {
	selfExe, _ := os.Executable()
	bin, err := findUIBinary(runtime.GOOS, selfExe, exec.LookPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v (install fto-ui alongside fto or via the FTO installer)\n", err)
		return 1
	}
	cmd := exec.Command(bin, args...)
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Stdin = nil
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "error launching %s: %v\n", bin, err)
		return 1
	}
	_ = cmd.Process.Release()
	return 0
}
