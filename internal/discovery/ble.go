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
	PeerTTL    time.Duration
	OnPeerSeen func(PeerInfo)
}

type BLEProvider struct {
	opts  BLEProviderOptions
	mu    sync.RWMutex
	peers map[string]PeerInfo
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

func (b *BLEProvider) Start(ctx context.Context) error {
	return StartDesktopBLE(ctx, b)
}

func (b *BLEProvider) Close() error {
	return nil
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
