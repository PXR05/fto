package transport

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/stun/v4"
	"github.com/quic-go/quic-go"

	"fto/internal/config"
	"fto/internal/crypto"
	"fto/internal/nat"
	"fto/internal/signaling"
)

type PeerConnector struct {
	cfg    config.Config
	mapper nat.PortMapper
}

func NewPeerConnector(cfg config.Config, mapper nat.PortMapper) *PeerConnector {
	cfg = cfg.WithDefaults()
	if mapper == nil && cfg.EnableNATMap {
		mapper = nat.DefaultMapper()
	}
	return &PeerConnector{cfg: cfg, mapper: mapper}
}

type PendingHost struct {
	Code             string
	Offer            *signaling.Offer
	EncodedOffer     string
	HasUPnP          bool
	SignalActive     bool
	SignalWarning    string
	CandidateSummary string

	cfg       config.Config
	identity  *crypto.Identity
	udpConn   net.PacketConn
	quicTr    *quic.Transport
	listener  *quic.Listener
	iceAgent  *ice.Agent
	lanResp   *signaling.LANResponder
	signaler  signaling.Signaler
	mapper    nat.PortMapper
	natLease  *nat.Lease
	answerCh  chan *signaling.Answer
	closeOnce sync.Once
}

func (h *PendingHost) SubmitAnswer(encodedAnswer string) error {
	ans, err := signaling.DecodeAnswer(encodedAnswer)
	if err != nil {
		return err
	}
	select {
	case h.answerCh <- ans:
		return nil
	default:
		return errors.New("answer already submitted")
	}
}

func (h *PendingHost) Wait(ctx context.Context) (Session, string, error) {
	waitCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	if sig := h.signaler; sig != nil {
		go func() {
			ans, err := sig.WaitAnswer(waitCtx, h.Code)
			if err == nil && ans != nil {
				select {
				case h.answerCh <- ans:
				default:
				}
			}
		}()
	}

	type outcome struct {
		sess Session
		err  error
	}
	resCh := make(chan outcome, 2)

	if ln := h.listener; ln != nil {
		go func() {
			winnerCh := make(chan *quic.Conn, 1)
			acceptErrCh := make(chan error, 1)

			go func() {
				for {
					conn, err := ln.Accept(waitCtx)
					if err != nil {
						select {
						case acceptErrCh <- err:
						default:
						}
						return
					}
					go func(c *quic.Conn) {
						uni, uerr := c.AcceptUniStream(waitCtx)
						if uerr != nil {
							_ = c.CloseWithError(0, "no winner signal")
							return
						}
						var b [1]byte
						if _, rerr := io.ReadFull(uni, b[:]); rerr != nil || b[0] != 1 {
							_ = c.CloseWithError(0, "invalid winner signal")
							return
						}
						select {
						case winnerCh <- c:
						default:
							_ = c.CloseWithError(0, "duplicate winner")
						}
					}(conn)
				}
			}()

			select {
			case <-waitCtx.Done():
				return
			case err := <-acceptErrCh:
				if waitCtx.Err() == nil {
					resCh <- outcome{err: err}
				}
			case win := <-winnerCh:
				pt := classifyDirectAddr(win.RemoteAddr())
				if h.natLease != nil && pt != PathDirectLAN {
					pt = PathDirectUPnP
				}
				sess := NewQUICSession(win, pt, h.closeAuxiliary, h.listener.Close, h.quicTr.Close, h.udpConn.Close, h.closeICE)
				resCh <- outcome{sess: sess}
			}
		}()
	}

	if h.iceAgent != nil {
		go func() {
			var ans *signaling.Answer
			select {
			case <-waitCtx.Done():
				return
			case ans = <-h.answerCh:
			}
			sess, err := h.acceptOverICE(waitCtx, ans)
			resCh <- outcome{sess: sess, err: err}
		}()
	}

	var firstErr error
	for {
		select {
		case <-ctx.Done():
			_ = h.Close()
			return nil, "", ctx.Err()
		case out := <-resCh:
			if out.err == nil && out.sess != nil {
				cancel()
				return out.sess, h.Offer.Token, nil
			}
			if firstErr == nil && out.err != nil {
				firstErr = out.err
			}
			if h.listener == nil {
				_ = h.Close()
				return nil, "", firstErr
			}
		}
	}
}

