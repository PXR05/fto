package nat

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

type fakeMapper struct {
	name      string
	lease     *Lease
	mapErr    error
	unmapped  bool
	unmapCall int
}

func (f *fakeMapper) Map(ctx context.Context, proto string, internalPort uint16, ttl time.Duration) (*Lease, error) {
	if f.mapErr != nil {
		return nil, f.mapErr
	}
	if f.lease != nil {
		return f.lease, nil
	}
	return &Lease{
		ExternalIP:   net.ParseIP("203.0.113.10"),
		ExternalPort: internalPort,
		InternalPort: internalPort,
		Protocol:     proto,
		Source:       f.name,
	}, nil
}

func (f *fakeMapper) Unmap(ctx context.Context, lease *Lease) error {
	f.unmapped = true
	f.unmapCall++
	return nil
}

func TestCompositeMapperFallbackAndUnmapRouting(t *testing.T) {
	m1 := &fakeMapper{name: "NAT-PMP", mapErr: errors.New("gateway unsupported")}
	m2 := &fakeMapper{name: "UPnP"}

	comp := NewCompositeMapper(m1, m2)
	lease, err := comp.Map(context.Background(), "udp", 12345, 5*time.Minute)
	if err != nil {
		t.Fatalf("Map failed: %v", err)
	}
	if lease.Source != "UPnP" {
		t.Fatalf("expected UPnP fallback, got %q", lease.Source)
	}
	if lease.ExternalAddr() != "203.0.113.10:12345" {
		t.Fatalf("unexpected ExternalAddr: %s", lease.ExternalAddr())
	}

	if err := comp.Unmap(context.Background(), lease); err != nil {
		t.Fatalf("Unmap failed: %v", err)
	}
	if m1.unmapCall != 0 {
		t.Fatalf("expected m1 not to be unmapped, got %d", m1.unmapCall)
	}
	if !m2.unmapped {
		t.Fatal("expected m2 to be unmapped")
	}
}

func TestCompositeMapperAllFail(t *testing.T) {
	comp := NewCompositeMapper(
		&fakeMapper{mapErr: errors.New("fail 1")},
		&fakeMapper{mapErr: errors.New("fail 2")},
	)
	if _, err := comp.Map(context.Background(), "udp", 9999, time.Minute); !errors.Is(err, ErrNoPortMapper) {
		t.Fatalf("expected ErrNoPortMapper, got %v", err)
	}
}

func TestCompositeMapperContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	comp := NewCompositeMapper(&fakeMapper{name: "NAT-PMP"})
	if _, err := comp.Map(ctx, "udp", 9999, time.Minute); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
