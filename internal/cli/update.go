package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"fto/internal/config"
	"fto/internal/daemon"
	"fto/internal/service"
	"fto/internal/ui"
	"fto/internal/updater"
)

func runUpdate(args []string) int {
	fs := flag.NewFlagSet("fto update", flag.ContinueOnError)
	checkOnly := fs.Bool("check", false, "Check for updates without installing")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if *checkOnly {
		info, err := updater.Check(ctx, Version)
		if err != nil {
			fmt.Fprintf(os.Stderr, "update check failed: %v\n", err)
			return 1
		}
		if info.HasUpdate {
			fmt.Printf("Update available: %s -> %s (%s)\n", info.Current, info.Latest, info.AssetName)
		} else {
			fmt.Printf("Up to date (%s)\n", info.Current)
		}
		return 0
	}

	layout := updater.DetectCurrentLayout()
	configDir, _ := config.ConfigDir()
	daemonWasRunning := false

	fmt.Printf("Checking for updates (current: %s)...\n", Version)
	res, err := updater.ApplyUnified(ctx, Version, updater.ApplyOptions{
		Layout: &layout,
		OnProgress: func(comp updater.Component, got, total int64) {
			label := string(comp)
			if total > 0 {
				fmt.Printf("\rDownloading %s... %5.1f%%  %s / %s", label, float64(got)/float64(total)*100, ui.FormatBytes(got), ui.FormatBytes(total))
			} else {
				fmt.Printf("\rDownloading %s... %s", label, ui.FormatBytes(got))
			}
		},
		BeforeSwap: func(ctx context.Context) error {
			if configDir == "" {
				return nil
			}
			client := daemon.NewClient(configDir)
			stCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
			st, err := client.Status(stCtx)
			cancel()
			if err != nil || st == nil || !st.Running {
				return nil
			}
			daemonWasRunning = true
			fmt.Print("\nStopping running daemon...\n")
			stopCtx, stopCancel := context.WithTimeout(ctx, 4*time.Second)
			_ = client.Stop(stopCtx)
			stopCancel()
			waitDaemonStopped(client, 3*time.Second)
			return nil
		},
		AfterSwap: func(_ context.Context, _ []updater.Target) error {
			if !daemonWasRunning {
				return nil
			}
			exe := layout.CLIPath
			if exe == "" {
				var err error
				exe, err = service.ExecutablePath()
				if err != nil {
					return err
				}
			}
			fmt.Print("Restarting daemon...\n")
			_, err := service.SpawnBackground(exe)
			return err
		},
	})
	if err != nil {
		if errors.Is(err, updater.ErrManagedInstall) {
			fmt.Fprintf(os.Stderr, "\n%v\n", err)
			return 1
		}
		fmt.Fprintf(os.Stderr, "\nupdate failed: %v\n", err)
		return 1
	}
	if !res.Info.HasUpdate {
		fmt.Printf("Already up to date (%s)\n", res.Info.Current)
		return 0
	}

	names := make([]string, 0, len(res.Updated))
	for _, t := range res.Updated {
		names = append(names, string(t.Component))
	}
	fmt.Printf("\nUpdated (%s): %s -> %s\n", strings.Join(names, ", "), res.Info.Current, res.Info.Latest)
	return 0
}

func waitDaemonStopped(client *daemon.Client, maxWait time.Duration) {
	deadline := time.Now().Add(maxWait)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		st, err := client.Status(ctx)
		cancel()
		if err != nil || st == nil || !st.Running {
			time.Sleep(250 * time.Millisecond)
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
}
