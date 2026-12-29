package transfer

import (
	"errors"
	"sync"
	"time"

	"fto/internal/protocol"
	"fto/internal/transport"
)

var (
	ErrTransferRejected   = errors.New("transfer rejected by receiver")
	ErrInvalidToken       = errors.New("session token mismatch")
	ErrChecksumMismatch   = errors.New("SHA-256 checksum mismatch")
	ErrOptimisticRejected = errors.New("optimistic_rejected")
)

type State int

const (
	StatePreparing State = iota
	StateWaitingForPeer
	StateConnecting
	StateHandshaking
	StateWaitingApproval
	StateTransferring
	StateVerifying
	StateCompleted
	StateRejected
	StateCancelled
	StateError
)

func (s State) IsTerminal() bool {
	switch s {
	case StateCompleted, StateRejected, StateCancelled, StateError:
		return true
	default:
		return false
	}
}

type Progress struct {
	State            State
	BytesTransferred int64
	TotalBytes       int64
	ResumedFrom      int64
	SpeedBytesPerSec float64
	ETA              time.Duration
	PathType         transport.PathType
	Manifest         *protocol.Manifest
	SHA256           string
	SavedPath        string
	TextContent      string
	Error            error
}

func (p Progress) Percent() float64 {
	if p.TotalBytes <= 0 {
		if p.State == StateCompleted {
			return 1.0
		}
		return 0
	}
	v := float64(p.BytesTransferred) / float64(p.TotalBytes)
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

type Result struct {
	Manifest         protocol.Manifest
	BytesTransferred int64
	ResumedFrom      int64
	SHA256           string
	SavedPath        string
	TextContent      string
	PathType         transport.PathType
	Duration         time.Duration
}

type Reporter interface {
	Report(p Progress)
}

type ChannelReporter struct {
	ch       chan Progress
	mu       sync.Mutex
	lastTick time.Time
	lastStat State
	interval time.Duration
}

func NewChannelReporter(ch chan Progress) *ChannelReporter {
	return &ChannelReporter{
		ch:       ch,
		interval: 75 * time.Millisecond,
	}
}

func (r *ChannelReporter) Report(p Progress) {
	if r == nil || r.ch == nil {
		return
	}
	now := time.Now()
	r.mu.Lock()
	isSameTick := p.State == StateTransferring && r.lastStat == StateTransferring
	if isSameTick && now.Sub(r.lastTick) < r.interval {
		r.mu.Unlock()
		return
	}
	r.lastTick = now
	r.lastStat = p.State
	r.mu.Unlock()

	if p.State == StateTransferring {

		select {
		case r.ch <- p:
		default:
			select {
			case <-r.ch:
			default:
			}
			select {
			case r.ch <- p:
			default:
			}
		}
		return
	}

	r.ch <- p
}

type SpeedTracker struct {
	startTime   time.Time
	lastTime    time.Time
	startBytes  int64
	lastBytes   int64
	ewmaSpeed   float64
	initialized bool
}

func NewSpeedTracker(initialOffset int64) *SpeedTracker {
	now := time.Now()
	return &SpeedTracker{
		startTime:  now,
		lastTime:   now,
		startBytes: initialOffset,
		lastBytes:  initialOffset,
	}
}

func (t *SpeedTracker) Update(currentBytes, totalBytes int64) (float64, time.Duration) {
	now := time.Now()
	dt := now.Sub(t.lastTime).Seconds()
	if dt >= 0.05 {
		inst := float64(currentBytes-t.lastBytes) / dt
		if inst < 0 {
			inst = 0
		}
		if !t.initialized {
			t.ewmaSpeed = inst
			t.initialized = true
		} else {
			t.ewmaSpeed = 0.35*inst + 0.65*t.ewmaSpeed
		}
		t.lastTime = now
		t.lastBytes = currentBytes
	}

	speed := t.ewmaSpeed
	if speed <= 0 {
		elapsed := now.Sub(t.startTime).Seconds()
		if elapsed > 0 && currentBytes > t.startBytes {
			speed = float64(currentBytes-t.startBytes) / elapsed
		}
	}

	var eta time.Duration
	if speed > 0 && totalBytes > currentBytes {
		eta = time.Duration(float64(totalBytes-currentBytes)/speed) * time.Second
	}
	return speed, eta
}
