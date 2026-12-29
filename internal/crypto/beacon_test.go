package crypto

import (
	"encoding/hex"
	"testing"
	"time"
)

func TestComputeBLEBeaconRotationAndSkew(t *testing.T) {
	idA, err := NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	idB, err := NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	idUnpinned, err := NewIdentity()
	if err != nil {
		t.Fatal(err)
	}

	base := time.Unix(1700000000-1700000000%BLEBeaconWindowSeconds+10, 0)
	tok1 := ComputeBLEBeacon(idA.Fingerprint[:], base)
	tok2 := ComputeBLEBeacon(idA.Fingerprint[:], base.Add(100*time.Second))
	if tok1 != tok2 {
		t.Fatal("beacon should be deterministic within the same 15-minute window")
	}

	nextWin := base.Add(time.Duration(BLEBeaconWindowSeconds) * time.Second)
	tokNext := ComputeBLEBeacon(idA.Fingerprint[:], nextWin)
	if tok1 == tokNext {
		t.Fatal("beacon should rotate across 15-minute windows")
	}

	known := [][]byte{idB.Fingerprint[:], idA.Fingerprint[:]}
	if idx, ok := MatchBLEBeacon(tok1, known, nextWin); !ok || idx != 1 {
		t.Fatalf("expected +1 window skew match for idx 1, got idx=%d ok=%v", idx, ok)
	}
	prevWin := base.Add(-time.Duration(BLEBeaconWindowSeconds) * time.Second)
	if idx, ok := MatchBLEBeacon(tok1, known, prevWin); !ok || idx != 1 {
		t.Fatalf("expected -1 window skew match for idx 1, got idx=%d ok=%v", idx, ok)
	}

	outside := base.Add(2 * time.Duration(BLEBeaconWindowSeconds) * time.Second)
	if _, ok := MatchBLEBeacon(tok1, known, outside); ok {
		t.Fatal("expected token outside ±1 window tolerance to be rejected")
	}

	unpinnedTok := ComputeBLEBeacon(idUnpinned.Fingerprint[:], base)
	if _, ok := MatchBLEBeacon(unpinnedTok, known, base); ok {
		t.Fatal("expected unpinned peer token to be rejected")
	}

	hexTok := hex.EncodeToString(tok1[:])
	gotFP, ok := MatchBLEBeaconHex(hexTok, []string{idB.FingerprintBase64(), idA.FingerprintBase64()}, base)
	if !ok || gotFP != idA.FingerprintBase64() {
		t.Fatalf("MatchBLEBeaconHex = (%q, %v), want %q", gotFP, ok, idA.FingerprintBase64())
	}
}
