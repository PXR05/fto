package signaling

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"fto/internal/crypto"
)

func TestOfferAnswerCodecRoundTrip(t *testing.T) {
	tok := base64.RawURLEncoding.EncodeToString([]byte("12345678"))
	fp1 := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef"))
	fp2 := base64.RawURLEncoding.EncodeToString([]byte("fedcba9876543210"))

	offer := &Offer{
		Version:     TicketVersion,
		Token:       tok,
		Fingerprint: fp1,
		Direct:      []string{"192.168.1.10:50000"},
		Ufrag:       "abcd",
		Pwd:         "abcdefghijklmnopqrstuv",
		Candidates: []string{
			"candidate:1 1 udp 2122252543 192.168.1.10 50000 typ host",
			"candidate:2 1 udp 1686052607 203.0.113.10 50000 typ srflx raddr 192.168.1.10 rport 50000",
		},
	}

	encoded, err := EncodeOffer(offer)
	if err != nil {
		t.Fatalf("EncodeOffer: %v", err)
	}
	if !IsOfferTicket(encoded) {
		t.Fatalf("expected offer prefix, got %q", encoded)
	}
	if len(encoded) > 140 {
		t.Fatalf("expected compact offer ticket <= 140 chars, got %d: %s", len(encoded), encoded)
	}

	wrapped := encoded[:15] + "\n  " + encoded[15:]
	decoded, err := DecodeOffer(wrapped)
	if err != nil {
		t.Fatalf("DecodeOffer: %v", err)
	}
	if decoded.Token != offer.Token || decoded.Fingerprint != offer.Fingerprint || len(decoded.Direct) != 1 || len(decoded.Candidates) != 2 {
		t.Fatalf("round-trip mismatch: %+v", decoded)
	}

	answer := &Answer{
		Version:     TicketVersion,
		Fingerprint: fp2,
		Ufrag:       "wxyz",
		Pwd:         "0123456789abcdefghijkl",
		Candidates:  []string{"candidate:2 1 udp 2122252543 10.0.0.5 51000 typ host"},
	}
	encAns, err := EncodeAnswer(answer)
	if err != nil {
		t.Fatalf("EncodeAnswer: %v", err)
	}
	if !IsAnswerTicket(encAns) {
		t.Fatalf("expected answer prefix, got %q", encAns)
	}
	if len(encAns) > 120 {
		t.Fatalf("expected compact answer ticket <= 120 chars, got %d: %s", len(encAns), encAns)
	}
	decAns, err := DecodeAnswer(encAns)
	if err != nil {
		t.Fatalf("DecodeAnswer: %v", err)
	}
	if decAns.Ufrag != answer.Ufrag || decAns.Pwd != answer.Pwd || len(decAns.Candidates) != 1 {
		t.Fatalf("answer round-trip mismatch: %+v", decAns)
	}

	if _, err := DecodeOffer("invalid:abc"); !errors.Is(err, ErrInvalidTicket) {
		t.Fatalf("expected ErrInvalidTicket, got %v", err)
	}
	if _, err := DecodeAnswer(encoded); !errors.Is(err, ErrInvalidTicket) {
		t.Fatalf("expected ErrInvalidTicket for offer decoded as answer, got %v", err)
	}
}

func TestGenerateCodeFormatAndNoSimilarAdjacent(t *testing.T) {
	for range 200 {
		code := GenerateCode()
		if len(code) != 9 || code[4] != '-' {
			t.Fatalf("unexpected code format: %q", code)
		}
		raw := code[:4] + code[5:]
		for j := 0; j < len(raw); j++ {
			ch := raw[j]
			if (ch < 'A' || ch > 'Z') && (ch < '2' || ch > '9') {
				t.Fatalf("invalid character %q in code %q", ch, code)
			}
			if ch == 'I' || ch == 'L' || ch == 'O' {
				t.Fatalf("excluded character %q in code %q", ch, code)
			}
			if j > 0 && isSimilarPair(raw[j-1], ch) {
				t.Fatalf("similar adjacent chars %q%q in code %q", raw[j-1], ch, code)
			}
		}
		if NormalizeCode(code) != NormalizeCode(" "+code+" ") {
			t.Fatalf("NormalizeCode mismatch for %q", code)
		}
	}
}

