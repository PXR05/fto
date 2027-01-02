package transport

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/ice/v4"
)

const (
	birthdayMagic          = "FTOB"
	birthdayTypeSYN        = byte(1)
	birthdayTypeACK        = byte(2)
	birthdayPacketLen      = 20
	defaultHostSockets     = 256
	defaultReceiverSockets = 64
	defaultStrideRange     = 64
	defaultSprayPerRound   = 256
	defaultSprayRounds     = 3
	defaultPaceInterval    = 5 * time.Millisecond
)

type birthdayOpts struct {
	hostSockets     int
	receiverSockets int
	strideRange     int
	sprayPerRound   int
	sprayRounds     int
	paceInterval    time.Duration
	timeout         time.Duration
}

func defaultBirthdayOpts(timeout time.Duration) birthdayOpts {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	return birthdayOpts{
		hostSockets:     defaultHostSockets,
		receiverSockets: defaultReceiverSockets,
		strideRange:     defaultStrideRange,
		sprayPerRound:   defaultSprayPerRound,
		sprayRounds:     defaultSprayRounds,
		paceInterval:    defaultPaceInterval,
		timeout:         timeout,
	}
}

func birthdayTag(token string, fromHost bool) []byte {
	mac := hmac.New(sha256.New, []byte(token))
	if fromHost {
		_, _ = mac.Write([]byte("fto-bday-v1-host"))
	} else {
		_, _ = mac.Write([]byte("fto-bday-v1-recv"))
	}
	return mac.Sum(nil)[:15]
}

func buildBirthdayPacket(pktType byte, tag []byte) []byte {
	buf := make([]byte, birthdayPacketLen)
	copy(buf[:4], birthdayMagic)
	buf[4] = pktType
	copy(buf[5:], tag)
	return buf
}

func verifyBirthdayPacket(data, expectedTag []byte) (byte, bool) {
	if len(data) != birthdayPacketLen {
		return 0, false
	}
	if !bytes.HasPrefix(data, []byte(birthdayMagic)) {
		return 0, false
	}
	t := data[4]
	if t != birthdayTypeSYN && t != birthdayTypeACK {
		return 0, false
	}
	if !hmac.Equal(data[5:], expectedTag) {
		return 0, false
	}
	return t, true
}

func extractSRFLXAddr(candidates []string) (*net.UDPAddr, bool) {
	for _, raw := range candidates {
		c, err := ice.UnmarshalCandidate(raw)
		if err != nil {
			continue
		}
		if c.Type() != ice.CandidateTypeServerReflexive {
			continue
		}
		ip := net.ParseIP(c.Address())
		if ip == nil {
			continue
		}
		ip4 := ip.To4()
		if ip4 == nil {
			continue
		}
		if c.Port() <= 0 || c.Port() > 65535 {
			continue
		}
		return &net.UDPAddr{IP: ip4, Port: c.Port()}, true
	}
	return nil, false
}

func clampPort(p int) int {
	if p < 1024 {
		return 1024 + ((p%64512)+64512)%64512
	}
	if p > 65535 {
		return 1024 + (p-1024)%64512
	}
	return p
}

