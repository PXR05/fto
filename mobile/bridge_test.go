package mobile

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fto/internal/peers"
	"fto/internal/signaling"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompactQRPairRoundTrip(t *testing.T) {
	ticket, err := peers.EncodePairTicket(peers.PairTicket{
		Version:     peers.PairVersion,
		Name:        "pixel-9",
		Fingerprint: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x42}, 32)),
		PublicKey:   base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x24}, 32)),
		Addrs:       []string{"192.168.1.25:45872"},
	})
	if err != nil {
		t.Fatalf("EncodePairTicket: %v", err)
	}
	bin := EncodeCompactQRPayload(ticket)
	if !bytes.HasPrefix(bin, []byte(peers.PairBinaryMagic)) {
		t.Fatalf("expected ftp\\x00 magic, got %q", bin[:4])
	}
	decoded, err := DecodeCompactQRPayload(bin)
	if err != nil {
		t.Fatalf("DecodeCompactQRPayload: %v", err)
	}
	if !strings.HasPrefix(decoded, peers.PairPrefix) {
		t.Fatalf("expected ftp: prefix, got %q", decoded)
	}
	rawJSON, err := ClassifyScannedPayload(bin)
	if err != nil {
		t.Fatalf("ClassifyScannedPayload: %v", err)
	}
	var parsed ScannedPayload
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if parsed.Kind != "pair" || parsed.Name != "pixel-9" {
		t.Fatalf("unexpected classified pair: %+v", parsed)
	}
}
func TestCompactQROfferRoundTrip(t *testing.T) {
	offer := &signaling.Offer{
		Version:     signaling.TicketVersion,
		Token:       base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x11}, 16)),
		Fingerprint: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x22}, 32)),
		Direct:      []string{"192.168.1.10:45872"},
		Ufrag:       "abcd",
		Pwd:         "efghijklmnopqrstuvwxyz",
	}
	ticket, err := signaling.EncodeOffer(offer)
	if err != nil {
		t.Fatalf("EncodeOffer: %v", err)
	}
	bin := EncodeCompactQRPayload(ticket)
	if !bytes.HasPrefix(bin, []byte(offerBinaryMagic)) {
		t.Fatalf("expected fto\\x00 magic, got %q", bin[:4])
	}
	decoded, err := DecodeCompactQRPayload(bin)
	if err != nil {
		t.Fatalf("DecodeCompactQRPayload: %v", err)
	}
	if decoded != ticket {
		t.Fatalf("round-trip mismatch:\ngot:  %s\nwant: %s", decoded, ticket)
	}
	rawJSON, err := ClassifyScannedPayload(bin)
	if err != nil {
		t.Fatalf("ClassifyScannedPayload: %v", err)
	}
	var parsed ScannedPayload
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if parsed.Kind != "offer" || parsed.Value != ticket {
		t.Fatalf("unexpected classified offer: %+v", parsed)
	}
}
func TestClassifyOneOffCode(t *testing.T) {
	rawJSON, err := ClassifyScannedPayload([]byte("abcd-2345"))
	if err != nil {
		t.Fatalf("ClassifyScannedPayload: %v", err)
	}
	var parsed ScannedPayload
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if parsed.Kind != "code" || parsed.Value != "ABCD-2345" {
		t.Fatalf("unexpected code classification: %+v", parsed)
	}
}
func TestSetLocalInterfaces(t *testing.T) {
	dir := t.TempDir()
	eng, err := NewEngine(filepath.Join(dir, "cfg"), filepath.Join(dir, "stage"), "", nil)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	defer signaling.SetDirectIPsProvider(nil)
	if err := eng.SetLocalInterfaces(`[{"ip":"192.168.1.42","kind":"lan","interface":"wlan0"},{"ip":"100.93.143.22","kind":"overlay_v4","interface":"tun0"}]`); err != nil {
		t.Fatalf("SetLocalInterfaces: %v", err)
	}
	ips := signaling.DirectIPs()
	if len(ips) != 2 {
		t.Fatalf("expected 2 direct IPs, got %d", len(ips))
	}
	if ips[0].IP.String() != "192.168.1.42" || ips[0].Kind != signaling.DirectIPLAN {
		t.Fatalf("unexpected first IP: %+v", ips[0])
	}
	if ips[1].IP.String() != "100.93.143.22" || ips[1].Kind != signaling.DirectIPOverlayV4 {
		t.Fatalf("unexpected second IP: %+v", ips[1])
	}
}
func TestTransferBatchFD(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(p, []byte("hello fto"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	batch := NewTransferBatch()
	if err := batch.AddFD(int(f.Fd()), "sample.txt", 9); err != nil {
		_ = f.Close()
		t.Fatalf("AddFD: %v", err)
	}
	if batch.Count() != 1 {
		t.Fatalf("expected count 1, got %d", batch.Count())
	}
	_ = batch.Close()
}
