package transfer

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"fto/internal/config"
	"fto/internal/protocol"
	"fto/internal/transport"
)

type readDeadlineSetter interface {
	SetReadDeadline(time.Time) error
}

func watchReadCancel(ctx context.Context, dst any) func() {
	ds, ok := dst.(readDeadlineSetter)
	if !ok {
		return func() {}
	}
	done := make(chan struct{})
	var once sync.Once
	go func() {
		select {
		case <-ctx.Done():
			_ = ds.SetReadDeadline(time.Now())
		case <-done:
		}
	}()
	return func() { once.Do(func() { close(done) }) }
}

type ApproveFunc func(ctx context.Context, m protocol.Manifest, remoteAddr string, pathType transport.PathType, resumeOffset int64) (destDir string, accept bool, err error)

type Receiver struct {
	cfg             config.Config
	approve         ApproveFunc
	reporter        Reporter
	sink            FileSink
	allowOptimistic bool
}

func (r *Receiver) WithFileSink(sink FileSink) *Receiver {
	r.sink = sink
	return r
}

func (r *Receiver) WithAllowOptimistic(allow bool) *Receiver {
	r.allowOptimistic = allow
	return r
}

func NewReceiver(cfg config.Config, approve ApproveFunc, reporter Reporter) *Receiver {
	cfg = cfg.WithDefaults()
	if approve == nil {
		approve = func(context.Context, protocol.Manifest, string, transport.PathType, int64) (string, bool, error) {
			return cfg.OutputDir, true, nil
		}
	}
	return &Receiver{
		cfg:      cfg,
		approve:  approve,
		reporter: reporter,
	}
}

func (r *Receiver) report(p Progress) {
	if r.reporter != nil {
		r.reporter.Report(p)
	}
}

