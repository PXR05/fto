package nat

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

var ErrNoPortMapper = errors.New("no NAT port mapping available")

type Lease struct {
	ExternalIP   net.IP
	ExternalPort uint16
	InternalPort uint16
	Protocol     string
	Source       string
}

func (l *Lease) ExternalAddr() string {
	return net.JoinHostPort(l.ExternalIP.String(), fmt.Sprintf("%d", l.ExternalPort))
}

type PortMapper interface {
	Map(ctx context.Context, proto string, internalPort uint16, ttl time.Duration) (*Lease, error)
	Unmap(ctx context.Context, lease *Lease) error
}

type CompositeMapper struct {
	mappers []PortMapper
	mu      sync.Mutex
	owners  map[*Lease]PortMapper
}

func NewCompositeMapper(mappers ...PortMapper) *CompositeMapper {
	return &CompositeMapper{
		mappers: mappers,
		owners:  make(map[*Lease]PortMapper),
	}
}

func DefaultMapper() *CompositeMapper {
	return NewCompositeMapper(NewNATPMPMapper(), NewUPnPMapper())
}

func (c *CompositeMapper) Map(ctx context.Context, proto string, internalPort uint16, ttl time.Duration) (*Lease, error) {
	if len(c.mappers) == 0 {
		return nil, ErrNoPortMapper
	}

	proto = strings.ToLower(proto)
	var errs []error
	for _, m := range c.mappers {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		lease, err := m.Map(ctx, proto, internalPort, ttl)
		if err == nil && lease != nil {
			c.mu.Lock()
			c.owners[lease] = m
			c.mu.Unlock()
			return lease, nil
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) == 0 {
		return nil, ErrNoPortMapper
	}
	return nil, fmt.Errorf("%w: %v", ErrNoPortMapper, errors.Join(errs...))
}

func (c *CompositeMapper) Unmap(ctx context.Context, lease *Lease) error {
	if lease == nil {
		return nil
	}
	c.mu.Lock()
	owner, ok := c.owners[lease]
	if ok {
		delete(c.owners, lease)
	}
	c.mu.Unlock()
	if !ok {
		return nil
	}
	return owner.Unmap(ctx, lease)
}
