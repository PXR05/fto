package daemon

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/quic-go/quic-go"

	"fto/internal/config"
	"fto/internal/crypto"
	"fto/internal/discovery"
	"fto/internal/nat"
	"fto/internal/peers"
	"fto/internal/protocol"
	"fto/internal/signaling"
	"fto/internal/transfer"
	"fto/internal/transport"
)

type inboxDecision struct {
	accept  bool
	destDir string
}

type pendingInbox struct {
	item       InboxItem
	decisionCh chan inboxDecision
}

type Daemon struct {
	configDir string
	version   string
	cfg       config.DaemonConfig
	identity  *crypto.Identity
	store     *peers.Store

	udpConn  net.PacketConn
	quicTr   *quic.Transport
	listener *quic.Listener
	mapper   nat.PortMapper
	natLease *nat.Lease

	lan      *discovery.LANDiscovery
	registry *discovery.Registry

	ipcLn   net.Listener
	ipcInfo IPCInfo

	events *EventBus

	mu               sync.Mutex
	fileSinkProvider func() transfer.FileSink
	inbox            map[string]*pendingInbox
	activeTransfers  map[string]context.CancelFunc
	transferSeq      atomic.Uint64
	signalConnected  atomic.Bool
	peerStoreChanged chan struct{}
	startedAt        time.Time
	parentCtx        context.Context
	netCancel        context.CancelFunc
	sigCancel        context.CancelFunc
	sigDone          chan struct{}
	stopOnce         sync.Once
	stopCh           chan struct{}
	cancel           context.CancelFunc
	wg               sync.WaitGroup
}

func New(configDir string, cfg config.DaemonConfig) (*Daemon, error) {
	cfg = cfg.WithDefaults()
	idPath := filepath.Join(configDir, "identity.key")
	id, err := crypto.LoadOrCreateIdentity(idPath)
	if err != nil {
		return nil, err
	}
	store, err := peers.Open(filepath.Join(configDir, "peers.json"))
	if err != nil {
		return nil, err
	}
	var mapper nat.PortMapper
	if cfg.EnableNATMap {
		mapper = nat.DefaultMapper()
	}
	return &Daemon{
		configDir:        configDir,
		cfg:              cfg,
		identity:         id,
		store:            store,
		mapper:           mapper,
		events:           NewEventBus(),
		inbox:            make(map[string]*pendingInbox),
		activeTransfers:  make(map[string]context.CancelFunc),
		peerStoreChanged: make(chan struct{}, 1),
		stopCh:           make(chan struct{}),
	}, nil
}

func (d *Daemon) Start(parentCtx context.Context) error {
	ctx, cancel := context.WithCancel(parentCtx)
	d.parentCtx = ctx
	d.cancel = cancel
	d.startedAt = time.Now().UTC()

	udpConn, err := net.ListenPacket("udp", fmt.Sprintf(":%d", d.cfg.ListenPort))
	if err != nil {
		return fmt.Errorf("listen udp :%d: %w", d.cfg.ListenPort, err)
	}
	d.udpConn = udpConn
	d.quicTr = &quic.Transport{Conn: udpConn}
	ln, err := d.quicTr.Listen(d.identity.ServerTLSConfigAnyClient(), &quic.Config{
		MaxIdleTimeout:             config.DefaultIdleTimeout,
		KeepAlivePeriod:            10 * time.Second,
		InitialStreamReceiveWindow: 2 << 20,
		MaxStreamReceiveWindow:     16 << 20,
		MaxConnectionReceiveWindow: 32 << 20,
	})
	if err != nil {
		_ = d.quicTr.Close()
		_ = d.udpConn.Close()
		return fmt.Errorf("listen quic: %w", err)
	}
	d.listener = ln

	quicPort := udpConn.LocalAddr().(*net.UDPAddr).Port

	if d.cfg.EnableNATMap && d.mapper != nil {
		go func() {
			mapCtx, cancel := context.WithTimeout(ctx, config.DefaultNATMapTimeout)
			defer cancel()
			if lease, err := d.mapper.Map(mapCtx, "udp", uint16(quicPort), 10*time.Minute); err == nil {
				d.mu.Lock()
				d.natLease = lease
				d.mu.Unlock()
			}
		}()
	}

	d.mu.Lock()
	d.startDiscoveryLocked(ctx, quicPort)
	d.mu.Unlock()

	ipcLn, ipcInfo, err := startIPCServer(d.configDir, d.ipcHandler())
	if err != nil {
		_ = d.Close()
		return fmt.Errorf("start ipc server: %w", err)
	}
	d.ipcLn = ipcLn
	d.ipcInfo = ipcInfo

	d.wg.Add(1)
	go d.acceptLoop(ctx)

	d.mu.Lock()
	d.startSignalLoopLocked(ctx)
	d.mu.Unlock()

	d.publishStatus()
	return nil
}

