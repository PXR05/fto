package cli

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"fto/internal/config"
	"fto/internal/protocol"
	"fto/internal/transfer"
	"fto/internal/transport"
	"fto/internal/ui"
)

func runReceive(args []string) int {
	cfg := config.Default()
	fs := flag.NewFlagSet("fto receive", flag.ContinueOnError)
	common := registerCommonFlags(fs, &cfg)
	fs.StringVar(&cfg.OutputDir, "output", cfg.OutputDir, "Output directory for received files")
	autoYes := fs.Bool("yes", false, "Automatically accept incoming transfer without prompting")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	common.apply(&cfg)
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		return 2
	}

	codeOrOffer := ""
	if fs.NArg() > 0 {
		codeOrOffer = strings.TrimSpace(fs.Arg(0))
	} else {
		if cfg.SignalURL != "" {
			fmt.Print("Enter code or paste fto:... offer ticket: ")
		} else {
			fmt.Print("Enter LAN code or paste fto:... offer ticket: ")
		}
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(make([]byte, 0, 64*1024), 64*1024)
		if sc.Scan() {
			codeOrOffer = strings.TrimSpace(sc.Text())
		}
	}
	if codeOrOffer == "" {
		fmt.Fprintln(os.Stderr, "no code or offer ticket provided")
		return 2
	}

	printSignalNotice(cfg.SignalURL)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	conn := transport.NewPeerConnector(cfg, nil)
	sess, token, err := conn.JoinSession(ctx, codeOrOffer, func(encodedAnswer string) {
		fmt.Printf("\nNAT hole punching required. Send this Answer Ticket to the sender:\n%s\n\n", encodedAnswer)
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "connection failed: %v\n", err)
		return 1
	}
	defer sess.Close()

	fmt.Printf("Connected to %s via %s\n", sess.RemoteAddr(), sess.PathType())

	var approve transfer.ApproveFunc
	if *autoYes {
		approve = func(context.Context, protocol.Manifest, string, transport.PathType, int64) (string, bool, error) {
			return cfg.OutputDir, true, nil
		}
	} else {
		approve = func(_ context.Context, m protocol.Manifest, _ string, _ transport.PathType, resumeOffset int64) (string, bool, error) {
			fmt.Printf("Incoming: %s (%s", m.Name, ui.FormatBytes(m.TotalSize))
			if m.IsArchive {
				fmt.Printf(", %d files", m.EntryCount)
			}
			fmt.Println(")")
			if resumeOffset > 0 {
				fmt.Printf("Resuming partial file from %s\n", ui.FormatBytes(resumeOffset))
			}
			fmt.Printf("Accept into %q? [Y/n]: ", cfg.OutputDir)
			var line string
			_, _ = fmt.Scanln(&line)
			line = strings.ToLower(strings.TrimSpace(line))
			return cfg.OutputDir, line == "" || line == "y" || line == "yes", nil
		}
	}

	res, err := transfer.NewReceiver(cfg, approve, cliReporter{}).Receive(ctx, sess, token)
	if err != nil {
		fmt.Fprintf(os.Stderr, "\ntransfer failed: %v\n", err)
		return 1
	}
	fmt.Printf("Saved to: %s (elapsed %s)\n", res.SavedPath, formatDurationShort(res.Duration))
	return 0
}
