package peers

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"fto/internal/config"
)

const (
	PairPrefix        = "ftp:"
	PairVersion       = 1
	PairBinaryMagic   = "ftp\x00"
	PairBinaryVersion = 2
)

const (
	pairFlagFPRaw        = 1 << 0
	pairFlagHasPK        = 1 << 1
	pairFlagPKRaw        = 1 << 2
	pairFlagCustomSignal = 1 << 3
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

func EncodePairTicketBinary(t PairTicket) ([]byte, error) {
	if strings.TrimSpace(t.Fingerprint) == "" {
		return nil, fmt.Errorf("%w: missing fingerprint", ErrInvalidPairTicket)
	}

	var flags byte
	fpBytes := []byte(t.Fingerprint)
	if dec, err := base64.RawURLEncoding.DecodeString(t.Fingerprint); err == nil && len(dec) > 0 && base64.RawURLEncoding.EncodeToString(dec) == t.Fingerprint {
		fpBytes = dec
		flags |= pairFlagFPRaw
	}

	var pkBytes []byte
	if t.PublicKey != "" {
		flags |= pairFlagHasPK
		pkBytes = []byte(t.PublicKey)
		if dec, err := base64.RawURLEncoding.DecodeString(t.PublicKey); err == nil && len(dec) > 0 && base64.RawURLEncoding.EncodeToString(dec) == t.PublicKey {
			pkBytes = dec
			flags |= pairFlagPKRaw
		}
	}

	sig := strings.TrimSpace(t.SignalURL)
	if sig != "" && sig != config.DefaultSignalURL {
		flags |= pairFlagCustomSignal
	}

	var buf bytes.Buffer
	buf.WriteString(PairBinaryMagic)
	buf.WriteByte(PairBinaryVersion)
	buf.WriteByte(flags)
	writeBinBytes(&buf, fpBytes)
	if flags&pairFlagHasPK != 0 {
		writeBinBytes(&buf, pkBytes)
	}
	writeBinBytes(&buf, []byte(t.Name))

	maxAddrs := min(len(t.Addrs), 16)
	buf.WriteByte(byte(maxAddrs))
	for i := 0; i < maxAddrs; i++ {
		writeBinAddr(&buf, t.Addrs[i])
	}
	if flags&pairFlagCustomSignal != 0 {
		writeBinBytes(&buf, []byte(sig))
	}
	return buf.Bytes(), nil
}

func DecodePairTicketBinary(raw []byte) (PairTicket, error) {
	if len(raw) < len(PairBinaryMagic)+2 || string(raw[:len(PairBinaryMagic)]) != PairBinaryMagic {
		return PairTicket{}, fmt.Errorf("%w: invalid binary header", ErrInvalidPairTicket)
	}
	r := bytes.NewReader(raw[len(PairBinaryMagic):])
	ver, err := r.ReadByte()
	if err != nil || ver != PairBinaryVersion {
		return PairTicket{}, fmt.Errorf("%w: unsupported binary version %d", ErrInvalidPairTicket, ver)
	}
	flags, err := r.ReadByte()
	if err != nil {
		return PairTicket{}, fmt.Errorf("%w: truncated flags", ErrInvalidPairTicket)
	}

	fpRaw, err := readBinBytes(r)
	if err != nil || len(fpRaw) == 0 {
		return PairTicket{}, fmt.Errorf("%w: invalid fingerprint", ErrInvalidPairTicket)
	}
	fp := string(fpRaw)
	if flags&pairFlagFPRaw != 0 {
		fp = base64.RawURLEncoding.EncodeToString(fpRaw)
	}

	var pk string
	if flags&pairFlagHasPK != 0 {
		pkRaw, err := readBinBytes(r)
		if err != nil {
			return PairTicket{}, fmt.Errorf("%w: invalid public key", ErrInvalidPairTicket)
		}
		if flags&pairFlagPKRaw != 0 {
			pk = base64.RawURLEncoding.EncodeToString(pkRaw)
		} else {
			pk = string(pkRaw)
		}
	}

	nameRaw, err := readBinBytes(r)
	if err != nil {
		return PairTicket{}, fmt.Errorf("%w: invalid name", ErrInvalidPairTicket)
	}

	addrCount, err := r.ReadByte()
	if err != nil {
		return PairTicket{}, fmt.Errorf("%w: invalid addr count", ErrInvalidPairTicket)
	}
	var addrs []string
	for i := 0; i < int(addrCount); i++ {
		a, err := readBinAddr(r)
		if err != nil {
			return PairTicket{}, fmt.Errorf("%w: invalid addr: %v", ErrInvalidPairTicket, err)
		}
		addrs = append(addrs, a)
	}

	sig := config.DefaultSignalURL
	if flags&pairFlagCustomSignal != 0 {
		sigRaw, err := readBinBytes(r)
		if err != nil {
			return PairTicket{}, fmt.Errorf("%w: invalid signal url", ErrInvalidPairTicket)
		}
		sig = string(sigRaw)
	}

	return PairTicket{
		Version:     PairVersion,
		Name:        string(nameRaw),
		Fingerprint: fp,
		PublicKey:   pk,
		Addrs:       addrs,
		SignalURL:   sig,
	}, nil
}

func DecodePairTicket(s string) (PairTicket, error) {
	if strings.HasPrefix(s, PairBinaryMagic) {
		return DecodePairTicketBinary([]byte(s))
	}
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
	if bytes.HasPrefix(raw, []byte(PairBinaryMagic)) {
		return DecodePairTicketBinary(raw)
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

func writeBinBytes(buf *bytes.Buffer, b []byte) {
	if len(b) > 255 {
		b = b[:255]
	}
	buf.WriteByte(byte(len(b)))
	buf.Write(b)
}

func readBinBytes(r *bytes.Reader) ([]byte, error) {
	n, err := r.ReadByte()
	if err != nil {
		return nil, err
	}
	out := make([]byte, int(n))
	if n > 0 {
		if _, err := r.Read(out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func writeBinAddr(buf *bytes.Buffer, addr string) {
	host, portStr, err := net.SplitHostPort(addr)
	if err == nil {
		if port, perr := strconv.Atoi(portStr); perr == nil && port >= 0 && port <= 65535 {
			if ip := net.ParseIP(host); ip != nil {
				if ip4 := ip.To4(); ip4 != nil {
					buf.WriteByte(4)
					buf.Write(ip4)
					var p [2]byte
					binary.BigEndian.PutUint16(p[:], uint16(port))
					buf.Write(p[:])
					return
				}
				if ip16 := ip.To16(); ip16 != nil {
					buf.WriteByte(6)
					buf.Write(ip16)
					var p [2]byte
					binary.BigEndian.PutUint16(p[:], uint16(port))
					buf.Write(p[:])
					return
				}
			}
		}
	}
	buf.WriteByte(0)
	writeBinBytes(buf, []byte(addr))
}

func readBinAddr(r *bytes.Reader) (string, error) {
	kind, err := r.ReadByte()
	if err != nil {
		return "", err
	}
	switch kind {
	case 4:
		var raw [6]byte
		if _, err := r.Read(raw[:]); err != nil {
			return "", err
		}
		ip := net.IP(raw[:4]).String()
		port := binary.BigEndian.Uint16(raw[4:6])
		return net.JoinHostPort(ip, strconv.Itoa(int(port))), nil
	case 6:
		var raw [18]byte
		if _, err := r.Read(raw[:]); err != nil {
			return "", err
		}
		ip := net.IP(raw[:16]).String()
		port := binary.BigEndian.Uint16(raw[16:18])
		return net.JoinHostPort(ip, strconv.Itoa(int(port))), nil
	case 0:
		b, err := readBinBytes(r)
		if err != nil {
			return "", err
		}
		return string(b), nil
	default:
		return "", fmt.Errorf("unknown addr type %d", kind)
	}
}
