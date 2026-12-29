package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"time"

	"fto/internal/config"
	"fto/internal/daemon"
	"fto/internal/service"
)

func runDaemon(args []string) int {
	if len(args) == 0 {
		printDaemonUsage()
		return 2
	}
	sub := args[0]
	rest := args[1:]

	dir, err := config.ConfigDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config dir error: %v\n", err)
		return 1
	}

	switch sub {
	case "run":
		cfg, err := config.LoadDaemonConfig(dir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "load daemon config: %v\n", err)
			return 1
		}
		fs := flag.NewFlagSet("fto daemon run", flag.ContinueOnError)
		fs.IntVar(&cfg.ListenPort, "port", cfg.ListenPort, "QUIC listen port")
		fs.StringVar(&cfg.OutputDir, "output", cfg.OutputDir, "Default directory for received files")
		fs.StringVar(&cfg.Policy, "policy", cfg.Policy, "Incoming transfer policy: ask, trusted, or manual")
		fs.StringVar(&cfg.DeviceName, "name", cfg.DeviceName, "Device display name")
		fs.StringVar(&cfg.SignalURL, "signal", cfg.SignalURL, "Signaling server URL for WAN presence (default: "+config.DefaultSignalURL+")")
		noSignal := fs.Bool("no-signal", false, "Disable HTTP signaling server (LAN and direct probes only)")
		noLAN := fs.Bool("no-lan", false, "Disable LAN beacon discovery")
		noUPnP := fs.Bool("no-upnp", false, "Disable UPnP/NAT-PMP port mapping")
		if err := fs.Parse(rest); err != nil {
			return 2
		}
		if *noSignal {
			cfg.SignalURL = ""
		}
		if *noLAN {
			cfg.EnableLAN = false
		}
		if *noUPnP {
			cfg.EnableNATMap = false
		}
		_ = config.SaveDaemonConfig(dir, cfg)

		d, err := daemon.New(dir, cfg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "daemon init failed: %v\n", err)
			return 1
		}
		d.SetVersion(VersionString())
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()

		if err := d.Start(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "daemon start failed: %v\n", err)
			return 1
		}
		fmt.Printf("fto daemon (%s) running as %s (%s) on %s\n", config.BuildChannel, cfg.DeviceName, d.Identity().ShortID(), d.ListenAddr())
		go func() {
			<-ctx.Done()
			_ = d.Close()
		}()
		d.Wait()
		return 0

	case "start":
		cli := daemon.NewClient(dir)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		st, err := cli.Status(ctx)
		cancel()
		if err == nil && st.Running {
			fmt.Printf("fto daemon is already running (%s, %s)\n", st.DeviceName, st.ShortID)
			return 0
		}
		exe, err := service.ExecutablePath()
		if err != nil {
			fmt.Fprintf(os.Stderr, "locate executable: %v\n", err)
			return 1
		}
		pid, err := service.SpawnBackground(exe)
		if err != nil {
			fmt.Fprintf(os.Stderr, "start daemon: %v\n", err)
			return 1
		}
		fmt.Printf("fto daemon started (pid %d)\n", pid)
		return 0

	case "stop":
		cli := daemon.NewClient(dir)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := cli.Stop(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "stop daemon: %v\n", err)
			return 1
		}
		fmt.Println("fto daemon stopped")
		return 0

	case "status":
		cli := daemon.NewClient(dir)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		st, err := cli.Status(ctx)
		if err != nil {
			fmt.Println("fto daemon: stopped")
			if service.IsInstalled() {
				fmt.Println("autostart: installed")
			} else {
				fmt.Println("autostart: not installed")
			}
			return 1
		}
		fmt.Printf("fto daemon: running (%s)\n", config.BuildChannel)
		if st.Version != "" {
			fmt.Printf("Version:    %s\n", st.Version)
			if VersionString() != "" && st.Version != VersionString() {
				fmt.Printf("Warning:    daemon version (%s) differs from CLI (%s); restart daemon\n", st.Version, VersionString())
			}
		}
		fmt.Printf("Device:     %s\n", st.DeviceName)
		fmt.Printf("Peer ID:    %s (%s)\n", st.PeerID, st.ShortID)
		fmt.Printf("Listen:     %s\n", st.ListenAddr)
		fmt.Printf("LAN:        %v\n", st.LANEnabled)
		if st.SignalURL != "" {
			fmt.Printf("Signal:     %s\n", st.SignalURL)
		}
		fmt.Printf("Online:     %d peer(s)\n", st.OnlinePeers)
		fmt.Printf("Inbox:      %d pending\n", st.InboxCount)
		fmt.Printf("Autostart:  %v (%s)\n", service.IsInstalled(), service.ServiceName())
		return 0

	case "install":
		exe, err := service.ExecutablePath()
		if err != nil {
			fmt.Fprintf(os.Stderr, "locate executable: %v\n", err)
			return 1
		}
		if err := service.Install(exe); err != nil {
			fmt.Fprintf(os.Stderr, "install autostart: %v\n", err)
			return 1
		}
		fmt.Printf("fto daemon autostart installed (%s)\n", service.ServiceName())
		return 0

	case "uninstall":
		cli := daemon.NewClient(dir)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = cli.Stop(ctx)
		cancel()
		if err := service.Uninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "uninstall autostart: %v\n", err)
			return 1
		}
		fmt.Printf("fto daemon autostart removed (%s)\n", service.ServiceName())
		return 0

	default:
		printDaemonUsage()
		return 2
	}
}

func printDaemonUsage() {
	fmt.Print(`Usage:
  fto daemon run [flags]   Run daemon in foreground
  fto daemon start         Start daemon in background
  fto daemon stop          Stop running daemon
  fto daemon status        Show daemon status
  fto daemon install       Enable autostart at login
  fto daemon uninstall     Disable autostart and stop daemon
`)
}
