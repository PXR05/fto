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

	mu               sync.Mutex
	inbox            map[string]*pendingInbox
	peerStoreChanged chan struct{}
	startedAt        time.Time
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
		inbox:            make(map[string]*pendingInbox),
		peerStoreChanged: make(chan struct{}, 1),
		stopCh:           make(chan struct{}),
	}, nil
}

func (d *Daemon) Start(parentCtx context.Context) error {
	ctx, cancel := context.WithCancel(parentCtx)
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

	var providers []discovery.Provider
	if d.cfg.EnableLAN {
		d.lan = discovery.NewLANDiscovery(discovery.LANDiscoveryOptions{
			Port:         d.cfg.LANDiscoveryPort,
			Identity:     d.identity,
			DeviceName:   d.cfg.DeviceName,
			QUICPort:     quicPort,
			Discoverable: d.cfg.Discoverable,
			OnPeerSeen: func(info discovery.PeerInfo) {
				if _, ok := d.store.GetByFingerprint(info.Fingerprint); ok {
					_ = d.store.UpdateLastSeen(info.Fingerprint, info.Addrs, info.LastSeen)
				}
			},
		})
		if err := d.lan.Start(ctx); err != nil {
			d.lan = nil
		} else {
			providers = append(providers, d.lan)
		}
	}
	if d.lan != nil {
		direct := discovery.NewDirectProvider(discovery.DirectProviderOptions{
			Store: d.store,
			LAN:   d.lan,
		})
		_ = direct.Start(ctx)
		providers = append(providers, direct)
	}
	if d.cfg.SignalURL != "" {
		sigProv := discovery.NewSignalProvider(discovery.SignalProviderOptions{
			SignalURL: d.cfg.SignalURL,
			OnPeerOnline: func(info discovery.PeerInfo) {
				if _, ok := d.store.GetByFingerprint(info.Fingerprint); ok {
					_ = d.store.UpdateLastSeen(info.Fingerprint, info.Addrs, info.LastSeen)
				}
			},
		})
		_ = sigProv.Start(ctx)
		providers = append(providers, sigProv)
	}
	d.registry = discovery.NewRegistry(providers...)

	ipcLn, ipcInfo, err := startIPCServer(d.configDir, d.ipcHandler())
	if err != nil {
		_ = d.Close()
		return fmt.Errorf("start ipc server: %w", err)
	}
	d.ipcLn = ipcLn
	d.ipcInfo = ipcInfo

	d.wg.Add(1)
	go d.acceptLoop(ctx)

	if d.cfg.SignalURL != "" {
		d.wg.Add(1)
		go d.signalPeerLoop(ctx)
	}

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

func (d *Daemon) Close() error {
	d.stopOnce.Do(func() {
		close(d.stopCh)
		if d.cancel != nil {
			d.cancel()
		}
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
	for _, ip := range signaling.LocalIPs() {
		out = append(out, net.JoinHostPort(ip.String(), strconv.Itoa(port)))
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

func (d *Daemon) receiveFromPeer(ctx context.Context, peer peers.Peer, sess transport.Session, expectedToken string) {
	tcfg := config.Default()
	tcfg.SignalURL = d.cfg.SignalURL
	tcfg.OutputDir = d.cfg.OutputDir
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

		defer func() {
			d.mu.Lock()
			delete(d.inbox, reqID)
			d.mu.Unlock()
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

	_, _ = transfer.NewReceiver(tcfg, approve, nil).Receive(ctx, sess, expectedToken)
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
		err := sig.WatchPeer(wsCtx, d.identity, d.cfg.DeviceName, d.listenAddrs(), func(req signaling.ConnectRequest) {
			d.handleConnectRequest(ctx, req)
		})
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
		tcfg := config.Default()
		tcfg.SignalURL = d.cfg.SignalURL
		tcfg.OutputDir = d.cfg.OutputDir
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
				if live.Name != "" {
					existing.Name = live.Name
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

func (d *Daemon) SendToPeer(ctx context.Context, req SendRequest) (*SendResponse, error) {
	if len(req.Paths) == 0 {
		return nil, errors.New("no files specified")
	}
	peer, ok := d.store.Get(req.To)
	if !ok {
		return nil, fmt.Errorf("peer %q not found in saved peers (trust or add it first)", req.To)
	}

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
		return nil, fmt.Errorf("invalid peer fingerprint: %w", err)
	}
	cliTLS, err := d.identity.ClientTLSConfig(peerFP)
	if err != nil {
		return nil, err
	}

	var sess transport.Session
	var token string

	if len(addrs) > 0 {
		dialCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		sess, err = d.dialDirectRace(dialCtx, addrs, cliTLS)
		cancel()
		if err != nil {
			sess = nil
		}
	}

	if sess == nil && d.cfg.SignalURL != "" {
		tcfg := config.Default()
		tcfg.SignalURL = d.cfg.SignalURL
		tcfg.Compress = req.Compress
		conn := transport.NewPeerConnector(tcfg, d.mapper)
		host, herr := conn.HostSession(ctx)
		if herr != nil {
			return nil, fmt.Errorf("prepare ICE session: %w", herr)
		}
		defer host.Close()

		sig := signaling.NewHTTPSignaler(d.cfg.SignalURL)
		defer sig.Close()
		if serr := sig.SendConnectRequest(ctx, peer.ID, signaling.ConnectRequest{
			FromPeerID: d.identity.PeerID(),
			Code:       host.Code,
			Offer:      host.Offer,
		}); serr != nil {
			return nil, fmt.Errorf("signal connect request: %w", serr)
		}
		sess, token, err = host.Wait(ctx)
		if err != nil {
			return nil, fmt.Errorf("wait for peer connection: %w", err)
		}
	}

	if sess == nil {
		return nil, fmt.Errorf("could not reach peer %q directly and no signaling server is configured", peer.Name)
	}
	defer sess.Close()

	tcfg := config.Default()
	tcfg.SignalURL = d.cfg.SignalURL
	tcfg.Compress = req.Compress
	res, err := transfer.NewSender(tcfg, nil).Send(ctx, sess, token, req.Paths)
	if err != nil {
		return nil, err
	}
	return &SendResponse{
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
		online := 0
		for _, p := range d.mergedPeers() {
			if p.Online {
				online++
			}
		}
		d.mu.Lock()
		inboxCount := len(d.inbox)
		d.mu.Unlock()
		writeJSON(w, StatusResponse{
			Running:     true,
			PeerID:      d.identity.PeerID(),
			ShortID:     d.identity.ShortID(),
			DeviceName:  d.cfg.DeviceName,
			ListenAddr:  d.ListenAddr(),
			LANEnabled:  d.cfg.EnableLAN && d.lan != nil,
			SignalURL:   d.cfg.SignalURL,
			OnlinePeers: online,
			InboxCount:  inboxCount,
			StartedAt:   d.startedAt,
		})
	})

	mux.HandleFunc("/peers", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		d.refreshWANPeers(r.Context(), nil)
		writeJSON(w, map[string]any{"peers": d.mergedPeers()})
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
		var p peers.Peer
		if req.Ticket != "" {
			t, err := peers.DecodePairTicket(req.Ticket)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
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
				http.Error(w, "peer not found", http.StatusNotFound)
				return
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
			http.Error(w, "provide id_or_name or ticket", http.StatusBadRequest)
			return
		}
		if err := d.store.Upsert(p); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		d.notifyPeerStoreChanged()
		writeJSON(w, p)
	})

	mux.HandleFunc("/peers/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/peers/")
		if err := d.store.Remove(id); err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		d.notifyPeerStoreChanged()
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

	mux.HandleFunc("/inbox", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		d.mu.Lock()
		items := make([]InboxItem, 0, len(d.inbox))
		for _, p := range d.inbox {
			items = append(items, p.item)
		}
		d.mu.Unlock()
		writeJSON(w, map[string]any{"items": items})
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

		d.mu.Lock()
		p, ok := d.inbox[id]
		d.mu.Unlock()
		if !ok {
			http.Error(w, "inbox item not found", http.StatusNotFound)
			return
		}
		select {
		case p.decisionCh <- inboxDecision{accept: action == "accept", destDir: body.DestDir}:
		default:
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
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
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
