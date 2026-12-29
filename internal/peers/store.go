package peers

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrPeerNotFound  = errors.New("peer not found")
	ErrAmbiguousPeer = errors.New("ambiguous peer prefix")
)

type TrustTier string

const (
	TierSelf    TrustTier = "self"
	TierTrusted TrustTier = "trusted"
	TierAsk     TrustTier = "ask"
)

func NormalizeTrustTier(v string) (TrustTier, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case string(TierSelf):
		return TierSelf, true
	case string(TierTrusted):
		return TierTrusted, true
	case string(TierAsk):
		return TierAsk, true
	default:
		return "", false
	}
}

type TrustState string

const (
	StateMutual          TrustState = "mutual"
	StatePendingOutbound TrustState = "pending_outbound"
	StatePendingInbound  TrustState = "pending_inbound"
)

type Peer struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Fingerprint string     `json:"fingerprint"`
	PublicKey   string     `json:"public_key,omitempty"`
	LastAddrs   []string   `json:"last_addrs,omitempty"`
	Trusted     bool       `json:"trusted"`
	AutoAccept  bool       `json:"auto_accept"`
	TrustTier   TrustTier  `json:"trust_tier,omitempty"`
	TrustState  TrustState `json:"trust_state,omitempty"`
	AddedAt     time.Time  `json:"added_at"`
	LastSeen    time.Time  `json:"last_seen"`
}

func (p Peer) EffectiveTrustTier() TrustTier {
	if t, ok := NormalizeTrustTier(string(p.TrustTier)); ok {
		return t
	}
	if p.AutoAccept {
		return TierTrusted
	}
	return TierAsk
}

func (p Peer) EffectiveTrustState() TrustState {
	switch p.TrustState {
	case StateMutual, StatePendingOutbound, StatePendingInbound:
		return p.TrustState
	}
	if p.Trusted {
		return StateMutual
	}
	return StatePendingOutbound
}

type Store struct {
	path  string
	mu    sync.RWMutex
	peers map[string]Peer
}

func Open(path string) (*Store, error) {
	s := &Store{
		path:  path,
		peers: make(map[string]Peer),
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, fmt.Errorf("read peers store: %w", err)
	}
	var list []Peer
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("parse peers store: %w", err)
	}
	for _, p := range list {
		if p.ID == "" {
			p.ID = p.Fingerprint
		}
		if p.ID == "" {
			continue
		}
		p.TrustTier = p.EffectiveTrustTier()
		p.TrustState = p.EffectiveTrustState()
		p.Trusted = p.TrustState == StateMutual
		p.AutoAccept = p.TrustTier == TierSelf || p.TrustTier == TierTrusted
		s.peers[p.ID] = p
	}
	return s, nil
}

