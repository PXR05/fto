package updater

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type Component string

const (
	ComponentCLI      Component = "cli"
	ComponentUI       Component = "ui"
	ComponentAppImage Component = "appimage"
)

var ErrManagedInstall = errors.New("managed installation cannot self-update")

type Target struct {
	Component Component
	Path      string
	AssetName string
}

type InstallLayout struct {
	Mode       string
	Targets    []Target
	CLIPath    string
	UIPath     string
	Writable   bool
	ManageHint string
}

type ApplyOptions struct {
	Layout     *InstallLayout
	BeforeSwap func(ctx context.Context) error
	AfterSwap  func(ctx context.Context, updated []Target) error
	OnProgress func(component Component, done, total int64)
}

type UnifiedResult struct {
	Info    *Info
	Layout  InstallLayout
	Updated []Target
}

func AssetNameFor(comp Component, goos, goarch string) string {
	switch comp {
	case ComponentAppImage:
		return fmt.Sprintf("fto-linux-%s.AppImage", goarch)
	case ComponentUI:
		switch goos {
		case "windows":
			return fmt.Sprintf("fto-ui-windows-%s.exe", goarch)
		default:
			return fmt.Sprintf("fto-ui-%s-%s", goos, goarch)
		}
	default:
		return AssetName(goos, goarch, false)
	}
}

func DetectCurrentLayout() InstallLayout {
	exe, err := os.Executable()
	if err != nil {
		exe = ""
	}
	return DetectLayout(exe, runtime.GOOS, runtime.GOARCH, os.Getenv("APPIMAGE"))
}

func DetectLayout(currentExe, goos, goarch, appImageEnv string) InstallLayout {
	if goos == "linux" && strings.TrimSpace(appImageEnv) != "" {
		target := Target{
			Component: ComponentAppImage,
			Path:      appImageEnv,
			AssetName: AssetNameFor(ComponentAppImage, goos, goarch),
		}
		writable := isDirWritable(filepath.Dir(appImageEnv))
		layout := InstallLayout{
			Mode:     "appimage",
			Targets:  []Target{target},
			CLIPath:  appImageEnv,
			UIPath:   appImageEnv,
			Writable: writable,
		}
		if !writable {
			layout.Mode = "managed"
			layout.ManageHint = managedInstallHint(goos)
		}
		return layout
	}

	resolved := currentExe
	if resolved != "" {
		if r, err := filepath.EvalSymlinks(resolved); err == nil {
			resolved = r
		}
	}

	cliName := "fto"
	uiName := "fto-ui"
	if goos == "windows" {
		cliName = "fto.exe"
		uiName = "fto-ui.exe"
	}

	baseLower := strings.ToLower(filepath.Base(resolved))
	isUI := strings.HasPrefix(baseLower, "fto-ui") || baseLower == "fto.app" || (goos == "darwin" && strings.Contains(resolved, "FTO.app/Contents/MacOS/"))

	var cliPath, uiPath string
	dir := filepath.Dir(resolved)
	if isUI {
		uiPath = resolved
		cliPath = findFirstExisting([]string{
			filepath.Join(dir, cliName),
			"/usr/local/bin/fto",
			"/usr/bin/fto",
		})
	} else {
		cliPath = resolved
		candidates := []string{
			filepath.Join(dir, uiName),
		}
		if goos == "darwin" {
			candidates = append(candidates,
				"/Applications/FTO.app/Contents/MacOS/FTO",
				"/Applications/FTO.app/Contents/MacOS/fto-ui",
			)
		}
		uiPath = findFirstExisting(candidates)
	}

	var targets []Target
	if cliPath != "" {
		targets = append(targets, Target{
			Component: ComponentCLI,
			Path:      cliPath,
			AssetName: AssetNameFor(ComponentCLI, goos, goarch),
		})
	}
	if uiPath != "" && uiPath != cliPath {
		targets = append(targets, Target{
			Component: ComponentUI,
			Path:      uiPath,
			AssetName: AssetNameFor(ComponentUI, goos, goarch),
		})
	}

	writable := len(targets) > 0
	for _, t := range targets {
		if !isDirWritable(filepath.Dir(t.Path)) {
			writable = false
			break
		}
	}

	mode := "standalone"
	hint := ""
	if !writable {
		mode = "managed"
		hint = managedInstallHint(goos)
	}

	return InstallLayout{
		Mode:       mode,
		Targets:    targets,
		CLIPath:    cliPath,
		UIPath:     uiPath,
		Writable:   writable,
		ManageHint: hint,
	}
}

func managedInstallHint(goos string) string {
	switch goos {
	case "linux":
		return "FTO is installed in a system directory. Update using your package manager (.deb/.rpm) or download the latest release at https://github.com/PXR05/fto/releases/latest"
	case "darwin":
		return "FTO is installed in a protected directory. Download the latest .pkg installer at https://github.com/PXR05/fto/releases/latest"
	default:
		return "FTO install directory is not writable. Re-run the latest installer from https://github.com/PXR05/fto/releases/latest"
	}
}

func findFirstExisting(paths []string) string {
	for _, p := range paths {
		if p == "" {
			continue
		}
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			if r, err := filepath.EvalSymlinks(p); err == nil {
				return r
			}
			return p
		}
	}
	return ""
}

