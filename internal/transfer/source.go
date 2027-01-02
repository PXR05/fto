package transfer

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"fto/internal/protocol"
	"fto/internal/transport"
)

type FileSource interface {
	Name() string
	RelPath() string
	Size() int64
	IsDir() bool
	Open() (io.ReadCloser, error)
}

type FileSink interface {
	OpenTemp(relPath string, size int64) (io.WriteCloser, int64, error)
	Commit(relPath string, tempWriter io.WriteCloser) (string, error)
	Abort(relPath string, tempWriter io.WriteCloser) error
}

type TypedFileSink interface {
	FileSink
	OpenTempTyped(relPath string, size int64, payloadType, mimeType string) (io.WriteCloser, int64, error)
}

type ThumbnailSource interface {
	Thumbnail() (b64 string, mimeType string)
}

const MaxInlineTextBytes = 64 * 1024

type TextSource struct {
	text        string
	name        string
	payloadType string
	mimeType    string
}

func NewTextSource(text string, isURL bool) *TextSource {
	trimmed := strings.TrimSpace(text)
	pt := protocol.PayloadText
	name := "text.txt"
	mt := "text/plain; charset=utf-8"
	if isURL || protocol.IsSafeWebURL(trimmed) {
		if protocol.IsSafeWebURL(trimmed) {
			pt = protocol.PayloadURL
			name = "link.txt"
			mt = "text/uri-list"
			text = trimmed
		}
	}
	return &TextSource{
		text:        text,
		name:        name,
		payloadType: pt,
		mimeType:    mt,
	}
}

func (t *TextSource) Name() string        { return t.name }
func (t *TextSource) RelPath() string     { return t.name }
func (t *TextSource) Size() int64         { return int64(len(t.text)) }
func (t *TextSource) IsDir() bool         { return false }
func (t *TextSource) PayloadType() string { return t.payloadType }
func (t *TextSource) MIMEType() string    { return t.mimeType }
func (t *TextSource) Text() string        { return t.text }
func (t *TextSource) Open() (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader([]byte(t.text))), nil
}

type PathFileSource struct {
	path    string
	relPath string
	name    string
	size    int64
	isDir   bool
}

func NewPathFileSource(path string, relPath string) (*PathFileSource, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(filepath.Clean(path))
	if relPath == "" {
		relPath = name
	}
	return &PathFileSource{
		path:    path,
		relPath: filepath.ToSlash(relPath),
		name:    name,
		size:    info.Size(),
		isDir:   info.IsDir(),
	}, nil
}

func (p *PathFileSource) Name() string                 { return p.name }
func (p *PathFileSource) RelPath() string              { return p.relPath }
func (p *PathFileSource) Size() int64                  { return p.size }
func (p *PathFileSource) IsDir() bool                  { return p.isDir }
func (p *PathFileSource) Open() (io.ReadCloser, error) { return os.Open(p.path) }

type FDFileSource struct {
	mu        sync.Mutex
	file      *os.File
	opened    bool
	name      string
	relPath   string
	size      int64
	thumbB64  string
	thumbMIME string
}

func NewFDFileSource(fd int, relPath string, size int64) (*FDFileSource, error) {
	if fd < 0 {
		return nil, errors.New("invalid file descriptor")
	}
	cleanRel := filepath.ToSlash(strings.TrimLeft(strings.TrimSpace(relPath), "/\\"))
	if cleanRel == "" {
		return nil, errors.New("empty relative path")
	}
	name := filepath.Base(cleanRel)
	f := os.NewFile(uintptr(fd), name)
	if f == nil {
		return nil, errors.New("failed to wrap file descriptor")
	}
	if size < 0 {
		if info, err := f.Stat(); err == nil {
			size = info.Size()
		}
	}
	return &FDFileSource{
		file:    f,
		name:    name,
		relPath: cleanRel,
		size:    size,
	}, nil
}

func (f *FDFileSource) Name() string    { return f.name }
func (f *FDFileSource) RelPath() string { return f.relPath }
func (f *FDFileSource) Size() int64     { return f.size }
func (f *FDFileSource) IsDir() bool     { return false }

func (f *FDFileSource) SetThumbnail(b64, mimeType string) {
	f.mu.Lock()
	f.thumbB64 = b64
	f.thumbMIME = mimeType
	f.mu.Unlock()
}

func (f *FDFileSource) Thumbnail() (string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.thumbB64, f.thumbMIME
}