func (r *Receiver) Receive(ctx context.Context, session transport.Session, expectedToken string) (*Result, error) {
	start := time.Now()
	r.report(Progress{State: StateHandshaking, PathType: session.PathType()})

	ctrl, err := session.AcceptStream(ctx)
	if err != nil {
		r.report(Progress{State: StateError, Error: err, PathType: session.PathType()})
		return nil, fmt.Errorf("accept control stream: %w", err)
	}
	defer ctrl.Close()

	env, err := protocol.ReadFrame(ctrl)
	if err != nil {
		r.report(Progress{State: StateError, Error: err, PathType: session.PathType()})
		return nil, fmt.Errorf("read hello: %w", err)
	}
	if env.Type != protocol.MsgHello {
		err := fmt.Errorf("expected hello, got %q", env.Type)
		r.report(Progress{State: StateError, Error: err, PathType: session.PathType()})
		return nil, err
	}

	var hello protocol.HelloPayload
	if err := env.Decode(&hello); err != nil {
		return nil, fmt.Errorf("decode hello: %w", err)
	}
	if expectedToken != "" && subtle.ConstantTimeCompare([]byte(hello.Token), []byte(expectedToken)) != 1 {
		_ = protocol.WriteFrame(ctrl, protocol.MsgError, protocol.ErrorPayload{Message: ErrInvalidToken.Error()})
		r.report(Progress{State: StateError, Error: ErrInvalidToken, PathType: session.PathType()})
		return nil, ErrInvalidToken
	}

	manifest := hello.Manifest
	protocol.SanitizeManifestThumbnail(&manifest)
	safeName, err := protocol.SanitizeFilename(manifest.Name)
	if err != nil {
		_ = protocol.WriteFrame(ctrl, protocol.MsgError, protocol.ErrorPayload{Message: err.Error()})
		r.report(Progress{State: StateError, Error: err, PathType: session.PathType()})
		return nil, err
	}

	var (
		resumeOffset int64
		partialSHA   string
	)
	useSink := !manifest.IsArchive && r.sink != nil
	if manifest.Resumable && !manifest.IsArchive && !useSink {
		pp := protocol.PartPath(r.cfg.OutputDir, safeName, manifest.TransferID)
		resumeOffset, partialSHA, _ = protocol.InspectPartial(pp, manifest.TotalSize)
	}

	r.report(Progress{
		State:       StateWaitingApproval,
		TotalBytes:  manifest.TotalSize,
		ResumedFrom: resumeOffset,
		Manifest:    &manifest,
		PathType:    session.PathType(),
	})

	destDir, accept, err := r.approve(ctx, manifest, session.RemoteAddr(), session.PathType(), resumeOffset)
	if err != nil {
		_ = protocol.WriteFrame(ctrl, protocol.MsgCancel, nil)
		r.report(Progress{State: StateCancelled, Error: err, Manifest: &manifest, PathType: session.PathType()})
		return nil, err
	}
	if !accept {
		_ = protocol.WriteFrame(ctrl, protocol.MsgReject, protocol.RejectPayload{Reason: "rejected by user"})
		r.report(Progress{State: StateRejected, Error: ErrTransferRejected, Manifest: &manifest, PathType: session.PathType()})
		return nil, ErrTransferRejected
	}
	if destDir == "" {
		destDir = r.cfg.OutputDir
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		_ = protocol.WriteFrame(ctrl, protocol.MsgError, protocol.ErrorPayload{Message: err.Error()})
		return nil, err
	}

	if manifest.Resumable && !manifest.IsArchive && !useSink && filepath.Clean(destDir) != filepath.Clean(r.cfg.OutputDir) {
		pp := protocol.PartPath(destDir, safeName, manifest.TransferID)
		resumeOffset, partialSHA, _ = protocol.InspectPartial(pp, manifest.TotalSize)
	}

	if err := protocol.WriteFrame(ctrl, protocol.MsgAccept, protocol.AcceptPayload{
		ResumeOffset:  resumeOffset,
		PartialSHA256: partialSHA,
	}); err != nil {
		return nil, fmt.Errorf("send accept: %w", err)
	}

	resumeEnv, err := protocol.ReadFrame(ctrl)
	if err != nil {
		return nil, fmt.Errorf("read resume ack: %w", err)
	}
	if resumeEnv.Type != protocol.MsgResumeAck {
		return nil, fmt.Errorf("expected resume_ack, got %q", resumeEnv.Type)
	}
	var resumeAck protocol.ResumeAckPayload
	if err := resumeEnv.Decode(&resumeAck); err != nil {
		return nil, fmt.Errorf("decode resume_ack: %w", err)
	}
	effectiveOffset := resumeAck.Offset

	dataStream, err := session.AcceptStream(ctx)
	if err != nil {
		r.report(Progress{State: StateError, Error: err, Manifest: &manifest, PathType: session.PathType()})
		return nil, fmt.Errorf("accept data stream: %w", err)
	}
	defer dataStream.Close()

	type frameResult struct {
		env *protocol.Envelope
		err error
	}
	ctrlCh := make(chan frameResult, 1)
	go func() {
		f, rerr := protocol.ReadFrame(ctrl)
		ctrlCh <- frameResult{env: f, err: rerr}
	}()

	tracker := NewSpeedTracker(effectiveOffset)
	receivedBytes := effectiveOffset
	reportTick := func(n int64) {
		receivedBytes += n
		speed, eta := tracker.Update(receivedBytes, manifest.TotalSize)
		r.report(Progress{
			State:            StateTransferring,
			BytesTransferred: receivedBytes,
			TotalBytes:       manifest.TotalSize,
			ResumedFrom:      effectiveOffset,
			SpeedBytesPerSec: speed,
			ETA:              eta,
			Manifest:         &manifest,
			PathType:         session.PathType(),
		})
	}

	if effectiveOffset > 0 {
		r.report(Progress{
			State:            StateResuming,
			BytesTransferred: effectiveOffset,
			TotalBytes:       manifest.TotalSize,
			ResumedFrom:      effectiveOffset,
			Manifest:         &manifest,
			PathType:         session.PathType(),
		})
	}
	r.report(Progress{
		State:            StateTransferring,
		BytesTransferred: effectiveOffset,
		TotalBytes:       manifest.TotalSize,
		ResumedFrom:      effectiveOffset,
		Manifest:         &manifest,
		PathType:         session.PathType(),
	})

	stopReadWatch := watchReadCancel(ctx, dataStream)

	var (
		hasher     = sha256.New()
		savedPath  string
		partPath   string
		sinkWriter io.WriteCloser
		extractDir string
		streamErr  error
	)

	idleReader := &idleDeadlineReader{
		r:           dataStream,
		idleTimeout: r.cfg.IdleTimeout,
		deadlineDst: dataStream,
	}

	isInlineText := (manifest.EffectivePayloadType() == protocol.PayloadText || manifest.EffectivePayloadType() == protocol.PayloadURL) && manifest.InlineText != "" && len(manifest.InlineText) <= MaxInlineTextBytes
	if isInlineText {
		buf := make([]byte, r.cfg.ChunkSize)
		for {
			if ctx.Err() != nil {
				streamErr = ctx.Err()
				break
			}
			n, rerr := idleReader.Read(buf)
			if n > 0 {
				_, _ = hasher.Write(buf[:n])
				reportTick(int64(n))
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				streamErr = rerr
				break
			}
		}
	} else if useSink {
		if typed, ok := r.sink.(TypedFileSink); ok {
			sinkWriter, _, err = typed.OpenTempTyped(safeName, manifest.TotalSize, manifest.EffectivePayloadType(), manifest.MIMEType)
		} else {
			sinkWriter, _, err = r.sink.OpenTemp(safeName, manifest.TotalSize)
		}
		if err != nil {
			return nil, err
		}
		buf := make([]byte, r.cfg.ChunkSize)
		for {
			if ctx.Err() != nil {
				streamErr = ctx.Err()
				break
			}
			n, rerr := idleReader.Read(buf)
			if n > 0 {
				chunk := buf[:n]
				if _, werr := sinkWriter.Write(chunk); werr != nil {
					streamErr = werr
					break
				}
				_, _ = hasher.Write(chunk)
				reportTick(int64(n))
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				streamErr = rerr
				break
			}
		}
	} else if !manifest.IsArchive {
		partPath = protocol.PartPath(destDir, safeName, manifest.TransferID)
		var outFile *os.File
		if effectiveOffset > 0 {
			outFile, err = os.OpenFile(partPath, os.O_RDWR, 0o644)
			if err != nil {
				return nil, err
			}

			if _, err := outFile.Seek(0, io.SeekStart); err != nil {
				_ = outFile.Close()
				return nil, err
			}
			if _, err := io.CopyN(hasher, outFile, effectiveOffset); err != nil {
				_ = outFile.Close()
				return nil, err
			}
			if _, err := outFile.Seek(effectiveOffset, io.SeekStart); err != nil {
				_ = outFile.Close()
				return nil, err
			}
		} else {
			outFile, err = os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				return nil, err
			}
		}

		buf := make([]byte, r.cfg.ChunkSize)
		for {
			if ctx.Err() != nil {
				streamErr = ctx.Err()
				break
			}
			n, rerr := idleReader.Read(buf)
			if n > 0 {
				chunk := buf[:n]
				if _, werr := outFile.Write(chunk); werr != nil {
					streamErr = werr
					break
				}
				_, _ = hasher.Write(chunk)
				reportTick(int64(n))
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				streamErr = rerr
				break
			}
		}
		if closeErr := outFile.Close(); closeErr != nil && streamErr == nil {
			streamErr = closeErr
		}
	} else {
		folderName := safeName
		if manifest.EffectivePayloadType() == protocol.PayloadBundle {
			folderName = fmt.Sprintf("%s_%s", time.Now().Format("2006-01-02"), safeName)
		}
		extractDir = protocol.ResolveConflictPath(filepath.Join(destDir, folderName))

		if err := os.MkdirAll(extractDir, 0o755); err != nil {
			return nil, err
		}
		tee := io.TeeReader(idleReader, hasher)
		streamErr = protocol.ExtractTar(ctx, tee, manifest.Compressed, extractDir, reportTick)
	}

	stopReadWatch()
	if streamErr != nil {
		if useSink && sinkWriter != nil {
			_ = r.sink.Abort(safeName, sinkWriter)
		}
		if extractDir != "" {
			_ = os.RemoveAll(extractDir)
		}
		if errors.Is(streamErr, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			if partPath != "" {
				_ = os.Remove(partPath)
			}
			_ = protocol.WriteFrame(ctrl, protocol.MsgCancel, nil)
			r.report(Progress{State: StateCancelled, BytesTransferred: receivedBytes, TotalBytes: manifest.TotalSize, Manifest: &manifest, PathType: session.PathType(), Error: context.Canceled})
			return nil, context.Canceled
		}
		r.report(Progress{State: StateError, BytesTransferred: receivedBytes, TotalBytes: manifest.TotalSize, Manifest: &manifest, PathType: session.PathType(), Error: streamErr})
		return nil, streamErr
	}

	r.report(Progress{
		State:            StateVerifying,
		BytesTransferred: receivedBytes,
		TotalBytes:       manifest.TotalSize,
		ResumedFrom:      effectiveOffset,
		Manifest:         &manifest,
		PathType:         session.PathType(),
	})

	var compRes frameResult
	select {
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.Canceled) && partPath != "" {
			_ = os.Remove(partPath)
		}
		return nil, ctx.Err()
	case compRes = <-ctrlCh:
	}
	if compRes.err != nil {
		if useSink && sinkWriter != nil {
			_ = r.sink.Abort(safeName, sinkWriter)
		}
		if extractDir != "" {
			_ = os.RemoveAll(extractDir)
		}
		err := fmt.Errorf("read complete message: %w", compRes.err)
		r.report(Progress{State: StateError, Error: err, Manifest: &manifest, PathType: session.PathType()})
		return nil, err
	}
	compEnv := compRes.env

	if compEnv.Type == protocol.MsgCancel {
		if useSink && sinkWriter != nil {
			_ = r.sink.Abort(safeName, sinkWriter)
		}
		if partPath != "" {
			_ = os.Remove(partPath)
		}
		if extractDir != "" {
			_ = os.RemoveAll(extractDir)
		}
		r.report(Progress{State: StateCancelled, Manifest: &manifest, PathType: session.PathType(), Error: context.Canceled})
		return nil, context.Canceled
	}
	if compEnv.Type != protocol.MsgComplete {
		if useSink && sinkWriter != nil {
			_ = r.sink.Abort(safeName, sinkWriter)
		}
		err := fmt.Errorf("expected complete message, got %q", compEnv.Type)
		r.report(Progress{State: StateError, Error: err, Manifest: &manifest, PathType: session.PathType()})
		return nil, err
	}

	var comp protocol.CompletePayload
	if err := compEnv.Decode(&comp); err != nil {
		return nil, fmt.Errorf("decode complete payload: %w", err)
	}

	gotSHA := hex.EncodeToString(hasher.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(gotSHA), []byte(comp.SHA256)) != 1 {
		if useSink && sinkWriter != nil {
			_ = r.sink.Abort(safeName, sinkWriter)
		}
		if partPath != "" {
			_ = os.Remove(partPath)
		}
		if extractDir != "" {
			_ = os.RemoveAll(extractDir)
		}
		err := fmt.Errorf("%w: got %s, want %s", ErrChecksumMismatch, gotSHA, comp.SHA256)
		_ = protocol.WriteFrame(ctrl, protocol.MsgAck, protocol.AckPayload{OK: false, Error: err.Error()})
		r.report(Progress{State: StateError, Error: err, Manifest: &manifest, PathType: session.PathType()})
		return nil, err
	}

	if isInlineText {
		savedPath = ""
	} else if useSink {
		committedPath, cerr := r.sink.Commit(safeName, sinkWriter)
		if cerr != nil {
			_ = protocol.WriteFrame(ctrl, protocol.MsgAck, protocol.AckPayload{OK: false, Error: cerr.Error()})
			return nil, fmt.Errorf("commit file: %w", cerr)
		}
		savedPath = committedPath
	} else if !manifest.IsArchive {
		finalPath := protocol.ResolveConflictPath(filepath.Join(destDir, safeName))
		if err := os.Rename(partPath, finalPath); err != nil {
			_ = protocol.WriteFrame(ctrl, protocol.MsgAck, protocol.AckPayload{OK: false, Error: err.Error()})
			return nil, fmt.Errorf("commit file: %w", err)
		}
		savedPath = finalPath
	} else {
		savedPath = extractDir
	}

	_ = protocol.WriteFrame(ctrl, protocol.MsgAck, protocol.AckPayload{OK: true})
	_ = ctrl.Close()
	if ds, ok := ctrl.(readDeadlineSetter); ok {
		_ = ds.SetReadDeadline(time.Now().Add(2 * time.Second))
	}
	var drain [1]byte
	_, _ = ctrl.Read(drain[:])

	textContent := ""
	if isInlineText {
		textContent = manifest.InlineText
	}
	r.report(Progress{
		State:            StateCompleted,
		BytesTransferred: receivedBytes,
		TotalBytes:       manifest.TotalSize,
		ResumedFrom:      effectiveOffset,
		Manifest:         &manifest,
		SHA256:           gotSHA,
		SavedPath:        savedPath,
		TextContent:      textContent,
		PathType:         session.PathType(),
	})

	return &Result{
		Manifest:         manifest,
		BytesTransferred: receivedBytes,
		ResumedFrom:      effectiveOffset,
		SHA256:           gotSHA,
		SavedPath:        savedPath,
		TextContent:      textContent,
		PathType:         session.PathType(),
		Duration:         time.Since(start),
	}, nil
}

type idleDeadlineReader struct {
	r           io.Reader
	idleTimeout time.Duration
	deadlineDst any
}

func (i *idleDeadlineReader) Read(p []byte) (int, error) {
	if i.idleTimeout > 0 {
		if ds, ok := i.deadlineDst.(readDeadlineSetter); ok {
			_ = ds.SetReadDeadline(time.Now().Add(i.idleTimeout))
		}
	}
	return i.r.Read(p)
}
