package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"fto/internal/config"
	"fto/internal/crypto"
	"fto/internal/daemon"
	"fto/internal/discovery"
	"fto/internal/peers"
	"fto/internal/signaling"
	"fto/internal/ui"
)

func runPeers(args []string) int {
	fs := flag.NewFlagSet("fto peers", flag.ContinueOnError)
	onlineOnly := fs.Bool("online", false, "Show only online peers")
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dir, err := config.ConfigDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config dir error: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var list []daemon.PeerView
	if p, err := daemon.NewClient(dir).Peers(ctx); err == nil {
		list = p
	} else {
		store, _ := peers.Open(filepath.Join(dir, "peers.json"))
		if store != nil {
			for _, sp := range store.List() {
				list = append(list, daemon.PeerView{
					ID:          sp.ID,
					Name:        sp.Name,
					Fingerprint: sp.Fingerprint,
					Addrs:       sp.LastAddrs,
					Source:      "saved",
					Trusted:     sp.Trusted,
					AutoAccept:  sp.AutoAccept,
					Online:      false,
					LastSeen:    sp.LastSeen,
				})
			}
		}
		cfg, _ := config.LoadDaemonConfig(dir)
		if cfg.EnableLAN {
			if scanned, serr := discovery.ScanLAN(ctx, cfg.LANDiscoveryPort, 1500*time.Millisecond); serr == nil {
				byID := make(map[string]int, len(list))
				for i, v := range list {
					byID[v.ID] = i
				}
				for _, lp := range scanned {
					if idx, ok := byID[lp.ID]; ok {
						list[idx].Online = true
						list[idx].Source = lp.Source
						list[idx].Addrs = lp.Addrs
					} else {
						list = append(list, daemon.PeerView{
							ID:          lp.ID,
							Name:        lp.Name,
							Fingerprint: lp.Fingerprint,
							Addrs:       lp.Addrs,
							Source:      lp.Source,
							Online:      true,
							LastSeen:    lp.LastSeen,
						})
					}
				}
			}
		}
		if cfg.SignalURL != "" && len(list) > 0 {
			var missingIDs []string
			byID := make(map[string]int, len(list))
			for i, v := range list {
				byID[v.ID] = i
				if !v.Online {
					missingIDs = append(missingIDs, v.ID)
				}
			}
			if len(missingIDs) > 0 {
				sp := discovery.NewSignalProvider(discovery.SignalProviderOptions{SignalURL: cfg.SignalURL})
				if found, serr := sp.Lookup(ctx, missingIDs); serr == nil {
					for _, wp := range found {
						if idx, ok := byID[wp.ID]; ok {
							list[idx].Online = true
							list[idx].Source = wp.Source
							if len(wp.Addrs) > 0 {
								list[idx].Addrs = wp.Addrs
							}
							list[idx].LastSeen = wp.LastSeen
						}
					}
				}
				_ = sp.Close()
			}
		}
	}

	if *onlineOnly {
		filtered := list[:0]
		for _, p := range list {
			if p.Online {
				filtered = append(filtered, p)
			}
		}
		list = filtered
	}

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(list)
		return 0
	}
	if len(list) == 0 {
		fmt.Println("No peers found. Start 'fto daemon start' or add a peer with 'fto peer add <ticket>'.")
		return 0
	}
	for _, p := range list {
		state := "offline"
		if p.Online {
			state = "online "
		}
		trust := "nearby "
		if p.TrustState == string(peers.StatePendingInbound) || p.TrustState == string(peers.StatePendingOutbound) {
			trust = "pending"
		} else if p.Trusted {
			switch peers.TrustTier(p.TrustTier) {
			case peers.TierSelf:
				trust = "self   "
			case peers.TierTrusted:
				trust = "trusted"
			default:
				if p.AutoAccept {
					trust = "trusted"
				} else {
					trust = "ask    "
				}
			}
			if p.TrustState == string(peers.StatePendingOutbound) {
				trust = "sent   "
			}
		}
		short := p.ID
		if len(short) >= 8 {
			short = short[:4] + "-" + short[4:8]
		}
		addr := ""
		if len(p.Addrs) > 0 {
			addr = p.Addrs[0]
		}
		fmt.Printf("[%s] [%s] %-18s %s  (%s) %s\n", state, trust, p.Name, short, p.Source, addr)
	}
	return 0
}