func (f *FDFileSource) SeekStart() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.file == nil {
		return errors.New("file descriptor already closed")
	}
	_, err := f.file.Seek(0, io.SeekStart)
	return err
}

func (f *FDFileSource) File() *os.File {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.file
}

func (f *FDFileSource) Open() (io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.file == nil {
		return nil, errors.New("file descriptor already closed")
	}
	if f.opened {
		if _, err := f.file.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
	}
	f.opened = true
	return &fdReadCloser{parent: f}, nil
}

func (f *FDFileSource) Close() error {
	f.mu.Lock()
	file := f.file
	f.file = nil
	f.mu.Unlock()
	if file != nil {
		return file.Close()
	}
	return nil
}

type fdReadCloser struct {
	parent *FDFileSource
}

func (r *fdReadCloser) Read(p []byte) (int, error) {
	r.parent.mu.Lock()
	file := r.parent.file
	r.parent.mu.Unlock()
	if file == nil {
		return 0, io.ErrClosedPipe
	}
	return file.Read(p)
}

func (r *fdReadCloser) Close() error {
	return nil
}

type DirFileSink struct {
	Dir        string
	TransferID string
	mu         sync.Mutex
	tempPaths  map[io.WriteCloser]string
}

func NewDirFileSink(dir, transferID string) *DirFileSink {
	return &DirFileSink{
		Dir:        dir,
		TransferID: transferID,
		tempPaths:  make(map[io.WriteCloser]string),
	}
}

func (s *DirFileSink) OpenTemp(relPath string, size int64) (io.WriteCloser, int64, error) {
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return nil, 0, err
	}
	safe, err := protocol.SanitizeFilename(filepath.Base(relPath))
	if err != nil {
		return nil, 0, err
	}
	tid := s.TransferID
	if tid == "" {
		tid = "direct"
	}
	partPath := protocol.PartPath(s.Dir, safe, tid)
	var offset int64
	if info, err := os.Stat(partPath); err == nil && info.Mode().IsRegular() && info.Size() > 0 && (size <= 0 || info.Size() <= size) {
		offset = info.Size()
	}
	flags := os.O_CREATE | os.O_WRONLY
	if offset > 0 {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(partPath, flags, 0o644)
	if err != nil {
		return nil, 0, err
	}
	s.mu.Lock()
	s.tempPaths[f] = partPath
	s.mu.Unlock()
	return f, offset, nil
}

func (s *DirFileSink) Commit(relPath string, tempWriter io.WriteCloser) (string, error) {
	s.mu.Lock()
	partPath := s.tempPaths[tempWriter]
	delete(s.tempPaths, tempWriter)
	s.mu.Unlock()
	if tempWriter != nil {
		if err := tempWriter.Close(); err != nil {
			return "", err
		}
	}
	if partPath == "" {
		return "", errors.New("unknown temp writer")
	}
	safe, err := protocol.SanitizeFilename(filepath.Base(relPath))
	if err != nil {
		return "", err
	}
	finalPath := protocol.ResolveConflictPath(filepath.Join(s.Dir, safe))
	if err := os.Rename(partPath, finalPath); err != nil {
		return "", err
	}
	return finalPath, nil
}

func (s *DirFileSink) Abort(_ string, tempWriter io.WriteCloser) error {
	s.mu.Lock()
	partPath := s.tempPaths[tempWriter]
	delete(s.tempPaths, tempWriter)
	s.mu.Unlock()
	if tempWriter != nil {
		_ = tempWriter.Close()
	}
	if partPath != "" {
		return os.Remove(partPath)
	}
	return nil
}

func extractSourceThumbnail(src FileSource) (string, string) {
	ths, ok := src.(ThumbnailSource)
	if !ok {
		return "", ""
	}
	b64, tm := ths.Thumbnail()
	if b64 == "" {
		return "", ""
	}
	if _, normMIME, err := protocol.ValidateThumbnail(b64, tm); err == nil {
		return b64, normMIME
	}
	return "", ""
}