func (d *Daemon) startDiscoveryLocked(parent context.Context, quicPort int) {
	netCtx, netCancel := context.WithCancel(parent)
	d.netCancel = netCancel
	cfg := d.cfg

	var providers []discovery.Provider
	if cfg.EnableLAN {
		d.lan = discovery.NewLANDiscovery(discovery.LANDiscoveryOptions{
			Port:         cfg.LANDiscoveryPort,
			Identity:     d.identity,
			DeviceName:   cfg.DeviceName,
			QUICPort:     quicPort,
			Discoverable: cfg.Discoverable,
			OnPeerSeen: func(info discovery.PeerInfo) {
				if _, ok := d.store.GetByFingerprint(info.Fingerprint); ok {
					_ = d.store.UpdateLastSeen(info.Fingerprint, info.Addrs, info.LastSeen)
				}
				d.publishPeersUpdated()
			},
		})
		if err := d.lan.Start(netCtx); err != nil {
			d.lan = nil
		} else {
			providers = append(providers, d.lan)
		}
	} else {
		d.lan = nil
	}
	if d.lan != nil {
		direct := discovery.NewDirectProvider(discovery.DirectProviderOptions{
			Store: d.store,
			LAN:   d.lan,
		})
		_ = direct.Start(netCtx)
		providers = append(providers, direct)
	}
	if cfg.SignalURL != "" {
		sigProv := discovery.NewSignalProvider(discovery.SignalProviderOptions{
			SignalURL: cfg.SignalURL,
			OnPeerOnline: func(info discovery.PeerInfo) {
				if _, ok := d.store.GetByFingerprint(info.Fingerprint); ok {
					_ = d.store.UpdateLastSeen(info.Fingerprint, info.Addrs, info.LastSeen)
				}
				d.publishPeersUpdated()
			},
		})
		_ = sigProv.Start(netCtx)
		providers = append(providers, sigProv)
	}
	d.registry = discovery.NewRegistry(providers...)
}

func (d *Daemon) startSignalLoopLocked(parent context.Context) {
	if d.cfg.SignalURL == "" {
		d.sigCancel = nil
		d.sigDone = nil
		d.signalConnected.Store(false)
		return
	}
	sigCtx, sigCancel := context.WithCancel(parent)
	done := make(chan struct{})
	d.sigCancel = sigCancel
	d.sigDone = done
	d.wg.Add(1)
	go func() {
		defer close(done)
		d.signalPeerLoop(sigCtx)
	}()
}

func (d *Daemon) ReloadConfig(newCfg config.DaemonConfig) error {
	newCfg = newCfg.WithDefaults()
	if err := config.SaveDaemonConfig(d.configDir, newCfg); err != nil {
		return err
	}

	d.mu.Lock()
	oldCfg := d.cfg
	d.cfg = newCfg
	parent := d.parentCtx
	var quicPort int
	if d.udpConn != nil {
		if ua, ok := d.udpConn.LocalAddr().(*net.UDPAddr); ok {
			quicPort = ua.Port
		}
	}

	discoveryChanged := oldCfg.DeviceName != newCfg.DeviceName ||
		oldCfg.Discoverable != newCfg.Discoverable ||
		oldCfg.EnableLAN != newCfg.EnableLAN ||
		oldCfg.LANDiscoveryPort != newCfg.LANDiscoveryPort ||
		oldCfg.SignalURL != newCfg.SignalURL
	signalChanged := oldCfg.SignalURL != newCfg.SignalURL ||
		oldCfg.DeviceName != newCfg.DeviceName

	var oldNetCancel context.CancelFunc
	var oldRegistry *discovery.Registry
	var oldLan *discovery.LANDiscovery
	if discoveryChanged && parent != nil {
		oldNetCancel = d.netCancel
		oldRegistry = d.registry
		oldLan = d.lan
		d.netCancel = nil
		d.registry = nil
		d.lan = nil
	}

	var oldSigCancel context.CancelFunc
	var oldSigDone chan struct{}
	if signalChanged && parent != nil {
		oldSigCancel = d.sigCancel
		oldSigDone = d.sigDone
		d.sigCancel = nil
		d.sigDone = nil
	}

	var leaseToUnmap *nat.Lease
	var unmapMapper nat.PortMapper
	needMap := false
	if oldCfg.EnableNATMap != newCfg.EnableNATMap {
		if newCfg.EnableNATMap {
			if d.mapper == nil {
				d.mapper = nat.DefaultMapper()
			}
			needMap = parent != nil && quicPort > 0 && d.mapper != nil
		} else {
			leaseToUnmap = d.natLease
			unmapMapper = d.mapper
			d.natLease = nil
		}
	}
	d.mu.Unlock()

	if oldNetCancel != nil {
		oldNetCancel()
	}
	if oldRegistry != nil {
		_ = oldRegistry.Close()
	} else if oldLan != nil {
		_ = oldLan.Close()
	}
	if oldSigCancel != nil {
		oldSigCancel()
		if oldSigDone != nil {
			select {
			case <-oldSigDone:
			case <-time.After(2 * time.Second):
			}
		}
	}
	if leaseToUnmap != nil && unmapMapper != nil {
		go func() {
			unmapCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = unmapMapper.Unmap(unmapCtx, leaseToUnmap)
		}()
	}
	if needMap {
		go func() {
			mapCtx, cancel := context.WithTimeout(parent, config.DefaultNATMapTimeout)
			defer cancel()
			if lease, err := d.mapper.Map(mapCtx, "udp", uint16(quicPort), 10*time.Minute); err == nil {
				d.mu.Lock()
				d.natLease = lease
				d.mu.Unlock()
			}
		}()
	}

	if parent != nil && parent.Err() == nil {
		d.mu.Lock()
		if discoveryChanged {
			d.startDiscoveryLocked(parent, quicPort)
		}
		if signalChanged {
			d.startSignalLoopLocked(parent)
		}
		d.mu.Unlock()
	}

	d.publishStatus()
	d.publishPeersUpdated()
	return nil
}