func TestLANDiscoveryLoopback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	probe, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("probe port: %v", err)
	}
	port := probe.LocalAddr().(*net.UDPAddr).Port
	_ = probe.Close()

	code := GenerateCode()
	want := &Offer{
		Version:     TicketVersion,
		Token:       base64.RawURLEncoding.EncodeToString([]byte("lantok01")),
		Fingerprint: base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef")),
		Direct:      []string{"127.0.0.1:44444"},
	}

	resp, err := StartLANResponder(ctx, port, code, want)
	if err != nil {
		t.Fatalf("StartLANResponder: %v", err)
	}
	defer resp.Close()

	got, err := discoverLAN(ctx, code, port, []*net.UDPAddr{{IP: net.IPv4(127, 0, 0, 1), Port: port}})
	if err != nil {
		t.Fatalf("discoverLAN: %v", err)
	}
	if got.Token != want.Token || got.Direct[0] != want.Direct[0] {
		t.Fatalf("discovered offer mismatch: %+v", got)
	}
}

func TestHTTPSignalerAndServerRoundTrip(t *testing.T) {
	sigSrv := NewSignalServer(":0", 5*time.Second)
	defer sigSrv.Shutdown(context.Background())

	ts := httptest.NewServer(sigSrv.Handler())
	defer ts.Close()

	client := NewHTTPSignaler(ts.URL)
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	code := GenerateCode()
	offer := &Offer{
		Version:     TicketVersion,
		Token:       "tok-1",
		Fingerprint: "fp-1",
		Direct:      []string{"192.0.2.1:40000"},
	}

	if _, err := client.FetchOffer(ctx, code); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("expected ErrSessionNotFound, got %v", err)
	}
	if err := client.PublishOffer(ctx, code, offer); err != nil {
		t.Fatalf("PublishOffer: %v", err)
	}
	if err := client.PublishOffer(ctx, code, offer); !errors.Is(err, ErrSessionConflict) {
		t.Fatalf("expected ErrSessionConflict, got %v", err)
	}
	gotOffer, err := client.FetchOffer(ctx, code)
	if err != nil {
		t.Fatalf("FetchOffer: %v", err)
	}
	if gotOffer.Token != offer.Token {
		t.Fatalf("got token %q, want %q", gotOffer.Token, offer.Token)
	}

	ansCh := make(chan *Answer, 1)
	go func() {
		a, err := client.WaitAnswer(ctx, code)
		if err == nil {
			ansCh <- a
		}
	}()

	time.Sleep(100 * time.Millisecond)
	ans := &Answer{
		Version:     TicketVersion,
		Fingerprint: "fp-2",
		Ufrag:       "u2",
		Pwd:         "p2",
	}
	if err := client.PublishAnswer(ctx, code, ans); err != nil {
		t.Fatalf("PublishAnswer: %v", err)
	}

	select {
	case gotAns := <-ansCh:
		if gotAns.Fingerprint != ans.Fingerprint {
			t.Fatalf("got answer fp %q, want %q", gotAns.Fingerprint, ans.Fingerprint)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for answer")
	}
}