func runPair(args []string) int {
	dir, err := config.ConfigDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config dir error: %v\n", err)
		return 1
	}
	cfg, err := config.LoadDaemonConfig(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config: %v\n", err)
		return 1
	}
	id, err := crypto.LoadOrCreateIdentity(filepath.Join(dir, "identity.key"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "load identity: %v\n", err)
		return 1
	}

	var addrs []string
	for _, ip := range signaling.LocalIPs() {
		addrs = append(addrs, net.JoinHostPort(ip.String(), strconv.Itoa(cfg.ListenPort)))
	}
	ticket, err := peers.EncodePairTicket(peers.PairTicket{
		Name:        cfg.DeviceName,
		Fingerprint: id.FingerprintBase64(),
		PublicKey:   id.PublicKeyBase64(),
		Addrs:       addrs,
		SignalURL:   cfg.SignalURL,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "encode pairing ticket: %v\n", err)
		return 1
	}
	fmt.Printf("Device:  %s\n", cfg.DeviceName)
	fmt.Printf("Peer ID: %s\n", id.ShortID())
	fmt.Printf("Pair Ticket:\n%s\n", ticket)
	return 0
}

func runPeer(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: fto peer <add|trust|tier|accept|decline|rm|set> ...")
		return 2
	}
	dir, err := config.ConfigDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config dir error: %v\n", err)
		return 1
	}
	storePath := filepath.Join(dir, "peers.json")

	switch args[0] {
	case "add":
		fs := flag.NewFlagSet("fto peer add", flag.ContinueOnError)
		name := fs.String("name", "", "Override display name")
		autoAccept := fs.Bool("auto-accept", false, "Automatically accept transfers from this peer")
		if err := fs.Parse(reorderFlags(args[1:], map[string]bool{"name": true})); err != nil {
			return 2
		}
		if fs.NArg() == 0 {
			fmt.Fprintln(os.Stderr, "usage: fto peer add <ftp-ticket> [--name name] [--auto-accept]")
			return 2
		}
		ticket := fs.Arg(0)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		p, err := daemon.NewClient(dir).TrustPeer(ctx, daemon.TrustRequest{
			Ticket:     ticket,
			Name:       *name,
			AutoAccept: *autoAccept,
		})
		cancel()
		if err == nil {
			fmt.Printf("Added trusted peer: %s (%s, auto-accept=%v)\n", p.Name, p.ID, p.AutoAccept)
			return 0
		}
		t, derr := peers.DecodePairTicket(ticket)
		if derr != nil {
			fmt.Fprintf(os.Stderr, "invalid pairing ticket: %v\n", derr)
			return 1
		}
		store, oerr := peers.Open(storePath)
		if oerr != nil {
			fmt.Fprintf(os.Stderr, "open peers store: %v\n", oerr)
			return 1
		}
		peerName := *name
		if peerName == "" {
			peerName = t.Name
		}
		np := peers.Peer{
			ID:          t.Fingerprint,
			Name:        peerName,
			Fingerprint: t.Fingerprint,
			PublicKey:   t.PublicKey,
			LastAddrs:   t.Addrs,
			Trusted:     true,
			AutoAccept:  *autoAccept,
			AddedAt:     time.Now().UTC(),
		}
		if err := store.Upsert(np); err != nil {
			fmt.Fprintf(os.Stderr, "save peer: %v\n", err)
			return 1
		}
		fmt.Printf("Added trusted peer: %s (%s, auto-accept=%v)\n", np.Name, np.ID, np.AutoAccept)
		return 0

	case "trust":
		fs := flag.NewFlagSet("fto peer trust", flag.ContinueOnError)
		name := fs.String("name", "", "Override display name")
		autoAccept := fs.Bool("auto-accept", false, "Automatically accept transfers from this peer")
		if err := fs.Parse(reorderFlags(args[1:], map[string]bool{"name": true})); err != nil {
			return 2
		}
		if fs.NArg() == 0 {
			fmt.Fprintln(os.Stderr, "usage: fto peer trust <id|name> [--name name] [--auto-accept]")
			return 2
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		p, err := daemon.NewClient(dir).TrustPeer(ctx, daemon.TrustRequest{
			IDOrName:   fs.Arg(0),
			Name:       *name,
			AutoAccept: *autoAccept,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "trust peer failed: %v\n", err)
			return 1
		}
		fmt.Printf("Trusted peer: %s (%s, auto-accept=%v)\n", p.Name, p.ID, p.AutoAccept)
		return 0

	case "rm", "remove":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: fto peer rm <id|name>")
			return 2
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		err := daemon.NewClient(dir).RemovePeer(ctx, args[1])
		cancel()
		if err != nil {
			store, oerr := peers.Open(storePath)
			if oerr != nil {
				fmt.Fprintf(os.Stderr, "open peers store: %v\n", oerr)
				return 1
			}
			if rerr := store.Remove(args[1]); rerr != nil {
				fmt.Fprintf(os.Stderr, "remove peer: %v\n", rerr)
				return 1
			}
		}
		fmt.Printf("Removed peer %s\n", args[1])
		return 0

	case "tier":
		if len(args) < 3 {
			fmt.Fprintln(os.Stderr, "usage: fto peer tier <id|name> <self|trusted|ask>")
			return 2
		}
		tier, ok := peers.NormalizeTrustTier(args[2])
		if !ok {
			fmt.Fprintf(os.Stderr, "invalid tier %q (expected self, trusted, or ask)\n", args[2])
			return 2
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		err := daemon.NewClient(dir).SetTrustTier(ctx, args[1], string(tier))
		cancel()
		if err != nil {
			store, oerr := peers.Open(storePath)
			if oerr != nil {
				fmt.Fprintf(os.Stderr, "open peers store: %v\n", oerr)
				return 1
			}
			if serr := store.SetTrustTier(args[1], tier); serr != nil {
				fmt.Fprintf(os.Stderr, "set tier: %v\n", serr)
				return 1
			}
		}
		fmt.Printf("Updated %s (tier=%s)\n", args[1], tier)
		return 0

	case "accept", "decline":
		if len(args) < 2 {
			fmt.Fprintf(os.Stderr, "usage: fto peer %s <id|name>\n", args[0])
			return 2
		}
		accept := args[0] == "accept"
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := daemon.NewClient(dir).RespondTrust(ctx, args[1], accept); err != nil {
			fmt.Fprintf(os.Stderr, "%s peer failed: %v\n", args[0], err)
			return 1
		}
		if accept {
			fmt.Printf("Accepted trust request from %s\n", args[1])
		} else {
			fmt.Printf("Declined trust request from %s\n", args[1])
		}
		return 0

	case "set":
		fs := flag.NewFlagSet("fto peer set", flag.ContinueOnError)
		autoAccept := fs.Bool("auto-accept", false, "Automatically accept transfers from this peer")
		if err := fs.Parse(reorderFlags(args[1:], nil)); err != nil {
			return 2
		}
		if fs.NArg() == 0 {
			fmt.Fprintln(os.Stderr, "usage: fto peer set <id|name> --auto-accept=true|false")
			return 2
		}
		store, err := peers.Open(storePath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "open peers store: %v\n", err)
			return 1
		}
		if err := store.SetAutoAccept(fs.Arg(0), *autoAccept); err != nil {
			fmt.Fprintf(os.Stderr, "update peer: %v\n", err)
			return 1
		}
		fmt.Printf("Updated %s (auto-accept=%v)\n", fs.Arg(0), *autoAccept)
		return 0

	default:
		fmt.Fprintf(os.Stderr, "unknown peer subcommand %q\n", args[0])
		return 2
	}
}

