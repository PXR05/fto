package discovery

import (
	"context"
	"sync"
)

type Provider interface {
	Name() string
	Start(ctx context.Context) error
	Close() error
	Peers() []PeerInfo
	Lookup(ctx context.Context, ids []string) ([]PeerInfo, error)
}

type Registry struct {
	mu        sync.RWMutex
	providers []Provider
}

func NewRegistry(providers ...Provider) *Registry {
	filtered := make([]Provider, 0, len(providers))
	for _, p := range providers {
		if p != nil {
			filtered = append(filtered, p)
		}
	}
	return &Registry{providers: filtered}
}

func (r *Registry) Start(ctx context.Context) error {
	r.mu.RLock()
	providers := append([]Provider(nil), r.providers...)
	r.mu.RUnlock()
	for _, p := range providers {
		if err := p.Start(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (r *Registry) Close() error {
	r.mu.RLock()
	providers := append([]Provider(nil), r.providers...)
	r.mu.RUnlock()
	var firstErr error
	for _, p := range providers {
		if err := p.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (r *Registry) Peers() []PeerInfo {
	r.mu.RLock()
	providers := append([]Provider(nil), r.providers...)
	r.mu.RUnlock()
	byID := make(map[string]PeerInfo)
	for _, p := range providers {
		for _, info := range p.Peers() {
			if existing, ok := byID[info.ID]; ok {
				info.Addrs = mergeAddrs(info.Addrs, existing.Addrs)
				if existing.Name != "" && info.Name == "" {
					info.Name = existing.Name
				}
				if existing.PublicKey != "" && info.PublicKey == "" {
					info.PublicKey = existing.PublicKey
				}
			}
			byID[info.ID] = info
		}
	}
	out := make([]PeerInfo, 0, len(byID))
	for _, info := range byID {
		out = append(out, info)
	}
	return out
}

func (r *Registry) Lookup(ctx context.Context, ids []string) ([]PeerInfo, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	r.mu.RLock()
	providers := append([]Provider(nil), r.providers...)
	r.mu.RUnlock()

	live := make(map[string]bool)
	for _, info := range r.Peers() {
		live[info.ID] = true
	}

	missing := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] || live[id] {
			continue
		}
		seen[id] = true
		missing = append(missing, id)
	}
	if len(missing) == 0 {
		return nil, nil
	}

	byID := make(map[string]PeerInfo)
	var firstErr error
	for _, p := range providers {
		found, err := p.Lookup(ctx, missing)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, info := range found {
			if existing, ok := byID[info.ID]; ok {
				info.Addrs = mergeAddrs(info.Addrs, existing.Addrs)
			}
			byID[info.ID] = info
		}
	}
	out := make([]PeerInfo, 0, len(byID))
	for _, info := range byID {
		out = append(out, info)
	}
	return out, firstErr
}