func TestSignalPresenceAndInboxRoundTrip(t *testing.T) {
	sigSrv := NewSignalServer(":0", 5*time.Second)
	defer sigSrv.Shutdown(context.Background())

	ts := httptest.NewServer(sigSrv.Handler())
	defer ts.Close()

	client := NewHTTPSignaler(ts.URL)
	defer client.Close()

	idA, err := crypto.NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	idB, err := crypto.NewIdentity()
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if err := client.RegisterPresence(ctx, idA, "alice", []string{"192.168.1.2:45872"}); err != nil {
		t.Fatalf("RegisterPresence: %v", err)
	}
	found, err := client.LookupPresence(ctx, []string{idA.PeerID(), "unknown-id"})
	if err != nil {
		t.Fatalf("LookupPresence: %v", err)
	}
	if len(found) != 1 || found[0].PeerID != idA.PeerID() || found[0].Name != "alice" {
		t.Fatalf("unexpected lookup result: %+v", found)
	}

	req := ConnectRequest{
		FromPeerID: idA.PeerID(),
		Code:       GenerateCode(),
		Offer: &Offer{
			Version:     TicketVersion,
			Token:       "tok-x",
			Fingerprint: idA.FingerprintBase64(),
			Direct:      []string{"192.168.1.2:45872"},
		},
	}
	if err := client.SendConnectRequest(ctx, idB.PeerID(), req); err != nil {
		t.Fatalf("SendConnectRequest: %v", err)
	}

	got, err := client.PollConnectRequests(ctx, idB)
	if err != nil {
		t.Fatalf("PollConnectRequests: %v", err)
	}
	if len(got) != 1 || got[0].FromPeerID != idA.PeerID() {
		t.Fatalf("unexpected inbox requests: %+v", got)
	}

	got2, err := client.PollConnectRequests(ctx, idB)
	if err != nil {
		t.Fatalf("second PollConnectRequests: %v", err)
	}
	if len(got2) != 0 {
		t.Fatalf("expected drained inbox, got %+v", got2)
	}
}

func TestWaitAnswerWebSocketPush(t *testing.T) {
	sigSrv := NewSignalServer(":0", 10*time.Second)
	defer sigSrv.Shutdown(context.Background())

	ts := httptest.NewServer(sigSrv.Handler())
	defer ts.Close()

	client := NewHTTPSignaler(ts.URL)
	client.SetWaitAnswerDelay(0)
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	code := GenerateCode()
	offer := &Offer{
		Version:     TicketVersion,
		Token:       "tok-ws",
		Fingerprint: "fp-ws",
		Direct:      []string{"192.0.2.1:40000"},
	}
	if err := client.PublishOffer(ctx, code, offer); err != nil {
		t.Fatalf("PublishOffer: %v", err)
	}

	ansCh := make(chan *Answer, 1)
	errCh := make(chan error, 1)
	go func() {
		a, err := client.WaitAnswer(ctx, code)
		if err != nil {
			errCh <- err
			return
		}
		ansCh <- a
	}()

	time.Sleep(50 * time.Millisecond)
	ans := &Answer{
		Version:     TicketVersion,
		Fingerprint: "fp-ws-ans",
		Ufrag:       "uws",
		Pwd:         "pws",
	}
	if err := client.PublishAnswer(ctx, code, ans); err != nil {
		t.Fatalf("PublishAnswer: %v", err)
	}

	select {
	case got := <-ansCh:
		if got.Fingerprint != ans.Fingerprint {
			t.Fatalf("got %q, want %q", got.Fingerprint, ans.Fingerprint)
		}
	case err := <-errCh:
		t.Fatalf("WaitAnswer failed: %v", err)
	case <-ctx.Done():
		t.Fatal("timed out waiting for ws answer")
	}

	code2 := GenerateCode()
	if err := client.PublishOffer(ctx, code2, offer); err != nil {
		t.Fatalf("PublishOffer code2: %v", err)
	}
	if err := client.PublishAnswer(ctx, code2, ans); err != nil {
		t.Fatalf("PublishAnswer code2: %v", err)
	}
	got2, err := client.WaitAnswer(ctx, code2)
	if err != nil {
		t.Fatalf("WaitAnswer pre-existing failed: %v", err)
	}
	if got2.Fingerprint != ans.Fingerprint {
		t.Fatalf("got2 %q, want %q", got2.Fingerprint, ans.Fingerprint)
	}
}

func TestWaitAnswerDelayZeroRequestsOnFastCancel(t *testing.T) {
	var hits atomic.Int64
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.NotFound(w, r)
	}))
	defer ts.Close()

	client := NewHTTPSignaler(ts.URL)
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	_, err := client.WaitAnswer(ctx, GenerateCode())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 requests on fast cancel, got %d", hits.Load())
	}
}