func (h *PendingHost) acceptOverICE(ctx context.Context, ans *signaling.Answer) (Session, error) {
	peerFP, err := crypto.DecodeFingerprint(ans.Fingerprint)
	if err != nil {
		return nil, fmt.Errorf("invalid peer fingerprint: %w", err)
	}
	for _, raw := range ans.Candidates {
		cand, err := ice.UnmarshalCandidate(raw)
		if err != nil {
			continue
		}
		_ = h.iceAgent.AddRemoteCandidate(cand)
	}

	peerSRFLX, hasPeerSRFLX := extractSRFLXAddr(ans.Candidates)
	_, hasHostSRFLX := extractSRFLXAddr(h.Offer.Candidates)
	canPunch := h.cfg.EnableBirthdayPunch && hasPeerSRFLX && hasHostSRFLX

	iceCtx := ctx
	var iceCancel context.CancelFunc
	if canPunch && h.cfg.ICETimeout > 0 {
		iceCtx, iceCancel = context.WithTimeout(ctx, h.cfg.ICETimeout)
	}
	iceConn, err := h.iceAgent.Accept(iceCtx, ans.Ufrag, ans.Pwd)
	if iceCancel != nil {
		iceCancel()
	}
	if err != nil {
		if canPunch && ctx.Err() == nil {
			_ = h.closeICE()
			return h.acceptOverBirthday(ctx, peerFP, peerSRFLX)
		}
		return nil, fmt.Errorf("ice accept: %w", err)
	}
	pt := selectedICEPathType(h.iceAgent)
	pc := NewICEPacketConn(iceConn)
	tr := &quic.Transport{Conn: pc}
	ln, err := tr.Listen(h.identity.ServerTLSConfig(peerFP), defaultQUICConfig(true, h.cfg.IdleTimeout))
	if err != nil {
		_ = tr.Close()
		_ = pc.Close()
		return nil, fmt.Errorf("quic listen over ice: %w", err)
	}
	conn, err := ln.Accept(ctx)
	if err != nil {
		_ = ln.Close()
		_ = tr.Close()
		_ = pc.Close()
		return nil, fmt.Errorf("quic accept over ice: %w", err)
	}
	return NewQUICSession(conn, pt, h.closeAuxiliary, h.closeDirect, ln.Close, tr.Close, pc.Close, h.closeICE), nil
}

func (h *PendingHost) acceptOverBirthday(ctx context.Context, peerFP []byte, peerSRFLX *net.UDPAddr) (Session, error) {
	opts := defaultBirthdayOpts(h.cfg.BirthdayTimeout)
	if h.cfg.BirthdaySockets > 0 {
		opts.hostSockets = h.cfg.BirthdaySockets
	}
	udpConn, _, err := birthdayPunch(ctx, true, h.Offer.Token, peerSRFLX, opts)
	if err != nil {
		return nil, fmt.Errorf("birthday accept: %w", err)
	}
	pc := newFilteredPacketConn(udpConn)
	tr := &quic.Transport{Conn: pc}
	ln, err := tr.Listen(h.identity.ServerTLSConfig(peerFP), defaultQUICConfig(true, h.cfg.IdleTimeout))
	if err != nil {
		_ = tr.Close()
		_ = pc.Close()
		return nil, fmt.Errorf("quic listen over punch: %w", err)
	}
	conn, err := ln.Accept(ctx)
	if err != nil {
		_ = ln.Close()
		_ = tr.Close()
		_ = pc.Close()
		return nil, fmt.Errorf("quic accept over punch: %w", err)
	}
	return NewQUICSession(conn, PathBirthdayP2P, h.closeAuxiliary, h.closeDirect, ln.Close, tr.Close, pc.Close), nil
}

func (h *PendingHost) closeAuxiliary() error {
	if h.lanResp != nil {
		_ = h.lanResp.Close()
		h.lanResp = nil
	}
	if h.signaler != nil {
		_ = h.signaler.Close()
		h.signaler = nil
	}
	if h.natLease != nil && h.mapper != nil {
		unmapCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = h.mapper.Unmap(unmapCtx, h.natLease)
		cancel()
		h.natLease = nil
	}
	return nil
}

