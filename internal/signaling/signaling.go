package signaling

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

const (
	TicketVersion = 2
	OfferPrefix   = "fto:"
	AnswerPrefix  = "fta:"

	codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
)

var (
	ErrInvalidTicket   = errors.New("invalid signaling ticket")
	ErrSessionNotFound = errors.New("session not found")
	ErrSessionConflict = errors.New("session already exists")
)

type Offer struct {
	Version     int      `json:"v"`
	Token       string   `json:"t"`
	Fingerprint string   `json:"fp"`
	Direct      []string `json:"d,omitempty"`
	Ufrag       string   `json:"u,omitempty"`
	Pwd         string   `json:"p,omitempty"`
	Candidates  []string `json:"c,omitempty"`
}

type Answer struct {
	Version     int      `json:"v"`
	Fingerprint string   `json:"fp"`
	Ufrag       string   `json:"u"`
	Pwd         string   `json:"p"`
	Candidates  []string `json:"c,omitempty"`
}

type Signaler interface {
	PublishOffer(ctx context.Context, code string, offer *Offer) error
	FetchOffer(ctx context.Context, code string) (*Offer, error)
	PublishAnswer(ctx context.Context, code string, answer *Answer) error
	WaitAnswer(ctx context.Context, code string) (*Answer, error)
	Close() error
}

var similarPairs = [][2]byte{
	{'R', 'N'},
	{'V', 'W'},
	{'U', 'V'},
	{'M', 'N'},
	{'B', '8'},
	{'S', '5'},
	{'Z', '2'},
	{'G', '6'},
	{'G', 'C'},
	{'3', '8'},
	{'P', 'R'},
	{'E', 'F'},
	{'T', '7'},
	{'A', '4'},
}

func isSimilarPair(a, b byte) bool {
	if a == b {
		return true
	}
	for _, p := range similarPairs {
		if (a == p[0] && b == p[1]) || (a == p[1] && b == p[0]) {
			return true
		}
	}
	return false
}

func GenerateCode() string {
	out := make([]byte, 9)
	out[4] = '-'
	var prev byte
	var b [1]byte
	for i := range 8 {
		var ch byte
		for {
			_, _ = rand.Read(b[:])
			ch = codeAlphabet[int(b[0])%len(codeAlphabet)]
			if prev == 0 || !isSimilarPair(prev, ch) {
				break
			}
		}
		if i < 4 {
			out[i] = ch
		} else {
			out[i+1] = ch
		}
		prev = ch
	}
	return string(out)
}

func NormalizeCode(code string) string {
	s := strings.ToLower(strings.TrimSpace(code))
	if s == "" || strings.HasPrefix(s, OfferPrefix) || strings.HasPrefix(s, AnswerPrefix) {
		return s
	}
	var compact strings.Builder
	compact.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '-' || c == ' ' {
			continue
		}
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			compact.WriteByte(c)
		} else {
			return s
		}
	}
	if compact.Len() == 8 {
		raw := compact.String()
		return raw[:4] + "-" + raw[4:]
	}
	return s
}

func IsOfferTicket(s string) bool {
	return strings.HasPrefix(strings.TrimSpace(s), OfferPrefix)
}

func IsAnswerTicket(s string) bool {
	return strings.HasPrefix(strings.TrimSpace(s), AnswerPrefix)
}

func EncodeOffer(offer *Offer) (string, error) {
	if offer == nil {
		return "", fmt.Errorf("%w: nil offer", ErrInvalidTicket)
	}
	o := *offer
	if o.Version == 0 {
		o.Version = TicketVersion
	}
	if err := validateOffer(&o); err != nil {
		return "", err
	}

	tok, err := base64.RawURLEncoding.DecodeString(o.Token)
	if err != nil {
		return "", fmt.Errorf("%w: invalid token", ErrInvalidTicket)
	}
	fp, err := base64.RawURLEncoding.DecodeString(o.Fingerprint)
	if err != nil {
		return "", fmt.Errorf("%w: invalid fingerprint", ErrInvalidTicket)
	}

	var buf bytes.Buffer
	buf.WriteByte(TicketVersion)
	buf.WriteByte(byte(len(tok)))
	buf.Write(tok)
	buf.WriteByte(byte(len(fp)))
	buf.Write(fp)
	writeString(&buf, o.Ufrag)
	writeString(&buf, o.Pwd)

	buf.WriteByte(byte(len(o.Direct)))
	for _, d := range o.Direct {
		if err := writeEndpoint(&buf, d, 0); err != nil {
			return "", fmt.Errorf("%w: direct addr %q: %v", ErrInvalidTicket, d, err)
		}
	}

	var packedCands int
	var candBuf bytes.Buffer
	for _, c := range o.Candidates {
		if err := writeCandidate(&candBuf, c); err == nil {
			packedCands++
		}
	}
	buf.WriteByte(byte(packedCands))
	buf.Write(candBuf.Bytes())

	return OfferPrefix + base64.RawURLEncoding.EncodeToString(buf.Bytes()), nil
}

