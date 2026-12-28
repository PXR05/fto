package cli

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFindUIBinarySiblingFirst(t *testing.T) {
	dir := t.TempDir()
	self := filepath.Join(dir, "fto")
	sib := filepath.Join(dir, "fto-ui")
	if err := os.WriteFile(sib, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := findUIBinary("linux", self, func(string) (string, error) {
		return "/usr/bin/fto-ui", nil
	})
	if err != nil {
		t.Fatalf("findUIBinary: %v", err)
	}
	if got != sib {
		t.Fatalf("got %q, want sibling %q", got, sib)
	}
}

func TestFindUIBinaryFallbackPath(t *testing.T) {
	dir := t.TempDir()
	self := filepath.Join(dir, "fto.exe")
	got, err := findUIBinary("windows", self, func(name string) (string, error) {
		if name != "fto-ui.exe" {
			t.Fatalf("expected fto-ui.exe lookup, got %q", name)
		}
		return `C:\Program Files\fto\fto-ui.exe`, nil
	})
	if err != nil {
		t.Fatalf("findUIBinary: %v", err)
	}
	if got != `C:\Program Files\fto\fto-ui.exe` {
		t.Fatalf("got %q", got)
	}
}

func TestFindUIBinaryNotFound(t *testing.T) {
	dir := t.TempDir()
	_, err := findUIBinary("linux", filepath.Join(dir, "fto"), func(string) (string, error) {
		return "", errors.New("not found")
	})
	if err == nil {
		t.Fatal("expected error when fto-ui is absent")
	}
}
