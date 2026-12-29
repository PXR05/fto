package discovery

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"fto/internal/crypto"
	"fto/internal/signaling"
)

const (
	BeaconPrefix            = "FTOP:"
	BeaconVersion           = 1
	DefaultBroadcastEvery   = 5 * time.Second
	DefaultPeerTTL          = 18 * time.Second
	DefaultBeaconClockDrift = 30 * time.Second
)

type PeerInfo struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Fingerprint string    `json:"fingerprint"`
	PublicKey   string    `json:"public_key,omitempty"`
	Addrs       []string  `json:"addrs,omitempty"`
	Source      string    `json:"source"`
	Trusted     bool      `json:"trusted"`
	AutoAccept  bool      `json:"auto_accept"`
	Online      bool      `json:"online"`
	LastSeen    time.Time `json:"last_seen"`
}

type Beacon struct {
	Version     int      `json:"v"`
	Name        string   `json:"n"`
	Fingerprint string   `json:"fp"`
	PublicKey   string   `json:"pk"`
	QUICPort    int      `json:"p"`
	Addrs       []string `json:"addrs,omitempty"`
	Timestamp   int64    `json:"ts"`
	Signature   string   `json:"sig"`
}

func (b Beacon) signPayload() []byte {
	return []byte(fmt.Sprintf("FTOP|%d|%s|%s|%d|%d", b.Version, b.Name, b.Fingerprint, b.QUICPort, b.Timestamp))
}

func isRoutableDirectIP(ip net.IP) bool {
	return ip != nil && !ip.IsLoopback() && !ip.IsUnspecified() && !ip.IsMulticast() && !ip.IsLinkLocalUnicast()
}

func beaconDirectAddrs(quicPort int) []string {
	if quicPort <= 0 || quicPort > 65535 {
		return nil
	}
	portStr := strconv.Itoa(quicPort)
	seen := make(map[string]bool)
	var out []string
	for _, entry := range signaling.DirectIPs() {
		if !isRoutableDirectIP(entry.IP) {
			continue
		}
		addr := net.JoinHostPort(entry.IP.String(), portStr)
		if seen[addr] {
			continue
		}
		seen[addr] = true
		out = append(out, addr)
		if len(out) >= 8 {
			break
		}
	}
	return out
}

func validateBeaconAddrs(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	var out []string
	seen := make(map[string]bool)
	for _, item := range raw {
		host, portStr, err := net.SplitHostPort(strings.TrimSpace(item))
		if err != nil {
			continue
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port <= 0 || port > 65535 {
			continue
		}
		ip := net.ParseIP(host)
		if !isRoutableDirectIP(ip) {
			continue
		}
		addr := net.JoinHostPort(ip.String(), strconv.Itoa(port))
		if seen[addr] {
			continue
		}
		seen[addr] = true
		out = append(out, addr)
		if len(out) >= 8 {
			break
		}
	}
	return out
}

func BuildBeacon(id *crypto.Identity, name string, quicPort int) ([]byte, error) {
	if id == nil {
		return nil, errors.New("nil identity")
	}
	b := Beacon{
		Version:     BeaconVersion,
		Name:        name,
		Fingerprint: id.FingerprintBase64(),
		PublicKey:   id.PublicKeyBase64(),
		QUICPort:    quicPort,
		Addrs:       beaconDirectAddrs(quicPort),
		Timestamp:   time.Now().Unix(),
	}
	b.Signature = base64.RawURLEncoding.EncodeToString(id.Sign(b.signPayload()))
	raw, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}
	return append([]byte(BeaconPrefix), raw...), nil
}

func ParseAndVerifyBeacon(data []byte, now time.Time) (*Beacon, error) {
	if !bytes.HasPrefix(data, []byte(BeaconPrefix)) {
		return nil, errors.New("missing FTOP prefix")
	}
	var b Beacon
	if err := json.Unmarshal(data[len(BeaconPrefix):], &b); err != nil {
		return nil, err
	}
	if b.Version != BeaconVersion {
		return nil, fmt.Errorf("unsupported beacon version %d", b.Version)
	}
	if b.Fingerprint == "" || b.PublicKey == "" || b.Signature == "" || b.QUICPort <= 0 || b.QUICPort > 65535 {
		return nil, errors.New("incomplete beacon")
	}
	ts := time.Unix(b.Timestamp, 0)
	if now.Sub(ts) > DefaultBeaconClockDrift || ts.Sub(now) > DefaultBeaconClockDrift {
		return nil, errors.New("stale beacon timestamp")
	}
	pubBytes, err := base64.RawURLEncoding.DecodeString(b.PublicKey)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return nil, errors.New("invalid beacon public key")
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(b.Signature)
	if err != nil || !crypto.VerifySignature(ed25519.PublicKey(pubBytes), b.signPayload(), sigBytes) {
		return nil, errors.New("invalid beacon signature")
	}
	return &b, nil
}

