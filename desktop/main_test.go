package main

import (
	"path/filepath"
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
	})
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
