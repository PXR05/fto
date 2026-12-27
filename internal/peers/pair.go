package peers

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	PairPrefix  = "ftp:"
	PairVersion = 1
)

var ErrInvalidPairTicket = errors.New("invalid pairing ticket")

type PairTicket struct {
	Version     int      `json:"v"`
	Name        string   `json:"n"`
	Fingerprint string   `json:"fp"`
	PublicKey   string   `json:"pk,omitempty"`
	Addrs       []string `json:"a,omitempty"`
	SignalURL   string   `json:"s,omitempty"`
}

func EncodePairTicket(t PairTicket) (string, error) {
	if t.Version == 0 {
		t.Version = PairVersion
	}
	if strings.TrimSpace(t.Fingerprint) == "" {
		return "", fmt.Errorf("%w: missing fingerprint", ErrInvalidPairTicket)
	}
	raw, err := json.Marshal(t)
	if err != nil {
		return "", err
	}
	return PairPrefix + base64.RawURLEncoding.EncodeToString(raw), nil
}

func DecodePairTicket(s string) (PairTicket, error) {
	trimmed := strings.TrimSpace(s)
	if !strings.HasPrefix(trimmed, PairPrefix) {
		return PairTicket{}, fmt.Errorf("%w: expected prefix %q", ErrInvalidPairTicket, PairPrefix)
	}
	payload := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, strings.TrimPrefix(trimmed, PairPrefix))
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return PairTicket{}, fmt.Errorf("%w: %v", ErrInvalidPairTicket, err)
	}
	var t PairTicket
	if err := json.Unmarshal(raw, &t); err != nil {
		return PairTicket{}, fmt.Errorf("%w: %v", ErrInvalidPairTicket, err)
	}
	if t.Version != PairVersion {
		return PairTicket{}, fmt.Errorf("%w: unsupported version %d", ErrInvalidPairTicket, t.Version)
	}
	if strings.TrimSpace(t.Fingerprint) == "" {
		return PairTicket{}, fmt.Errorf("%w: missing fingerprint", ErrInvalidPairTicket)
	}
	return t, nil
}
