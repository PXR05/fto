package cli

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"fto/internal/config"
	"fto/internal/transfer"
	"fto/internal/ui"
	"fto/internal/updater"
)

var Version string

func VersionString() string {
	if config.IsDev() && !strings.HasSuffix(Version, "-dev") {
		return Version + "-dev"
	}
	return Version
}

func Execute(args []string) int {
	updater.CleanupOldAll()

	if len(args) > 0 {
		switch args[0] {
		case "send":
			return runSend(args[1:])
		case "receive", "recv":
			return runReceive(args[1:])
		case "signal":
			return runSignal(args[1:])
		case "daemon":
			return runDaemon(args[1:])
		case "peers":
			return runPeers(args[1:])
		case "peer":
			return runPeer(args[1:])
		case "pair":
			return runPair(args[1:])
		case "inbox":
			return runInbox(args[1:])
		case "ui":
			return runUI(args[1:])
		case "update":
			return runUpdate(args[1:])
		case "version", "-v", "--version":
			fmt.Printf("fto %s\n", VersionString())
			return 0
		case "help", "-h", "--help":
			printUsage()
			return 0
		}
	}

	cfg := config.Default()
	fs := flag.NewFlagSet("fto", flag.ContinueOnError)
	common := registerCommonFlags(fs, &cfg)
	fs.StringVar(&cfg.OutputDir, "output", cfg.OutputDir, "Output directory for received files")
	fs.BoolVar(&cfg.Compress, "compress", cfg.Compress, "Gzip-compress directory/multi-file archive streams")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	common.apply(&cfg)
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		return 2
	}

	model := ui.NewAppModel(cfg, VersionString())
	p := tea.NewProgram(model, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

type stringListFlag []string

func (s *stringListFlag) String() string { return strings.Join(*s, ",") }
func (s *stringListFlag) Set(v string) error {
	for part := range strings.SplitSeq(v, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			*s = append(*s, part)
		}
	}
	return nil
}

type commonFlagValues struct {
	stuns    stringListFlag
	turns    stringListFlag
	noUPnP   bool
	noLAN    bool
	noSignal bool
	noPunch  bool
}

func registerCommonFlags(fs *flag.FlagSet, cfg *config.Config) *commonFlagValues {
	v := &commonFlagValues{}
	fs.Var(&v.stuns, "stun", "STUN server URL(s), comma-separated or repeated")
	fs.Var(&v.turns, "turn", "Optional TURN server URL(s) for symmetric NAT fallback")
	fs.StringVar(&cfg.SignalURL, "signal", cfg.SignalURL, "HTTP signaling server URL (default: "+config.DefaultSignalURL+", override via FTO_SIGNAL_URL)")
	fs.BoolVar(&v.noSignal, "no-signal", false, "Disable HTTP signaling server (LAN and manual tickets only)")
	fs.IntVar(&cfg.ChunkSize, "chunk-size", cfg.ChunkSize, "Transfer chunk size in bytes")
	fs.BoolVar(&cfg.ForceICE, "force-ice", cfg.ForceICE, "Skip direct LAN/UPnP fast-path and force ICE hole punching")
	fs.BoolVar(&cfg.IncludeLoopback, "include-loopback", cfg.IncludeLoopback, "Include loopback candidates (for local testing)")
	fs.BoolVar(&v.noUPnP, "no-upnp", false, "Disable UPnP/NAT-PMP port mapping fast-path")
	fs.BoolVar(&v.noLAN, "no-lan", false, "Disable LAN UDP auto-discovery")
	fs.BoolVar(&v.noPunch, "no-punch", false, "Disable birthday/stride UDP port spraying fallback after ICE fails")
	return v
}

func (v *commonFlagValues) apply(cfg *config.Config) {
	if len(v.stuns) > 0 {
		cfg.STUNServers = v.stuns
	}
	if len(v.turns) > 0 {
		cfg.TURNServers = v.turns
	}
	if v.noUPnP {
		cfg.EnableNATMap = false
	}
	if v.noLAN {
		cfg.EnableLAN = false
	}
	if v.noSignal {
		cfg.SignalURL = ""
	}
	if v.noPunch {
		cfg.EnableBirthdayPunch = false
	}
}

func printSignalNotice(signalURL string) {
	if signalURL == "" {
		fmt.Println("Signaling: disabled (LAN / manual tickets only)")
		return
	}
	if signalURL == config.DefaultSignalURL {
		fmt.Printf("Signaling: %s (default | override with --signal <url> or disable with --no-signal)\n", signalURL)
		return
	}
	fmt.Printf("Signaling: %s\n", signalURL)
}

type cliReporter struct{}

func (cliReporter) Report(p transfer.Progress) {
	switch p.State {
	case transfer.StateTransferring:
		fmt.Printf("\r[%s] %5.1f%%  %s / %s  %s  ETA %s   ",
			p.PathType.String(),
			p.Percent()*100,
			ui.FormatBytes(p.BytesTransferred),
			ui.FormatBytes(p.TotalBytes),
			ui.FormatSpeed(p.SpeedBytesPerSec),
			ui.FormatETA(p.ETA),
		)
	case transfer.StateReconnecting:
		fmt.Printf("\r[%s] Reconnecting...                                   ", p.PathType.String())
	case transfer.StateResuming:
		fmt.Printf("\r[%s] Resuming from %s...                             ", p.PathType.String(), ui.FormatBytes(p.ResumedFrom))
	case transfer.StateVerifying:
		fmt.Printf("\r[%s] Verifying SHA-256...                              ", p.PathType.String())
	case transfer.StateCompleted:
		fmt.Printf("\r[%s] Done! %s verified in SHA-256: %s\n",
			p.PathType.String(),
			ui.FormatBytes(p.TotalBytes),
			p.SHA256,
		)
	}
}

func formatDurationShort(d time.Duration) string {
	if d < time.Second {
		return d.Round(time.Millisecond).String()
	}
	return d.Round(10 * time.Millisecond).String()
}

func reorderFlags(args []string, valueFlags map[string]bool) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if len(a) > 1 && strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			if !strings.Contains(a, "=") {
				name := strings.TrimLeft(a, "-")
				if valueFlags[name] && i+1 < len(args) {
					i++
					flags = append(flags, args[i])
				}
			}
			continue
		}
		pos = append(pos, a)
	}
	return append(flags, pos...)
}

func printUsage() {
	fmt.Print(`fto - Serverless encrypted P2P file transfer

Usage:
  fto                                Launch interactive TUI (Send / Receive / Peers)
  fto ui                             Launch native desktop GUI (fto-ui)
  fto send [flags] <path...>         Send file(s) or folder(s) (use --to <peer> via daemon)
  fto receive [flags] [code|offer]   Receive file(s) headlessly
  fto daemon <cmd>                   Manage background daemon (run/start/stop/status/install/uninstall)
  fto peers [--online] [--json]      List discovered & saved peers
  fto pair                           Show pairing ticket for this device
  fto peer <add|trust|rm|set> ...    Manage saved peers
  fto inbox [accept|reject] [id]     View or respond to pending incoming transfers
  fto signal [flags]                 Run optional lightweight signaling server
  fto update [--check]               Update fto in-place from latest GitHub release
  fto version                        Show version
`)
}