func (h *PendingHost) closeDirect() error {
	if h.listener != nil {
		_ = h.listener.Close()
		h.listener = nil
	}
	if h.quicTr != nil {
		_ = h.quicTr.Close()
		h.quicTr = nil
	}
	if h.udpConn != nil {
		_ = h.udpConn.Close()
		h.udpConn = nil
	}
	return nil
}

func (h *PendingHost) closeICE() error {
	if h.iceAgent != nil {
		_ = h.iceAgent.Close()
		h.iceAgent = nil
	}
	return nil
}

func (h *PendingHost) Close() error {
	h.closeOnce.Do(func() {
		_ = h.closeAuxiliary()
		_ = h.closeDirect()
		_ = h.closeICE()
	})
	return nil
}

func (p *PeerConnector) HostSession(ctx context.Context) (*PendingHost, error) {
	id, err := crypto.NewIdentity()
	if err != nil {
		return nil, err
	}
	token, err := crypto.GenerateToken()
	if err != nil {
		return nil, err
	}
	code := signaling.GenerateCode()

	h := &PendingHost{
		Code:     code,
		cfg:      p.cfg,
		identity: id,
		mapper:   p.mapper,
		answerCh: make(chan *signaling.Answer, 1),
	}

	var directAddrs []string
	if !p.cfg.ForceICE {
		bindAddr := ":0"
		if p.cfg.LoopbackOnly {
			bindAddr = "127.0.0.1:0"
		}
		udpConn, err := net.ListenPacket("udp", bindAddr)
		if err != nil {
			return nil, fmt.Errorf("listen udp: %w", err)
		}
		h.udpConn = udpConn
		h.quicTr = &quic.Transport{Conn: udpConn}
		ln, err := h.quicTr.Listen(id.ServerTLSConfig(nil), defaultQUICConfig(false, p.cfg.IdleTimeout))
		if err != nil {
			_ = h.Close()
			return nil, fmt.Errorf("listen quic: %w", err)
		}
		h.listener = ln

		port := udpConn.LocalAddr().(*net.UDPAddr).Port
		for _, entry := range signaling.DirectIPs() {
			directAddrs = append(directAddrs, net.JoinHostPort(entry.IP.String(), strconv.Itoa(port)))
		}
		if p.cfg.IncludeLoopback {
			directAddrs = append(directAddrs, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		}

		var natLease *nat.Lease
		var wg sync.WaitGroup
		if p.cfg.EnableNATMap && p.mapper != nil {
			wg.Go(func() {
				mapCtx, cancel := context.WithTimeout(ctx, p.cfg.NATMapTimeout)
				defer cancel()
				lease, err := p.mapper.Map(mapCtx, "udp", uint16(port), 10*time.Minute)
				if err == nil && lease != nil {
					natLease = lease
				}
			})
		}

		agent, ufrag, pwd, cands, err := p.gatherICECandidates(ctx)
		wg.Wait()

		if natLease != nil {
			h.natLease = natLease
			h.HasUPnP = true
			directAddrs = append([]string{natLease.ExternalAddr()}, directAddrs...)
		}
		if err == nil {
			h.iceAgent = agent
		}

		h.Offer = &signaling.Offer{
			Version:     signaling.TicketVersion,
			Token:       token,
			Fingerprint: id.FingerprintBase64(),
			Direct:      directAddrs,
			Ufrag:       ufrag,
			Pwd:         pwd,
			Candidates:  cands,
		}
	} else {
		agent, ufrag, pwd, cands, err := p.gatherICECandidates(ctx)
		if err != nil {
			_ = h.Close()
			return nil, fmt.Errorf("ice gather: %w", err)
		}
		h.iceAgent = agent
		h.Offer = &signaling.Offer{
			Version:     signaling.TicketVersion,
			Token:       token,
			Fingerprint: id.FingerprintBase64(),
			Ufrag:       ufrag,
			Pwd:         pwd,
			Candidates:  cands,
		}
	}

	encoded, err := signaling.EncodeOffer(h.Offer)
	if err != nil {
		_ = h.Close()
		return nil, err
	}
	h.EncodedOffer = encoded
	h.CandidateSummary = fmt.Sprintf("%d direct, %d ICE", len(h.Offer.Direct), len(h.Offer.Candidates))

	if p.cfg.EnableLAN {
		if lr, err := signaling.StartLANResponder(ctx, p.cfg.LANDiscoveryPort, code, h.Offer); err == nil {
			h.lanResp = lr
		}
	}

	if p.cfg.SignalURL != "" {
		sig := signaling.NewHTTPSignaler(p.cfg.SignalURL)
		pubCtx, cancelPub := context.WithTimeout(ctx, 5*time.Second)
		err := sig.PublishOffer(pubCtx, code, h.Offer)
		cancelPub()
		if err != nil {
			_ = sig.Close()
			if !p.cfg.EnableLAN && len(h.Offer.Direct) == 0 && h.Offer.Ufrag == "" {
				_ = h.Close()
				return nil, fmt.Errorf("publish offer to signaling server: %w", err)
			}
			h.SignalWarning = err.Error()
		} else {
			h.signaler = sig
			h.SignalActive = true
		}
	}

	return h, nil
}

func (p *PeerConnector) JoinSession(ctx context.Context, codeOrOffer string, onAnswerReady func(encodedAnswer string)) (Session, string, error) {
	var offer *signaling.Offer
	var sig signaling.Signaler
	var code string
	var err error

	if signaling.IsOfferTicket(codeOrOffer) {
		offer, err = signaling.DecodeOffer(codeOrOffer)
		if err != nil {
			return nil, "", err
		}
	} else {
		code = signaling.NormalizeCode(codeOrOffer)
		if p.cfg.SignalURL != "" {
			sig = signaling.NewHTTPSignaler(p.cfg.SignalURL)
			defer sig.Close()
			fetchCtx, cancelFetch := context.WithTimeout(ctx, 5*time.Second)
			offer, err = sig.FetchOffer(fetchCtx, code)
			cancelFetch()
			if err != nil {
				if p.cfg.EnableLAN {
					discCtx, cancel := context.WithTimeout(ctx, p.cfg.DirectDialTimeout)
					offer, err = signaling.DiscoverLAN(discCtx, code, p.cfg.LANDiscoveryPort)
					cancel()
					if err != nil {
						return nil, "", fmt.Errorf("fetch offer and LAN discovery failed: %w", err)
					}
					sig = nil
				} else {
					return nil, "", fmt.Errorf("fetch offer: %w", err)
				}
			}
		} else if p.cfg.EnableLAN {
			discCtx, cancel := context.WithTimeout(ctx, p.cfg.DirectDialTimeout)
			offer, err = signaling.DiscoverLAN(discCtx, code, p.cfg.LANDiscoveryPort)
			cancel()
			if err != nil {
				return nil, "", fmt.Errorf("LAN discovery failed (for internet transfers, paste the sender's fto:... offer ticket): %w", err)
			}
		} else {
			return nil, "", errors.New("please paste a full fto:... offer ticket")
		}
	}

	peerFP, err := crypto.DecodeFingerprint(offer.Fingerprint)
	if err != nil {
		return nil, "", fmt.Errorf("invalid offer fingerprint: %w", err)
	}
	id, err := crypto.NewIdentity()
	if err != nil {
		return nil, "", err
	}
	cliTLS, err := id.ClientTLSConfig(peerFP)
	if err != nil {
		return nil, "", err
	}

	if !p.cfg.ForceICE && len(offer.Direct) > 0 {
		dialCtx, cancel := context.WithTimeout(ctx, p.cfg.DirectDialTimeout)
		sess, err := p.dialDirectRace(dialCtx, offer.Direct, cliTLS)
		cancel()
		if err == nil && sess != nil {
			return sess, offer.Token, nil
		}
	}

	if offer.Ufrag == "" || offer.Pwd == "" {
		return nil, "", errors.New("could not connect directly and offer contains no ICE candidates")
	}

	agent, ufrag, pwd, cands, err := p.gatherICECandidates(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("ice gather: %w", err)
	}

	ans := &signaling.Answer{
		Version:     signaling.TicketVersion,
		Fingerprint: id.FingerprintBase64(),
		Ufrag:       ufrag,
		Pwd:         pwd,
		Candidates:  cands,
	}
	encodedAns, err := signaling.EncodeAnswer(ans)
	if err != nil {
		_ = agent.Close()
		return nil, "", err
	}

	if sig != nil && code != "" {
		if err := sig.PublishAnswer(ctx, code, ans); err != nil {
			_ = agent.Close()
			return nil, "", fmt.Errorf("publish answer: %w", err)
		}
	} else if onAnswerReady != nil {
		onAnswerReady(encodedAns)
	}

	for _, raw := range offer.Candidates {
		cand, err := ice.UnmarshalCandidate(raw)
		if err != nil {
			continue
		}
		_ = agent.AddRemoteCandidate(cand)
	}

	hostSRFLX, hasHostSRFLX := extractSRFLXAddr(offer.Candidates)
	_, hasLocalSRFLX := extractSRFLXAddr(cands)
	canPunch := p.cfg.EnableBirthdayPunch && hasHostSRFLX && hasLocalSRFLX

	iceCtx := ctx
	var iceCancel context.CancelFunc
	if canPunch && p.cfg.ICETimeout > 0 {
		iceCtx, iceCancel = context.WithTimeout(ctx, p.cfg.ICETimeout)
	}
	iceConn, err := agent.Dial(iceCtx, offer.Ufrag, offer.Pwd)
	if iceCancel != nil {
		iceCancel()
	}
	if err != nil {
		_ = agent.Close()
		if canPunch && ctx.Err() == nil {
			opts := defaultBirthdayOpts(p.cfg.BirthdayTimeout)
			if p.cfg.BirthdaySockets > 0 && p.cfg.BirthdaySockets < opts.receiverSockets {
				opts.receiverSockets = p.cfg.BirthdaySockets
			}
			udpConn, remoteAddr, perr := birthdayPunch(ctx, false, offer.Token, hostSRFLX, opts)
			if perr != nil {
				return nil, "", fmt.Errorf("ice dial (%v) and birthday punch failed: %w", err, perr)
			}
			pc := newFilteredPacketConn(udpConn)
			conn, qerr := quic.Dial(ctx, pc, remoteAddr, cliTLS, defaultQUICConfig(true, p.cfg.IdleTimeout))
			if qerr != nil {
				_ = pc.Close()
				return nil, "", fmt.Errorf("quic dial over punch: %w", qerr)
			}
			return NewQUICSession(conn, PathBirthdayP2P, pc.Close), offer.Token, nil
		}
		return nil, "", fmt.Errorf("ice dial: %w", err)
	}
	pt := selectedICEPathType(agent)
	pc := NewICEPacketConn(iceConn)
	conn, err := quic.Dial(ctx, pc, pc.RemoteAddr(), cliTLS, defaultQUICConfig(true, p.cfg.IdleTimeout))
	if err != nil {
		_ = pc.Close()
		_ = agent.Close()
		return nil, "", fmt.Errorf("quic dial over ice: %w", err)
	}
	return NewQUICSession(conn, pt, pc.Close, agent.Close), offer.Token, nil
}

func (p *PeerConnector) dialDirectRace(ctx context.Context, addrs []string, tlsConf *tls.Config) (Session, error) {
	raceCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	type res struct {
		sess Session
		err  error
	}
	ch := make(chan res, len(addrs))

	for _, addr := range addrs {
		delay := time.Duration(0)
		if classifyDirectAddrString(addr) != PathDirectLAN {
			delay = 25 * time.Millisecond
		}
		go func() {
			if delay > 0 {
				t := time.NewTimer(delay)
				select {
				case <-raceCtx.Done():
					t.Stop()
					ch <- res{err: raceCtx.Err()}
					return
				case <-t.C:
				}
			}
			conn, err := quic.DialAddr(raceCtx, addr, tlsConf, defaultQUICConfig(false, p.cfg.IdleTimeout))
			if err != nil {
				ch <- res{err: err}
				return
			}
			pt := classifyDirectAddr(conn.RemoteAddr())
			ch <- res{sess: NewQUICSession(conn, pt)}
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

				if qs, ok := r.sess.(*QUICSession); ok {
					if uni, uerr := qs.conn.OpenUniStream(); uerr == nil {
						_, _ = uni.Write([]byte{1})
						_ = uni.Close()
					}
				}
				return r.sess, nil
			}
			lastErr = r.err
		}
	}
	if lastErr == nil {
		lastErr = errors.New("all direct dial attempts failed")
	}
	return nil, lastErr
}