func BuildManifestFromSources(sources []FileSource, chunkSize int, compress bool) (*protocol.Manifest, error) {
	if len(sources) == 0 {
		return nil, errors.New("no sources provided")
	}
	if len(sources) == 1 && !sources[0].IsDir() {
		src := sources[0]
		h := sha256.New()
		_, _ = fmt.Fprintf(h, "%s|%d|%d", src.Name(), src.Size(), time.Now().UnixNano())
		pt := protocol.PayloadFile
		mt := mime.TypeByExtension(strings.ToLower(filepath.Ext(src.Name())))
		if idx := strings.IndexByte(mt, ';'); idx >= 0 {
			mt = strings.TrimSpace(mt[:idx])
		}
		inlineText := ""
		resumable := false
		var thumbB64, thumbMIME string
		if ts, ok := src.(*TextSource); ok {
			pt = ts.PayloadType()
			mt = ts.MIMEType()
			if len(ts.Text()) <= MaxInlineTextBytes {
				inlineText = ts.Text()
			}
		} else if ps, ok := src.(*PathFileSource); ok {
			pt, mt = protocol.ClassifyFilePayload(ps.path)
			resumable = true
			if info, serr := os.Stat(ps.path); serr == nil {
				h = sha256.New()
				_, _ = fmt.Fprintf(h, "%s|%d|%d|", ps.Name(), info.Size(), info.ModTime().UnixNano())
				if f, oerr := os.Open(ps.path); oerr == nil {
					_, _ = io.CopyN(h, f, 64*1024)
					_ = f.Close()
				}
			}
			if pt == protocol.PayloadMedia && strings.HasPrefix(strings.ToLower(mt), "image/") {
				if b64, outMIME, terr := protocol.GenerateThumbnail(ps.path, mt); terr == nil {
					thumbB64, thumbMIME = b64, outMIME
				}
			}
		} else if fds, ok := src.(*FDFileSource); ok {
			if strings.HasPrefix(mt, "image/") || strings.HasPrefix(mt, "video/") {
				pt = protocol.PayloadMedia
			}
			if f := fds.File(); f != nil {
				if _, serr := f.Seek(0, io.SeekStart); serr == nil {
					resumable = true
					h = sha256.New()
					_, _ = fmt.Fprintf(h, "%s|%d|", fds.Name(), fds.Size())
					_, _ = io.CopyN(h, f, 64*1024)
					_, _ = f.Seek(0, io.SeekStart)
				}
			}
		} else if strings.HasPrefix(mt, "image/") || strings.HasPrefix(mt, "video/") {
			pt = protocol.PayloadMedia
		}
		if thumbB64 == "" {
			thumbB64, thumbMIME = extractSourceThumbnail(src)
		}
		return &protocol.Manifest{
			TransferID:    hex.EncodeToString(h.Sum(nil))[:16],
			Name:          src.Name(),
			TotalSize:     src.Size(),
			EntryCount:    1,
			IsArchive:     false,
			Compressed:    false,
			Resumable:     resumable,
			ChunkSize:     chunkSize,
			PayloadType:   pt,
			MIMEType:      mt,
			InlineText:    inlineText,
			ThumbnailB64:  thumbB64,
			ThumbnailMIME: thumbMIME,
		}, nil
	}

	var totalSize int64
	var entryCount int
	var thumbB64, thumbMIME string
	var firstImagePath, firstImageMIME string
	h := sha256.New()
	for _, src := range sources {
		if src.IsDir() {
			continue
		}
		totalSize += src.Size()
		entryCount++
		_, _ = fmt.Fprintf(h, "%s|%d\n", src.RelPath(), src.Size())
		if thumbB64 == "" {
			thumbB64, thumbMIME = extractSourceThumbnail(src)
		}
		if firstImagePath == "" {
			if ps, ok := src.(*PathFileSource); ok {
				if pt, mt := protocol.ClassifyFilePayload(ps.path); pt == protocol.PayloadMedia && strings.HasPrefix(strings.ToLower(mt), "image/") {
					firstImagePath, firstImageMIME = ps.path, mt
				}
			}
		}
	}
	if thumbB64 == "" && firstImagePath != "" {
		if b64, outMIME, terr := protocol.GenerateThumbnail(firstImagePath, firstImageMIME); terr == nil {
			thumbB64, thumbMIME = b64, outMIME
		}
	}
	name := sources[0].Name()
	if len(sources) > 1 {
		name = fmt.Sprintf("%s_and_%d_more", name, len(sources)-1)
	}
	pt := protocol.PayloadBundle
	if entryCount <= 1 {
		pt = protocol.PayloadFile
	}
	return &protocol.Manifest{
		TransferID:    hex.EncodeToString(h.Sum(nil))[:16],
		Name:          name,
		TotalSize:     totalSize,
		EntryCount:    entryCount,
		IsArchive:     true,
		Compressed:    compress,
		Resumable:     false,
		ChunkSize:     chunkSize,
		PayloadType:   pt,
		ThumbnailB64:  thumbB64,
		ThumbnailMIME: thumbMIME,
	}, nil
}

