package nat

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/huin/goupnp/dcps/internetgateway1"
	"github.com/huin/goupnp/dcps/internetgateway2"
)

type upnpClient interface {
	AddPortMapping(remoteHost string, externalPort uint16, protocol string, internalPort uint16, internalClient string, enabled bool, description string, leaseDuration uint32) error
	DeletePortMapping(remoteHost string, externalPort uint16, protocol string) error
	GetExternalIPAddress() (string, error)
}

type UPnPMapper struct {
	mu      sync.Mutex
	clients map[*Lease]upnpClient
}

func NewUPnPMapper() *UPnPMapper {
	return &UPnPMapper{
		clients: make(map[*Lease]upnpClient),
	}
}

func (m *UPnPMapper) discover(ctx context.Context) (upnpClient, error) {
	if c, _, err := internetgateway2.NewWANIPConnection2ClientsCtx(ctx); err == nil && len(c) > 0 {
		return c[0], nil
	}
	if c, _, err := internetgateway2.NewWANIPConnection1ClientsCtx(ctx); err == nil && len(c) > 0 {
		return c[0], nil
	}
	if c, _, err := internetgateway2.NewWANPPPConnection1ClientsCtx(ctx); err == nil && len(c) > 0 {
		return c[0], nil
	}
	if c, _, err := internetgateway1.NewWANIPConnection1ClientsCtx(ctx); err == nil && len(c) > 0 {
		return c[0], nil
	}
	if c, _, err := internetgateway1.NewWANPPPConnection1ClientsCtx(ctx); err == nil && len(c) > 0 {
		return c[0], nil
	}
	return nil, errors.New("upnp: no internet gateway device found")
}

func (m *UPnPMapper) Map(ctx context.Context, proto string, internalPort uint16, ttl time.Duration) (*Lease, error) {
	client, err := m.discover(ctx)
	if err != nil {
		return nil, err
	}

	localIP, err := outboundLocalIP()
	if err != nil {
		return nil, fmt.Errorf("upnp local ip: %w", err)
	}

	extIPStr, err := client.GetExternalIPAddress()
	if err != nil {
		return nil, fmt.Errorf("upnp external ip: %w", err)
	}
	extIP := net.ParseIP(extIPStr)
	if extIP == nil {
		return nil, fmt.Errorf("upnp invalid external ip %q", extIPStr)
	}

	seconds := uint32(ttl.Seconds())
	if seconds == 0 {
		seconds = 600
	}
	upnpProto := strings.ToUpper(proto)
	if err := client.AddPortMapping("", internalPort, upnpProto, internalPort, localIP.String(), true, "fto", seconds); err != nil {
		return nil, fmt.Errorf("upnp add mapping: %w", err)
	}

	lease := &Lease{
		ExternalIP:   extIP,
		ExternalPort: internalPort,
		InternalPort: internalPort,
		Protocol:     strings.ToLower(proto),
		Source:       "UPnP",
	}
	m.mu.Lock()
	m.clients[lease] = client
	m.mu.Unlock()
	return lease, nil
}

func (m *UPnPMapper) Unmap(ctx context.Context, lease *Lease) error {
	if lease == nil {
		return nil
	}
	m.mu.Lock()
	client, ok := m.clients[lease]
	if ok {
		delete(m.clients, lease)
	}
	m.mu.Unlock()
	if !ok {
		return nil
	}

	done := make(chan error, 1)
	go func() {
		done <- client.DeletePortMapping("", lease.ExternalPort, strings.ToUpper(lease.Protocol))
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-done:
		return err
	}
}

func outboundLocalIP() (net.IP, error) {
	conn, err := net.Dial("udp4", "1.1.1.1:80")
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	addr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		return nil, errors.New("unexpected local address type")
	}
	return addr.IP, nil
}
