package cli

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"fto/internal/config"
	"fto/internal/daemon"
	"fto/internal/transfer"
	"fto/internal/transport"
	"fto/internal/ui"
)

func runSend(args []string) int {
	cfg := config.Default()
	fs := flag.NewFlagSet("fto send", flag.ContinueOnError)
	common := registerCommonFlags(fs, &cfg)
	fs.BoolVar(&cfg.Compress, "compress", false, "Gzip-compress directory/multi-file archive streams")
	toPeer := fs.String("to", "", "Send directly to a saved/discovered peer via fto daemon")
	if err := fs.Parse(reorderFlags(args, map[string]bool{
		"to":         true,
		"stun":       true,
		"turn":       true,
		"signal":     true,
		"chunk-size": true,
	})); err != nil {
		return 2
	}
	common.apply(&cfg)
	paths := fs.Args()
	if len(paths) == 0 {
		fmt.Fprintln(os.Stderr, "usage: fto send [flags] <path...>")
		return 2
	}
	if strings.TrimSpace(*toPeer) != "" {
		dir, err := config.ConfigDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, "config dir error: %v\n", err)
			return 1
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		resp, err := daemon.NewClient(dir).Send(ctx, daemon.SendRequest{
			To:       *toPeer,
			Paths:    paths,
			Compress: cfg.Compress,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "send failed: %v\n", err)
			return 1
		}
		fmt.Printf("Sent %s to %s via %s (SHA-256: %s, elapsed %s)\n",
			ui.FormatBytes(resp.BytesSent),
			resp.PeerName,
			resp.PathType,
			resp.SHA256,
			formatDurationShort(time.Duration(resp.DurationMs)*time.Millisecond),
		)
		return 0
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		return 2
	}

	printSignalNotice(cfg.SignalURL)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	conn := transport.NewPeerConnector(cfg, nil)
	host, err := conn.HostSession(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error preparing session: %v\n", err)
		return 1
	}
	defer host.Close()

	if host.SignalWarning != "" {
		fmt.Fprintf(os.Stderr, "warning: signaling unreachable (%s); falling back to LAN/manual ticket\n", host.SignalWarning)
	}
	if host.SignalActive {
		fmt.Printf("Code: %s\n", host.Code)
	} else {
		fmt.Printf("LAN Code: %s\n", host.Code)
	}
	if host.HasUPnP {
		fmt.Println("UPnP/NAT-PMP mapped: 1-step direct internet fast-path enabled")
	}
	fmt.Printf("Endpoints: %s\n", host.CandidateSummary)
	fmt.Printf("Offer Ticket:\n%s\n\n", host.EncodedOffer)

	if !host.SignalActive {
		fmt.Println("Waiting for receiver... (if behind NAT without UPnP, paste their fta:... answer and press Enter)")
		go func() {
			sc := bufio.NewScanner(os.Stdin)
			sc.Buffer(make([]byte, 0, 64*1024), 64*1024)
			for sc.Scan() {
				line := strings.TrimSpace(sc.Text())
				if line == "" {
					continue
				}
				if err := host.SubmitAnswer(line); err != nil {
					fmt.Fprintf(os.Stderr, "invalid answer ticket: %v\n", err)
					continue
				}
				fmt.Println("Answer accepted, punching NAT hole via ICE...")
				return
			}
		}()
	}

	sess, token, err := host.Wait(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "connection failed: %v\n", err)
		return 1
	}
	defer sess.Close()

	fmt.Printf("Connected to %s via %s\n", sess.RemoteAddr(), sess.PathType())
	res, err := transfer.NewSender(cfg, cliReporter{}).Send(ctx, sess, token, paths)
	if err != nil {
		fmt.Fprintf(os.Stderr, "\ntransfer failed: %v\n", err)
		return 1
	}
	fmt.Printf("Elapsed: %s\n", formatDurationShort(res.Duration))
	return 0
}