func runInbox(args []string) int {
	dir, err := config.ConfigDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config dir error: %v\n", err)
		return 1
	}
	cli := daemon.NewClient(dir)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if len(args) == 0 || args[0] == "list" {
		items, err := cli.Inbox(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "inbox error: %v\n", err)
			return 1
		}
		if len(items) == 0 {
			fmt.Println("Inbox is empty.")
			return 0
		}
		for _, it := range items {
			fmt.Printf("%s  from %-16s  %s (%s)\n", it.ID, it.PeerName, it.Name, ui.FormatBytes(it.TotalSize))
		}
		return 0
	}

	switch args[0] {
	case "accept":
		fs := flag.NewFlagSet("fto inbox accept", flag.ContinueOnError)
		outDir := fs.String("output", "", "Override output directory")
		if err := fs.Parse(reorderFlags(args[1:], map[string]bool{"output": true})); err != nil {
			return 2
		}
		if fs.NArg() == 0 {
			fmt.Fprintln(os.Stderr, "usage: fto inbox accept <id> [--output dir]")
			return 2
		}
		if err := cli.RespondInbox(ctx, fs.Arg(0), true, strings.TrimSpace(*outDir)); err != nil {
			fmt.Fprintf(os.Stderr, "accept failed: %v\n", err)
			return 1
		}
		fmt.Printf("Accepted %s\n", fs.Arg(0))
		return 0

	case "reject":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: fto inbox reject <id>")
			return 2
		}
		if err := cli.RespondInbox(ctx, args[1], false, ""); err != nil {
			fmt.Fprintf(os.Stderr, "reject failed: %v\n", err)
			return 1
		}
		fmt.Printf("Rejected %s\n", args[1])
		return 0

	default:
		fmt.Fprintln(os.Stderr, "usage: fto inbox [accept <id> | reject <id>]")
		return 2
	}
}
