package discovery

import (
	"context"
	"sync"
	"time"

	"fto/internal/crypto"
	"fto/internal/peers"
	"fto/internal/signaling"
)

const (
	DefaultWANProbeInterval   = 30 * time.Second
	DefaultSignalSyncInterval = 30 * time.Second
	DefaultSignalPeerTTL      = 60 * time.Second
)

type WANDiscoveryOptions struct {
	Identity     *crypto.Identity
	DeviceName   string
	Store        *peers.Store
	LAN          *LANDiscovery
	SignalURL    string
	ListenAddrs  func() []string
	OnPeerOnline func(PeerInfo)
}

type WANDiscovery struct {
	opts     WANDiscoveryOptions
	signaler *signaling.HTTPSignaler

	mu    sync.RWMutex
	peers map[string]PeerInfo

	done chan struct{}
	wg   sync.WaitGroup
}

func NewWANDiscovery(opts WANDiscoveryOptions) *WANDiscovery {
	var sig *signaling.HTTPSignaler
	if opts.SignalURL != "" {
		sig = signaling.NewHTTPSignaler(opts.SignalURL)
	}
	return &WANDiscovery{
		opts:     opts,
		signaler: sig,
		peers:    make(map[string]PeerInfo),
		done:     make(chan struct{}),
	}
}

func (w *WANDiscovery) Start(ctx context.Context) {
	w.wg.Add(1)
	go w.probeLoop(ctx)

	if w.signaler != nil && w.opts.Identity != nil {
		w.wg.Add(1)
		go w.signalLoop(ctx)
	}
}

func (w *WANDiscovery) Close() {
	select {
	case <-w.done:
		return
	default:
		close(w.done)
	}
	w.wg.Wait()
	if w.signaler != nil {
		_ = w.signaler.Close()
	}
}

func (w *WANDiscovery) Peers() []PeerInfo {
	now := time.Now()
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]PeerInfo, 0, len(w.peers))
	for id, p := range w.peers {
		if now.Sub(p.LastSeen) > DefaultSignalPeerTTL {
			delete(w.peers, id)
			continue
		}
		out = append(out, p)
	}
	return out
}

func (w *WANDiscovery) probeLoop(ctx context.Context) {
	defer w.wg.Done()
	ticker := time.NewTicker(DefaultWANProbeInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-w.done:
			return
		case <-ticker.C:
			if w.opts.Store == nil || w.opts.LAN == nil {
				continue
			}
			live := make(map[string]bool)
			for _, p := range w.opts.LAN.Peers() {
				live[p.ID] = true
			}
			for _, saved := range w.opts.Store.List() {
				if live[saved.ID] || len(saved.LastAddrs) == 0 {
					continue
				}
				w.opts.LAN.ProbeAddrs(saved.LastAddrs)
			}
		}
	}
}

func (w *WANDiscovery) signalLoop(ctx context.Context) {
	defer w.wg.Done()
	w.syncSignal(ctx)
	ticker := time.NewTicker(DefaultSignalSyncInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-w.done:
			return
		case <-ticker.C:
			w.syncSignal(ctx)
		}
	}
}

func (w *WANDiscovery) syncSignal(ctx context.Context) {
	var addrs []string
	if w.opts.ListenAddrs != nil {
		addrs = w.opts.ListenAddrs()
	}
	regCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	_ = w.signaler.RegisterPresence(regCtx, w.opts.Identity, w.opts.DeviceName, addrs)
	cancel()

	if w.opts.Store == nil {
		return
	}
	saved := w.opts.Store.List()
	if len(saved) == 0 {
		return
	}
	liveLAN := make(map[string]bool)
	if w.opts.LAN != nil {
		for _, p := range w.opts.LAN.Peers() {
			liveLAN[p.ID] = true
		}
	}
	ids := make([]string, 0, len(saved))
	for _, p := range saved {
		if !liveLAN[p.ID] {
			ids = append(ids, p.ID)
		}
	}
	if len(ids) == 0 {
		return
	}

	lookCtx, cancel2 := context.WithTimeout(ctx, 5*time.Second)
	entries, err := w.signaler.LookupPresence(lookCtx, ids)
	cancel2()
	if err != nil {
		return
	}
	now := time.Now().UTC()
	w.mu.Lock()
	for _, e := range entries {
		info := PeerInfo{
			ID:          e.PeerID,
			Name:        e.Name,
			Fingerprint: e.Fingerprint,
			PublicKey:   e.PublicKey,
			Addrs:       e.Addrs,
			Source:      "signal",
			Trusted:     true,
			Online:      true,
			LastSeen:    now,
		}
		w.peers[info.ID] = info
		if w.opts.OnPeerOnline != nil {
			w.opts.OnPeerOnline(info)
		}
	}
	w.mu.Unlock()
}
