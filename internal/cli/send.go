package cli

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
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
	webShare := fs.Bool("web", false, "Share files via a zero-install browser WebRTC link (fto.pxr0.dev/r/)")
	toPeer := fs.String("to", "", "Send directly to a saved/discovered peer via fto daemon")
	textVal := fs.String("text", "", "Send inline text to a peer")
	urlVal := fs.String("url", "", "Send a URL to a peer")
	stdinName := fs.String("name", "stdin.txt", "Filename to use when piping stdin via '-'")
	if err := fs.Parse(reorderFlags(args, map[string]bool{
		"to":         true,
		"text":       true,
		"url":        true,
		"name":       true,
		"stun":       true,
		"turn":       true,
		"signal":     true,
		"chunk-size": true,
	})); err != nil {
		return 2
	}
	common.apply(&cfg)
	paths := fs.Args()

	targetPeer := strings.TrimSpace(*toPeer)
	if targetPeer == "" && (*textVal != "" || *urlVal != "") && len(paths) == 1 {
		targetPeer = paths[0]
		paths = nil
	} else if targetPeer == "" && len(paths) >= 2 && paths[0] != "-" {
		if _, err := os.Stat(paths[0]); err != nil {
			targetPeer = paths[0]
			paths = paths[1:]
		}
	}

	if targetPeer != "" {
		dir, err := config.ConfigDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, "config dir error: %v\n", err)
			return 1
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()

		if *textVal != "" || *urlVal != "" {
			isURL := *urlVal != ""
			body := *textVal
			if isURL {
				body = *urlVal
			}
			resp, err := daemon.NewClient(dir).SendText(ctx, daemon.SendTextRequest{
				To:    targetPeer,
				Text:  body,
				IsURL: isURL,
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

		if len(paths) == 0 {
			fmt.Fprintln(os.Stderr, "usage: fto send [flags] [peer] <path... | ->")
			return 2
		}

		var cleanupTemp string
		if len(paths) == 1 && paths[0] == "-" {
			tmpDir, err := os.MkdirTemp("", "fto-stdin-*")
			if err != nil {
				fmt.Fprintf(os.Stderr, "stdin temp dir error: %v\n", err)
				return 1
			}
			cleanupTemp = tmpDir
			defer os.RemoveAll(cleanupTemp)
			name := filepath.Base(strings.TrimSpace(*stdinName))
			if name == "" || name == "." || name == string(filepath.Separator) {
				name = "stdin.txt"
			}
			tmpFile := filepath.Join(tmpDir, name)
			f, err := os.Create(tmpFile)
			if err != nil {
				fmt.Fprintf(os.Stderr, "stdin temp file error: %v\n", err)
				return 1
			}
			if _, err := io.Copy(f, os.Stdin); err != nil {
				_ = f.Close()
				fmt.Fprintf(os.Stderr, "read stdin error: %v\n", err)
				return 1
			}
			_ = f.Close()
			paths = []string{tmpFile}
		}

		resp, err := daemon.NewClient(dir).Send(ctx, daemon.SendRequest{
			To:       targetPeer,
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

	if len(paths) == 0 {
		fmt.Fprintln(os.Stderr, "usage: fto send [flags] [peer] <path... | ->")
		return 2
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		return 2
	}

	printSignalNotice(cfg.SignalURL)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if *webShare {
		var sources []transfer.FileSource
		for _, p := range paths {
			src, err := transfer.NewPathFileSource(p, filepath.Base(p))
			if err != nil {
				fmt.Fprintf(os.Stderr, "error preparing %s: %v\n", p, err)
				return 1
			}
			sources = append(sources, src)
		}
		if len(sources) == 0 {
			fmt.Fprintln(os.Stderr, "no files specified")
			return 2
		}
		hostName, _ := os.Hostname()
		if hostName == "" {
			hostName = "fto-device"
		}
		sess, err := transfer.HostWebShare(ctx, cfg, hostName, sources, cliReporter{})
		if err != nil {
			fmt.Fprintf(os.Stderr, "error preparing web share: %v\n", err)
			return 1
		}
		defer sess.Close()
		fmt.Printf("Code: %s\n", sess.Code)
		fmt.Printf("Web link: %s\n\n", sess.URL)
		fmt.Println("Waiting for browser receiver... (the decryption key stays in the #fragment)")
		res, err := sess.Wait(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "\nweb transfer failed: %v\n", err)
			return 1
		}
		fmt.Printf("Delivered %s (SHA-256: %s, elapsed %s)\n", ui.FormatBytes(res.BytesTransferred), res.SHA256, formatDurationShort(res.Duration))
		return 0
	}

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
