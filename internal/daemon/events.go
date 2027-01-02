package daemon

import (
	"sync"
	"time"

	"fto/internal/transfer"
)

type EventType string

const (
	EventTransferProgress EventType = "transfer_progress"
	EventInboxUpdated     EventType = "inbox_updated"
	EventPeersUpdated     EventType = "peers_updated"
	EventDaemonStatus     EventType = "daemon_status"
	EventError            EventType = "error"
	EventTrustRequest     EventType = "trust_request"
)

type Event struct {
	Type      EventType `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Data      any       `json:"data"`
}

type TransferProgressEvent struct {
	ID               string  `json:"id"`
	Direction        string  `json:"direction"`
	PeerName         string  `json:"peer_name,omitempty"`
	FileName         string  `json:"file_name,omitempty"`
	State            string  `json:"state"`
	BytesTransferred int64   `json:"bytes_transferred"`
	TotalBytes       int64   `json:"total_bytes"`
	ResumedFrom      int64   `json:"resumed_from,omitempty"`
	SpeedBps         float64 `json:"speed_bps"`
	ETAMs            int64   `json:"eta_ms"`
	PathType         string  `json:"path_type,omitempty"`
	SHA256           string  `json:"sha256,omitempty"`
	SavedPath        string  `json:"saved_path,omitempty"`
	PayloadType      string  `json:"payload_type,omitempty"`
	MIMEType         string  `json:"mime_type,omitempty"`
	TextContent      string  `json:"text_content,omitempty"`
	PeerTrustTier    string  `json:"peer_trust_tier,omitempty"`
	ThumbnailB64     string  `json:"thumbnail_b64,omitempty"`
	ThumbnailMIME    string  `json:"thumbnail_mime,omitempty"`
	Error            string  `json:"error,omitempty"`
}

type TrustRequestEvent struct {
	PeerID      string `json:"peer_id"`
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
	PublicKey   string `json:"public_key,omitempty"`
	Action      string `json:"action"`
	Timestamp   int64  `json:"timestamp"`
}

type InboxUpdatedEvent struct {
	Items []InboxItem `json:"items"`
}

type PeersUpdatedEvent struct {
	Peers []PeerView `json:"peers"`
}

type ErrorEvent struct {
	Scope   string `json:"scope"`
	Message string `json:"message"`
}

type EventBus struct {
	mu     sync.RWMutex
	subs   map[uint64]chan Event
	nextID uint64
	closed bool
}

func NewEventBus() *EventBus {
	return &EventBus{
		subs: make(map[uint64]chan Event),
	}
}

func (b *EventBus) Subscribe() (<-chan Event, func()) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		ch := make(chan Event)
		close(ch)
		return ch, func() {}
	}
	b.nextID++
	id := b.nextID
	ch := make(chan Event, 64)
	b.subs[id] = ch
	b.mu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			b.mu.Lock()
			if c, ok := b.subs[id]; ok {
				delete(b.subs, id)
				close(c)
			}
			b.mu.Unlock()
		})
	}
	return ch, unsub
}

func (b *EventBus) Publish(ev Event) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.closed {
		return
	}
	for _, ch := range b.subs {
		select {
		case ch <- ev:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- ev:
			default:
			}
		}
	}
}

func (b *EventBus) Close() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	for id, ch := range b.subs {
		delete(b.subs, id)
		close(ch)
	}
	b.mu.Unlock()
}

func TransferStateString(s transfer.State) string {
	switch s {
	case transfer.StatePreparing:
		return "preparing"
	case transfer.StateWaitingForPeer:
		return "waiting_for_peer"
	case transfer.StateConnecting:
		return "connecting"
	case transfer.StateHandshaking:
		return "handshaking"
	case transfer.StateWaitingApproval:
		return "waiting_approval"
	case transfer.StateTransferring:
		return "transferring"
	case transfer.StateReconnecting:
		return "reconnecting"
	case transfer.StateResuming:
		return "resuming"
	case transfer.StateVerifying:
		return "verifying"
	case transfer.StateCompleted:
		return "completed"
	case transfer.StateRejected:
		return "rejected"
	case transfer.StateCancelled:
		return "cancelled"
	case transfer.StateError:
		return "error"
	default:
		return "unknown"
	}
}

func ProgressToEvent(id, direction, peerName string, p transfer.Progress) Event {
	ev := TransferProgressEvent{
		ID:               id,
		Direction:        direction,
		PeerName:         peerName,
		State:            TransferStateString(p.State),
		BytesTransferred: p.BytesTransferred,
		TotalBytes:       p.TotalBytes,
		ResumedFrom:      p.ResumedFrom,
		SpeedBps:         p.SpeedBytesPerSec,
		ETAMs:            p.ETA.Milliseconds(),
		PathType:         p.PathType.String(),
		SHA256:           p.SHA256,
		SavedPath:        p.SavedPath,
		TextContent:      p.TextContent,
	}
	if p.Manifest != nil {
		ev.FileName = p.Manifest.Name
		ev.PayloadType = string(p.Manifest.EffectivePayloadType())
		ev.MIMEType = p.Manifest.MIMEType
		if ev.TextContent == "" && p.Manifest.InlineText != "" {
			ev.TextContent = p.Manifest.InlineText
		}
		if p.State == transfer.StateWaitingApproval {
			ev.ThumbnailB64 = p.Manifest.ThumbnailB64
			ev.ThumbnailMIME = p.Manifest.ThumbnailMIME
		}
	}
	if p.Error != nil {
		ev.Error = p.Error.Error()
	}
	return Event{
		Type:      EventTransferProgress,
		Timestamp: time.Now().UTC(),
		Data:      ev,
	}
}
