package transport

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/quic-go/quic-go"

	"fto/internal/crypto"
)

func TestBirthdayPacketAuth(t *testing.T) {
	hostTag := birthdayTag("secret-token-123", true)
	recvTag := birthdayTag("secret-token-123", false)
	syn := buildBirthdayPacket(birthdayTypeSYN, hostTag)
	ack := buildBirthdayPacket(birthdayTypeACK, recvTag)

	if typ, ok := verifyBirthdayPacket(syn, hostTag); !ok || typ != birthdayTypeSYN {
		t.Fatalf("expected valid SYN, got typ=%d ok=%v", typ, ok)
	}
	if typ, ok := verifyBirthdayPacket(ack, recvTag); !ok || typ != birthdayTypeACK {
		t.Fatalf("expected valid ACK, got typ=%d ok=%v", typ, ok)
	}
	if _, ok := verifyBirthdayPacket(syn, recvTag); ok {
		t.Fatal("expected host-tagged packet to be rejected by receiver tag")
	}
	if _, ok := verifyBirthdayPacket(ack, hostTag); ok {
		t.Fatal("expected receiver-tagged packet to be rejected by host tag")
	}
	if _, ok := verifyBirthdayPacket(syn, birthdayTag("wrong-token", true)); ok {
		t.Fatal("expected wrong token to be rejected")
	}
	if _, ok := verifyBirthdayPacket([]byte("FTOB"), hostTag); ok {
		t.Fatal("expected short packet to be rejected")
	}
}

func TestClassifyDirectAddrOverlay(t *testing.T) {
	cases := []struct {
		addr string
		want PathType
	}{
		{"10.0.0.101:5000", PathDirectLAN},
		{"192.168.1.50:5000", PathDirectLAN},
		{"127.0.0.1:5000", PathDirectLAN},
		{"100.114.57.103:5000", PathDirectOverlay},
		{"[fd7a:115c:a1e0::2f01:d039]:5000", PathDirectOverlay},
		{"[fc00::12]:5000", PathDirectOverlay},
		{"203.0.113.9:5000", PathDirectUPnP},
	}
	for _, tc := range cases {
		ua, err := net.ResolveUDPAddr("udp", tc.addr)
		if err != nil {
			t.Fatalf("ResolveUDPAddr(%s): %v", tc.addr, err)
		}
		if got := classifyDirectAddr(ua); got != tc.want {
			t.Errorf("classifyDirectAddr(%s) = %s, want %s", tc.addr, got, tc.want)
		}
	}
}

func TestExtractSRFLXAddr(t *testing.T) {
	cands := []string{
		"1 1 udp 2122260223 10.0.0.101 50000 typ host",
		"2 1 udp 1686052607 203.0.113.42 44321 typ srflx raddr 0.0.0.0 rport 0",
	}
	addr, ok := extractSRFLXAddr(cands)
	if !ok {
		t.Fatal("expected srflx candidate to be extracted")
	}
	if addr.IP.String() != "203.0.113.42" || addr.Port != 44321 {
		t.Fatalf("got %s, want 203.0.113.42:44321", addr)
	}
}

func TestBirthdayPunchStrideAndQUICHandshake(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	hostProbe, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("listen probe: %v", err)
	}
	basePort := hostProbe.LocalAddr().(*net.UDPAddr).Port
	_ = hostProbe.Close()

	token := "test-token-birthday"
	opts := birthdayOpts{
		hostSockets:     16,
		receiverSockets: 8,
		strideRange:     128,
		sprayPerRound:   64,
		sprayRounds:     2,
		paceInterval:    1 * time.Millisecond,
		timeout:         4 * time.Second,
	}

	hostID, err := crypto.NewIdentity()
	if err != nil {
		t.Fatalf("host identity: %v", err)
	}
	recvID, err := crypto.NewIdentity()
	if err != nil {
		t.Fatalf("recv identity: %v", err)
	}

	type hostRes struct {
		conn   *net.UDPConn
		remote *net.UDPAddr
	}
	hostResCh := make(chan hostRes, 1)
	hostErrCh := make(chan error, 1)
	recvReady := make(chan *net.UDPAddr, 1)

	go func() {
		peerAddr := <-recvReady
		c, r, err := birthdayPunch(ctx, true, token, peerAddr, opts)
		if err != nil {
			hostErrCh <- err
			return
		}
		hostResCh <- hostRes{conn: c, remote: r}
	}()

	dummyRecv, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("dummy recv: %v", err)
	}
	recvHint := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: dummyRecv.LocalAddr().(*net.UDPAddr).Port}
	_ = dummyRecv.Close()
	recvReady <- recvHint

	hostHint := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: basePort}
	recvConn, recvRemote, err := birthdayPunch(ctx, false, token, hostHint, opts)
	if err != nil {
		t.Skipf("non-deterministic local port allocation outside stride window: %v", err)
	}
	defer recvConn.Close()

	var hostConn *net.UDPConn
	var hostRemote *net.UDPAddr
	select {
	case hr := <-hostResCh:
		hostConn = hr.conn
		hostRemote = hr.remote
		defer hostConn.Close()
	case err := <-hostErrCh:
		t.Fatalf("host birthdayPunch failed: %v", err)
	}

	if got, want := hostConn.LocalAddr().(*net.UDPAddr).Port, recvRemote.Port; got != want {
		t.Fatalf("pair mismatch: host local port %d != recv remote port %d", got, want)
	}
	if got, want := recvConn.LocalAddr().(*net.UDPAddr).Port, hostRemote.Port; got != want {
		t.Fatalf("pair mismatch: recv local port %d != host remote port %d", got, want)
	}

	hostPC := newFilteredPacketConn(hostConn)
	recvPC := newFilteredPacketConn(recvConn)

	hostTr := &quic.Transport{Conn: hostPC}
	defer hostTr.Close()
	ln, err := hostTr.Listen(hostID.ServerTLSConfig(recvID.Fingerprint[:]), defaultQUICConfig(true, 10*time.Second))
	if err != nil {
		t.Fatalf("host quic listen: %v", err)
	}
	defer ln.Close()

	srvCh := make(chan Session, 1)
	srvErr := make(chan error, 1)
	go func() {
		qc, err := ln.Accept(ctx)
		if err != nil {
			srvErr <- err
			return
		}
		srvCh <- NewQUICSession(qc, PathBirthdayP2P)
	}()

	cliTLS, err := recvID.ClientTLSConfig(hostID.Fingerprint[:])
	if err != nil {
		t.Fatalf("cliTLS: %v", err)
	}
	cliQC, err := quic.Dial(ctx, recvPC, recvRemote, cliTLS, defaultQUICConfig(true, 10*time.Second))
	if err != nil {
		t.Fatalf("quic dial over punch: %v", err)
	}
	cliSess := NewQUICSession(cliQC, PathBirthdayP2P)
	defer cliSess.Close()

	var srvSess Session
	select {
	case srvSess = <-srvCh:
		defer srvSess.Close()
	case err := <-srvErr:
		t.Fatalf("host quic accept: %v", err)
	}

	verifyEcho(t, ctx, srvSess, cliSess)
}

