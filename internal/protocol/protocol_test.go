package protocol

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFramingRoundTripAndSizeLimit(t *testing.T) {
	var buf bytes.Buffer
	want := HelloPayload{
		Token: "secret-tok",
		Manifest: Manifest{
			TransferID: "abc123",
			Name:       "hello.txt",
			TotalSize:  42,
			EntryCount: 1,
		},
	}
	if err := WriteFrame(&buf, MsgHello, want); err != nil {
		t.Fatalf("WriteFrame: %v", err)
	}
	env, err := ReadFrame(&buf)
	if err != nil {
		t.Fatalf("ReadFrame: %v", err)
	}
	if env.Type != MsgHello {
		t.Fatalf("got type %s, want %s", env.Type, MsgHello)
	}
	var got HelloPayload
	if err := env.Decode(&got); err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if got.Token != want.Token || got.Manifest.Name != want.Manifest.Name {
		t.Fatalf("round-trip mismatch: %+v", got)
	}

	var badHeader [4]byte
	binary.BigEndian.PutUint32(badHeader[:], MaxFrameSize+1)
	if _, err := ReadFrame(bytes.NewReader(badHeader[:])); !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("expected ErrFrameTooLarge, got %v", err)
	}
}

func TestPathSanitizationAndTraversalRejection(t *testing.T) {
	dir := t.TempDir()
	badNames := []string{"", ".", "..", "../evil", `a\b`, "C:evil", "CON", "nul.txt", "a\x00b"}
	for _, name := range badNames {
		if _, err := SanitizeFilename(name); err == nil {
			t.Errorf("expected SanitizeFilename(%q) to fail", name)
		}
	}
	badRelPaths := []string{"../../etc/passwd", "/abs/path", `C:\Windows\System32`, "dir/../escape", "dir/CON.txt"}
	for _, p := range badRelPaths {
		if _, err := SafeJoin(dir, p); err == nil {
			t.Errorf("expected SafeJoin(%q) to fail", p)
		}
	}
	good, err := SafeJoin(dir, "folder/sub/file.txt")
	if err != nil {
		t.Fatalf("SafeJoin valid failed: %v", err)
	}
	if filepath.Dir(good) != filepath.Join(dir, "folder", "sub") {
		t.Fatalf("unexpected SafeJoin result: %s", good)
	}
}

func TestTarStreamRoundTripPlainAndGzip(t *testing.T) {
	for _, compress := range []bool{false, true} {
		name := "plain"
		if compress {
			name = "gzip"
		}
		t.Run(name, func(t *testing.T) {
			src := t.TempDir()
			dst := t.TempDir()

			sub := filepath.Join(src, "bundle", "nested")
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			f1 := filepath.Join(src, "bundle", "a.txt")
			f2 := filepath.Join(sub, "b.bin")
			_ = os.WriteFile(f1, []byte("alpha"), 0o644)
			_ = os.WriteFile(f2, []byte("beta-data"), 0o644)

			var buf bytes.Buffer
			if err := StreamTar(context.Background(), []string{filepath.Join(src, "bundle")}, compress, &buf); err != nil {
				t.Fatalf("StreamTar: %v", err)
			}
			if err := ExtractTar(context.Background(), &buf, compress, dst, nil); err != nil {
				t.Fatalf("ExtractTar: %v", err)
			}
			got1, err := os.ReadFile(filepath.Join(dst, "bundle", "a.txt"))
			if err != nil || string(got1) != "alpha" {
				t.Fatalf("a.txt mismatch: %q, err=%v", got1, err)
			}
			got2, err := os.ReadFile(filepath.Join(dst, "bundle", "nested", "b.bin"))
			if err != nil || string(got2) != "beta-data" {
				t.Fatalf("b.bin mismatch: %q, err=%v", got2, err)
			}
		})
	}
}

func TestExtractTarRejectsSymlink(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = tw.WriteHeader(&tar.Header{
		Name:     "evil-link",
		Typeflag: tar.TypeSymlink,
		Linkname: "/etc/passwd",
	})
	_ = tw.Close()

	if err := ExtractTar(context.Background(), &buf, false, t.TempDir(), nil); err == nil {
		t.Fatal("expected symlink extraction to fail")
	}
}

func TestResumeInspectAndVerifyPrefix(t *testing.T) {
	dir := t.TempDir()
	full := []byte("0123456789abcdef0123456789abcdef")
	srcPath := filepath.Join(dir, "data.bin")
	if err := os.WriteFile(srcPath, full, 0o644); err != nil {
		t.Fatal(err)
	}
	partPath := PartPath(dir, "data.bin", "deadbeef12345678")
	if err := os.WriteFile(partPath, full[:16], 0o644); err != nil {
		t.Fatal(err)
	}

	off, sumHex, err := InspectPartial(partPath, int64(len(full)))
	if err != nil {
		t.Fatalf("InspectPartial: %v", err)
	}
	if off != 16 {
		t.Fatalf("got offset %d, want 16", off)
	}

	f, err := os.Open(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	h, ok, err := VerifyPrefixSHA256(f, off, sumHex)
	if err != nil || !ok {
		t.Fatalf("VerifyPrefixSHA256 failed: ok=%v err=%v", ok, err)
	}

	if _, err := h.Write(full[16:]); err != nil {
		t.Fatal(err)
	}
	wantFull := sha256.Sum256(full)
	if hex.EncodeToString(h.Sum(nil)) != hex.EncodeToString(wantFull[:]) {
		t.Fatal("seeded hasher did not match full SHA-256")
	}

	_, ok, err = VerifyPrefixSHA256(f, off, "0000000000000000000000000000000000000000000000000000000000000000")
	if err != nil || ok {
		t.Fatalf("expected invalid prefix check to return ok=false, got ok=%v err=%v", ok, err)
	}
}