func (d *Daemon) Wait() {
	<-d.stopCh
	d.wg.Wait()
}

func (d *Daemon) ListenAddr() string {
	if d.udpConn == nil {
		return ""
	}
	return d.udpConn.LocalAddr().String()
}

func (d *Daemon) Identity() *crypto.Identity {
	return d.identity
}

func (d *Daemon) Config() config.DaemonConfig {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cfg
}

func (d *Daemon) Mapper() nat.PortMapper {
	return d.mapper
}
func (d *Daemon) SetFileSinkProvider(fn func() transfer.FileSink) {
	d.mu.Lock()
	d.fileSinkProvider = fn
	d.mu.Unlock()
}
func (d *Daemon) FileSink() transfer.FileSink {
	d.mu.Lock()
	fn := d.fileSinkProvider
	d.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn()
}

func (d *Daemon) Subscribe() (<-chan Event, func()) {
	return d.events.Subscribe()
}

func (d *Daemon) PublishEvent(ev Event) {
	d.events.Publish(ev)
}

func (d *Daemon) NextTransferID(prefix string) string {
	n := d.transferSeq.Add(1)
	return fmt.Sprintf("%s-%d-%d", prefix, time.Now().UnixMilli(), n)
}

func (d *Daemon) RegisterTransfer(id string, cancel context.CancelFunc) {
	d.mu.Lock()
	d.activeTransfers[id] = cancel
	d.mu.Unlock()
}

func (d *Daemon) UnregisterTransfer(id string) {
	d.mu.Lock()
	delete(d.activeTransfers, id)
	d.mu.Unlock()
}

func (d *Daemon) CancelTransfer(id string) error {
	d.mu.Lock()
	cancel, ok := d.activeTransfers[id]
	d.mu.Unlock()
	if !ok {
		return fmt.Errorf("transfer %q not found", id)
	}
	cancel()
	return nil
}

func (d *Daemon) SetVersion(v string) {
	d.mu.Lock()
	d.version = v
	d.mu.Unlock()
}

func (d *Daemon) Status() StatusResponse {
	online := 0
	for _, p := range d.mergedPeers() {
		if p.Online {
			online++
		}
	}
	d.mu.Lock()
	inboxCount := len(d.inbox)
	ver := d.version
	d.mu.Unlock()
	return StatusResponse{
		Running:           true,
		Version:           ver,
		PeerID:            d.identity.PeerID(),
		ShortID:           d.identity.ShortID(),
		DeviceName:        d.cfg.DeviceName,
		ListenAddr:        d.ListenAddr(),
		LANEnabled:        d.cfg.EnableLAN && d.lan != nil,
		SignalURL:         d.cfg.SignalURL,
		SignalWSConnected: d.signalConnected.Load(),
		OnlinePeers:       online,
		InboxCount:        inboxCount,
		StartedAt:         d.startedAt,
	}
}

func (d *Daemon) Peers() []PeerView {
	return d.mergedPeers()
}

func (d *Daemon) RefreshPeers(ctx context.Context) []PeerView {
	d.refreshWANPeers(ctx, nil)
	list := d.mergedPeers()
	d.events.Publish(Event{
		Type: EventPeersUpdated,
		Data: PeersUpdatedEvent{Peers: list},
	})
	return list
}

func (d *Daemon) TrustPeer(req TrustRequest) (peers.Peer, error) {
	var p peers.Peer
	if req.Ticket != "" {
		t, err := peers.DecodePairTicket(req.Ticket)
		if err != nil {
			return peers.Peer{}, err
		}
		name := req.Name
		if name == "" {
			name = t.Name
		}
		p = peers.Peer{
			ID:          t.Fingerprint,
			Name:        name,
			Fingerprint: t.Fingerprint,
			PublicKey:   t.PublicKey,
			LastAddrs:   t.Addrs,
			Trusted:     true,
			AutoAccept:  req.AutoAccept,
			AddedAt:     time.Now().UTC(),
		}
	} else if req.IDOrName != "" {
		var found *PeerView
		for _, pv := range d.mergedPeers() {
			if pv.ID == req.IDOrName || strings.EqualFold(pv.Name, req.IDOrName) ||
				strings.HasPrefix(pv.ID, strings.ReplaceAll(req.IDOrName, "-", "")) {
				cp := pv
				found = &cp
				break
			}
		}
		if found == nil {
			return peers.Peer{}, errors.New("peer not found")
		}
		name := req.Name
		if name == "" {
			name = found.Name
		}
		p = peers.Peer{
			ID:          found.ID,
			Name:        name,
			Fingerprint: found.Fingerprint,
			PublicKey:   found.PublicKey,
			LastAddrs:   found.Addrs,
			Trusted:     true,
			AutoAccept:  req.AutoAccept,
			AddedAt:     time.Now().UTC(),
		}
	} else {
		return peers.Peer{}, errors.New("provide id_or_name or ticket")
	}
	if err := d.store.Upsert(p); err != nil {
		return peers.Peer{}, err
	}
	d.notifyPeerStoreChanged()
	d.publishPeersUpdated()
	return p, nil
}

func (d *Daemon) RemovePeer(idOrName string) error {
	if err := d.store.Remove(idOrName); err != nil {
		return err
	}
	d.notifyPeerStoreChanged()
	d.publishPeersUpdated()
	return nil
}

