package transport

import (
	"context"
	"io"
)

type PathType int

const (
	PathUnknown PathType = iota
	PathDirectLAN
	PathDirectUPnP
	PathICEP2P
	PathTURNRelay
	PathInMemory
)

func (p PathType) String() string {
	switch p {
	case PathDirectLAN:
		return "LAN Direct"
	case PathDirectUPnP:
		return "UPnP Direct"
	case PathICEP2P:
		return "ICE P2P"
	case PathTURNRelay:
		return "TURN Relay"
	case PathInMemory:
		return "In-Memory"
	default:
		return "Direct"
	}
}

type Session interface {
	OpenStream(ctx context.Context) (io.ReadWriteCloser, error)
	AcceptStream(ctx context.Context) (io.ReadWriteCloser, error)
	RemoteAddr() string
	PathType() PathType
	Close() error
}
