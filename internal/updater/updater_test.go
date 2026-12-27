package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAssetName(t *testing.T) {
	cases := []struct {
		goos, goarch string
		appImage     bool
		want         string
	}{
		{"windows", "amd64", false, "fto-windows-amd64.exe"},
		{"windows", "arm64", false, "fto-windows-arm64.exe"},
		{"darwin", "amd64", false, "fto-darwin-amd64"},
		{"darwin", "arm64", false, "fto-darwin-arm64"},
		{"linux", "amd64", false, "fto-linux-amd64"},
		{"linux", "arm64", false, "fto-linux-arm64"},
		{"linux", "amd64", true, "fto-linux-amd64.AppImage"},
		{"linux", "arm64", true, "fto-linux-arm64.AppImage"},
	}
	for _, tc := range cases {
		if got := AssetName(tc.goos, tc.goarch, tc.appImage); got != tc.want {
			t.Errorf("AssetName(%s,%s,%v) = %q, want %q", tc.goos, tc.goarch, tc.appImage, got, tc.want)
		}
	}
}

func TestIsNewer(t *testing.T) {
	if !isNewer("v2.1.0", "2.0.0") {
		t.Fatal("expected v2.1.0 > 2.0.0")
	}
	if !isNewer("v2.0.1", "v2.0.0") {
		t.Fatal("expected v2.0.1 > v2.0.0")
	}
	if isNewer("v2.0.0", "2.0.0") {
		t.Fatal("expected v2.0.0 == 2.0.0")
	}
	if isNewer("v1.9.9", "2.0.0") {
		t.Fatal("expected v1.9.9 < 2.0.0")
	}
	if isNewer("invalid", "2.0.0") {
		t.Fatal("expected invalid to return false")
	}
}

func TestApplyToPathSuccess(t *testing.T) {
	t.Setenv("APPIMAGE", "")
	payload := []byte("new-fto-binaryv2.1.0")
	sum := sha256.Sum256(payload)
	sumHex := hex.EncodeToString(sum[:])
	asset := AssetName(runtime.GOOS, runtime.GOARCH, false)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/" + Repo + "/releases/latest":
			base := "http://" + r.Host
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v2.1.0",
				"assets": []map[string]string{
					{"name": asset, "browser_download_url": base + "/bin"},
					{"name": "checksums.txt", "browser_download_url": base + "/checksums.txt"},
				},
			})
		case "/checksums.txt":
			_, _ = fmt.Fprintf(w, "%s  %s\n", sumHex, asset)
		case "/bin":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	prevAPI := APIBase
	APIBase = srv.URL
	defer func() { APIBase = prevAPI }()

	dir := t.TempDir()
	target := filepath.Join(dir, "fto")
	if err := os.WriteFile(target, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	info, err := ApplyToPath(context.Background(), "2.0.0", target, nil)
	if err != nil {
		t.Fatalf("ApplyToPath failed: %v", err)
	}
	if !info.HasUpdate || info.Latest != "v2.1.0" {
		t.Fatalf("unexpected info: %+v", info)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("updated binary mismatch: got %q err %v", got, err)
	}
}

func TestApplyToPathChecksumMismatch(t *testing.T) {
	t.Setenv("APPIMAGE", "")
	asset := AssetName(runtime.GOOS, runtime.GOARCH, false)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/" + Repo + "/releases/latest":
			base := "http://" + r.Host
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v2.1.0",
				"assets": []map[string]string{
					{"name": asset, "browser_download_url": base + "/bin"},
					{"name": "checksums.txt", "browser_download_url": base + "/checksums.txt"},
				},
			})
		case "/checksums.txt":
			_, _ = fmt.Fprintf(w, "0000000000000000000000000000000000000000000000000000000000000000  %s\n", asset)
		case "/bin":
			_, _ = w.Write([]byte("tampered"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	prevAPI := APIBase
	APIBase = srv.URL
	defer func() { APIBase = prevAPI }()

	dir := t.TempDir()
	target := filepath.Join(dir, "fto")
	if err := os.WriteFile(target, []byte("original"), 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := ApplyToPath(context.Background(), "2.0.0", target, nil); err == nil {
		t.Fatal("expected checksum mismatch error")
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "original" {
		t.Fatalf("original binary was modified: %q err %v", got, err)
	}
}