func (d *Daemon) SetAutoAccept(idOrName string, enabled bool) error {
	p, ok := d.store.Get(idOrName)
	if !ok {
		return fmt.Errorf("peer %q not found", idOrName)
	}
	p.AutoAccept = enabled
	if err := d.store.Upsert(p); err != nil {
		return err
	}
	d.publishPeersUpdated()
	return nil
}

func (d *Daemon) PairTicket() (string, error) {
	return peers.EncodePairTicket(peers.PairTicket{
		Version:     peers.PairVersion,
		Name:        d.cfg.DeviceName,
		Fingerprint: d.identity.FingerprintBase64(),
		PublicKey:   d.identity.PublicKeyBase64(),
		Addrs:       d.listenAddrs(),
		SignalURL:   d.cfg.SignalURL,
	})
}

func (d *Daemon) Inbox() []InboxItem {
	d.mu.Lock()
	items := make([]InboxItem, 0, len(d.inbox))
	for _, p := range d.inbox {
		items = append(items, p.item)
	}
	d.mu.Unlock()
	return items
}

func (d *Daemon) RespondInbox(id string, accept bool, destDir string) error {
	d.mu.Lock()
	p, ok := d.inbox[id]
	d.mu.Unlock()
	if !ok {
		return errors.New("inbox item not found")
	}
	select {
	case p.decisionCh <- inboxDecision{accept: accept, destDir: destDir}:
	default:
	}
	return nil
}

func (d *Daemon) publishInboxUpdated() {
	d.events.Publish(Event{
		Type: EventInboxUpdated,
		Data: InboxUpdatedEvent{Items: d.Inbox()},
	})
}

func (d *Daemon) publishPeersUpdated() {
	d.events.Publish(Event{
		Type: EventPeersUpdated,
		Data: PeersUpdatedEvent{Peers: d.mergedPeers()},
	})
}

func (d *Daemon) publishStatus() {
	d.events.Publish(Event{
		Type: EventDaemonStatus,
		Data: d.Status(),
	})
}

func (d *Daemon) startProgressForwarder(transferID, direction, peerName string) (transfer.Reporter, func()) {
	ch := make(chan transfer.Progress, 32)
	rep := transfer.NewChannelReporter(ch)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for p := range ch {
			d.events.Publish(ProgressToEvent(transferID, direction, peerName, p))
		}
	}()
	stop := func() {
		close(ch)
		<-done
	}
	return rep, stop
}

func (d *Daemon) Close() error {
	d.stopOnce.Do(func() {
		close(d.stopCh)
		if d.cancel != nil {
			d.cancel()
		}
		d.mu.Lock()
		for _, cancel := range d.activeTransfers {
			cancel()
		}
		d.mu.Unlock()
		if d.ipcLn != nil {
			_ = d.ipcLn.Close()
			removeIPCFiles(d.configDir, d.ipcInfo)
		}
		if d.registry != nil {
			_ = d.registry.Close()
		} else if d.lan != nil {
			_ = d.lan.Close()
		}
		if d.listener != nil {
			_ = d.listener.Close()
		}
		if d.quicTr != nil {
			_ = d.quicTr.Close()
		}
		if d.udpConn != nil {
			_ = d.udpConn.Close()
		}
		d.mu.Lock()
		lease := d.natLease
		d.natLease = nil
		d.mu.Unlock()
		if lease != nil && d.mapper != nil {
			unmapCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = d.mapper.Unmap(unmapCtx, lease)
			cancel()
		}
	})
	d.wg.Wait()
	d.events.Close()
	return nil
}

func (d *Daemon) listenAddrs() []string {
	if d.udpConn == nil {
		return nil
	}
	port := d.udpConn.LocalAddr().(*net.UDPAddr).Port
	var out []string
	d.mu.Lock()
	if d.natLease != nil {
		out = append(out, d.natLease.ExternalAddr())
	}
	d.mu.Unlock()
	for _, entry := range signaling.DirectIPs() {
		out = append(out, net.JoinHostPort(entry.IP.String(), strconv.Itoa(port)))
	}
	return out
}

func (d *Daemon) acceptLoop(ctx context.Context) {
	defer d.wg.Done()
	for {
		conn, err := d.listener.Accept(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			select {
			case <-d.stopCh:
				return
			default:
				time.Sleep(50 * time.Millisecond)
				continue
			}
		}
		d.wg.Add(1)
		go func(c *quic.Conn) {
			defer d.wg.Done()
			d.handleIncomingConn(ctx, c)
		}(conn)
	}
}

func (d *Daemon) handleIncomingConn(ctx context.Context, conn *quic.Conn) {
	certs := conn.ConnectionState().TLS.PeerCertificates
	if len(certs) == 0 {
		_ = conn.CloseWithError(1, "missing peer certificate")
		return
	}
	peerFP := crypto.CertFingerprintBase64(certs[0].Raw)
	peer, ok := d.store.GetByFingerprint(peerFP)
	if !ok || !peer.Trusted {
		_ = conn.CloseWithError(2, "untrusted peer")
		return
	}
	remoteAddr := conn.RemoteAddr().String()
	_ = d.store.UpdateLastSeen(peer.ID, []string{remoteAddr}, time.Now().UTC())

	sess := transport.NewQUICSession(conn, classifyAddr(conn.RemoteAddr()))
	defer sess.Close()
	d.receiveFromPeer(ctx, peer, sess, "")
}

