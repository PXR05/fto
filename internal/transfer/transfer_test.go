package transfer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fto/internal/config"
	"fto/internal/protocol"
	"fto/internal/transport"
)

type pipeSession struct {
	openCh   chan io.ReadWriteCloser
	acceptCh chan io.ReadWriteCloser
}

func newPipeSessionPair() (*pipeSession, *pipeSession) {
	aToB := make(chan io.ReadWriteCloser, 8)
	bToA := make(chan io.ReadWriteCloser, 8)
	return &pipeSession{openCh: aToB, acceptCh: bToA},
		&pipeSession{openCh: bToA, acceptCh: aToB}
}

func (p *pipeSession) OpenStream(ctx context.Context) (io.ReadWriteCloser, error) {
	c1, c2 := net.Pipe()
	select {
	case <-ctx.Done():
		_ = c1.Close()
		_ = c2.Close()
		return nil, ctx.Err()
	case p.openCh <- c2:
		return c1, nil
	}
}

func (p *pipeSession) AcceptStream(ctx context.Context) (io.ReadWriteCloser, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case c := <-p.acceptCh:
		return c, nil
	}
}

func (p *pipeSession) RemoteAddr() string           { return "in-memory" }
func (p *pipeSession) PathType() transport.PathType { return transport.PathInMemory }
func (p *pipeSession) Close() error                 { return nil }

func TestSingleFileTransferAndSHA256(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	data := bytes.Repeat([]byte("fto-modern-p2p"), 10000)
	srcPath := filepath.Join(srcDir, "payload.bin")
	if err := os.WriteFile(srcPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	wantSum := sha256.Sum256(data)
	wantHex := hex.EncodeToString(wantSum[:])

	sSess, rSess := newPipeSessionPair()
	cfg := config.Default()
	cfg.OutputDir = dstDir

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	var recvRes *Result
	go func() {
		var err error
		recvRes, err = NewReceiver(cfg, nil, nil).Receive(ctx, rSess, "tok-1")
		errCh <- err
	}()

	sendRes, err := NewSender(cfg, nil).Send(ctx, sSess, "tok-1", []string{srcPath})
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("Receive failed: %v", err)
	}
	if sendRes.SHA256 != wantHex || recvRes.SHA256 != wantHex {
		t.Fatalf("SHA-256 mismatch: send=%s recv=%s want=%s", sendRes.SHA256, recvRes.SHA256, wantHex)
	}
	got, err := os.ReadFile(recvRes.SavedPath)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("saved file content mismatch (err=%v, len=%d)", err, len(got))
	}
}

