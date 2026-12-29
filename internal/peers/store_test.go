package peers

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStoreCRUDAndPersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "peers.json")

	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	p := Peer{
		ID:          "peer-alpha-123456",
		Name:        "Alice Laptop",
		Fingerprint: "peer-alpha-123456",
		PublicKey:   "pub1",
		LastAddrs:   []string{"192.168.1.10:45872"},
		Trusted:     true,
	}
	if err := s.Upsert(p); err != nil {
		t.Fatalf("Upsert: %v", err)
	}

	if got, ok := s.Get("alice laptop"); !ok || got.ID != p.ID {
		t.Fatalf("Get by name failed: got=%+v ok=%v", got, ok)
	}
	if got, ok := s.Get("peer-a"); !ok || got.ID != p.ID {
		t.Fatalf("Get by prefix failed: got=%+v ok=%v", got, ok)
	}
	if got, ok := s.GetByFingerprint(p.Fingerprint); !ok || got.Name != p.Name {
		t.Fatalf("GetByFingerprint failed: got=%+v ok=%v", got, ok)
	}

	now := time.Now().UTC()
	if err := s.UpdateLastSeen(p.ID, []string{"10.0.0.5:45872", "192.168.1.10:45872"}, now); err != nil {
		t.Fatalf("UpdateLastSeen: %v", err)
	}
	if err := s.SetAutoAccept("Alice Laptop", true); err != nil {
		t.Fatalf("SetAutoAccept: %v", err)
	}

	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got, ok := s2.Get(p.ID)
	if !ok {
		t.Fatal("peer missing after reopen")
	}
	if !got.AutoAccept {
		t.Fatal("expected AutoAccept to persist")
	}
	if len(got.LastAddrs) != 2 {
		t.Fatalf("expected 2 deduped addrs, got %v", got.LastAddrs)
	}

	if err := s2.Remove("Alice Laptop"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if len(s2.List()) != 0 {
		t.Fatalf("expected empty store, got %d", len(s2.List()))
	}
}

func TestPairTicketRoundTrip(t *testing.T) {
	in := PairTicket{
		Version:     PairVersion,
		Name:        "workstation",
		Fingerprint: "abcdefghijklmnop",
		PublicKey:   "pubbase64",
		Addrs:       []string{"192.168.1.20:45872"},
		SignalURL:   "https://sig.example.com",
	}
	encoded, err := EncodePairTicket(in)
	if err != nil {
		t.Fatalf("EncodePairTicket: %v", err)
	}
	out, err := DecodePairTicket(encoded)
	if err != nil {
		t.Fatalf("DecodePairTicket: %v", err)
	}
	if out.Name != in.Name || out.Fingerprint != in.Fingerprint || out.PublicKey != in.PublicKey || out.SignalURL != in.SignalURL {
		t.Fatalf("ticket mismatch: got %+v want %+v", out, in)
	}
	if _, err := DecodePairTicket("fto:invalid"); err == nil {
		t.Fatal("expected error for wrong prefix")
	}
}

func TestPairTicketBinaryRoundTrip(t *testing.T) {
	in := PairTicket{
		Version:     PairVersion,
		Name:        "lenovo-win",
		Fingerprint: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		PublicKey:   "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB",
		Addrs:       []string{"192.168.1.42:52481", "100.114.57.103:52481"},
		SignalURL:   "https://signal.fto.pxr0.dev",
	}
	textEnc, err := EncodePairTicket(in)
	if err != nil {
		t.Fatalf("EncodePairTicket: %v", err)
	}
	binEnc, err := EncodePairTicketBinary(in)
	if err != nil {
		t.Fatalf("EncodePairTicketBinary: %v", err)
	}
	if len(binEnc) >= len(textEnc)/2 {
		t.Fatalf("expected binary ticket (%d B) to be < half of text (%d B)", len(binEnc), len(textEnc))
	}
	out, err := DecodePairTicketBinary(binEnc)
	if err != nil {
		t.Fatalf("DecodePairTicketBinary: %v", err)
	}
	if out.Name != in.Name || out.Fingerprint != in.Fingerprint || out.PublicKey != in.PublicKey || out.SignalURL != in.SignalURL || len(out.Addrs) != len(in.Addrs) || out.Addrs[0] != in.Addrs[0] {
		t.Fatalf("binary round-trip mismatch: got %+v want %+v", out, in)
	}
}

func TestTrustTierAndStateMigration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "peers.json")
	legacy := `[
  {"id":"peer-a","name":"Laptop","fingerprint":"peer-a","trusted":true,"auto_accept":true},
  {"id":"peer-b","name":"Friend","fingerprint":"peer-b","trusted":true,"auto_accept":false}
]`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatalf("write legacy: %v", err)
	}
	st, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	pa, ok := st.Get("peer-a")
	if !ok || pa.TrustTier != TierTrusted || pa.TrustState != StateMutual {
		t.Fatalf("unexpected peer-a migration: %+v", pa)
	}
	pb, ok := st.Get("peer-b")
	if !ok || pb.TrustTier != TierAsk || pb.TrustState != StateMutual {
		t.Fatalf("unexpected peer-b migration: %+v", pb)
	}
	if err := st.SetTrustTier("peer-a", TierSelf); err != nil {
		t.Fatalf("SetTrustTier: %v", err)
	}
	pa, _ = st.Get("peer-a")
	if pa.TrustTier != TierSelf || !pa.AutoAccept {
		t.Fatalf("expected TierSelf + AutoAccept: %+v", pa)
	}
	if err := st.SetTrustState("peer-b", StatePendingOutbound); err != nil {
		t.Fatalf("SetTrustState: %v", err)
	}
	pb, _ = st.Get("peer-b")
	if pb.TrustState != StatePendingOutbound || pb.Trusted {
		t.Fatalf("expected pending_outbound + Trusted=false: %+v", pb)
	}
}
