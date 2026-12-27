package signaling

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"time"
)

const lanQueryPrefix = "FTOQ:"
const lanReplyPrefix = "FTOR:"

func codeHash(code string) []byte {
	sum := sha256.Sum256([]byte(NormalizeCode(code)))
	return sum[:8]
}

type LANResponder struct {
	conn   *net.UDPConn
	done   chan struct{}
	closed chan struct{}
}

func StartLANResponder(ctx context.Context, port int, code string, offer *Offer) (*LANResponder, error) {
	encoded, err := EncodeOffer(offer)
	if err != nil {
		return nil, err
	}
	payload := append([]byte(lanReplyPrefix), []byte(encoded)...)
	target := codeHash(code)

	addr := &net.UDPAddr{IP: net.IPv4zero, Port: port}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		return nil, fmt.Errorf("lan responder listen on :%d: %w", port, err)
	}

	r := &LANResponder{
		conn:   conn,
		done:   make(chan struct{}),
		closed: make(chan struct{}),
	}

	go func() {
		defer close(r.closed)
		buf := make([]byte, 2048)
		for {
			select {
			case <-ctx.Done():
				return
			case <-r.done:
				return
			default:
			}

			_ = conn.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
			n, src, err := conn.ReadFromUDP(buf)
			if err != nil {
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() {
					continue
				}
				return
			}
			msg := buf[:n]
			if bytes.HasPrefix(msg, []byte(lanQueryPrefix)) {
				gotHash := msg[len(lanQueryPrefix):]
				if bytes.Equal(gotHash, target) {
					_, _ = conn.WriteToUDP(payload, src)
				}
			}
		}
	}()

	return r, nil
}

func (r *LANResponder) Close() error {
	if r == nil {
		return nil
	}
	select {
	case <-r.done:
		return nil
	default:
		close(r.done)
	}
	err := r.conn.Close()
	<-r.closed
	return err
}

func DiscoverLAN(ctx context.Context, code string, port int) (*Offer, error) {
	return discoverLAN(ctx, code, port, broadcastAddrs(port))
}

func discoverLAN(ctx context.Context, code string, port int, targets []*net.UDPAddr) (*Offer, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return nil, fmt.Errorf("lan discover listen: %w", err)
	}
	defer conn.Close()

	query := append([]byte(lanQueryPrefix), codeHash(code)...)
	sendQuery := func() {
		for _, addr := range targets {
			_, _ = conn.WriteToUDP(query, addr)
		}
	}

	sendQuery()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	replyCh := make(chan *Offer, 1)
	go func() {
		buf := make([]byte, 16*1024)
		for {
			_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
			n, _, err := conn.ReadFromUDP(buf)
			if err != nil {
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() {
					if ctx.Err() != nil {
						return
					}
					continue
				}
				return
			}
			msg := buf[:n]
			if !bytes.HasPrefix(msg, []byte(lanReplyPrefix)) {
				continue
			}
			offer, err := DecodeOffer(string(msg[len(lanReplyPrefix):]))
			if err == nil {
				select {
				case replyCh <- offer:
				default:
				}
				return
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("lan discovery timed out for code %q: %w", code, ctx.Err())
		case offer := <-replyCh:
			return offer, nil
		case <-ticker.C:
			sendQuery()
		}
	}
}

func broadcastAddrs(port int) []*net.UDPAddr {
	seen := make(map[string]bool)
	var addrs []*net.UDPAddr
	add := func(ip net.IP) {
		ip4 := ip.To4()
		if ip4 == nil {
			return
		}
		key := ip4.String()
		if seen[key] {
			return
		}
		seen[key] = true
		addrs = append(addrs, &net.UDPAddr{IP: ip4, Port: port})
	}

	add(net.IPv4bcast)
	add(net.IPv4(127, 0, 0, 1))

	ifaces, err := net.Interfaces()
	if err != nil {
		return addrs
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		iaddrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range iaddrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || ip4.IsLinkLocalUnicast() {
				continue
			}
			mask := ipNet.Mask
			if len(mask) == 4 {
				bcast := make(net.IP, 4)
				for i := 0; i < 4; i++ {
					bcast[i] = ip4[i] | ^mask[i]
				}
				add(bcast)
			}
		}
	}
	return addrs
}

func LocalIPs() []net.IP {
	var ips []net.IP
	ifaces, err := net.Interfaces()
	if err != nil {
		return ips
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			ips = append(ips, ip4)
		}
	}
	return ips
}