func DecodeOffer(ticket string) (*Offer, error) {
	raw, err := decodePayload(ticket, OfferPrefix)
	if err != nil {
		return nil, err
	}
	r := bytes.NewReader(raw)
	ver, err := r.ReadByte()
	if err != nil || ver != TicketVersion {
		return nil, fmt.Errorf("%w: unsupported version %d", ErrInvalidTicket, ver)
	}
	tok, err := readBytes(r)
	if err != nil {
		return nil, err
	}
	fp, err := readBytes(r)
	if err != nil {
		return nil, err
	}
	ufrag, err := readString(r)
	if err != nil {
		return nil, err
	}
	pwd, err := readString(r)
	if err != nil {
		return nil, err
	}

	directCount, err := r.ReadByte()
	if err != nil {
		return nil, fmt.Errorf("%w: truncated direct count", ErrInvalidTicket)
	}
	var direct []string
	for i := 0; i < int(directCount); i++ {
		addr, _, err := readEndpoint(r)
		if err != nil {
			return nil, err
		}
		direct = append(direct, addr)
	}

	candCount, err := r.ReadByte()
	if err != nil {
		return nil, fmt.Errorf("%w: truncated candidate count", ErrInvalidTicket)
	}
	var cands []string
	for i := 0; i < int(candCount); i++ {
		cand, err := readCandidate(r, i+1)
		if err != nil {
			return nil, err
		}
		cands = append(cands, cand)
	}

	o := &Offer{
		Version:     int(ver),
		Token:       base64.RawURLEncoding.EncodeToString(tok),
		Fingerprint: base64.RawURLEncoding.EncodeToString(fp),
		Direct:      direct,
		Ufrag:       ufrag,
		Pwd:         pwd,
		Candidates:  cands,
	}
	if err := validateOffer(o); err != nil {
		return nil, err
	}
	return o, nil
}

func EncodeAnswer(answer *Answer) (string, error) {
	if answer == nil {
		return "", fmt.Errorf("%w: nil answer", ErrInvalidTicket)
	}
	a := *answer
	if a.Version == 0 {
		a.Version = TicketVersion
	}
	if err := validateAnswer(&a); err != nil {
		return "", err
	}

	fp, err := base64.RawURLEncoding.DecodeString(a.Fingerprint)
	if err != nil {
		return "", fmt.Errorf("%w: invalid fingerprint", ErrInvalidTicket)
	}

	var buf bytes.Buffer
	buf.WriteByte(TicketVersion)
	buf.WriteByte(byte(len(fp)))
	buf.Write(fp)
	writeString(&buf, a.Ufrag)
	writeString(&buf, a.Pwd)

	var packedCands int
	var candBuf bytes.Buffer
	for _, c := range a.Candidates {
		if err := writeCandidate(&candBuf, c); err == nil {
			packedCands++
		}
	}
	buf.WriteByte(byte(packedCands))
	buf.Write(candBuf.Bytes())

	return AnswerPrefix + base64.RawURLEncoding.EncodeToString(buf.Bytes()), nil
}

func DecodeAnswer(ticket string) (*Answer, error) {
	raw, err := decodePayload(ticket, AnswerPrefix)
	if err != nil {
		return nil, err
	}
	r := bytes.NewReader(raw)
	ver, err := r.ReadByte()
	if err != nil || ver != TicketVersion {
		return nil, fmt.Errorf("%w: unsupported version %d", ErrInvalidTicket, ver)
	}
	fp, err := readBytes(r)
	if err != nil {
		return nil, err
	}
	ufrag, err := readString(r)
	if err != nil {
		return nil, err
	}
	pwd, err := readString(r)
	if err != nil {
		return nil, err
	}
	candCount, err := r.ReadByte()
	if err != nil {
		return nil, fmt.Errorf("%w: truncated candidate count", ErrInvalidTicket)
	}
	var cands []string
	for i := 0; i < int(candCount); i++ {
		cand, err := readCandidate(r, i+1)
		if err != nil {
			return nil, err
		}
		cands = append(cands, cand)
	}

	a := &Answer{
		Version:     int(ver),
		Fingerprint: base64.RawURLEncoding.EncodeToString(fp),
		Ufrag:       ufrag,
		Pwd:         pwd,
		Candidates:  cands,
	}
	if err := validateAnswer(a); err != nil {
		return nil, err
	}
	return a, nil
}

func validateOffer(o *Offer) error {
	if o.Version != TicketVersion {
		return fmt.Errorf("%w: unsupported version %d", ErrInvalidTicket, o.Version)
	}
	if o.Token == "" {
		return fmt.Errorf("%w: missing token", ErrInvalidTicket)
	}
	if o.Fingerprint == "" {
		return fmt.Errorf("%w: missing fingerprint", ErrInvalidTicket)
	}
	if len(o.Direct) == 0 && (o.Ufrag == "" || o.Pwd == "") {
		return fmt.Errorf("%w: offer must contain direct addresses or ICE credentials", ErrInvalidTicket)
	}
	return nil
}

