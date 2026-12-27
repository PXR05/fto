package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildChannelIsolation(t *testing.T) {
	orig := BuildChannel
	defer func() { BuildChannel = orig }()

	BuildChannel = "dev"
	if !IsDev() {
		t.Fatal("expected IsDev() == true for dev channel")
	}
	if got := AppName(); got != "fto-dev" {
		t.Fatalf("AppName() = %q, want fto-dev", got)
	}
	devCfg := DefaultDaemonConfig()
	if devCfg.ListenPort != DefaultDevDaemonListenPort {
		t.Fatalf("dev ListenPort = %d, want %d", devCfg.ListenPort, DefaultDevDaemonListenPort)
	}
	if devCfg.LANDiscoveryPort != DefaultDevLANDiscoveryPort {
		t.Fatalf("dev LANDiscoveryPort = %d, want %d", devCfg.LANDiscoveryPort, DefaultDevLANDiscoveryPort)
	}
	if !strings.HasSuffix(devCfg.DeviceName, "-dev") {
		t.Fatalf("expected dev DeviceName suffix -dev, got %q", devCfg.DeviceName)
	}
	t.Setenv("FTO_CONFIG_DIR", "")
	devDir, err := ConfigDir()
	if err != nil {
		t.Fatalf("ConfigDir dev: %v", err)
	}
	if filepath.Base(devDir) != "fto-dev" {
		t.Fatalf("dev ConfigDir base = %q, want fto-dev", filepath.Base(devDir))
	}

	BuildChannel = "release"
	if IsDev() {
		t.Fatal("expected IsDev() == false for release channel")
	}
	if got := AppName(); got != "fto" {
		t.Fatalf("AppName() = %q, want fto", got)
	}
	relCfg := DefaultDaemonConfig()
	if relCfg.ListenPort != DefaultDaemonListenPort {
		t.Fatalf("release ListenPort = %d, want %d", relCfg.ListenPort, DefaultDaemonListenPort)
	}
	if relCfg.LANDiscoveryPort != DefaultLANDiscoveryPort {
		t.Fatalf("release LANDiscoveryPort = %d, want %d", relCfg.LANDiscoveryPort, DefaultLANDiscoveryPort)
	}
	relDir, err := ConfigDir()
	if err != nil {
		t.Fatalf("ConfigDir release: %v", err)
	}
	if filepath.Base(relDir) != "fto" {
		t.Fatalf("release ConfigDir base = %q, want fto", filepath.Base(relDir))
	}

	t.Setenv("FTO_SIGNAL_URL", "")
	if got := DefaultDaemonConfig().SignalURL; got != "" {
		t.Fatalf("expected empty SignalURL when FTO_SIGNAL_URL='', got %q", got)
	}
	t.Setenv("FTO_SIGNAL_URL", "https://custom.signal.example")
	if got := DefaultDaemonConfig().SignalURL; got != "https://custom.signal.example" {
		t.Fatalf("expected custom SignalURL, got %q", got)
	}
}