type LANDiscoveryOptions struct {
	Port              int
	Identity          *crypto.Identity
	DeviceName        string
	QUICPort          int
	Discoverable      bool
	BroadcastInterval time.Duration
	PeerTTL           time.Duration
	OnPeerSeen        func(PeerInfo)
	BindAddr          string
}

type LANDiscovery struct {
	opts LANDiscoveryOptions
	conn *net.UDPConn

	mu    sync.RWMutex
	peers map[string]PeerInfo

	done   chan struct{}
	closed chan struct{}
}

func NewLANDiscovery(opts LANDiscoveryOptions) *LANDiscovery {
	if opts.BroadcastInterval <= 0 {
		opts.BroadcastInterval = DefaultBroadcastEvery
	}
	if opts.PeerTTL <= 0 {
		opts.PeerTTL = DefaultPeerTTL
	}
	return &LANDiscovery{
		opts:   opts,
		peers:  make(map[string]PeerInfo),
		done:   make(chan struct{}),
		closed: make(chan struct{}),
	}
}

func (l *LANDiscovery) Start(ctx context.Context) error {
	bind := l.opts.BindAddr
	if bind == "" {
		bind = fmt.Sprintf(":%d", l.opts.Port)
	}
	lc := net.ListenConfig{
		Control: func(_, _ string, c syscall.RawConn) error {
			var serr error
			_ = c.Control(func(fd uintptr) {
				serr = setReuseAddr(fd)
			})
			return serr
		},
	}
	pc, err := lc.ListenPacket(ctx, "udp4", bind)
	if err != nil {
		return fmt.Errorf("lan discovery listen on %s: %w", bind, err)
	}
	conn, ok := pc.(*net.UDPConn)
	if !ok {
		_ = pc.Close()
		return errors.New("expected UDPConn")
	}
	l.conn = conn

	go l.readLoop(ctx)
	if l.opts.Identity != nil && l.opts.Discoverable && l.opts.QUICPort > 0 {
		go l.broadcastLoop(ctx)
	}
	return nil
}

func (l *LANDiscovery) LocalAddr() *net.UDPAddr {
	if l.conn == nil {
		return nil
	}
	addr, _ := l.conn.LocalAddr().(*net.UDPAddr)
	return addr
}

func (l *LANDiscovery) Close() error {
	select {
	case <-l.done:
		return nil
	default:
		close(l.done)
	}
	var err error
	if l.conn != nil {
		err = l.conn.Close()
	}
	<-l.closed
	return err
}

func (l *LANDiscovery) Name() string {
	return "lan"
}

func (l *LANDiscovery) Lookup(_ context.Context, ids []string) ([]PeerInfo, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	var out []PeerInfo
	for _, p := range l.Peers() {
		if want[p.ID] {
			out = append(out, p)
		}
	}
	return out, nil
}

func (l *LANDiscovery) Peers() []PeerInfo {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]PeerInfo, 0, len(l.peers))
	for id, p := range l.peers {
		if now.Sub(p.LastSeen) > l.opts.PeerTTL {
			delete(l.peers, id)
			continue
		}
		out = append(out, p)
	}
	return out
}

func (l *LANDiscovery) ProbeAddrs(addrs []string) {
	if l.conn == nil || l.opts.Identity == nil || l.opts.QUICPort <= 0 {
		return
	}
	pkt, err := BuildBeacon(l.opts.Identity, l.opts.DeviceName, l.opts.QUICPort)
	if err != nil {
		return
	}
	for _, raw := range addrs {
		host, _, err := net.SplitHostPort(raw)
		if err != nil {
			host = raw
		}
		ip := net.ParseIP(strings.TrimSpace(host))
		if ip == nil {
			continue
		}
		_, _ = l.conn.WriteToUDP(pkt, &net.UDPAddr{IP: ip, Port: l.opts.Port})
	}
}