func StreamTarSources(ctx context.Context, sources []FileSource, compress bool, w io.Writer) error {
	var out io.Writer = w
	var gz *gzip.Writer
	if compress {
		gz = gzip.NewWriter(w)
		out = gz
	}
	tw := tar.NewWriter(out)
	closeWriters := func() {
		_ = tw.Close()
		if gz != nil {
			_ = gz.Close()
		}
	}

	buf := make([]byte, 64*1024)
	for _, src := range sources {
		if ctx.Err() != nil {
			closeWriters()
			return ctx.Err()
		}
		if src.IsDir() {
			continue
		}
		rel := strings.TrimLeft(filepath.ToSlash(src.RelPath()), "/")
		if rel == "" {
			rel = src.Name()
		}
		hdr := &tar.Header{
			Name:    rel,
			Mode:    0o644,
			Size:    src.Size(),
			ModTime: time.Now(),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			closeWriters()
			return err
		}
		rc, err := src.Open()
		if err != nil {
			closeWriters()
			return err
		}
		var copyErr error
		for {
			if ctx.Err() != nil {
				copyErr = ctx.Err()
				break
			}
			n, rerr := rc.Read(buf)
			if n > 0 {
				if _, werr := tw.Write(buf[:n]); werr != nil {
					copyErr = werr
					break
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				copyErr = rerr
				break
			}
		}
		_ = rc.Close()
		if copyErr != nil {
			closeWriters()
			return copyErr
		}
	}

	if err := tw.Close(); err != nil {
		if gz != nil {
			_ = gz.Close()
		}
		return err
	}
	if gz != nil {
		return gz.Close()
	}
	return nil
}

func (s *Sender) SendSources(ctx context.Context, session transport.Session, token string, sources []FileSource) (*Result, error) {
	return s.SendSourcesWithManifest(ctx, session, token, sources, nil)
}

func (s *Sender) SendSourcesWithManifest(ctx context.Context, session transport.Session, token string, sources []FileSource, manifest *protocol.Manifest) (*Result, error) {
	start := time.Now()
	s.report(Progress{State: StatePreparing, PathType: session.PathType()})

	var err error
	if manifest == nil {
		manifest, err = BuildManifestFromSources(sources, s.cfg.ChunkSize, s.cfg.Compress)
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
		Token:    token,
		Manifest: *manifest,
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
		hasher          hash.Hash = sha256.New()
		effectiveOffset int64
		rc              io.ReadCloser
	)
	if !manifest.IsArchive && len(sources) == 1 {
		if accept.ResumeOffset > 0 && accept.PartialSHA256 != "" {
			if fds, ok := sources[0].(*FDFileSource); ok && fds.File() != nil {
				if h, vok, verr := protocol.VerifyPrefixSHA256(fds.File(), accept.ResumeOffset, accept.PartialSHA256); verr == nil && vok {
					hasher = h
					effectiveOffset = accept.ResumeOffset
				}
			} else if ps, ok := sources[0].(*PathFileSource); ok {
				if f, oerr := os.Open(ps.path); oerr == nil {
					if h, vok, verr := protocol.VerifyPrefixSHA256(f, accept.ResumeOffset, accept.PartialSHA256); verr == nil && vok {
						hasher = h
						effectiveOffset = accept.ResumeOffset
						rc = f
					} else {
						_ = f.Close()
					}
				}
			}
		}
	}

	if err := protocol.WriteFrame(ctrl, protocol.MsgResumeAck, protocol.ResumeAckPayload{Offset: effectiveOffset}); err != nil {
		if rc != nil {
			_ = rc.Close()
		}
		return nil, fmt.Errorf("send resume ack: %w", err)
	}

	dataStream, err := session.OpenStream(ctx)
	if err != nil {
		if rc != nil {
			_ = rc.Close()
		}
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
		var openErr error
		if rc == nil {
			if effectiveOffset > 0 {
				if fds, ok := sources[0].(*FDFileSource); ok && fds.File() != nil {
					rc = &fdReadCloser{parent: fds}
				}
			}
			if rc == nil {
				rc, openErr = sources[0].Open()
			}
		}
		if openErr != nil {
			streamErr = openErr
		} else {
			buf := make([]byte, s.cfg.ChunkSize)
			for {
				if txCtx.Err() != nil {
					streamErr = txCtx.Err()
					break
				}
				n, rerr := rc.Read(buf)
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
			_ = rc.Close()
		}
	} else {
		streamErr = StreamTarSources(txCtx, sources, manifest.Compressed, writer)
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