func TestWaitAnswerHTTPFallbackWhenWSUnsupported(t *testing.T) {
	ans := Answer{
		Version:     TicketVersion,
		Fingerprint: "fp-fb",
		Ufrag:       "ufb",
		Pwd:         "pfb",
	}
	var pollHits atomic.Int64
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/ws") {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/answer") {
			if pollHits.Add(1) == 1 {
				http.Error(w, "not ready", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(ans)
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()

	client := NewHTTPSignaler(ts.URL)
	client.SetWaitAnswerDelay(0)
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	got, err := client.WaitAnswer(ctx, GenerateCode())
	if err != nil {
		t.Fatalf("WaitAnswer fallback failed: %v", err)
	}
	if got.Fingerprint != ans.Fingerprint {
		t.Fatalf("got %q, want %q", got.Fingerprint, ans.Fingerprint)
	}
}

func TestWatchPeerWebSocketPushAndPresence(t *testing.T) {
	sigSrv := NewSignalServer(":0", 10*time.Second)
	defer sigSrv.Shutdown(context.Background())

	ts := httptest.NewServer(sigSrv.Handler())
	defer ts.Close()

	client := NewHTTPSignaler(ts.URL)
	client.SetWSPingInterval(100 * time.Millisecond)
	defer client.Close()

	idA, err := crypto.NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	idB, err := crypto.NewIdentity()
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	queuedReq := ConnectRequest{
		FromPeerID: idA.PeerID(),
		Code:       GenerateCode(),
		Offer: &Offer{
			Version:     TicketVersion,
			Token:       "tok-queued",
			Fingerprint: idA.FingerprintBase64(),
			Direct:      []string{"192.168.1.2:45872"},
		},
	}
	if err := client.SendConnectRequest(ctx, idB.PeerID(), queuedReq); err != nil {
		t.Fatalf("SendConnectRequest queued: %v", err)
	}

	watchCtx, watchCancel := context.WithCancel(ctx)
	defer watchCancel()

	gotCh := make(chan ConnectRequest, 4)
	go func() {
		_ = client.WatchPeer(watchCtx, idB, "bob-ws", []string{"10.0.0.2:45872"}, func(cr ConnectRequest) {
			gotCh <- cr
		})
	}()

	select {
	case cr := <-gotCh:
		if cr.Offer == nil || cr.Offer.Token != "tok-queued" {
			t.Fatalf("unexpected drained connect request: %+v", cr)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for drained connect request")
	}

	found, err := client.LookupPresence(ctx, []string{idB.PeerID()})
	if err != nil {
		t.Fatalf("LookupPresence: %v", err)
	}
	if len(found) != 1 || found[0].PeerID != idB.PeerID() || found[0].Name != "bob-ws" {
		t.Fatalf("expected ws peer online in presence, got %+v", found)
	}

	liveReq := ConnectRequest{
		FromPeerID: idA.PeerID(),
		Code:       GenerateCode(),
		Offer: &Offer{
			Version:     TicketVersion,
			Token:       "tok-live",
			Fingerprint: idA.FingerprintBase64(),
			Direct:      []string{"192.168.1.2:45872"},
		},
	}
	if err := client.SendConnectRequest(ctx, idB.PeerID(), liveReq); err != nil {
		t.Fatalf("SendConnectRequest live: %v", err)
	}

	select {
	case cr := <-gotCh:
		if cr.Offer == nil || cr.Offer.Token != "tok-live" {
			t.Fatalf("unexpected live connect request: %+v", cr)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for live ws push")
	}

	watchCancel()
	time.Sleep(100 * time.Millisecond)

	after, err := client.LookupPresence(ctx, []string{idB.PeerID()})
	if err != nil {
		t.Fatalf("LookupPresence after close: %v", err)
	}
	if len(after) != 0 {
		t.Fatalf("expected ws peer offline after close, got %+v", after)
	}
}

func TestNormalizeCodeDashless(t *testing.T) {
	cases := map[string]string{
		"abcd1234":    "abcd-1234",
		"ABCD1234":    "abcd-1234",
		" abcd 1234 ": "abcd-1234",
		"abcd-1234":   "abcd-1234",
		"ABCD-1234":   "abcd-1234",
	}
	for in, want := range cases {
		if got := NormalizeCode(in); got != want {
			t.Fatalf("NormalizeCode(%q) = %q, want %q", in, got, want)
		}
	}
}
