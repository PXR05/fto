package main

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fto/internal/config"
)

func TestDesktopChannelIsolation(t *testing.T) {
	orig := config.BuildChannel
	defer func() { config.BuildChannel = orig }()

	t.Setenv("FTO_CONFIG_DIR", "")

	config.BuildChannel = "dev"
	devMeta := channelMeta()
	if devMeta.appName != "FTO Dev" {
		t.Fatalf("dev appName = %q, want %q", devMeta.appName, "FTO Dev")
	}
	if devMeta.windowTitle != "FTO (dev)" {
		t.Fatalf("dev windowTitle = %q, want %q", devMeta.windowTitle, "FTO (dev)")
	}
	if devMeta.stateKey != "fto-dev-main" {
		t.Fatalf("dev stateKey = %q, want %q", devMeta.stateKey, "fto-dev-main")
	}
	if devMeta.trayID != "fto-dev-tray" {
		t.Fatalf("dev trayID = %q, want %q", devMeta.trayID, "fto-dev-tray")
	}
	if devMeta.openLabel != "Open FTO (dev)" {
		t.Fatalf("dev openLabel = %q, want %q", devMeta.openLabel, "Open FTO (dev)")
	}
	if devMeta.quitLabel != "Quit FTO (dev)" {
		t.Fatalf("dev quitLabel = %q, want %q", devMeta.quitLabel, "Quit FTO (dev)")
	}
	devDir, err := config.ConfigDir()
	if err != nil {
		t.Fatalf("ConfigDir dev: %v", err)
	}
	devUIDir := uiDataDir(devDir)
	if filepath.Base(devUIDir) != "ui" || filepath.Base(filepath.Dir(devUIDir)) != "fto-dev" {
		t.Fatalf("dev uiDataDir = %q, want .../fto-dev/ui", devUIDir)
	}

	config.BuildChannel = "release"
	relMeta := channelMeta()
	if relMeta.appName != "FTO" {
		t.Fatalf("release appName = %q, want %q", relMeta.appName, "FTO")
	}
	if relMeta.windowTitle != "FTO" {
		t.Fatalf("release windowTitle = %q, want %q", relMeta.windowTitle, "FTO")
	}
	if relMeta.stateKey != "fto-main" {
		t.Fatalf("release stateKey = %q, want %q", relMeta.stateKey, "fto-main")
	}
	if relMeta.trayID != "fto-tray" {
		t.Fatalf("release trayID = %q, want %q", relMeta.trayID, "fto-tray")
	}
	if relMeta.openLabel != "Open FTO" {
		t.Fatalf("release openLabel = %q, want %q", relMeta.openLabel, "Open FTO")
	}
	if relMeta.quitLabel != "Quit FTO" {
		t.Fatalf("release quitLabel = %q, want %q", relMeta.quitLabel, "Quit FTO")
	}
	relDir, err := config.ConfigDir()
	if err != nil {
		t.Fatalf("ConfigDir release: %v", err)
	}
	relUIDir := uiDataDir(relDir)
	if filepath.Base(relUIDir) != "ui" || filepath.Base(filepath.Dir(relUIDir)) != "fto" {
		t.Fatalf("release uiDataDir = %q, want .../fto/ui", relUIDir)
	}

	if devMeta.appName == relMeta.appName {
		t.Fatalf("dev and release appName must differ: %q", devMeta.appName)
	}
	if devMeta.windowTitle == relMeta.windowTitle {
		t.Fatalf("dev and release windowTitle must differ: %q", devMeta.windowTitle)
	}
	if devMeta.stateKey == relMeta.stateKey {
		t.Fatalf("dev and release stateKey must differ: %q", devMeta.stateKey)
	}
	if devMeta.trayID == relMeta.trayID {
		t.Fatalf("dev and release trayID must differ: %q", devMeta.trayID)
	}
	if devUIDir == relUIDir {
		t.Fatalf("dev and release uiDataDir must differ: %q", devUIDir)
	}
}

