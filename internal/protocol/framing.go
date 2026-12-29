package protocol

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const MaxFrameSize = 1 << 20

type MessageType string

const (
	MsgHello        MessageType = "hello"
	MsgAccept       MessageType = "accept"
	MsgReject       MessageType = "reject"
	MsgResumeAck    MessageType = "resume_ack"
	MsgComplete     MessageType = "complete"
	MsgAck          MessageType = "ack"
	MsgCancel       MessageType = "cancel"
	MsgError        MessageType = "error"
	MsgTrustControl MessageType = "trust_control"
)

type Envelope struct {
	Type    MessageType     `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

func (e *Envelope) Decode(dst any) error {
	if len(e.Payload) == 0 {
		return nil
	}
	return json.Unmarshal(e.Payload, dst)
}

type HelloPayload struct {
	Token      string   `json:"token"`
	Manifest   Manifest `json:"manifest"`
	Optimistic bool     `json:"optimistic,omitempty"`
}

const (
	TrustActionRequest = "trust_request"
	TrustActionAccept  = "trust_accept"
	TrustActionDecline = "trust_decline"
	TrustActionRevoke  = "trust_revoke"
)

type TrustControlPayload struct {
	Action        string `json:"action"`
	FromPeerID    string `json:"from_peer_id"`
	FromName      string `json:"from_name,omitempty"`
	FromPublicKey string `json:"from_public_key,omitempty"`
	ToPeerID      string `json:"to_peer_id"`
	Timestamp     int64  `json:"timestamp"`
	Signature     string `json:"signature,omitempty"`
}

func TrustControlSigningBytes(p TrustControlPayload) []byte {
	return []byte(fmt.Sprintf("fto-trust-v1|%s|%s|%s|%s|%d", p.Action, p.FromPeerID, p.ToPeerID, p.FromName, p.Timestamp))
}

type AcceptPayload struct {
	ResumeOffset  int64  `json:"resume_offset,omitempty"`
	PartialSHA256 string `json:"partial_sha256,omitempty"`
}

type RejectPayload struct {
	Reason string `json:"reason,omitempty"`
}

type ResumeAckPayload struct {
	Offset int64 `json:"offset"`
}

type CompletePayload struct {
	BytesSent int64  `json:"bytes_sent"`
	SHA256    string `json:"sha256"`
}

type AckPayload struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

type ErrorPayload struct {
	Message string `json:"message"`
}

var (
	ErrFrameTooLarge = errors.New("control frame exceeds maximum size")
)

func WriteFrame(w io.Writer, msgType MessageType, payload any) error {
	var rawPayload json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("marshal %s payload: %w", msgType, err)
		}
		rawPayload = b
	}
	env := Envelope{
		Type:    msgType,
		Payload: rawPayload,
	}
	data, err := json.Marshal(&env)
	if err != nil {
		return fmt.Errorf("marshal %s envelope: %w", msgType, err)
	}
	if len(data) > MaxFrameSize {
		return fmt.Errorf("%w: %d bytes", ErrFrameTooLarge, len(data))
	}

	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(len(data)))
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func ReadFrame(r io.Reader) (*Envelope, error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	length := binary.BigEndian.Uint32(header[:])
	if length == 0 {
		return nil, errors.New("empty control frame")
	}
	if length > MaxFrameSize {
		return nil, fmt.Errorf("%w: %d bytes", ErrFrameTooLarge, length)
	}

	data := make([]byte, length)
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, err
	}
	var env Envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, fmt.Errorf("unmarshal control frame: %w", err)
	}
	return &env, nil
}
