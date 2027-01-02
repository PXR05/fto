package transport

import (
	"context"
	"io"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

type QUICSession struct {
	conn     *quic.Conn
	pathType PathType
	closeFn  func() error
	once     sync.Once
	closeErr error
}

func NewQUICSession(conn *quic.Conn, pathType PathType, cleanups ...func() error) *QUICSession {
	return &QUICSession{
		conn:     conn,
		pathType: pathType,
		closeFn: func() error {
			var firstErr error
			if err := conn.CloseWithError(0, "session closed"); err != nil {
				firstErr = err
			}
			for _, fn := range cleanups {
				if fn == nil {
					continue
				}
				if err := fn(); err != nil && firstErr == nil {
					firstErr = err
				}
			}
			return firstErr
		},
	}
}

func (s *QUICSession) OpenStream(ctx context.Context) (io.ReadWriteCloser, error) {
	return s.conn.OpenStreamSync(ctx)
}

func (s *QUICSession) AcceptStream(ctx context.Context) (io.ReadWriteCloser, error) {
	return s.conn.AcceptStream(ctx)
}

func (s *QUICSession) RemoteAddr() string {
	return s.conn.RemoteAddr().String()
}

func (s *QUICSession) PathType() PathType {
	return s.pathType
}

func (s *QUICSession) Close() error {
	s.once.Do(func() {
		if s.closeFn != nil {
			s.closeErr = s.closeFn()
		}
	})
	return s.closeErr
}

func DefaultQUICConfig(overICE bool, idleTimeout time.Duration) *quic.Config {
	if idleTimeout <= 0 {
		idleTimeout = 30 * time.Second
	}
	return &quic.Config{
		MaxIdleTimeout:             idleTimeout,
		KeepAlivePeriod:            5 * time.Second,
		DisablePathMTUDiscovery:    overICE,
		InitialStreamReceiveWindow: 2 << 20,
		MaxStreamReceiveWindow:     16 << 20,
		MaxConnectionReceiveWindow: 32 << 20,
		Allow0RTT:                  true,
	}
}

func defaultQUICConfig(overICE bool, idleTimeout time.Duration) *quic.Config {
	return DefaultQUICConfig(overICE, idleTimeout)
}
