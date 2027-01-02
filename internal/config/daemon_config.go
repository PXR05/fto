package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const (
	DefaultDaemonListenPort    = 45872
	DefaultDevDaemonListenPort = 45972
	DefaultDevLANDiscoveryPort = 45971
)

const (
	PolicyAsk     = "ask"
	PolicyTrusted = "trusted"
)

type DaemonConfig struct {
	DeviceName          string `json:"device_name"`
	ListenHost          string `json:"listen_host,omitempty"`
	ListenPort          int    `json:"listen_port"`
	LANDiscoveryPort    int    `json:"lan_discovery_port"`
	OutputDir           string `json:"output_dir"`
	Policy              string `json:"policy"`
	Discoverable        bool   `json:"discoverable"`
	EnableLAN             bool   `json:"enable_lan"`
	EnableBLE             bool   `json:"enable_ble,omitempty"`
	EnableNATMap          bool   `json:"enable_nat_map"`
	EnableBirthdayPunch bool   `json:"enable_birthday_punch"`
	BirthdaySockets     int    `json:"birthday_sockets,omitempty"`
	SignalURL             string `json:"signal_url"`
	OnboardingCompleted   bool   `json:"onboarding_completed,omitempty"`
}

func ConfigDir() (string, error) {
	if custom := strings.TrimSpace(os.Getenv("FTO_CONFIG_DIR")); custom != "" {
		return custom, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, AppName()), nil
}

func DefaultDaemonConfig() DaemonConfig {
	name, err := os.Hostname()
	if err != nil || strings.TrimSpace(name) == "" {
		name = "fto-device"
	}
	listenPort := DefaultDaemonListenPort
	lanPort := DefaultLANDiscoveryPort
	outSubdir := "fto"
	if IsDev() {
		name += "-dev"
		listenPort = DefaultDevDaemonListenPort
		lanPort = DefaultDevLANDiscoveryPort
		outSubdir = "fto-dev"
	}
	outDir := "."
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		outDir = filepath.Join(home, "Downloads", outSubdir)
	}
	return DaemonConfig{
		DeviceName:          name,
		ListenPort:          listenPort,
		LANDiscoveryPort:    lanPort,
		OutputDir:           outDir,
		Policy:              PolicyAsk,
		Discoverable:        true,
		EnableLAN:           true,
		EnableNATMap:        true,
		EnableBirthdayPunch: true,
		BirthdaySockets:       DefaultBirthdaySockets,
		SignalURL:             Default().SignalURL,
	}
}

func (c DaemonConfig) WithDefaults() DaemonConfig {
	d := DefaultDaemonConfig()
	if strings.TrimSpace(c.DeviceName) == "" {
		c.DeviceName = d.DeviceName
	}
	if c.ListenPort < 0 || c.ListenPort > 65535 {
		c.ListenPort = d.ListenPort
	}
	if c.LANDiscoveryPort <= 0 || c.LANDiscoveryPort > 65535 {
		c.LANDiscoveryPort = d.LANDiscoveryPort
	}
	if strings.TrimSpace(c.OutputDir) == "" {
		c.OutputDir = d.OutputDir
	}
	if c.BirthdaySockets <= 0 {
		c.BirthdaySockets = d.BirthdaySockets
	}
	switch c.Policy {
	case PolicyAsk, PolicyTrusted:
	default:
		c.Policy = d.Policy
	}
	return c
}

func LoadDaemonConfig(dir string) (DaemonConfig, error) {
	path := filepath.Join(dir, "config.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DefaultDaemonConfig(), nil
		}
		return DaemonConfig{}, err
	}
	cfg := DefaultDaemonConfig()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return DaemonConfig{}, err
	}
	return cfg.WithDefaults(), nil
}

func SaveDaemonConfig(dir string, cfg DaemonConfig) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	cfg = cfg.WithDefaults()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	path := filepath.Join(dir, "config.json")
	tmp, err := os.CreateTemp(dir, "config-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	_ = os.Chmod(tmpPath, 0o600)
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