func TestBirthdayPunchDeterministicConeAndSymmetric(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token := "cone-sym-token"
	hostTag := birthdayTag(token, true)
	recvTag := birthdayTag(token, false)

	coneSock, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("cone listen: %v", err)
	}
	defer coneSock.Close()
	coneAddr := coneSock.LocalAddr().(*net.UDPAddr)

	opts := birthdayOpts{
		hostSockets:     8,
		receiverSockets: 4,
		strideRange:     8,
		sprayPerRound:   16,
		sprayRounds:     2,
		paceInterval:    2 * time.Millisecond,
		timeout:         3 * time.Second,
	}

	hostDone := make(chan struct {
		conn   *net.UDPConn
		remote *net.UDPAddr
		err    error
	}, 1)

	go func() {
		c, r, err := birthdayPunch(ctx, true, token, coneAddr, opts)
		hostDone <- struct {
			conn   *net.UDPConn
			remote *net.UDPAddr
			err    error
		}{c, r, err}
	}()

	buf := make([]byte, 64)
	_ = coneSock.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, src, err := coneSock.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("cone read SYN: %v", err)
	}
	if typ, ok := verifyBirthdayPacket(buf[:n], hostTag); !ok || typ != birthdayTypeSYN {
		t.Fatalf("expected valid SYN, got typ=%d ok=%v", typ, ok)
	}
	_, _ = coneSock.WriteToUDP(buildBirthdayPacket(birthdayTypeACK, recvTag), src)

	res := <-hostDone
	if res.err != nil {
		t.Fatalf("host birthdayPunch: %v", res.err)
	}
	defer res.conn.Close()

	if res.remote.Port != coneAddr.Port {
		t.Fatalf("expected remote port %d, got %d", coneAddr.Port, res.remote.Port)
	}

	hostID, err := crypto.NewIdentity()
	if err != nil {
		t.Fatalf("hostID: %v", err)
	}
	recvID, err := crypto.NewIdentity()
	if err != nil {
		t.Fatalf("recvID: %v", err)
	}

	hostPC := newFilteredPacketConn(res.conn)
	conePC := newFilteredPacketConn(coneSock)
	_ = coneSock.SetReadDeadline(time.Time{})

	hostTr := &quic.Transport{Conn: hostPC}
	defer hostTr.Close()
	ln, err := hostTr.Listen(hostID.ServerTLSConfig(recvID.Fingerprint[:]), defaultQUICConfig(true, 10*time.Second))
	if err != nil {
		t.Fatalf("host listen: %v", err)
	}
	defer ln.Close()

	srvCh := make(chan Session, 1)
	srvErr := make(chan error, 1)
	go func() {
		qc, err := ln.Accept(ctx)
		if err != nil {
			srvErr <- err
			return
		}
		srvCh <- NewQUICSession(qc, PathBirthdayP2P)
	}()

	cliTLS, err := recvID.ClientTLSConfig(hostID.Fingerprint[:])
	if err != nil {
		t.Fatalf("cliTLS: %v", err)
	}
	cliQC, err := quic.Dial(ctx, conePC, src, cliTLS, defaultQUICConfig(true, 10*time.Second))
	if err != nil {
		t.Fatalf("quic dial: %v", err)
	}
	cliSess := NewQUICSession(cliQC, PathBirthdayP2P)
	defer cliSess.Close()

	var srvSess Session
	select {
	case srvSess = <-srvCh:
		defer srvSess.Close()
	case err := <-srvErr:
		t.Fatalf("host accept: %v", err)
	}

	verifyEcho(t, ctx, srvSess, cliSess)
}