func (s *Store) List() []Peer {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Peer, 0, len(s.peers))
	for _, p := range s.peers {
		out = append(out, clonePeer(p))
	}
	sort.Slice(out, func(i, j int) bool {
		ni, nj := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if ni != nj {
			return ni < nj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (s *Store) Get(idOrName string) (Peer, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, err := s.findLocked(idOrName)
	if err != nil {
		return Peer{}, false
	}
	return clonePeer(p), true
}

func (s *Store) GetByFingerprint(fp string) (Peer, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.peers {
		if p.Fingerprint == fp {
			return clonePeer(p), true
		}
	}
	return Peer{}, false
}

func (s *Store) Upsert(p Peer) error {
	if p.Fingerprint == "" && p.ID == "" {
		return errors.New("peer requires id or fingerprint")
	}
	if p.ID == "" {
		p.ID = p.Fingerprint
	}
	if p.Fingerprint == "" {
		p.Fingerprint = p.ID
	}
	if strings.TrimSpace(p.Name) == "" {
		p.Name = shortID(p.ID)
	}
	if p.AddedAt.IsZero() {
		p.AddedAt = time.Now().UTC()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.peers[p.ID]; ok {
		if p.PublicKey == "" {
			p.PublicKey = existing.PublicKey
		}
		if len(p.LastAddrs) == 0 {
			p.LastAddrs = existing.LastAddrs
		}
		if p.LastSeen.IsZero() {
			p.LastSeen = existing.LastSeen
		}
		if !existing.AddedAt.IsZero() {
			p.AddedAt = existing.AddedAt
		}
		if p.TrustTier == "" && existing.TrustTier != "" {
			p.TrustTier = existing.TrustTier
		}
		if p.TrustState == "" && existing.TrustState != "" {
			p.TrustState = existing.TrustState
		}
	}
	if p.TrustState == "" {
		if p.Trusted {
			p.TrustState = StateMutual
		} else {
			p.TrustState = StatePendingOutbound
		}
	}
	p.Trusted = p.TrustState == StateMutual
	if p.TrustTier == "" {
		if p.AutoAccept {
			p.TrustTier = TierTrusted
		} else {
			p.TrustTier = TierAsk
		}
	}
	p.AutoAccept = p.TrustTier == TierSelf || p.TrustTier == TierTrusted
	p.LastAddrs = dedupeStrings(p.LastAddrs)
	s.peers[p.ID] = clonePeer(p)
	return s.saveLocked()
}

func (s *Store) Remove(idOrName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.findLocked(idOrName)
	if err != nil {
		return err
	}
	delete(s.peers, p.ID)
	return s.saveLocked()
}

func (s *Store) UpdateLastSeen(id string, addrs []string, t time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.peers[id]
	if !ok {
		return ErrPeerNotFound
	}
	if t.IsZero() {
		t = time.Now().UTC()
	}
	p.LastSeen = t.UTC()
	if len(addrs) > 0 {
		merged := append(append([]string{}, addrs...), p.LastAddrs...)
		merged = dedupeStrings(merged)
		if len(merged) > 8 {
			merged = merged[:8]
		}
		p.LastAddrs = merged
	}
	s.peers[id] = p
	return s.saveLocked()
}

func (s *Store) SetAutoAccept(idOrName string, auto bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.findLocked(idOrName)
	if err != nil {
		return err
	}
	p.AutoAccept = auto
	if auto {
		if p.EffectiveTrustTier() != TierSelf {
			p.TrustTier = TierTrusted
		}
	} else {
		p.TrustTier = TierAsk
	}
	s.peers[p.ID] = p
	return s.saveLocked()
}

func (s *Store) SetTrustTier(idOrName string, tier TrustTier) error {
	norm, ok := NormalizeTrustTier(string(tier))
	if !ok {
		return fmt.Errorf("invalid trust tier %q", tier)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.findLocked(idOrName)
	if err != nil {
		return err
	}
	p.TrustTier = norm
	p.AutoAccept = norm == TierSelf || norm == TierTrusted
	s.peers[p.ID] = p
	return s.saveLocked()
}

func (s *Store) SetTrustState(idOrName string, state TrustState) error {
	switch state {
	case StateMutual, StatePendingOutbound, StatePendingInbound:
	default:
		return fmt.Errorf("invalid trust state %q", state)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.findLocked(idOrName)
	if err != nil {
		return err
	}
	p.TrustState = state
	p.Trusted = state == StateMutual
	s.peers[p.ID] = p
	return s.saveLocked()
}

func (s *Store) UpdateName(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.peers[id]
	if !ok {
		return ErrPeerNotFound
	}
	if p.Name == name {
		return nil
	}
	p.Name = name
	s.peers[id] = p
	return s.saveLocked()
}

func (s *Store) findLocked(idOrName string) (Peer, error) {
	q := strings.TrimSpace(idOrName)
	if q == "" {
		return Peer{}, ErrPeerNotFound
	}
	if p, ok := s.peers[q]; ok {
		return p, nil
	}
	for _, p := range s.peers {
		if p.Fingerprint == q {
			return p, nil
		}
	}
	lq := strings.ToLower(q)
	for _, p := range s.peers {
		if strings.ToLower(p.Name) == lq {
			return p, nil
		}
	}
	cleanPrefix := strings.ReplaceAll(lq, "-", "")
	if len(cleanPrefix) >= 4 {
		var matches []Peer
		for _, p := range s.peers {
			if strings.HasPrefix(strings.ToLower(p.ID), cleanPrefix) ||
				strings.HasPrefix(strings.ToLower(p.Fingerprint), q) {
				matches = append(matches, p)
			}
		}
		if len(matches) == 1 {
			return matches[0], nil
		}
		if len(matches) > 1 {
			return Peer{}, ErrAmbiguousPeer
		}
	}
	return Peer{}, ErrPeerNotFound
}

func (s *Store) saveLocked() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	list := make([]Peer, 0, len(s.peers))
	for _, p := range s.peers {
		list = append(list, p)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].ID < list[j].ID
	})
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, "peers-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	_ = os.Chmod(tmpPath, 0o600)
	if err := os.Rename(tmpPath, s.path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func clonePeer(p Peer) Peer {
	if p.LastAddrs != nil {
		addrs := make([]string, len(p.LastAddrs))
		copy(addrs, p.LastAddrs)
		p.LastAddrs = addrs
	}
	return p
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func shortID(id string) string {
	if len(id) >= 8 {
		return id[:4] + "-" + id[4:8]
	}
	return id
}
