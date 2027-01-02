package transport

import (
	"context"
	"io"
	"testing"
	"time"

	"fto/internal/config"
	"fto/internal/signaling"
)

func TestDirectQUICOverLoopback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cfg := config.Default()
	cfg.SignalURL = ""
	cfg.STUNServers = nil
	cfg.EnableLAN = false
	cfg.EnableNATMap = false
	cfg.IncludeLoopback = true
	cfg.LoopbackOnly = true
	cfg.GatherTimeout = 2 * time.Second

	pc := NewPeerConnector(cfg, nil)
	host, err := pc.HostSession(ctx)
	if err != nil {
		t.Fatalf("HostSession: %v", err)
	}
	defer host.Close()

	srvCh := make(chan Session, 1)
	errCh := make(chan error, 1)
	go func() {
		sess, _, err := host.Wait(ctx)
		if err != nil {
			errCh <- err
			return
		}
		srvCh <- sess
	}()

	cliSess, cliTok, err := pc.JoinSession(ctx, host.EncodedOffer, nil)
	if err != nil {
		t.Fatalf("JoinSession: %v", err)
	}
	defer cliSess.Close()

	if cliTok != host.Offer.Token {
		t.Fatalf("token mismatch")
	}
	if cliSess.PathType() != PathDirectLAN {
		t.Fatalf("expected PathDirectLAN, got %s", cliSess.PathType())
	}

	var srvSess Session
	select {
	case srvSess = <-srvCh:
		defer srvSess.Close()
	case err := <-errCh:
		t.Fatalf("host Wait failed: %v", err)
	}

	verifyEcho(t, ctx, srvSess, cliSess)
}

func TestICEHolePunchingAndQUICMutualTLS(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cfg := config.Default()
	cfg.SignalURL = ""
	cfg.STUNServers = nil
	cfg.EnableLAN = false
	cfg.EnableNATMap = false
	cfg.ForceICE = true
	cfg.IncludeLoopback = true
	cfg.LoopbackOnly = true
	cfg.GatherTimeout = 2 * time.Second

	pc := NewPeerConnector(cfg, nil)
	host, err := pc.HostSession(ctx)
	if err != nil {
		t.Fatalf("HostSession: %v", err)
	}
	defer host.Close()

	if len(host.Offer.Direct) != 0 {
		t.Fatalf("expected no direct addresses when ForceICE=true")
	}

	srvCh := make(chan Session, 1)
	errCh := make(chan error, 1)
	go func() {
		sess, _, err := host.Wait(ctx)
		if err != nil {
			errCh <- err
			return
		}
		srvCh <- sess
	}()

	ansSubmitted := make(chan error, 1)
	cliSess, _, err := pc.JoinSession(ctx, host.EncodedOffer, func(encodedAnswer string) {
		ansSubmitted <- host.SubmitAnswer(encodedAnswer)
	})
	if err != nil {
		t.Fatalf("JoinSession ICE: %v", err)
	}
	defer cliSess.Close()

	if err := <-ansSubmitted; err != nil {
		t.Fatalf("SubmitAnswer: %v", err)
	}
	if cliSess.PathType() != PathICEP2P {
		t.Fatalf("expected PathICEP2P, got %s", cliSess.PathType())
	}

	var srvSess Session
	select {
	case srvSess = <-srvCh:
		defer srvSess.Close()
	case err := <-errCh:
		t.Fatalf("host Wait ICE failed: %v", err)
	}

	verifyEcho(t, ctx, srvSess, cliSess)
}

func TestRejectInvalidOfferTicket(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cfg := config.Default()
	cfg.SignalURL = ""
	cfg.EnableLAN = false
	pc := NewPeerConnector(cfg, nil)
	_, _, err := pc.JoinSession(ctx, signaling.OfferPrefix+"not-valid-base64!!!", nil)
	if err == nil {
		t.Fatal("expected error for invalid offer ticket")
	}
}

func verifyEcho(t *testing.T, ctx context.Context, srv, cli Session) {
	t.Helper()
	errCh := make(chan error, 1)
	go func() {
		st, err := srv.AcceptStream(ctx)
		if err != nil {
			errCh <- err
			return
		}
		defer st.Close()
		buf := make([]byte, 12)
		if _, err := io.ReadFull(st, buf); err != nil {
			errCh <- err
			return
		}
		_, err = st.Write(buf)
		errCh <- err
	}()

	st, err := cli.OpenStream(ctx)
	if err != nil {
		t.Fatalf("OpenStream: %v", err)
	}
	defer st.Close()
	want := "hello-fto-p2"
	if _, err := st.Write([]byte(want)); err != nil {
		t.Fatalf("Write: %v", err)
	}
	got := make([]byte, len(want))
	if _, err := io.ReadFull(st, got); err != nil {
		t.Fatalf("ReadFull: %v", err)
	}
	if string(got) != want {
		t.Fatalf("echo got %q, want %q", string(got), want)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("server echo error: %v", err)
	}
}
