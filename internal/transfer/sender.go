package transfer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"sync"
	"time"

	"fto/internal/config"
	"fto/internal/protocol"
	"fto/internal/transport"
)

type deadlineSetter interface {
	SetWriteDeadline(time.Time) error
}

func watchWriteCancel(ctx context.Context, dst any) func() {
	ds, ok := dst.(deadlineSetter)
	if !ok {
		return func() {}
	}
	done := make(chan struct{})
	var once sync.Once
	go func() {
		select {
		case <-ctx.Done():
			_ = ds.SetWriteDeadline(time.Now())
		case <-done:
		}
	}()
	return func() { once.Do(func() { close(done) }) }
}

func flushCancelFrame(ctrl io.ReadWriteCloser) {
	_ = protocol.WriteFrame(ctrl, protocol.MsgCancel, nil)
	_ = ctrl.Close()
	if ds, ok := ctrl.(readDeadlineSetter); ok {
		_ = ds.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	}
	var drain [1]byte
	_, _ = ctrl.Read(drain[:])
}

type Sender struct {
	cfg        config.Config
	reporter   Reporter
	optimistic bool
}

func (s *Sender) WithOptimistic(enabled bool) *Sender {
	s.optimistic = enabled
	return s
}

func NewSender(cfg config.Config, reporter Reporter) *Sender {
	return &Sender{
		cfg:      cfg.WithDefaults(),
		reporter: reporter,
	}
}

func (s *Sender) report(p Progress) {
	if s.reporter != nil {
		s.reporter.Report(p)
	}
}

func (s *Sender) Send(ctx context.Context, session transport.Session, token string, paths []string) (*Result, error) {
	return s.SendWithManifest(ctx, session, token, paths, nil)
}

