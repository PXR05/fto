package discovery

import (
	"context"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

const DefaultBLEPeerTTL = 30 * time.Second

type BLEProviderOptions struct {
	PeerTTL           time.Duration
	Enabled           bool
	LocalFingerprint  []byte
	SavedFingerprints func() []string
	QUICPort          int
	OnPeerSeen        func(PeerInfo)
}

type BLEProvider struct {
	opts    BLEProviderOptions
	mu      sync.RWMutex
	peers   map[string]PeerInfo
	manager *BLEManager
	avail   bool
	status  string
}

func NewBLEProvider(opts BLEProviderOptions) *BLEProvider {
	if opts.PeerTTL <= 0 {
		opts.PeerTTL = DefaultBLEPeerTTL
	}
	return &BLEProvider{
		opts:  opts,
		peers: make(map[string]PeerInfo),
	}
}

func (b *BLEProvider) Name() string {
	return "ble"
}

func (b *BLEProvider) Status() (bool, string) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.status == "" {
		return b.avail, "Off"
	}
	return b.avail, b.status
}

func (b *BLEProvider) setStatus(avail bool, status string) {
	b.mu.Lock()
	b.avail = avail
	b.status = status
	b.mu.Unlock()
}

func (b *BLEProvider) Start(ctx context.Context) error {
	adapter := newPlatformBLEAdapter()
	avail, status := adapter.Available()
	if !b.opts.Enabled {
		if avail {
			b.setStatus(true, "Off")
		} else {
			b.setStatus(false, status)
		}
		return nil
	}
	b.setStatus(avail, status)
	if !avail {
		return nil
	}
	p2p := newPlatformP2PBootstrap()
	mgr := NewBLEManager(adapter, p2p, b)
	b.mu.Lock()
	b.manager = mgr
	b.mu.Unlock()
	return mgr.Start(ctx)
}

func (b *BLEProvider) Close() error {
	b.mu.Lock()
	mgr := b.manager
	b.manager = nil
	b.mu.Unlock()
	if mgr != nil {
		return mgr.Close()
	}
	return nil
}

func (b *BLEProvider) MarkPeerSeen(peerFP, source string) {
	peerFP = strings.TrimSpace(peerFP)
	if peerFP == "" {
		return
	}
	if source == "" {
		source = "ble"
	}
	now := time.Now().UTC()

	b.mu.Lock()
	existing := b.peers[peerFP]
	existing.ID = peerFP
	existing.Fingerprint = peerFP
	existing.Source = source
	existing.Online = true
	existing.LastSeen = now
	b.peers[peerFP] = existing
	cb := b.opts.OnPeerSeen
	b.mu.Unlock()

	if cb != nil {
		cb(existing)
	}
}

func (b *BLEProvider) InjectEndpoint(peerFP, ip string, port int, source string) {
	peerFP = strings.TrimSpace(peerFP)
	ip = strings.TrimSpace(ip)
	if peerFP == "" || ip == "" || port <= 0 || port > 65535 {
		return
	}
	parsedIP := net.ParseIP(ip)
	if parsedIP == nil {
		return
	}
	if source == "" {
		source = "ble"
	}
	addr := net.JoinHostPort(parsedIP.String(), strconv.Itoa(port))
	now := time.Now().UTC()

	b.mu.Lock()
	existing := b.peers[peerFP]
	existing.ID = peerFP
	existing.Fingerprint = peerFP
	existing.Source = source
	existing.Online = true
	existing.LastSeen = now
	existing.Addrs = mergeAddrs([]string{addr}, existing.Addrs)
	b.peers[peerFP] = existing
	cb := b.opts.OnPeerSeen
	b.mu.Unlock()

	if cb != nil {
		cb(existing)
	}
}

func (b *BLEProvider) Peers() []PeerInfo {
	cutoff := time.Now().UTC().Add(-b.opts.PeerTTL)
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]PeerInfo, 0, len(b.peers))
	for id, info := range b.peers {
		if info.LastSeen.Before(cutoff) {
			delete(b.peers, id)
			continue
		}
		out = append(out, info)
	}
	return out
}

func (b *BLEProvider) Lookup(_ context.Context, ids []string) ([]PeerInfo, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	var out []PeerInfo
	for _, info := range b.Peers() {
		if want[info.ID] {
			out = append(out, info)
		}
	}
	return out, nil
}