func shuffledRandomPorts(count int) []int {
	if count <= 0 {
		return nil
	}
	seen := make(map[int]bool, count)
	out := make([]int, 0, count)
	var b [2]byte
	for len(out) < count {
		_, _ = rand.Read(b[:])
		p := 1024 + int(binary.BigEndian.Uint16(b[:]))%64512
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func birthdayPunch(ctx context.Context, isHost bool, token string, peerAddr *net.UDPAddr, opts birthdayOpts) (*net.UDPConn, *net.UDPAddr, error) {
	if peerAddr == nil || peerAddr.IP == nil {
		return nil, nil, errors.New("birthday punch requires peer address")
	}
	punchCtx, cancel := context.WithTimeout(ctx, opts.timeout)
	defer cancel()

	numSockets := opts.receiverSockets
	if isHost {
		numSockets = opts.hostSockets
	}
	if numSockets < 1 {
		numSockets = 1
	}

	bindIP := net.IPv4zero
	if peerAddr != nil && peerAddr.IP.IsLoopback() {
		bindIP = net.IPv4(127, 0, 0, 1)
	}
	sockets := make([]*net.UDPConn, 0, numSockets)
	for i := 0; i < numSockets; i++ {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: bindIP, Port: 0})
		if err != nil {
			if len(sockets) > 0 {
				break
			}
			return nil, nil, fmt.Errorf("birthday listen udp: %w", err)
		}
		sockets = append(sockets, c)
	}

	sendTag := birthdayTag(token, isHost)
	expectTag := birthdayTag(token, !isHost)
	synPkt := buildBirthdayPacket(birthdayTypeSYN, sendTag)
	ackPkt := buildBirthdayPacket(birthdayTypeACK, sendTag)

	type winResult struct {
		idx    int
		conn   *net.UDPConn
		remote *net.UDPAddr
	}
	winCh := make(chan winResult, 1)
	var won atomic.Bool

	var wg sync.WaitGroup
	for i, s := range sockets {
		wg.Add(1)
		go func(idx int, conn *net.UDPConn) {
			defer wg.Done()
			buf := make([]byte, 64)
			for {
				if punchCtx.Err() != nil {
					return
				}
				_ = conn.SetReadDeadline(time.Now().Add(80 * time.Millisecond))
				n, src, err := conn.ReadFromUDP(buf)
				if err != nil {
					var ne net.Error
					if errors.As(err, &ne) && ne.Timeout() {
						continue
					}
					return
				}
				pktType, ok := verifyBirthdayPacket(buf[:n], expectTag)
				if !ok {
					continue
				}
				if isHost {
					if !won.CompareAndSwap(false, true) {
						return
					}
					winCh <- winResult{idx: idx, conn: conn, remote: src}
					for k := range 3 {
						_, _ = conn.WriteToUDP(ackPkt, src)
						if k < 2 {
							time.Sleep(15 * time.Millisecond)
						}
					}
					return
				}
				switch pktType {
				case birthdayTypeSYN:
					_, _ = conn.WriteToUDP(ackPkt, src)
					continue
				case birthdayTypeACK:
					if !won.CompareAndSwap(false, true) {
						return
					}
					winCh <- winResult{idx: idx, conn: conn, remote: src}
					return
				}
			}
		}(i, s)
	}

	wg.Go(func() {
		pace := opts.paceInterval
		if pace <= 0 {
			pace = defaultPaceInterval
		}
		sleepPace := func(d time.Duration) bool {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-punchCtx.Done():
				return false
			case <-t.C:
				return true
			}
		}

		if isHost {
			strideCount := min(len(sockets), 32)
			for i := range strideCount {
				if punchCtx.Err() != nil {
					return
				}
				dst := &net.UDPAddr{IP: peerAddr.IP, Port: clampPort(peerAddr.Port + i)}
				_, _ = sockets[i].WriteToUDP(synPkt, dst)
				if !sleepPace(pace) {
					return
				}
			}
			for round := 0; round < opts.sprayRounds; round++ {
				for _, s := range sockets {
					if punchCtx.Err() != nil {
						return
					}
					_, _ = s.WriteToUDP(synPkt, peerAddr)
					if !sleepPace(pace) {
						return
					}
				}
				if !sleepPace(150 * time.Millisecond) {
					return
				}
			}
			return
		}

		strideEnd := opts.strideRange
		if strideEnd <= 0 {
			strideEnd = defaultStrideRange
		}
		for delta := -8; delta <= strideEnd; delta++ {
			if punchCtx.Err() != nil {
				return
			}
			dst := &net.UDPAddr{IP: peerAddr.IP, Port: clampPort(peerAddr.Port + delta)}
			s := sockets[(delta+8)%len(sockets)]
			_, _ = s.WriteToUDP(synPkt, dst)
			if !sleepPace(pace) {
				return
			}
		}

		for round := 0; round < opts.sprayRounds; round++ {
			ports := shuffledRandomPorts(opts.sprayPerRound)
			for i, port := range ports {
				if punchCtx.Err() != nil {
					return
				}
				dst := &net.UDPAddr{IP: peerAddr.IP, Port: port}
				s := sockets[i%len(sockets)]
				_, _ = s.WriteToUDP(synPkt, dst)
				if !sleepPace(pace) {
					return
				}
			}
			if !sleepPace(150 * time.Millisecond) {
				return
			}
		}
	})

	select {
	case win := <-winCh:
		cancel()
		for i, s := range sockets {
			if i != win.idx {
				_ = s.Close()
			}
		}
		wg.Wait()
		_ = win.conn.SetReadDeadline(time.Time{})
		return win.conn, win.remote, nil
	case <-punchCtx.Done():
		cancel()
		for _, s := range sockets {
			_ = s.Close()
		}
		wg.Wait()
		return nil, nil, fmt.Errorf("birthday punch timed out: %w", punchCtx.Err())
	}
}

type filteredPacketConn struct {
	*net.UDPConn
}

func newFilteredPacketConn(c *net.UDPConn) *filteredPacketConn {
	return &filteredPacketConn{UDPConn: c}
}

func (f *filteredPacketConn) ReadFrom(p []byte) (int, net.Addr, error) {
	for {
		n, addr, err := f.UDPConn.ReadFrom(p)
		if err != nil {
			return n, addr, err
		}
		if n == birthdayPacketLen && bytes.HasPrefix(p[:n], []byte(birthdayMagic)) {
			continue
		}
		return n, addr, nil
	}
}
