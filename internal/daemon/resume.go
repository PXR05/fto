package daemon

import (
	"crypto/subtle"
	"errors"
	"sync"
	"time"

	"fto/internal/peers"
	"fto/internal/protocol"
	"fto/internal/transfer"
)

type resumeSlot struct {
	transferID      string
	peerFingerprint string
	destDir         string
	uiTransferID    string
	lastBytes       int64
	totalBytes      int64
	manifest        *protocol.Manifest
	expiresAt       time.Time
	timer           *time.Timer
}

const (
	defaultResumeGraceWindow = 60 * time.Second
	defaultResumeMaxAttempts = 5
	defaultResumeBackoffBase = 1 * time.Second
	defaultResumeBackoffMax  = 12 * time.Second
)

func (d *Daemon) forgetSeenTransfer(id string) {
	if id == "" {
		return
	}
	d.mu.Lock()
	delete(d.seenTransfers, id)
	d.mu.Unlock()
}

func (d *Daemon) matchResumeSlot(transferID, peerFP string) (slot *resumeSlot, found bool, fpMismatch bool) {
	if transferID == "" {
		return nil, false, false
	}
	now := time.Now()
	d.mu.Lock()
	defer d.mu.Unlock()
	s, ok := d.resumeSlots[transferID]
	if !ok {
		return nil, false, false
	}
	if now.After(s.expiresAt) {
		if s.timer != nil {
			s.timer.Stop()
		}
		delete(d.resumeSlots, transferID)
		return nil, false, false
	}
	if subtle.ConstantTimeCompare([]byte(s.peerFingerprint), []byte(peerFP)) != 1 {
		return nil, true, true
	}
	if s.timer != nil {
		s.timer.Stop()
	}
	delete(d.resumeSlots, transferID)
	return s, true, false
}

func (d *Daemon) parkResumeSlot(transferID, peerFP, destDir, uiTransferID, peerName string, tier peers.TrustTier, last transfer.Progress) {
	if transferID == "" {
		return
	}
	grace := d.resumeGraceWindow
	if grace <= 0 {
		grace = defaultResumeGraceWindow
	}
	var manifestCopy *protocol.Manifest
	if last.Manifest != nil {
		cp := *last.Manifest
		manifestCopy = &cp
	}
	slot := &resumeSlot{
		transferID:      transferID,
		peerFingerprint: peerFP,
		destDir:         destDir,
		uiTransferID:    uiTransferID,
		lastBytes:       last.BytesTransferred,
		totalBytes:      last.TotalBytes,
		manifest:        manifestCopy,
		expiresAt:       time.Now().Add(grace),
	}
	slot.timer = time.AfterFunc(grace, func() {
		d.mu.Lock()
		cur, ok := d.resumeSlots[transferID]
		if !ok || cur != slot {
			d.mu.Unlock()
			return
		}
		delete(d.resumeSlots, transferID)
		d.mu.Unlock()
		publishTransferProgress(d, uiTransferID, "receive", peerName, tier, transfer.Progress{
			State:            transfer.StateError,
			BytesTransferred: slot.lastBytes,
			TotalBytes:       slot.totalBytes,
			Manifest:         slot.manifest,
			Error:            errors.New("connection lost; resume window expired"),
		})
	})

	d.mu.Lock()
	if prev, ok := d.resumeSlots[transferID]; ok && prev.timer != nil {
		prev.timer.Stop()
	}
	d.resumeSlots[transferID] = slot
	delete(d.seenTransfers, transferID)
	d.mu.Unlock()
}

func (d *Daemon) clearResumeSlot(transferID string) {
	if transferID == "" {
		return
	}
	d.mu.Lock()
	if slot, ok := d.resumeSlots[transferID]; ok {
		if slot.timer != nil {
			slot.timer.Stop()
		}
		delete(d.resumeSlots, transferID)
	}
	d.mu.Unlock()
}

func publishTransferProgress(d *Daemon, uiID, direction, peerName string, tier peers.TrustTier, p transfer.Progress) {
	ev := ProgressToEvent(uiID, direction, peerName, p)
	if tp, ok := ev.Data.(TransferProgressEvent); ok && tier != "" {
		tp.PeerTrustTier = string(tier)
		ev.Data = tp
	}
	d.events.Publish(ev)
}

type resumeAwareReporter struct {
	mu           sync.Mutex
	d            *Daemon
	uiID         string
	direction    string
	peerName     string
	tier         peers.TrustTier
	holdErrors   bool
	lastProgress transfer.Progress
	heldError    *transfer.Progress
}

func (r *resumeAwareReporter) setUIID(id string) {
	r.mu.Lock()
	r.uiID = id
	r.mu.Unlock()
}

func (r *resumeAwareReporter) getUIID() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.uiID
}

func (r *resumeAwareReporter) setHoldErrors(hold bool) {
	r.mu.Lock()
	r.holdErrors = hold
	r.mu.Unlock()
}

func (r *resumeAwareReporter) snapshotLast() (transfer.Progress, *transfer.Progress) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastProgress, r.heldError
}

func (r *resumeAwareReporter) clearHeldError() {
	r.mu.Lock()
	r.heldError = nil
	r.mu.Unlock()
}

func (r *resumeAwareReporter) Report(p transfer.Progress) {
	r.mu.Lock()
	if p.BytesTransferred > 0 || r.lastProgress.BytesTransferred == 0 {
		if p.BytesTransferred > 0 || p.TotalBytes > 0 || p.Manifest != nil {
			r.lastProgress = p
		}
	}
	if p.State == transfer.StateError && r.holdErrors && transfer.IsRetriableTransportError(p.Error) {
		cp := p
		r.heldError = &cp
		r.mu.Unlock()
		return
	}
	uiID := r.uiID
	r.mu.Unlock()
	publishTransferProgress(r.d, uiID, r.direction, r.peerName, r.tier, p)
}

func (r *resumeAwareReporter) publishDirect(p transfer.Progress) {
	r.mu.Lock()
	uiID := r.uiID
	r.mu.Unlock()
	publishTransferProgress(r.d, uiID, r.direction, r.peerName, r.tier, p)
}
