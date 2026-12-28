package transfer

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"fto/internal/config"
)

func TestSendSourcesSingleFileAndMultiFile(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()

	p1 := filepath.Join(srcDir, "alpha.txt")
	p2 := filepath.Join(srcDir, "beta.txt")
	data1 := bytes.Repeat([]byte("hello-fto-source-1"), 256)
	data2 := bytes.Repeat([]byte("hello-fto-source-2"), 128)
	if err := os.WriteFile(p1, data1, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p2, data2, 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("single_path_source", func(t *testing.T) {
		s1, s2 := newPipeSessionPair()
		src, err := NewPathFileSource(p1, "")
		if err != nil {
			t.Fatal(err)
		}
		cfg := config.Default()
		cfg.OutputDir = dstDir

		errCh := make(chan error, 1)
		var recvRes *Result
		go func() {
			var rerr error
			recvRes, rerr = NewReceiver(cfg, nil, nil).Receive(context.Background(), s2, "tok1")
			errCh <- rerr
		}()

		sendRes, err := NewSender(cfg, nil).SendSources(context.Background(), s1, "tok1", []FileSource{src})
		if err != nil {
			t.Fatalf("SendSources single: %v", err)
		}
		if err := <-errCh; err != nil {
			t.Fatalf("Receive single: %v", err)
		}
		if sendRes.SHA256 != recvRes.SHA256 {
			t.Fatalf("sha mismatch: %s vs %s", sendRes.SHA256, recvRes.SHA256)
		}
		got, err := os.ReadFile(recvRes.SavedPath)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, data1) {
			t.Fatalf("content mismatch")
		}
	})

	t.Run("multi_path_archive_sources", func(t *testing.T) {
		s1, s2 := newPipeSessionPair()
		src1, err := NewPathFileSource(p1, "nested/alpha.txt")
		if err != nil {
			t.Fatal(err)
		}
		src2, err := NewPathFileSource(p2, "beta.txt")
		if err != nil {
			t.Fatal(err)
		}
		cfg := config.Default()
		cfg.OutputDir = t.TempDir()

		errCh := make(chan error, 1)
		var recvRes *Result
		go func() {
			var rerr error
			recvRes, rerr = NewReceiver(cfg, nil, nil).Receive(context.Background(), s2, "tok2")
			errCh <- rerr
		}()

		sendRes, err := NewSender(cfg, nil).SendSources(context.Background(), s1, "tok2", []FileSource{src1, src2})
		if err != nil {
			t.Fatalf("SendSources multi: %v", err)
		}
		if err := <-errCh; err != nil {
			t.Fatalf("Receive multi: %v", err)
		}
		if sendRes.SHA256 != recvRes.SHA256 {
			t.Fatalf("sha mismatch: %s vs %s", sendRes.SHA256, recvRes.SHA256)
		}
		got1, err := os.ReadFile(filepath.Join(recvRes.SavedPath, "nested", "alpha.txt"))
		if err != nil {
			t.Fatal(err)
		}
		got2, err := os.ReadFile(filepath.Join(recvRes.SavedPath, "beta.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got1, data1) || !bytes.Equal(got2, data2) {
			t.Fatalf("archive content mismatch")
		}
	})
}

func TestDirFileSinkCommitAndAbort(t *testing.T) {
	dir := t.TempDir()
	sink := NewDirFileSink(dir, "t123")

	w, off, err := sink.OpenTemp("sample.bin", 10)
	if err != nil {
		t.Fatal(err)
	}
	if off != 0 {
		t.Fatalf("expected offset 0, got %d", off)
	}
	if _, err := w.Write([]byte("0123456789")); err != nil {
		t.Fatal(err)
	}
	saved, err := sink.Commit("sample.bin", w)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(saved)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "0123456789" {
		t.Fatalf("unexpected content %q", string(got))
	}

	w2, _, err := sink.OpenTemp("aborted.bin", 5)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w2.Write([]byte("123"))
	if err := sink.Abort("aborted.bin", w2); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected only committed file to remain, got %d entries", len(entries))
	}
}