func (p *PeerConnector) gatherICECandidates(ctx context.Context) (*ice.Agent, string, string, []string, error) {
	var urls []*stun.URI
	for _, raw := range append(append([]string{}, p.cfg.STUNServers...), p.cfg.TURNServers...) {
		u, err := stun.ParseURI(raw)
		if err != nil {
			continue
		}
		urls = append(urls, u)
	}

	agent, err := ice.NewAgent(&ice.AgentConfig{
		Urls:             urls,
		LocalUfrag:       randAlphaNum(4),
		LocalPwd:         randAlphaNum(22),
		NetworkTypes:     []ice.NetworkType{ice.NetworkTypeUDP4, ice.NetworkTypeUDP6},
		IncludeLoopback:  p.cfg.IncludeLoopback,
		MulticastDNSMode: ice.MulticastDNSModeDisabled,
	})
	if err != nil {
		return nil, "", "", nil, err
	}

	gatherDone := make(chan struct{})
	var once sync.Once
	_ = agent.OnCandidate(func(c ice.Candidate) {
		if c == nil {
			once.Do(func() { close(gatherDone) })
		}
	})

	if err := agent.GatherCandidates(); err != nil {
		_ = agent.Close()
		return nil, "", "", nil, err
	}

	timeout := p.cfg.GatherTimeout
	if timeout <= 0 {
		timeout = config.DefaultGatherTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-gatherDone:
	case <-timer.C:
	case <-ctx.Done():
		_ = agent.Close()
		return nil, "", "", nil, ctx.Err()
	}

	ufrag, pwd, err := agent.GetLocalUserCredentials()
	if err != nil {
		_ = agent.Close()
		return nil, "", "", nil, err
	}
	rawCands, err := agent.GetLocalCandidates()
	if err != nil {
		_ = agent.Close()
		return nil, "", "", nil, err
	}
	cands := compactCandidates(rawCands, p.cfg.IncludeLoopback)
	return agent, ufrag, pwd, cands, nil
}