func TestSingleInstanceCoalescing300ms(t *testing.T) {
	cfgDir := t.TempDir()
	gotCh := make(chan []string, 2)
	stop := startSingleInstanceServer(cfgDir, func(paths []string) {
		gotCh <- paths
	}, nil)
	defer stop()

	for _, p := range []string{"/tmp/a.txt", "/tmp/b.txt", "/tmp/c.txt"} {
		if !tryForwardToRunningInstance(cfgDir, []string{p}) {
			t.Fatalf("failed to forward %s", p)
		}
		time.Sleep(40 * time.Millisecond)
	}

	select {
	case batch := <-gotCh:
		if len(batch) != 3 {
			t.Fatalf("expected 3 coalesced paths, got %d: %v", len(batch), batch)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for coalesced batch")
	}
}

func TestSingleInstanceFocusExisting(t *testing.T) {
	cfgDir := t.TempDir()
	focusCh := make(chan struct{}, 2)
	stop := startSingleInstanceServer(cfgDir, nil, func() {
		focusCh <- struct{}{}
	})

	if !tryForwardToRunningInstance(cfgDir, nil) {
		t.Fatal("expected focus forward to succeed")
	}
	select {
	case <-focusCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for focus callback")
	}

	stop()
	stop() // idempotent cleanup

	if tryForwardToRunningInstance(cfgDir, nil) {
		t.Fatal("expected focus forward to fail after stop")
	}

	// Stale ui-ipc.json pointing to an unrelated HTTP server must not match.
	unrelated := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer unrelated.Close()
	meta, _ := json.Marshal(uiIPCInfo{Addr: unrelated.Listener.Addr().String()})
	if err := os.WriteFile(uiIPCFile(cfgDir), meta, 0o600); err != nil {
		t.Fatalf("write stale ui-ipc.json: %v", err)
	}
	if tryForwardToRunningInstance(cfgDir, nil) {
		t.Fatal("expected focus forward to ignore server without X-FTO-UI header")
	}
}

func TestParseStartHidden(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want bool
	}{
		{"empty", nil, false},
		{"normal send", []string{"--send", "a.txt"}, false},
		{"tray flag", []string{"--tray"}, true},
		{"hidden flag", []string{"--hidden"}, true},
		{"mixed", []string{"--send", "a.txt", "--tray"}, true},
	}
	for _, tc := range cases {
		if got := parseStartHidden(tc.args); got != tc.want {
			t.Fatalf("%s: parseStartHidden(%v) = %v, want %v", tc.name, tc.args, got, tc.want)
		}
	}
}

func TestSingleInstancePingDoesNotFocus(t *testing.T) {
	cfgDir := t.TempDir()
	focusCalled := false
	stop := startSingleInstanceServer(cfgDir, nil, func() {
		focusCalled = true
	})
	defer stop()

	if !tryPingRunningInstance(cfgDir) {
		t.Fatal("expected tryPingRunningInstance to succeed")
	}
	if focusCalled {
		t.Fatal("expected /ping not to invoke onFocus")
	}

	stop()
	if tryPingRunningInstance(cfgDir) {
		t.Fatal("expected tryPingRunningInstance to fail after stop")
	}
}

func TestMacOSQuickActionBundle(t *testing.T) {
	base := filepath.Join("..", "packaging", "macos")
	infoPath := filepath.Join(base, "Send with FTO.workflow", "Contents", "Info.plist")
	wflowPath := filepath.Join(base, "Send with FTO.workflow", "Contents", "document.wflow")
	buildScriptPath := filepath.Join(base, "build-pkg.sh")

	for _, p := range []string{infoPath, wflowPath} {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		var doc any
		if err := xml.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("invalid XML in %s: %v", p, err)
		}
	}

	infoRaw, _ := os.ReadFile(infoPath)
	for _, want := range []string{"NSServices", "runWorkflowAsService", "Send with FTO", "public.item", "com.apple.finder"} {
		if !strings.Contains(string(infoRaw), want) {
			t.Fatalf("Info.plist missing %q", want)
		}
	}

	wflowRaw, _ := os.ReadFile(wflowPath)
	for _, want := range []string{"com.apple.Automator.servicesMenu", "com.apple.RunShellScript", "/usr/local/bin/fto-ui --send"} {
		if !strings.Contains(string(wflowRaw), want) {
			t.Fatalf("document.wflow missing %q", want)
		}
	}

	scriptRaw, err := os.ReadFile(buildScriptPath)
	if err != nil {
		t.Fatalf("read build-pkg.sh: %v", err)
	}
	for _, want := range []string{"Send with FTO.workflow", "postinstall", "pbs -flush", "CFBundleDocumentTypes"} {
		if !strings.Contains(string(scriptRaw), want) {
			t.Fatalf("build-pkg.sh missing %q", want)
		}
	}
}