func isDirWritable(dir string) bool {
	if dir == "" {
		return false
	}
	f, err := os.CreateTemp(dir, ".fto-write-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

func CleanupOldAll() {
	layout := DetectCurrentLayout()
	for _, t := range layout.Targets {
		if t.Path != "" {
			_ = os.Remove(t.Path + ".old")
		}
	}
	CleanupOld()
}

func ApplyUnified(ctx context.Context, current string, opts ApplyOptions) (*UnifiedResult, error) {
	layout := DetectCurrentLayout()
	if opts.Layout != nil {
		layout = *opts.Layout
	}

	rel, err := fetchLatestRelease(ctx)
	if err != nil {
		return nil, err
	}

	primaryAsset := AssetName(runtime.GOOS, runtime.GOARCH, layout.Mode == "appimage")
	if len(layout.Targets) > 0 {
		primaryAsset = layout.Targets[0].AssetName
	}

	info := &Info{
		Current:   current,
		Latest:    rel.TagName,
		AssetName: primaryAsset,
		HasUpdate: isNewer(rel.TagName, current),
	}
	assetURLs := make(map[string]string, len(rel.Assets))
	for _, a := range rel.Assets {
		assetURLs[a.Name] = a.BrowserDownloadURL
		if a.Name == primaryAsset {
			info.DownloadURL = a.BrowserDownloadURL
		}
		if a.Name == "checksums.txt" {
			info.ChecksumURL = a.BrowserDownloadURL
		}
	}

	res := &UnifiedResult{
		Info:   info,
		Layout: layout,
	}
	if !info.HasUpdate {
		return res, nil
	}
	if !layout.Writable {
		return res, fmt.Errorf("%w: %s", ErrManagedInstall, layout.ManageHint)
	}
	if len(layout.Targets) == 0 {
		return res, errors.New("no updatable FTO binaries found")
	}

	var checksums map[string]string
	if info.ChecksumURL != "" {
		checksums, err = fetchAllChecksums(ctx, info.ChecksumURL)
		if err != nil {
			return res, err
		}
	}

	type stagedTarget struct {
		target  Target
		tmpPath string
		bakPath string
	}
	staged := make([]stagedTarget, 0, len(layout.Targets))
	cleanupStaged := func() {
		for _, st := range staged {
			if st.tmpPath != "" {
				_ = os.Remove(st.tmpPath)
			}
		}
	}
	defer cleanupStaged()

	for _, t := range layout.Targets {
		dlURL := assetURLs[t.AssetName]
		if dlURL == "" {
			return res, fmt.Errorf("no release asset found for %s", t.AssetName)
		}
		var expectedHash string
		if checksums != nil {
			expectedHash = checksums[t.AssetName]
			if expectedHash == "" {
				return res, fmt.Errorf("checksum not found for %s", t.AssetName)
			}
		}
		var progressFn func(int64, int64)
		if opts.OnProgress != nil {
			comp := t.Component
			progressFn = func(done, total int64) {
				opts.OnProgress(comp, done, total)
			}
		}
		tmpPath, gotHash, err := downloadAsset(ctx, dlURL, filepath.Dir(t.Path), progressFn)
		if err != nil {
			return res, fmt.Errorf("download %s: %w", t.AssetName, err)
		}
		if expectedHash != "" && !strings.EqualFold(gotHash, expectedHash) {
			_ = os.Remove(tmpPath)
			return res, fmt.Errorf("checksum mismatch for %s: got %s, want %s", t.AssetName, gotHash, expectedHash)
		}
		staged = append(staged, stagedTarget{
			target:  t,
			tmpPath: tmpPath,
		})
	}

	if opts.BeforeSwap != nil {
		if err := opts.BeforeSwap(ctx); err != nil {
			return res, fmt.Errorf("prepare update: %w", err)
		}
	}

	swapped := make([]stagedTarget, 0, len(staged))
	rollback := func() {
		for i := len(swapped) - 1; i >= 0; i-- {
			st := swapped[i]
			if st.bakPath != "" {
				_ = os.Remove(st.target.Path)
				_ = os.Rename(st.bakPath, st.target.Path)
			}
		}
	}

	for i := range staged {
		bakPath, err := swapBinaryWithBackup(staged[i].tmpPath, staged[i].target.Path)
		if err != nil {
			rollback()
			return res, fmt.Errorf("replace %s: %w", staged[i].target.Path, err)
		}
		staged[i].tmpPath = ""
		staged[i].bakPath = bakPath
		swapped = append(swapped, staged[i])
		res.Updated = append(res.Updated, staged[i].target)
	}

	if runtime.GOOS != "windows" {
		for _, st := range swapped {
			if st.bakPath != "" {
				_ = os.Remove(st.bakPath)
			}
		}
	}

	if opts.AfterSwap != nil {
		if err := opts.AfterSwap(ctx, res.Updated); err != nil {
			return res, fmt.Errorf("post-update restart: %w", err)
		}
	}

	return res, nil
}

func swapBinaryWithBackup(tmpPath, targetPath string) (string, error) {
	if runtime.GOOS != "windows" {
		if err := os.Chmod(tmpPath, 0o755); err != nil {
			return "", err
		}
	}
	bakPath := targetPath + ".old"
	_ = os.Remove(bakPath)
	if _, err := os.Stat(targetPath); err == nil {
		if err := os.Rename(targetPath, bakPath); err != nil {
			return "", err
		}
	} else {
		bakPath = ""
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		if bakPath != "" {
			_ = os.Rename(bakPath, targetPath)
		}
		return "", err
	}
	return bakPath, nil
}