func (l *LANDiscovery) BroadcastNow() {
	if l.conn == nil || l.opts.Identity == nil || !l.opts.Discoverable || l.opts.QUICPort <= 0 {
		return
	}
	pkt, err := BuildBeacon(l.opts.Identity, l.opts.DeviceName, l.opts.QUICPort)
	if err != nil {
		return
	}
	for _, dst := range broadcastTargets(l.opts.Port) {
		_, _ = l.conn.WriteToUDP(pkt, dst)
	}
}

func (l *LANDiscovery) broadcastLoop(ctx context.Context) {
	l.BroadcastNow()
	ticker := time.NewTicker(l.opts.BroadcastInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.done:
			return
		case <-ticker.C:
			l.BroadcastNow()
		}
	}
}

func (l *LANDiscovery) readLoop(ctx context.Context) {
	defer close(l.closed)
	buf := make([]byte, 4096)
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.done:
			return
		default:
		}
		_ = l.conn.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
		n, src, err := l.conn.ReadFromUDP(buf)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return
		}
		msg := buf[:n]
		if !bytes.HasPrefix(msg, []byte(BeaconPrefix)) {
			continue
		}
		b, err := ParseAndVerifyBeacon(msg, time.Now())
		if err != nil {
			continue
		}
		if l.opts.Identity != nil && b.Fingerprint == l.opts.Identity.FingerprintBase64() {
			continue
		}
		addr := net.JoinHostPort(src.IP.String(), strconv.Itoa(b.QUICPort))
		addrs := mergeAddrs([]string{addr}, validateBeaconAddrs(b.Addrs))
		source := "lan"
		if !src.IP.IsPrivate() && !src.IP.IsLoopback() && !src.IP.IsLinkLocalUnicast() {
			source = "direct"
		}
		info := PeerInfo{
			ID:          b.Fingerprint,
			Name:        b.Name,
			Fingerprint: b.Fingerprint,
			PublicKey:   b.PublicKey,
			Addrs:       addrs,
			Source:      source,
			Online:      true,
			LastSeen:    time.Now().UTC(),
		}
		l.mu.Lock()
		if existing, ok := l.peers[info.ID]; ok {
			info.Addrs = mergeAddrs(info.Addrs, existing.Addrs)
		}
		l.peers[info.ID] = info
		l.mu.Unlock()

		if l.opts.OnPeerSeen != nil {
			l.opts.OnPeerSeen(info)
		}
	}
}

func ScanLAN(ctx context.Context, port int, timeout time.Duration) ([]PeerInfo, error) {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	d := NewLANDiscovery(LANDiscoveryOptions{
		Port:         port,
		Discoverable: false,
		PeerTTL:      timeout + time.Second,
	})
	if err := d.Start(ctx); err != nil {
		return nil, err
	}
	defer d.Close()

	select {
	case <-ctx.Done():
	case <-time.After(timeout):
	}
	return d.Peers(), nil
}

func broadcastTargets(port int) []*net.UDPAddr {
	seen := make(map[string]bool)
	var out []*net.UDPAddr
	add := func(ip net.IP) {
		ip4 := ip.To4()
		if ip4 == nil {
			return
		}
		k := ip4.String()
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, &net.UDPAddr{IP: ip4, Port: port})
	}
	add(net.IPv4bcast)
	add(net.IPv4(127, 0, 0, 1))
	for _, ip := range signaling.LocalIPs() {
		_ = ip
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || ip4.IsLinkLocalUnicast() || len(ipNet.Mask) != 4 {
				continue
			}
			bcast := make(net.IP, 4)
			for i := range 4 {
				bcast[i] = ip4[i] | ^ipNet.Mask[i]
			}
			add(bcast)
		}
	}
	return out
}

func mergeAddrs(primary, secondary []string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, list := range [][]string{primary, secondary} {
		for _, a := range list {
			a = strings.TrimSpace(a)
			if a == "" || seen[a] {
				continue
			}
			seen[a] = true
			out = append(out, a)
		}
	}
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}