func (d *Daemon) transferConfig(compress bool) config.Config {
	tcfg := config.Default()
	tcfg.SignalURL = d.cfg.SignalURL
	tcfg.OutputDir = d.cfg.OutputDir
	tcfg.EnableLAN = d.cfg.EnableLAN
	tcfg.LANDiscoveryPort = d.cfg.LANDiscoveryPort
	tcfg.EnableNATMap = d.cfg.EnableNATMap
	tcfg.EnableBirthdayPunch = d.cfg.EnableBirthdayPunch
	if d.cfg.BirthdaySockets > 0 {
		tcfg.BirthdaySockets = d.cfg.BirthdaySockets
	}
	tcfg.Compress = compress
	return tcfg
}

func (d *Daemon) receiveFromPeer(ctx context.Context, peer peers.Peer, sess transport.Session, expectedToken string) {
	tcfg := d.transferConfig(false)
	transferID := d.NextTransferID("rx")
	txCtx, txCancel := context.WithCancel(ctx)
	d.RegisterTransfer(transferID, txCancel)
	defer func() {
		d.UnregisterTransfer(transferID)
		txCancel()
	}()

	rep, stopRep := d.startProgressForwarder(transferID, "receive", peer.Name)
	defer stopRep()

	approve := func(actx context.Context, m protocol.Manifest, _ string, _ transport.PathType, _ int64) (string, bool, error) {
		if peer.AutoAccept || d.cfg.Policy == config.PolicyTrusted {
			return filepath.Join(d.cfg.OutputDir, sanitizeDirName(peer.Name)), true, nil
		}
		reqID := fmt.Sprintf("in-%d", time.Now().UnixNano())
		p := &pendingInbox{
			item: InboxItem{
				ID:         reqID,
				PeerID:     peer.ID,
				PeerName:   peer.Name,
				Name:       m.Name,
				TotalSize:  m.TotalSize,
				IsArchive:  m.IsArchive,
				EntryCount: m.EntryCount,
				ReceivedAt: time.Now().UTC(),
			},
			decisionCh: make(chan inboxDecision, 1),
		}
		d.mu.Lock()
		d.inbox[reqID] = p
		d.mu.Unlock()
		d.publishInboxUpdated()

		defer func() {
			d.mu.Lock()
			delete(d.inbox, reqID)
			d.mu.Unlock()
			d.publishInboxUpdated()
		}()

		select {
		case dec := <-p.decisionCh:
			dest := dec.destDir
			if dest == "" {
				dest = d.cfg.OutputDir
			}
			return dest, dec.accept, nil
		case <-actx.Done():
			return "", false, actx.Err()
		case <-d.stopCh:
			return "", false, context.Canceled
		}
	}

	_, _ = transfer.NewReceiver(tcfg, approve, rep).WithFileSink(d.FileSink()).Receive(txCtx, sess, expectedToken)
}

func (d *Daemon) notifyPeerStoreChanged() {
	select {
	case d.peerStoreChanged <- struct{}{}:
	default:
	}
}

func (d *Daemon) signalPeerLoop(ctx context.Context) {
	defer d.wg.Done()
	sig := signaling.NewHTTPSignaler(d.cfg.SignalURL)
	defer sig.Close()

	backoff := time.Second
	const maxBackoff = 30 * time.Second

	for {
		if ctx.Err() != nil {
			return
		}
		if len(d.store.List()) == 0 {
			d.signalConnected.Store(false)
			select {
			case <-ctx.Done():
				return
			case <-d.stopCh:
				return
			case <-d.peerStoreChanged:
				backoff = time.Second
				continue
			}
		}

		wsCtx, wsCancel := context.WithCancel(ctx)
		watchDone := make(chan struct{})
		go func() {
			defer close(watchDone)
			for {
				select {
				case <-wsCtx.Done():
					return
				case <-d.peerStoreChanged:
					if len(d.store.List()) == 0 {
						wsCancel()
						return
					}
				}
			}
		}()

		started := time.Now()
		d.signalConnected.Store(true)
		d.publishStatus()
		err := sig.WatchPeer(wsCtx, d.identity, d.cfg.DeviceName, d.listenAddrs(), func(req signaling.ConnectRequest) {
			d.handleConnectRequest(ctx, req)
		})
		d.signalConnected.Store(false)
		d.publishStatus()
		wsCancel()
		<-watchDone

		if ctx.Err() != nil {
			return
		}
		if len(d.store.List()) == 0 {
			backoff = time.Second
			continue
		}
		if errors.Is(err, signaling.ErrWebSocketUnsupported) {
			d.runSignalHTTPFallback(ctx, sig)
			backoff = time.Second
			continue
		}
		if time.Since(started) > 30*time.Second {
			backoff = time.Second
		}

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-d.stopCh:
			timer.Stop()
			return
		case <-timer.C:
		}
		if backoff < maxBackoff {
			backoff *= 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
		}
	}
}

