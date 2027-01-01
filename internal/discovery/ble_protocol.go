package discovery

import (
	"context"
	"encoding/hex"
	"sync"
	"time"

	"fto/internal/crypto"
)

const (
	BLEServiceUUID        = "0000f700-0000-1000-8000-00805f9b34fb"
	BLEServiceUUID16       = uint16(0xf700)
	BLEBeaconBytes         = 8
	BLEBeaconRotatePeriod  = 15 * time.Minute
	AndroidWifiDirectGOIP  = "192.168.49.1"
)

func EncodeBLEBeaconPayload(fpBytes []byte, now time.Time) []byte {
	if len(fpBytes) == 0 {
		return nil
	}
	tok := crypto.ComputeBLEBeacon(fpBytes, now)
	out := make([]byte, BLEBeaconBytes)
	copy(out, tok[:])
	return out
}

func DecodeBLEBeaconPayload(data []byte) ([BLEBeaconBytes]byte, bool) {
	var out [BLEBeaconBytes]byte
	if len(data) < BLEBeaconBytes {
		return out, false
	}
	copy(out[:], data[:BLEBeaconBytes])
	return out, true
}

type BLEAdapter interface {
	Available() (bool, string)
	StartAdvertise(ctx context.Context, serviceUUID string, payload []byte) error
	StopAdvertise() error
	StartScan(ctx context.Context, serviceUUID string, onServiceData func(data []byte, remoteAddr string)) error
	Close() error
}

type P2PBootstrap interface {
	Available() (bool, string)
	TryConnect(ctx context.Context, peerFP string, quicPort int, provider *BLEProvider) error
}

type BLEManager struct {
	adapter  BLEAdapter
	p2p      P2PBootstrap
	provider *BLEProvider
	nowFunc  func() time.Time
	rotate   time.Duration

	mu     sync.Mutex
	cancel context.CancelFunc
}

func NewBLEManager(adapter BLEAdapter, p2p P2PBootstrap, provider *BLEProvider) *BLEManager {
	return &BLEManager{
		adapter:  adapter,
		p2p:      p2p,
		provider: provider,
		nowFunc:  time.Now,
		rotate:   BLEBeaconRotatePeriod,
	}
}

func (m *BLEManager) Status() (bool, string) {
	if m.adapter == nil {
		return false, "Bluetooth adapter unavailable"
	}
	return m.adapter.Available()
}

func (m *BLEManager) Start(parent context.Context) error {
	if m.adapter == nil {
		return nil
	}
	ok, _ := m.adapter.Available()
	if !ok {
		return nil
	}
	ctx, cancel := context.WithCancel(parent)
	m.mu.Lock()
	m.cancel = cancel
	m.mu.Unlock()

	if err := m.adapter.StartScan(ctx, BLEServiceUUID, m.handleServiceData); err != nil {
		cancel()
		return err
	}

	if len(m.provider.opts.LocalFingerprint) > 0 {
		m.advertiseNow(ctx)
		go m.rotateLoop(ctx)
	}
	return nil
}

func (m *BLEManager) advertiseNow(ctx context.Context) {
	payload := EncodeBLEBeaconPayload(m.provider.opts.LocalFingerprint, m.nowFunc())
	if len(payload) != BLEBeaconBytes {
		return
	}
	_ = m.adapter.StopAdvertise()
	_ = m.adapter.StartAdvertise(ctx, BLEServiceUUID, payload)
}

func (m *BLEManager) rotateLoop(ctx context.Context) {
	period := m.rotate
	if period <= 0 {
		period = BLEBeaconRotatePeriod
	}
	ticker := time.NewTicker(period)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = m.adapter.StopAdvertise()
			return
		case <-ticker.C:
			m.advertiseNow(ctx)
		}
	}
}

func (m *BLEManager) handleServiceData(data []byte, _ string) {
	tok, ok := DecodeBLEBeaconPayload(data)
	if !ok || m.provider == nil || m.provider.opts.SavedFingerprints == nil {
		return
	}
	fpList := m.provider.opts.SavedFingerprints()
	if len(fpList) == 0 {
		return
	}
	hexTok := hex.EncodeToString(tok[:])
	matchedFP, matched := crypto.MatchBLEBeaconHex(hexTok, fpList, m.nowFunc())
	if !matched {
		return
	}
	m.provider.MarkPeerSeen(matchedFP, "ble")
	if m.p2p != nil && m.provider.opts.QUICPort > 0 {
		go func() {
			pctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = m.p2p.TryConnect(pctx, matchedFP, m.provider.opts.QUICPort, m.provider)
		}()
	}
}

func (m *BLEManager) Close() error {
	m.mu.Lock()
	cancel := m.cancel
	m.cancel = nil
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if m.adapter != nil {
		_ = m.adapter.StopAdvertise()
		return m.adapter.Close()
	}
	return nil
}
