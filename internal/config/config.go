package config

import (
	"fmt"
	"os"
	"strings"
	"time"
)

const (
	DefaultSignalURL         = "https://signal.fto.pxr0.dev"
	DefaultChunkSize         = 64 * 1024
	MinChunkSize             = 4 * 1024
	MaxChunkSize             = 4 * 1024 * 1024
	DefaultLANDiscoveryPort  = 45871
	DefaultNATMapTimeout     = 2 * time.Second
	DefaultGatherTimeout     = 4 * time.Second
	DefaultDirectDialTimeout = 2500 * time.Millisecond
	DefaultICETimeout        = 6 * time.Second
	DefaultBirthdayTimeout   = 5 * time.Second
	DefaultBirthdaySockets   = 256
	DefaultIdleTimeout       = 30 * time.Second
)

var DefaultSTUNServers = []string{
	"stun:stun.l.google.com:19302",
	"stun:stun.cloudflare.com:3478",
	"stun:stun1.l.google.com:19302",
}

type Config struct {
	ChunkSize           int
	STUNServers         []string
	TURNServers         []string
	SignalURL           string
	EnableLAN           bool
	LANDiscoveryPort    int
	EnableNATMap        bool
	EnableBirthdayPunch bool
	BirthdaySockets     int
	NATMapTimeout       time.Duration
	GatherTimeout       time.Duration
	DirectDialTimeout   time.Duration
	ICETimeout          time.Duration
	BirthdayTimeout     time.Duration
	IdleTimeout         time.Duration
	OutputDir           string
	Compress            bool
	ForceICE            bool
	IncludeLoopback     bool
	LoopbackOnly        bool
}

func Default() Config {
	stun := make([]string, len(DefaultSTUNServers))
	copy(stun, DefaultSTUNServers)
	signalURL := DefaultSignalURL
	if raw, ok := os.LookupEnv("FTO_SIGNAL_URL"); ok {
		trimmed := strings.TrimSpace(raw)
		switch strings.ToLower(trimmed) {
		case "", "off", "none", "false", "0":
			signalURL = ""
		default:
			signalURL = trimmed
		}
	}
	return Config{
		ChunkSize:           DefaultChunkSize,
		STUNServers:         stun,
		SignalURL:           signalURL,
		EnableLAN:           true,
		LANDiscoveryPort:    DefaultLANDiscoveryPort,
		EnableNATMap:        true,
		EnableBirthdayPunch: true,
		BirthdaySockets:     DefaultBirthdaySockets,
		NATMapTimeout:       DefaultNATMapTimeout,
		GatherTimeout:       DefaultGatherTimeout,
		DirectDialTimeout:   DefaultDirectDialTimeout,
		ICETimeout:          DefaultICETimeout,
		BirthdayTimeout:     DefaultBirthdayTimeout,
		IdleTimeout:         DefaultIdleTimeout,
		OutputDir:           ".",
	}
}

func (c Config) Validate() error {
	if c.ChunkSize < MinChunkSize || c.ChunkSize > MaxChunkSize {
		return fmt.Errorf("chunk size %d out of range [%d, %d]", c.ChunkSize, MinChunkSize, MaxChunkSize)
	}
	if c.LANDiscoveryPort < 1 || c.LANDiscoveryPort > 65535 {
		return fmt.Errorf("invalid LAN discovery port %d", c.LANDiscoveryPort)
	}
	if c.IdleTimeout <= 0 {
		return fmt.Errorf("idle timeout must be positive")
	}
	if c.GatherTimeout <= 0 {
		return fmt.Errorf("gather timeout must be positive")
	}
	if c.DirectDialTimeout <= 0 {
		return fmt.Errorf("direct dial timeout must be positive")
	}
	if strings.TrimSpace(c.OutputDir) == "" {
		return fmt.Errorf("output directory cannot be empty")
	}
	return nil
}

func (c Config) WithDefaults() Config {
	d := Default()
	if c.ChunkSize == 0 {
		c.ChunkSize = d.ChunkSize
	}
	if c.STUNServers == nil {
		c.STUNServers = d.STUNServers
	}
	if c.LANDiscoveryPort == 0 {
		c.LANDiscoveryPort = d.LANDiscoveryPort
	}
	if c.NATMapTimeout == 0 {
		c.NATMapTimeout = d.NATMapTimeout
	}
	if c.GatherTimeout == 0 {
		c.GatherTimeout = d.GatherTimeout
	}
	if c.DirectDialTimeout == 0 {
		c.DirectDialTimeout = d.DirectDialTimeout
	}
	if c.ICETimeout == 0 {
		c.ICETimeout = d.ICETimeout
	}
	if c.BirthdayTimeout == 0 {
		c.BirthdayTimeout = d.BirthdayTimeout
	}
	if c.BirthdaySockets <= 0 {
		c.BirthdaySockets = d.BirthdaySockets
	}
	if c.IdleTimeout == 0 {
		c.IdleTimeout = d.IdleTimeout
	}
	if c.OutputDir == "" {
		c.OutputDir = d.OutputDir
	}
	return c
}
