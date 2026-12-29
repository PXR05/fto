package crypto

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

const BLEBeaconWindowSeconds int64 = 900

func ComputeBLEBeaconWindow(fpBytes []byte, window int64) [8]byte {
	var out [8]byte
	mac := hmac.New(sha256.New, fpBytes)
	mac.Write([]byte("fto-ble-v1|"))
	mac.Write([]byte(strconv.FormatInt(window, 10)))
	sum := mac.Sum(nil)
	copy(out[:], sum[:8])
	return out
}

func ComputeBLEBeacon(fpBytes []byte, now time.Time) [8]byte {
	return ComputeBLEBeaconWindow(fpBytes, now.Unix()/BLEBeaconWindowSeconds)
}

func MatchBLEBeacon(token [8]byte, fpList [][]byte, now time.Time) (int, bool) {
	base := now.Unix() / BLEBeaconWindowSeconds
	for i, fp := range fpList {
		if len(fp) == 0 {
			continue
		}
		for delta := int64(-1); delta <= 1; delta++ {
			cand := ComputeBLEBeaconWindow(fp, base+delta)
			if subtle.ConstantTimeCompare(token[:], cand[:]) == 1 {
				return i, true
			}
		}
	}
	return -1, false
}

func MatchBLEBeaconHex(hexToken string, fpB64List []string, now time.Time) (string, bool) {
	raw, err := hex.DecodeString(strings.TrimSpace(hexToken))
	if err != nil || len(raw) != 8 {
		return "", false
	}
	var token [8]byte
	copy(token[:], raw)

	decoded := make([][]byte, len(fpB64List))
	for i, s := range fpB64List {
		if b, derr := DecodeFingerprint(s); derr == nil {
			decoded[i] = b
		}
	}
	idx, ok := MatchBLEBeacon(token, decoded, now)
	if !ok {
		return "", false
	}
	return fpB64List[idx], true
}
