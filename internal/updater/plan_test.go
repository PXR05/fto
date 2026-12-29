package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestDetectLayoutStandalonePair(t *testing.T) {
	dir := t.TempDir()
	cliName := "fto"
	uiName := "fto-ui"
	if runtime.GOOS == "windows" {
		cliName = "fto.exe"
		uiName = "fto-ui.exe"
	}
	cliPath := filepath.Join(dir, cliName)
	uiPath := filepath.Join(dir, uiName)
	if err := os.WriteFile(cliPath, []byte("old-cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(uiPath, []byte("old-ui"), 0o755); err != nil {
		t.Fatal(err)
	}

	fromCLI := DetectLayout(cliPath, runtime.GOOS, runtime.GOARCH, "")
	if fromCLI.Mode != "standalone" || !fromCLI.Writable {
		t.Fatalf("unexpected layout from CLI: %+v", fromCLI)
	}
	if len(fromCLI.Targets) != 2 {
		t.Fatalf("expected 2 targets from CLI, got %d: %+v", len(fromCLI.Targets), fromCLI.Targets)
	}

	fromUI := DetectLayout(uiPath, runtime.GOOS, runtime.GOARCH, "")
	if fromUI.Mode != "standalone" || !fromUI.Writable {
		t.Fatalf("unexpected layout from UI: %+v", fromUI)
	}
	if len(fromUI.Targets) != 2 {
		t.Fatalf("expected 2 targets from UI, got %d: %+v", len(fromUI.Targets), fromUI.Targets)
	}
}

func TestDetectLayoutAppImage(t *testing.T) {
	dir := t.TempDir()
	appImg := filepath.Join(dir, "fto-linux-amd64.AppImage")
	if err := os.WriteFile(appImg, []byte("appimage"), 0o755); err != nil {
		t.Fatal(err)
	}
	layout := DetectLayout("/tmp/mount/usr/bin/fto", "linux", "amd64", appImg)
	if layout.Mode != "appimage" || !layout.Writable {
		t.Fatalf("expected writable appimage layout, got %+v", layout)
	}
	if len(layout.Targets) != 1 || layout.Targets[0].Component != ComponentAppImage {
		t.Fatalf("unexpected appimage targets: %+v", layout.Targets)
	}
}

func TestApplyUnifiedSwapsBothBinariesAtomically(t *testing.T) {
	dir := t.TempDir()
	cliPath := filepath.Join(dir, "fto.exe")
	uiPath := filepath.Join(dir, "fto-ui.exe")
	if err := os.WriteFile(cliPath, []byte("old-cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(uiPath, []byte("old-ui"), 0o755); err != nil {
		t.Fatal(err)
	}

	newCLI := []byte("new-cli-binary-v2.4.0")
	newUI := []byte("new-ui-binary-v2.4.0")
	cliAsset := AssetNameFor(ComponentCLI, "windows", "amd64")
	uiAsset := AssetNameFor(ComponentUI, "windows", "amd64")

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/" + Repo + "/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v2.4.0",
				"assets": []map[string]string{
					{"name": cliAsset, "browser_download_url": srv.URL + "/dl/" + cliAsset},
					{"name": uiAsset, "browser_download_url": srv.URL + "/dl/" + uiAsset},
					{"name": "checksums.txt", "browser_download_url": srv.URL + "/dl/checksums.txt"},
				},
			})
		case "/dl/" + cliAsset:
			_, _ = w.Write(newCLI)
		case "/dl/" + uiAsset:
			_, _ = w.Write(newUI)
		case "/dl/checksums.txt":
			fmt.Fprintf(w, "%s  %s\n%s  %s\n", sha256Hex(newCLI), cliAsset, sha256Hex(newUI), uiAsset)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	prevBase := APIBase
	APIBase = srv.URL
	defer func() { APIBase = prevBase }()

	beforeCalled := false
	afterCalled := false
	layout := InstallLayout{
		Mode:     "standalone",
		Writable: true,
		CLIPath:  cliPath,
		UIPath:   uiPath,
		Targets: []Target{
			{Component: ComponentCLI, Path: cliPath, AssetName: cliAsset},
			{Component: ComponentUI, Path: uiPath, AssetName: uiAsset},
		},
	}

	res, err := ApplyUnified(context.Background(), "2.3.0", ApplyOptions{
		Layout: &layout,
		BeforeSwap: func(context.Context) error {
			beforeCalled = true
			return nil
		},
		AfterSwap: func(_ context.Context, updated []Target) error {
			afterCalled = true
			if len(updated) != 2 {
				t.Errorf("expected 2 updated targets, got %d", len(updated))
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("ApplyUnified failed: %v", err)
	}
	if !beforeCalled || !afterCalled {
		t.Fatalf("expected BeforeSwap and AfterSwap hooks to run (before=%v after=%v)", beforeCalled, afterCalled)
	}
	if res == nil || !res.Info.HasUpdate || len(res.Updated) != 2 {
		t.Fatalf("unexpected result: %+v", res)
	}
	gotCLI, _ := os.ReadFile(cliPath)
	gotUI, _ := os.ReadFile(uiPath)
	if string(gotCLI) != string(newCLI) || string(gotUI) != string(newUI) {
		t.Fatalf("binaries not updated: cli=%q ui=%q", string(gotCLI), string(gotUI))
	}
}

func TestApplyUnifiedAbortsOnChecksumMismatchBeforeTouchingBinaries(t *testing.T) {
	dir := t.TempDir()
	cliPath := filepath.Join(dir, "fto.exe")
	uiPath := filepath.Join(dir, "fto-ui.exe")
	_ = os.WriteFile(cliPath, []byte("old-cli"), 0o755)
	_ = os.WriteFile(uiPath, []byte("old-ui"), 0o755)

	newCLI := []byte("new-cli")
	newUI := []byte("corrupted-ui")
	cliAsset := AssetNameFor(ComponentCLI, "windows", "amd64")
	uiAsset := AssetNameFor(ComponentUI, "windows", "amd64")

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/" + Repo + "/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v2.4.0",
				"assets": []map[string]string{
					{"name": cliAsset, "browser_download_url": srv.URL + "/dl/" + cliAsset},
					{"name": uiAsset, "browser_download_url": srv.URL + "/dl/" + uiAsset},
					{"name": "checksums.txt", "browser_download_url": srv.URL + "/dl/checksums.txt"},
				},
			})
		case "/dl/" + cliAsset:
			_, _ = w.Write(newCLI)
		case "/dl/" + uiAsset:
			_, _ = w.Write(newUI)
		case "/dl/checksums.txt":
			fmt.Fprintf(w, "%s  %s\n%s  %s\n", sha256Hex(newCLI), cliAsset, "0000000000000000000000000000000000000000000000000000000000000000", uiAsset)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	prevBase := APIBase
	APIBase = srv.URL
	defer func() { APIBase = prevBase }()

	beforeCalled := false
	layout := InstallLayout{
		Mode:     "standalone",
		Writable: true,
		Targets: []Target{
			{Component: ComponentCLI, Path: cliPath, AssetName: cliAsset},
			{Component: ComponentUI, Path: uiPath, AssetName: uiAsset},
		},
	}

	_, err := ApplyUnified(context.Background(), "2.3.0", ApplyOptions{
		Layout: &layout,
		BeforeSwap: func(context.Context) error {
			beforeCalled = true
			return nil
		},
	})
	if err == nil {
		t.Fatal("expected checksum mismatch error")
	}
	if beforeCalled {
		t.Fatal("BeforeSwap must not be called if download/checksum verification fails")
	}
	gotCLI, _ := os.ReadFile(cliPath)
	gotUI, _ := os.ReadFile(uiPath)
	if string(gotCLI) != "old-cli" || string(gotUI) != "old-ui" {
		t.Fatalf("existing binaries should remain untouched on mismatch: cli=%q ui=%q", string(gotCLI), string(gotUI))
	}
}

func TestApplyUnifiedRejectsManagedInstall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v2.4.0",
			"assets":   []map[string]string{},
		})
	}))
	defer srv.Close()

	prevBase := APIBase
	APIBase = srv.URL
	defer func() { APIBase = prevBase }()

	layout := InstallLayout{
		Mode:       "managed",
		Writable:   false,
		ManageHint: "use apt",
	}
	_, err := ApplyUnified(context.Background(), "2.3.0", ApplyOptions{Layout: &layout})
	if !errors.Is(err, ErrManagedInstall) {
		t.Fatalf("expected ErrManagedInstall, got %v", err)
	}
}