func (d *Daemon) runSignalHTTPFallback(ctx context.Context, sig *signaling.HTTPSignaler) {
	register := func() {
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_ = sig.RegisterPresence(rctx, d.identity, d.cfg.DeviceName, d.listenAddrs())
		cancel()
	}
	poll := func() {
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		reqs, err := sig.PollConnectRequests(pctx, d.identity)
		cancel()
		if err != nil {
			return
		}
		for _, req := range reqs {
			d.handleConnectRequest(ctx, req)
		}
	}

	register()
	poll()
	regTicker := time.NewTicker(30 * time.Second)
	pollTicker := time.NewTicker(10 * time.Second)
	defer regTicker.Stop()
	defer pollTicker.Stop()

	for {
		if len(d.store.List()) == 0 {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-d.stopCh:
			return
		case <-d.peerStoreChanged:
			if len(d.store.List()) == 0 {
				return
			}
		case <-regTicker.C:
			register()
		case <-pollTicker.C:
			poll()
		}
	}
}

func (d *Daemon) handleConnectRequest(ctx context.Context, req signaling.ConnectRequest) {
	peer, ok := d.store.GetByFingerprint(req.FromPeerID)
	if !ok || !peer.Trusted || req.Offer == nil {
		return
	}
	d.wg.Add(1)
	go func(p peers.Peer, cr signaling.ConnectRequest) {
		defer d.wg.Done()
		var codeOrOffer string
		if cr.Code != "" && d.cfg.SignalURL != "" {
			codeOrOffer = cr.Code
		} else {
			encoded, err := signaling.EncodeOffer(cr.Offer)
			if err != nil {
				return
			}
			codeOrOffer = encoded
		}
		tcfg := d.transferConfig(false)
		conn := transport.NewPeerConnector(tcfg, d.mapper)
		sess, tok, err := conn.JoinSession(ctx, codeOrOffer, nil)
		if err != nil {
			return
		}
		defer sess.Close()
		d.receiveFromPeer(ctx, p, sess, tok)
	}(peer, req)
}