func (s *Sender) SendWithManifest(ctx context.Context, session transport.Session, token string, paths []string, manifest *protocol.Manifest) (*Result, error) {
	start := time.Now()
	s.report(Progress{State: StatePreparing, PathType: session.PathType()})

	var err error
	if manifest == nil {
		manifest, err = protocol.BuildManifest(paths, s.cfg.ChunkSize, s.cfg.Compress)
		if err != nil {
			s.report(Progress{State: StateError, Error: err, PathType: session.PathType()})
			return nil, err
		}
	}

	ctrl, err := session.OpenStream(ctx)
	if err != nil {
		s.report(Progress{State: StateError, Error: err, PathType: session.PathType()})
		return nil, fmt.Errorf("open control stream: %w", err)
	}
	defer ctrl.Close()

	s.report(Progress{
		State:      StateHandshaking,
		TotalBytes: manifest.TotalSize,
		Manifest:   manifest,
		PathType:   session.PathType(),
	})

	if err := protocol.WriteFrame(ctrl, protocol.MsgHello, protocol.HelloPayload{
		Token:      token,
		Manifest:   *manifest,
		Optimistic: s.optimistic,
	}); err != nil {
		s.report(Progress{State: StateError, Error: err, Manifest: manifest, PathType: session.PathType()})
		return nil, fmt.Errorf("send hello: %w", err)
	}

	s.report(Progress{
		State:      StateWaitingApproval,
		TotalBytes: manifest.TotalSize,
		Manifest:   manifest,
		PathType:   session.PathType(),
	})

	env, err := protocol.ReadFrame(ctrl)
	if err != nil {
		s.report(Progress{State: StateError, Error: err, Manifest: manifest, PathType: session.PathType()})
		return nil, fmt.Errorf("read approval response: %w", err)
	}
	switch env.Type {
	case protocol.MsgReject:
		s.report(Progress{State: StateRejected, Error: ErrTransferRejected, Manifest: manifest, PathType: session.PathType()})
		return nil, ErrTransferRejected
	case protocol.MsgError:
		var ep protocol.ErrorPayload
		_ = env.Decode(&ep)
		err := errors.New(ep.Message)
		s.report(Progress{State: StateError, Error: err, Manifest: manifest, PathType: session.PathType()})
		return nil, err
	case protocol.MsgAccept:
	default:
		err := fmt.Errorf("unexpected response %q", env.Type)
		s.report(Progress{State: StateError, Error: err, Manifest: manifest, PathType: session.PathType()})
		return nil, err
	}

	var accept protocol.AcceptPayload
	if err := env.Decode(&accept); err != nil {
		return nil, fmt.Errorf("decode accept payload: %w", err)
	}

	var (
		srcFile         *os.File
		hasher          hash.Hash = sha256.New()
		effectiveOffset int64
	)
	if !manifest.IsArchive {
		srcFile, err = os.Open(paths[0])
		if err != nil {
			s.report(Progress{State: StateError, Error: err, Manifest: manifest, PathType: session.PathType()})
			return nil, err
		}
		defer srcFile.Close()

		if accept.ResumeOffset > 0 && accept.PartialSHA256 != "" {
			if h, ok, verr := protocol.VerifyPrefixSHA256(srcFile, accept.ResumeOffset, accept.PartialSHA256); verr == nil && ok {
				hasher = h
				effectiveOffset = accept.ResumeOffset
			}
		}
	}

	if err := protocol.WriteFrame(ctrl, protocol.MsgResumeAck, protocol.ResumeAckPayload{Offset: effectiveOffset}); err != nil {
		return nil, fmt.Errorf("send resume ack: %w", err)
	}

	dataStream, err := session.OpenStream(ctx)
	if err != nil {
		s.report(Progress{State: StateError, Error: err, Manifest: manifest, PathType: session.PathType()})
		return nil, fmt.Errorf("open data stream: %w", err)
	}

	txCtx, cancelTx := context.WithCancel(ctx)
	defer cancelTx()

	type frameResult struct {
		env *protocol.Envelope
		err error
	}
	var remoteCancelErr error
	var cancelMu sync.Mutex
	ackCh := make(chan frameResult, 1)
	go func() {
		for {
			f, rerr := protocol.ReadFrame(ctrl)
			if rerr != nil {
				ackCh <- frameResult{err: rerr}
				return
			}
			if f.Type == protocol.MsgCancel {
				cancelMu.Lock()
				remoteCancelErr = context.Canceled
				cancelMu.Unlock()
				cancelTx()
				return
			}
			ackCh <- frameResult{env: f}
			return
		}
	}()

	tracker := NewSpeedTracker(effectiveOffset)
	sentBytes := effectiveOffset
	reportTick := func(n int64) {
		sentBytes += n
		speed, eta := tracker.Update(sentBytes, manifest.TotalSize)
		s.report(Progress{
			State:            StateTransferring,
			BytesTransferred: sentBytes,
			TotalBytes:       manifest.TotalSize,
			ResumedFrom:      effectiveOffset,
			SpeedBytesPerSec: speed,
			ETA:              eta,
			Manifest:         manifest,
			PathType:         session.PathType(),
		})
	}

	if effectiveOffset > 0 {
		s.report(Progress{
			State:            StateResuming,
			BytesTransferred: effectiveOffset,
			TotalBytes:       manifest.TotalSize,
			ResumedFrom:      effectiveOffset,
			Manifest:         manifest,
			PathType:         session.PathType(),
		})
	}
	s.report(Progress{
		State:            StateTransferring,
		BytesTransferred: effectiveOffset,
		TotalBytes:       manifest.TotalSize,
		ResumedFrom:      effectiveOffset,
		Manifest:         manifest,
		PathType:         session.PathType(),
	})

	stopWriteWatch := watchWriteCancel(txCtx, dataStream)

	var streamErr error
	writer := &countingWriter{
		w:           io.MultiWriter(dataStream, hasher),
		idleTimeout: s.cfg.IdleTimeout,
		deadlineDst: dataStream,
		onWrite:     reportTick,
	}

	if !manifest.IsArchive {
		buf := make([]byte, s.cfg.ChunkSize)
		for {
			if txCtx.Err() != nil {
				streamErr = txCtx.Err()
				break
			}
			n, rerr := srcFile.Read(buf)
			if n > 0 {
				if _, werr := writer.Write(buf[:n]); werr != nil {
					streamErr = werr
					break
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				streamErr = rerr
				break
			}
		}
	} else {
		streamErr = protocol.StreamTar(txCtx, paths, manifest.Compressed, writer)
	}

	stopWriteWatch()
	_ = dataStream.Close()

	if streamErr != nil {
		cancelMu.Lock()
		isRemoteCancel := remoteCancelErr != nil
		cancelMu.Unlock()
		if errors.Is(streamErr, context.Canceled) || errors.Is(txCtx.Err(), context.Canceled) || isRemoteCancel {
			flushCancelFrame(ctrl)
			s.report(Progress{State: StateCancelled, BytesTransferred: sentBytes, TotalBytes: manifest.TotalSize, Manifest: manifest, PathType: session.PathType(), Error: context.Canceled})
			return nil, context.Canceled
		}
		_ = protocol.WriteFrame(ctrl, protocol.MsgError, protocol.ErrorPayload{Message: streamErr.Error()})
		s.report(Progress{State: StateError, BytesTransferred: sentBytes, TotalBytes: manifest.TotalSize, Manifest: manifest, PathType: session.PathType(), Error: streamErr})
		return nil, streamErr
	}

	finalSHA := hex.EncodeToString(hasher.Sum(nil))
	s.report(Progress{
		State:            StateVerifying,
		BytesTransferred: sentBytes,
		TotalBytes:       manifest.TotalSize,
		ResumedFrom:      effectiveOffset,
		Manifest:         manifest,
		SHA256:           finalSHA,
		PathType:         session.PathType(),
	})

	if err := protocol.WriteFrame(ctrl, protocol.MsgComplete, protocol.CompletePayload{
		BytesSent: sentBytes,
		SHA256:    finalSHA,
	}); err != nil {
		return nil, fmt.Errorf("send complete: %w", err)
	}

	var ackRes frameResult
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case ackRes = <-ackCh:
	}
	if ackRes.err != nil {
		err := fmt.Errorf("read ack: %w", ackRes.err)
		s.report(Progress{State: StateError, Error: err, Manifest: manifest, PathType: session.PathType()})
		return nil, err
	}
	ackEnv := ackRes.env

	if ackEnv.Type != protocol.MsgAck {
		err := fmt.Errorf("expected ack, got %q", ackEnv.Type)
		s.report(Progress{State: StateError, Error: err, Manifest: manifest, PathType: session.PathType()})
		return nil, err
	}
	var ack protocol.AckPayload
	_ = ackEnv.Decode(&ack)
	if !ack.OK {
		err := fmt.Errorf("%w: %s", ErrChecksumMismatch, ack.Error)
		s.report(Progress{State: StateError, Error: err, Manifest: manifest, PathType: session.PathType()})
		return nil, err
	}

	s.report(Progress{
		State:            StateCompleted,
		BytesTransferred: sentBytes,
		TotalBytes:       manifest.TotalSize,
		ResumedFrom:      effectiveOffset,
		Manifest:         manifest,
		SHA256:           finalSHA,
		PathType:         session.PathType(),
	})

	return &Result{
		Manifest:         *manifest,
		BytesTransferred: sentBytes,
		ResumedFrom:      effectiveOffset,
		SHA256:           finalSHA,
		PathType:         session.PathType(),
		Duration:         time.Since(start),
	}, nil
}

type countingWriter struct {
	w           io.Writer
	idleTimeout time.Duration
	deadlineDst any
	onWrite     func(int64)
}

func (c *countingWriter) Write(p []byte) (int, error) {
	if c.idleTimeout > 0 {
		if ds, ok := c.deadlineDst.(deadlineSetter); ok {
			_ = ds.SetWriteDeadline(time.Now().Add(c.idleTimeout))
		}
	}
	n, err := c.w.Write(p)
	if n > 0 && c.onWrite != nil {
		c.onWrite(int64(n))
	}
	return n, err
}