func validateAnswer(a *Answer) error {
	if a.Version != TicketVersion {
		return fmt.Errorf("%w: unsupported version %d", ErrInvalidTicket, a.Version)
	}
	if a.Fingerprint == "" {
		return fmt.Errorf("%w: missing fingerprint", ErrInvalidTicket)
	}
	if a.Ufrag == "" || a.Pwd == "" {
		return fmt.Errorf("%w: missing ICE credentials", ErrInvalidTicket)
	}
	return nil
}

func decodePayload(ticket, prefix string) ([]byte, error) {
	s := strings.TrimSpace(ticket)
	if !strings.HasPrefix(s, prefix) {
		return nil, fmt.Errorf("%w: expected prefix %q", ErrInvalidTicket, prefix)
	}
	payload := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, strings.TrimPrefix(s, prefix))

	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: base64 decode: %v", ErrInvalidTicket, err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("%w: empty payload", ErrInvalidTicket)
	}
	return raw, nil
}

func writeString(buf *bytes.Buffer, s string) {
	buf.WriteByte(byte(len(s)))
	buf.WriteString(s)
}

func readString(r *bytes.Reader) (string, error) {
	b, err := readBytes(r)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func readBytes(r *bytes.Reader) ([]byte, error) {
	n, err := r.ReadByte()
	if err != nil {
		return nil, fmt.Errorf("%w: truncated length", ErrInvalidTicket)
	}
	b := make([]byte, n)
	if n > 0 {
		if _, err := r.Read(b); err != nil {
			return nil, fmt.Errorf("%w: truncated bytes", ErrInvalidTicket)
		}
	}
	return b, nil
}

func writeEndpoint(buf *bytes.Buffer, hostPort string, candType byte) error {
	host, portStr, err := net.SplitHostPort(hostPort)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("invalid ip %q", host)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 0 || port > 65535 {
		return fmt.Errorf("invalid port %q", portStr)
	}
	flags := candType & 0x03
	if ip4 := ip.To4(); ip4 != nil {
		buf.WriteByte(flags)
		buf.Write(ip4)
	} else {
		buf.WriteByte(flags | 0x04)
		buf.Write(ip.To16())
	}
	var p [2]byte
	binary.BigEndian.PutUint16(p[:], uint16(port))
	buf.Write(p[:])
	return nil
}

func readEndpoint(r *bytes.Reader) (string, byte, error) {
	flags, err := r.ReadByte()
	if err != nil {
		return "", 0, fmt.Errorf("%w: truncated endpoint flags", ErrInvalidTicket)
	}
	candType := flags & 0x03
	isV6 := flags&0x04 != 0
	ipLen := 4
	if isV6 {
		ipLen = 16
	}
	ipBytes := make([]byte, ipLen)
	if _, err := r.Read(ipBytes); err != nil {
		return "", 0, fmt.Errorf("%w: truncated endpoint ip", ErrInvalidTicket)
	}
	var p [2]byte
	if _, err := r.Read(p[:]); err != nil {
		return "", 0, fmt.Errorf("%w: truncated endpoint port", ErrInvalidTicket)
	}
	port := binary.BigEndian.Uint16(p[:])
	ip := net.IP(ipBytes)
	return net.JoinHostPort(ip.String(), strconv.Itoa(int(port))), candType, nil
}

func writeCandidate(buf *bytes.Buffer, raw string) error {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "candidate:")
	fields := strings.Fields(s)
	if len(fields) < 8 {
		return fmt.Errorf("unsupported candidate %q", raw)
	}
	if !strings.EqualFold(fields[2], "udp") {
		return fmt.Errorf("non-udp candidate")
	}
	host := fields[4]
	port := fields[5]
	var candType byte
	switch fields[7] {
	case "host":
		candType = 0
	case "srflx":
		candType = 1
	case "relay":
		candType = 2
	default:
		return fmt.Errorf("unsupported candidate type %q", fields[7])
	}
	return writeEndpoint(buf, net.JoinHostPort(host, port), candType)
}

func readCandidate(r *bytes.Reader, foundation int) (string, error) {
	addr, candType, err := readEndpoint(r)
	if err != nil {
		return "", err
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", err
	}
	switch candType {
	case 1:
		return fmt.Sprintf("%d 1 udp 1686052607 %s %s typ srflx raddr 0.0.0.0 rport 0", foundation, host, port), nil
	case 2:
		return fmt.Sprintf("%d 1 udp 16777215 %s %s typ relay raddr 0.0.0.0 rport 0", foundation, host, port), nil
	default:
		return fmt.Sprintf("%d 1 udp 2122260223 %s %s typ host", foundation, host, port), nil
	}
}
