package nat

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/jackpal/gateway"
	natpmp "github.com/jackpal/go-nat-pmp"
)

type NATPMPMapper struct{}

func NewNATPMPMapper() *NATPMPMapper {
	return &NATPMPMapper{}
}

func (m *NATPMPMapper) Map(ctx context.Context, proto string, internalPort uint16, ttl time.Duration) (*Lease, error) {
	type result struct {
		lease *Lease
		err   error
	}
	ch := make(chan result, 1)

	go func() {
		gwIP, err := gateway.DiscoverGateway()
		if err != nil {
			ch <- result{err: fmt.Errorf("nat-pmp discover gateway: %w", err)}
			return
		}
		client := natpmp.NewClientWithTimeout(gwIP, time.Second)
		if d, ok := ctx.Deadline(); ok {
			if rem := time.Until(d); rem > 0 && rem < time.Second {
				client = natpmp.NewClientWithTimeout(gwIP, rem)
			}
		}

		ext, err := client.GetExternalAddress()
		if err != nil {
			ch <- result{err: fmt.Errorf("nat-pmp external ip: %w", err)}
			return
		}

		seconds := int(ttl.Seconds())
		if seconds <= 0 {
			seconds = 600
		}
		resp, err := client.AddPortMapping(proto, int(internalPort), int(internalPort), seconds)
		if err != nil {
			ch <- result{err: fmt.Errorf("nat-pmp add mapping: %w", err)}
			return
		}

		ip := net.IPv4(ext.ExternalIPAddress[0], ext.ExternalIPAddress[1], ext.ExternalIPAddress[2], ext.ExternalIPAddress[3])
		ch <- result{
			lease: &Lease{
				ExternalIP:   ip,
				ExternalPort: resp.MappedExternalPort,
				InternalPort: internalPort,
				Protocol:     proto,
				Source:       "NAT-PMP",
			},
		}
	}()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-ch:
		return r.lease, r.err
	}
}

func (m *NATPMPMapper) Unmap(ctx context.Context, lease *Lease) error {
	if lease == nil {
		return nil
	}
	done := make(chan error, 1)
	go func() {
		gwIP, err := gateway.DiscoverGateway()
		if err != nil {
			done <- err
			return
		}
		client := natpmp.NewClientWithTimeout(gwIP, time.Second)
		_, err = client.AddPortMapping(lease.Protocol, int(lease.InternalPort), int(lease.ExternalPort), 0)
		done <- err
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-done:
		return err
	}
}
