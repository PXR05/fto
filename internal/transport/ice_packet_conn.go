package transport

import (
	"net"
	"time"

	"github.com/pion/ice/v4"
)

type ICEPacketConn struct {
	iceConn *ice.Conn
	local   net.Addr
	remote  net.Addr
}

func NewICEPacketConn(iceConn *ice.Conn) *ICEPacketConn {
	local := iceConn.LocalAddr()
	if local == nil {
		local = &net.UDPAddr{IP: net.IPv4zero, Port: 0}
	}
	remote := iceConn.RemoteAddr()
	if remote == nil {
		remote = &net.UDPAddr{IP: net.IPv4zero, Port: 0}
	}
	return &ICEPacketConn{
		iceConn: iceConn,
		local:   local,
		remote:  remote,
	}
}

func (c *ICEPacketConn) ReadFrom(p []byte) (int, net.Addr, error) {
	n, err := c.iceConn.Read(p)
	if err != nil {
		return 0, c.remote, err
	}
	return n, c.remote, nil
}

func (c *ICEPacketConn) WriteTo(p []byte, _ net.Addr) (int, error) {
	return c.iceConn.Write(p)
}

func (c *ICEPacketConn) Close() error {
	return c.iceConn.Close()
}

func (c *ICEPacketConn) LocalAddr() net.Addr {
	return c.local
}

func (c *ICEPacketConn) RemoteAddr() net.Addr {
	return c.remote
}

func (c *ICEPacketConn) SetDeadline(t time.Time) error {
	return c.iceConn.SetDeadline(t)
}

func (c *ICEPacketConn) SetReadDeadline(t time.Time) error {
	return c.iceConn.SetReadDeadline(t)
}

func (c *ICEPacketConn) SetWriteDeadline(t time.Time) error {
	return c.iceConn.SetWriteDeadline(t)
}
