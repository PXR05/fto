package discovery

import (
	"context"
	"sync"
	"time"

	"fto/internal/peers"
	"fto/internal/signaling"
)

const (
	DefaultDirectProbeInterval = 30 * time.Second
	DefaultSignalPeerTTL       = 60 * time.Second
)

type DirectProviderOptions struct {
	Store    *peers.Store
	LAN      *LANDiscovery
	Interval time.Duration
}

type DirectProvider struct {
	opts   DirectProviderOptions
	done   chan struct{}
	wg     sync.WaitGroup
	once   sync.Once
	closed bool
}

func NewDirectProvider(opts DirectProviderOptions) *DirectProvider {
	if opts.Interval <= 0 {
		opts.Interval = DefaultDirectProbeInterval
	}
	return &DirectProvider{
		opts: opts,
		done: make(chan struct{}),
	}
}

func (d *DirectProvider) Name() string {
	return "direct"
}

func (d *DirectProvider) Start(ctx context.Context) error {
	d.wg.Add(1)
	go d.probeLoop(ctx)
	return nil
}

func (d *DirectProvider) Close() error {
	d.once.Do(func() {
		d.closed = true
		close(d.done)
	})
	d.wg.Wait()
	return nil
}

func (d *DirectProvider) Peers() []PeerInfo {
	return nil
}

func (d *DirectProvider) Lookup(_ context.Context, ids []string) ([]PeerInfo, error) {
	if d.opts.Store == nil || d.opts.LAN == nil || len(ids) == 0 {
		return nil, nil
	}
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	for _, saved := range d.opts.Store.List() {
		if want[saved.ID] && len(saved.LastAddrs) > 0 {
			d.opts.LAN.ProbeAddrs(saved.LastAddrs)
		}
	}
	return nil, nil
}

func (d *DirectProvider) probeLoop(ctx context.Context) {
	defer d.wg.Done()
	ticker := time.NewTicker(d.opts.Interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-d.done:
			return
		case <-ticker.C:
			if d.opts.Store == nil || d.opts.LAN == nil {
				continue
			}
			saved := d.opts.Store.List()
			if len(saved) == 0 {
				continue
			}
			live := make(map[string]bool)
			for _, p := range d.opts.LAN.Peers() {
				live[p.ID] = true
			}
			for _, sp := range saved {
				if live[sp.ID] || len(sp.LastAddrs) == 0 {
					continue
				}
				d.opts.LAN.ProbeAddrs(sp.LastAddrs)
			}
		}
	}
}

type SignalProviderOptions struct {
	SignalURL    string
	OnPeerOnline func(PeerInfo)
	PeerTTL      time.Duration
}

type SignalProvider struct {
	opts     SignalProviderOptions
	signaler *signaling.HTTPSignaler

	mu    sync.RWMutex
	peers map[string]PeerInfo
}

func NewSignalProvider(opts SignalProviderOptions) *SignalProvider {
	if opts.PeerTTL <= 0 {
		opts.PeerTTL = DefaultSignalPeerTTL
	}
	var sig *signaling.HTTPSignaler
	if opts.SignalURL != "" {
		sig = signaling.NewHTTPSignaler(opts.SignalURL)
	}
	return &SignalProvider{
		opts:     opts,
		signaler: sig,
		peers:    make(map[string]PeerInfo),
	}
}

func (s *SignalProvider) Name() string {
	return "signal"
}

func (s *SignalProvider) Start(_ context.Context) error {
	return nil
}

func (s *SignalProvider) Close() error {
	if s.signaler != nil {
		return s.signaler.Close()
	}
	return nil
}

func (s *SignalProvider) Peers() []PeerInfo {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]PeerInfo, 0, len(s.peers))
	for id, p := range s.peers {
		if now.Sub(p.LastSeen) > s.opts.PeerTTL {
			delete(s.peers, id)
			continue
		}
		out = append(out, p)
	}
	return out
}

func (s *SignalProvider) Lookup(ctx context.Context, ids []string) ([]PeerInfo, error) {
	if s.signaler == nil || len(ids) == 0 {
		return nil, nil
	}
	entries, err := s.signaler.LookupPresence(ctx, ids)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	out := make([]PeerInfo, 0, len(entries))
	s.mu.Lock()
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
		s.peers[info.ID] = info
		out = append(out, info)
	}
	s.mu.Unlock()

	if s.opts.OnPeerOnline != nil {
		for _, info := range out {
			s.opts.OnPeerOnline(info)
		}
	}
	return out, nil
}