func randAlphaNum(n int) string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, n)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = chars[int(b[i])%len(chars)]
	}
	return string(b)
}

func compactCandidates(raw []ice.Candidate, includeLoopback bool) []string {
	var srflx, relay, hostV4, loop []string
	seen := make(map[string]bool)
	for _, c := range raw {
		ip := net.ParseIP(c.Address())
		if ip == nil {
			continue
		}
		key := fmt.Sprintf("%d|%s|%d", c.Type(), ip.String(), c.Port())
		if seen[key] {
			continue
		}
		seen[key] = true
		m := c.Marshal()
		switch c.Type() {
		case ice.CandidateTypeServerReflexive:
			srflx = append(srflx, m)
		case ice.CandidateTypeRelay:
			relay = append(relay, m)
		case ice.CandidateTypeHost:
			if ip.IsLoopback() {
				if includeLoopback {
					loop = append(loop, m)
				}
				continue
			}
			if ip.To4() != nil && !ip.IsLinkLocalUnicast() {
				hostV4 = append(hostV4, m)
			}
		}
	}
	out := make([]string, 0, 4)
	for _, group := range [][]string{srflx, relay, hostV4, loop} {
		for _, c := range group {
			if len(out) >= 4 {
				return out
			}
			out = append(out, c)
		}
	}
	return out
}

func classifyDirectAddr(addr net.Addr) PathType {
	if addr == nil {
		return PathDirectLAN
	}
	return classifyDirectAddrString(addr.String())
}

func classifyDirectAddrString(raw string) PathType {
	host, _, err := net.SplitHostPort(raw)
	if err != nil {
		return PathDirectLAN
	}
	if ip := net.ParseIP(host); ip != nil {
		if signaling.IsOverlayIP(ip) {
			return PathDirectOverlay
		}
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
			return PathDirectLAN
		}
		if ip4 := ip.To4(); ip4 != nil {
			if ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19) {
				return PathDirectLAN
			}
		}
		return PathDirectUPnP
	}
	return PathDirectLAN
}

func selectedICEPathType(agent *ice.Agent) PathType {
	pair, err := agent.GetSelectedCandidatePair()
	if err != nil || pair == nil {
		return PathICEP2P
	}
	if pair.Local.Type() == ice.CandidateTypeRelay || pair.Remote.Type() == ice.CandidateTypeRelay {
		return PathTURNRelay
	}
	return PathICEP2P
}