func TestZeroByteFileTransfer(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	srcPath := filepath.Join(srcDir, "empty.txt")
	if err := os.WriteFile(srcPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	sSess, rSess := newPipeSessionPair()
	cfg := config.Default()
	cfg.OutputDir = dstDir
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	var recvRes *Result
	go func() {
		var err error
		recvRes, err = NewReceiver(cfg, nil, nil).Receive(ctx, rSess, "tok")
		errCh <- err
	}()
	if _, err := NewSender(cfg, nil).Send(ctx, sSess, "tok", []string{srcPath}); err != nil {
		t.Fatalf("Send empty: %v", err)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("Receive empty: %v", err)
	}
	info, err := os.Stat(recvRes.SavedPath)
	if err != nil || info.Size() != 0 {
		t.Fatalf("expected 0-byte saved file, got err=%v", err)
	}
}

func TestDirectoryTransferWithGzip(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	bundle := filepath.Join(srcDir, "mydir")
	_ = os.MkdirAll(filepath.Join(bundle, "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(bundle, "one.txt"), []byte("hello one"), 0o644)
	_ = os.WriteFile(filepath.Join(bundle, "sub", "two.txt"), []byte("hello two"), 0o644)

	sSess, rSess := newPipeSessionPair()
	cfg := config.Default()
	cfg.OutputDir = dstDir
	cfg.Compress = true

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	var recvRes *Result
	go func() {
		var err error
		recvRes, err = NewReceiver(cfg, nil, nil).Receive(ctx, rSess, "tok")
		errCh <- err
	}()

	if _, err := NewSender(cfg, nil).Send(ctx, sSess, "tok", []string{bundle}); err != nil {
		t.Fatalf("Send dir: %v", err)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("Receive dir: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(recvRes.SavedPath, "mydir", "sub", "two.txt"))
	if err != nil || string(got) != "hello two" {
		t.Fatalf("extracted file mismatch: %q, err=%v", got, err)
	}
}

func TestTransferRejection(t *testing.T) {
	srcDir := t.TempDir()
	srcPath := filepath.Join(srcDir, "reject.txt")
	_ = os.WriteFile(srcPath, []byte("nope"), 0o644)

	sSess, rSess := newPipeSessionPair()
	cfg := config.Default()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		approve := func(context.Context, protocol.Manifest, string, transport.PathType, int64) (string, bool, error) {
			return "", false, nil
		}
		_, err := NewReceiver(cfg, approve, nil).Receive(ctx, rSess, "tok")
		errCh <- err
	}()

	_, sendErr := NewSender(cfg, nil).Send(ctx, sSess, "tok", []string{srcPath})
	recvErr := <-errCh
	if !errors.Is(sendErr, ErrTransferRejected) {
		t.Fatalf("expected sender ErrTransferRejected, got %v", sendErr)
	}
	if !errors.Is(recvErr, ErrTransferRejected) {
		t.Fatalf("expected receiver ErrTransferRejected, got %v", recvErr)
	}
}

func TestResumableTransferValidPartial(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	data := bytes.Repeat([]byte("resume-me-012345"), 4096)
	srcPath := filepath.Join(srcDir, "big.bin")
	if err := os.WriteFile(srcPath, data, 0o644); err != nil {
		t.Fatal(err)
	}

	manifest, err := protocol.BuildManifest([]string{srcPath}, 8192, false)
	if err != nil {
		t.Fatal(err)
	}
	half := int64(len(data) / 2)
	partPath := protocol.PartPath(dstDir, "big.bin", manifest.TransferID)
	if err := os.WriteFile(partPath, data[:half], 0o644); err != nil {
		t.Fatal(err)
	}

	sSess, rSess := newPipeSessionPair()
	cfg := config.Default()
	cfg.OutputDir = dstDir
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	var recvRes *Result
	go func() {
		var err error
		recvRes, err = NewReceiver(cfg, nil, nil).Receive(ctx, rSess, "tok")
		errCh <- err
	}()

	sendRes, err := NewSender(cfg, nil).Send(ctx, sSess, "tok", []string{srcPath})
	if err != nil {
		t.Fatalf("Send resume: %v", err)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("Receive resume: %v", err)
	}
	if sendRes.ResumedFrom != half || recvRes.ResumedFrom != half {
		t.Fatalf("expected resume from %d, got send=%d recv=%d", half, sendRes.ResumedFrom, recvRes.ResumedFrom)
	}
	got, err := os.ReadFile(recvRes.SavedPath)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("resumed file mismatch (err=%v, len=%d)", err, len(got))
	}
}

func TestResumableTransferCorruptedPartialFallsBackToZero(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	data := bytes.Repeat([]byte("corrupt-check-ab"), 1024)
	srcPath := filepath.Join(srcDir, "chk.bin")
	if err := os.WriteFile(srcPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	manifest, err := protocol.BuildManifest([]string{srcPath}, 4096, false)
	if err != nil {
		t.Fatal(err)
	}
	corrupt := bytes.Repeat([]byte("X"), len(data)/2)
	partPath := protocol.PartPath(dstDir, "chk.bin", manifest.TransferID)
	if err := os.WriteFile(partPath, corrupt, 0o644); err != nil {
		t.Fatal(err)
	}

	sSess, rSess := newPipeSessionPair()
	cfg := config.Default()
	cfg.OutputDir = dstDir
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	var recvRes *Result
	go func() {
		var err error
		recvRes, err = NewReceiver(cfg, nil, nil).Receive(ctx, rSess, "tok")
		errCh <- err
	}()
	sendRes, err := NewSender(cfg, nil).Send(ctx, sSess, "tok", []string{srcPath})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("Receive: %v", err)
	}
	if sendRes.ResumedFrom != 0 || recvRes.ResumedFrom != 0 {
		t.Fatalf("expected fallback to offset 0, got send=%d recv=%d", sendRes.ResumedFrom, recvRes.ResumedFrom)
	}
	got, err := os.ReadFile(recvRes.SavedPath)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("restarted file content mismatch (err=%v)", err)
	}
}
