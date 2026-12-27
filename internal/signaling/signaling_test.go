package signaling

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/http/httptest"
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
	for i := 0; i < 200; i++ {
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