func (d *Daemon) refreshWANPeers(ctx context.Context, targetIDs []string) {
	if d.registry == nil {
		return
	}
	liveLAN := make(map[string]bool)
	if d.lan != nil {
		for _, p := range d.lan.Peers() {
			liveLAN[p.ID] = true
		}
	}
	var ids []string
	if len(targetIDs) > 0 {
		for _, id := range targetIDs {
			if id != "" && !liveLAN[id] {
				ids = append(ids, id)
			}
		}
	} else {
		for _, sp := range d.store.List() {
			if !liveLAN[sp.ID] {
				ids = append(ids, sp.ID)
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	_, _ = d.registry.Lookup(lookupCtx, ids)
}

func (d *Daemon) mergedPeers() []PeerView {
	byID := make(map[string]PeerView)
	for _, p := range d.store.List() {
		byID[p.ID] = PeerView{
			ID:          p.ID,
			Name:        p.Name,
			Fingerprint: p.Fingerprint,
			PublicKey:   p.PublicKey,
			Addrs:       append([]string{}, p.LastAddrs...),
			Source:      "saved",
			Trusted:     p.Trusted,
			AutoAccept:  p.AutoAccept,
			Online:      false,
			LastSeen:    p.LastSeen,
		}
	}
	mergeLive := func(list []discovery.PeerInfo) {
		for _, live := range list {
			if existing, ok := byID[live.ID]; ok {
				existing.Online = true
				existing.Source = live.Source
				existing.LastSeen = live.LastSeen
				if live.Name != "" && live.Name != existing.Name {
					existing.Name = live.Name
					_ = d.store.UpdateName(live.ID, live.Name)
				}
				existing.Addrs = mergeStrings(live.Addrs, existing.Addrs)
				byID[live.ID] = existing
			} else {
				byID[live.ID] = PeerView{
					ID:          live.ID,
					Name:        live.Name,
					Fingerprint: live.Fingerprint,
					PublicKey:   live.PublicKey,
					Addrs:       live.Addrs,
					Source:      live.Source,
					Trusted:     false,
					AutoAccept:  false,
					Online:      true,
					LastSeen:    live.LastSeen,
				}
			}
		}
	}
	if d.registry != nil {
		mergeLive(d.registry.Peers())
	} else if d.lan != nil {
		mergeLive(d.lan.Peers())
	}

	out := make([]PeerView, 0, len(byID))
	for _, v := range byID {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		if out[i].Trusted != out[j].Trusted {
			return out[i].Trusted
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func (d *Daemon) connectPeer(ctx context.Context, peer peers.Peer, compress bool) (transport.Session, string, func(), error) {
	onLAN := false
	if d.lan != nil {
		for _, lp := range d.lan.Peers() {
			if lp.ID == peer.ID {
				onLAN = true
				break
			}
		}
	}
	if !onLAN {
		d.refreshWANPeers(ctx, []string{peer.ID})
	}

	var addrs []string
	for _, pv := range d.mergedPeers() {
		if pv.ID == peer.ID {
			addrs = mergeStrings(pv.Addrs, peer.LastAddrs)
			break
		}
	}
	if len(addrs) == 0 {
		addrs = peer.LastAddrs
	}

	peerFP, err := crypto.DecodeFingerprint(peer.Fingerprint)
	if err != nil {
		return nil, "", nil, fmt.Errorf("invalid peer fingerprint: %w", err)
	}
	cliTLS, err := d.identity.ClientTLSConfig(peerFP)
	if err != nil {
		return nil, "", nil, err
	}

	if len(addrs) > 0 {
		dialCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		sess, derr := d.dialDirectRace(dialCtx, addrs, cliTLS)
		cancel()
		if derr == nil && sess != nil {
			return sess, "", func() { _ = sess.Close() }, nil
		}
	}

	if d.cfg.SignalURL != "" {
		tcfg := d.transferConfig(compress)
		conn := transport.NewPeerConnector(tcfg, d.mapper)
		host, herr := conn.HostSession(ctx)
		if herr != nil {
			return nil, "", nil, fmt.Errorf("prepare ICE session: %w", herr)
		}

		sig := signaling.NewHTTPSignaler(d.cfg.SignalURL)
		serr := sig.SendConnectRequest(ctx, peer.ID, signaling.ConnectRequest{
			FromPeerID: d.identity.PeerID(),
			Code:       host.Code,
			Offer:      host.Offer,
		})
		_ = sig.Close()
		if serr != nil {
			_ = host.Close()
			return nil, "", nil, fmt.Errorf("signal connect request: %w", serr)
		}
		waitCtx, waitCancel := context.WithTimeout(ctx, 12*time.Second)
		sess, token, werr := host.Wait(waitCtx)
		waitCancel()
		if werr != nil {
			_ = host.Close()
			if errors.Is(werr, context.DeadlineExceeded) && ctx.Err() == nil {
				return nil, "", nil, fmt.Errorf("timed out connecting to %s (offline or has not trusted this device yet)", peer.Name)
			}
			return nil, "", nil, fmt.Errorf("wait for peer connection: %w", werr)
		}
		cleanup := func() {
			_ = sess.Close()
			_ = host.Close()
		}
		return sess, token, cleanup, nil
	}

	return nil, "", nil, fmt.Errorf("could not reach peer %q directly and no signaling server is configured", peer.Name)
}

func (d *Daemon) resolveSavedPeer(idOrName string) (peers.Peer, bool) {
	if p, ok := d.store.Get(idOrName); ok {
		return p, true
	}
	q := strings.TrimSpace(idOrName)
	if q == "" {
		return peers.Peer{}, false
	}
	for _, pv := range d.mergedPeers() {
		if pv.ID == q || pv.Fingerprint == q || strings.EqualFold(pv.Name, q) {
			if p, ok := d.store.Get(pv.ID); ok {
				if pv.Name != "" && pv.Name != p.Name {
					p.Name = pv.Name
					_ = d.store.UpdateName(p.ID, pv.Name)
				}
				return p, true
			}
		}
	}
	return peers.Peer{}, false
}

func (d *Daemon) SendToPeer(ctx context.Context, req SendRequest) (*SendResponse, error) {
	if len(req.Paths) == 0 {
		return nil, errors.New("no files specified")
	}
	peer, ok := d.resolveSavedPeer(req.To)
	if !ok {
		return nil, fmt.Errorf("peer %q not found in saved peers (trust or add it first)", req.To)
	}

	transferID := d.NextTransferID("tx")
	txCtx, txCancel := context.WithCancel(ctx)
	d.RegisterTransfer(transferID, txCancel)
	defer func() {
		d.UnregisterTransfer(transferID)
		txCancel()
	}()

	rep, stopRep := d.startProgressForwarder(transferID, "send", peer.Name)
	defer stopRep()

	rep.Report(transfer.Progress{State: transfer.StatePreparing})
	sess, token, cleanup, err := d.connectPeer(txCtx, peer, req.Compress)
	if err != nil {
		rep.Report(transfer.Progress{State: transfer.StateError, Error: err})
		return nil, err
	}
	defer cleanup()

	tcfg := d.transferConfig(req.Compress)
	res, err := transfer.NewSender(tcfg, rep).Send(txCtx, sess, token, req.Paths)
	if err != nil {
		var appErr *quic.ApplicationError
		if errors.As(err, &appErr) && appErr.ErrorCode == 2 {
			err = fmt.Errorf("%s has not trusted this device yet", peer.Name)
			rep.Report(transfer.Progress{State: transfer.StateError, Error: err})
			return nil, err
		}
		return nil, err
	}
	return &SendResponse{
		TransferID: transferID,
		PeerName:   peer.Name,
		PathType:   res.PathType.String(),
		BytesSent:  res.BytesTransferred,
		SHA256:     res.SHA256,
		DurationMs: res.Duration.Milliseconds(),
	}, nil
}

func (d *Daemon) SendSourcesToPeer(ctx context.Context, to string, sources []transfer.FileSource, compress bool) (*SendResponse, error) {
	if len(sources) == 0 {
		return nil, errors.New("no sources specified")
	}
	peer, ok := d.resolveSavedPeer(to)
	if !ok {
		return nil, fmt.Errorf("peer %q not found in saved peers (trust or add it first)", to)
	}

	transferID := d.NextTransferID("tx")
	txCtx, txCancel := context.WithCancel(ctx)
	d.RegisterTransfer(transferID, txCancel)
	defer func() {
		d.UnregisterTransfer(transferID)
		txCancel()
	}()

	rep, stopRep := d.startProgressForwarder(transferID, "send", peer.Name)
	defer stopRep()

	rep.Report(transfer.Progress{State: transfer.StatePreparing})
	sess, token, cleanup, err := d.connectPeer(txCtx, peer, compress)
	if err != nil {
		rep.Report(transfer.Progress{State: transfer.StateError, Error: err})
		return nil, err
	}
	defer cleanup()

	tcfg := d.transferConfig(compress)
	res, err := transfer.NewSender(tcfg, rep).SendSources(txCtx, sess, token, sources)
	if err != nil {
		var appErr *quic.ApplicationError
		if errors.As(err, &appErr) && appErr.ErrorCode == 2 {
			err = fmt.Errorf("%s has not trusted this device yet", peer.Name)
			rep.Report(transfer.Progress{State: transfer.StateError, Error: err})
			return nil, err
		}
		return nil, err
	}
	return &SendResponse{
		TransferID: transferID,
		PeerName:   peer.Name,
		PathType:   res.PathType.String(),
		BytesSent:  res.BytesTransferred,
		SHA256:     res.SHA256,
		DurationMs: res.Duration.Milliseconds(),
	}, nil
}

func (d *Daemon) dialDirectRace(ctx context.Context, addrs []string, tlsConf *tls.Config) (transport.Session, error) {
	raceCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	type res struct {
		sess transport.Session
		err  error
	}
	ch := make(chan res, len(addrs))
	for _, addr := range addrs {
		addr := addr
		go func() {
			conn, err := quic.DialAddr(raceCtx, addr, tlsConf, &quic.Config{
				MaxIdleTimeout:             config.DefaultIdleTimeout,
				KeepAlivePeriod:            10 * time.Second,
				InitialStreamReceiveWindow: 2 << 20,
				MaxStreamReceiveWindow:     16 << 20,
				MaxConnectionReceiveWindow: 32 << 20,
			})
			if err != nil {
				ch <- res{err: err}
				return
			}
			ch <- res{sess: transport.NewQUICSession(conn, classifyAddr(conn.RemoteAddr()))}
		}()
	}

	var lastErr error
	for range addrs {
		select {
		case <-ctx.Done():
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, ctx.Err()
		case r := <-ch:
			if r.err == nil && r.sess != nil {
				cancel()
				return r.sess, nil
			}
			lastErr = r.err
		}
	}
	return nil, lastErr
}

func (d *Daemon) ipcHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, d.Status())
	})

	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.WriteHeader(http.StatusOK)

		ch, unsub := d.Subscribe()
		defer unsub()

		initEv := Event{
			Type:      EventDaemonStatus,
			Timestamp: time.Now().UTC(),
			Data:      d.Status(),
		}
		if raw, err := json.Marshal(initEv); err == nil {
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", initEv.Type, raw)
			flusher.Flush()
		}

		keepalive := time.NewTicker(15 * time.Second)
		defer keepalive.Stop()

		for {
			select {
			case <-r.Context().Done():
				return
			case <-d.stopCh:
				return
			case <-keepalive.C:
				_, _ = fmt.Fprint(w, ": ping\n\n")
				flusher.Flush()
			case ev, ok := <-ch:
				if !ok {
					return
				}
				raw, err := json.Marshal(ev)
				if err != nil {
					continue
				}
				_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, raw)
				flusher.Flush()
			}
		}
	})

	mux.HandleFunc("/peers", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, map[string]any{"peers": d.RefreshPeers(r.Context())})
	})

	mux.HandleFunc("/peers/trust", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req TrustRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		p, err := d.TrustPeer(req)
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "peer not found" {
				status = http.StatusNotFound
			}
			http.Error(w, err.Error(), status)
			return
		}
		writeJSON(w, p)
	})

	mux.HandleFunc("/peers/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/peers/")
		if err := d.RemovePeer(id); err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("/send", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req SendRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		resp, err := d.SendToPeer(r.Context(), req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, resp)
	})

	mux.HandleFunc("/transfers/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/transfers/"), "/")
		if len(parts) != 2 || parts[1] != "cancel" {
			http.Error(w, "invalid path", http.StatusBadRequest)
			return
		}
		if err := d.CancelTransfer(parts[0]); err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("/inbox", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, map[string]any{"items": d.Inbox()})
	})

	mux.HandleFunc("/inbox/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/inbox/"), "/")
		if len(parts) != 2 {
			http.Error(w, "invalid path", http.StatusBadRequest)
			return
		}
		id, action := parts[0], parts[1]
		if action != "accept" && action != "reject" {
			http.Error(w, "invalid action", http.StatusBadRequest)
			return
		}
		var body struct {
			DestDir string `json:"dest_dir"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)

		if err := d.RespondInbox(id, action == "accept", body.DestDir); err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("/config/reload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var cfg config.DaemonConfig
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := d.ReloadConfig(cfg); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("/stop", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		go func() {
			time.Sleep(50 * time.Millisecond)
			_ = d.Close()
		}()
	})

	return mux
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func classifyAddr(addr net.Addr) transport.PathType {
	if addr == nil {
		return transport.PathDirectLAN
	}
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return transport.PathDirectLAN
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return transport.PathDirectLAN
	}
	if signaling.IsOverlayIP(ip) {
		return transport.PathDirectOverlay
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return transport.PathDirectLAN
	}
	return transport.PathDirectUPnP
}

func sanitizeDirName(name string) string {
	s := strings.TrimSpace(name)
	if s == "" {
		return "peer"
	}
	repl := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "..", "_")
	return repl.Replace(s)
}

func mergeStrings(primary, secondary []string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, list := range [][]string{primary, secondary} {
		for _, s := range list {
			s = strings.TrimSpace(s)
			if s == "" || seen[s] {
				continue
			}
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
