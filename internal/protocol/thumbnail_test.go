package protocol

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

func makeSolidRGBA(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func writeTestImage(t *testing.T, path string, isJPEG bool, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if isJPEG {
		err = jpeg.Encode(f, img, &jpeg.Options{Quality: 90})
	} else {
		err = png.Encode(f, img)
	}
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
}

func TestGenerateThumbnailPNGAndJPEGResize(t *testing.T) {
	dir := t.TempDir()

	pngPath := filepath.Join(dir, "wide.png")
	writeTestImage(t, pngPath, false, makeSolidRGBA(1024, 512, color.RGBA{0x20, 0x60, 0xA0, 0xFF}))

	b64, mime, err := GenerateThumbnail(pngPath, "image/png")
	if err != nil {
		t.Fatalf("GenerateThumbnail(png): %v", err)
	}
	if mime != "image/jpeg" {
		t.Fatalf("expected image/jpeg, got %q", mime)
	}
	raw, _, err := ValidateThumbnail(b64, mime)
	if err != nil {
		t.Fatalf("ValidateThumbnail: %v", err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("DecodeConfig thumb: %v", err)
	}
	if cfg.Width != 256 || cfg.Height != 128 {
		t.Fatalf("expected 256x128, got %dx%d", cfg.Width, cfg.Height)
	}

	jpgPath := filepath.Join(dir, "tall.jpg")
	writeTestImage(t, jpgPath, true, makeSolidRGBA(400, 800, color.RGBA{0xD0, 0x40, 0x20, 0xFF}))

	b64, mime, err = GenerateThumbnail(jpgPath, "image/jpeg")
	if err != nil {
		t.Fatalf("GenerateThumbnail(jpeg): %v", err)
	}
	raw, _, err = ValidateThumbnail(b64, mime)
	if err != nil {
		t.Fatalf("ValidateThumbnail(jpeg): %v", err)
	}
	cfg, _, err = image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("DecodeConfig jpeg thumb: %v", err)
	}
	if cfg.Width != 128 || cfg.Height != 256 {
		t.Fatalf("expected 128x256, got %dx%d", cfg.Width, cfg.Height)
	}
}

func TestGenerateThumbnailRespects16KiBCap(t *testing.T) {
	dir := t.TempDir()
	noisePath := filepath.Join(dir, "noise.png")
	img := image.NewRGBA(image.Rect(0, 0, 512, 512))
	rng := rand.New(rand.NewSource(42))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = byte(rng.Intn(256))
		img.Pix[i+1] = byte(rng.Intn(256))
		img.Pix[i+2] = byte(rng.Intn(256))
		img.Pix[i+3] = 255
	}
	writeTestImage(t, noisePath, false, img)

	b64, mime, err := GenerateThumbnail(noisePath, "image/png")
	if err == nil {
		raw, _, verr := ValidateThumbnail(b64, mime)
		if verr != nil {
			t.Fatalf("returned invalid thumbnail: %v", verr)
		}
		if len(raw) > MaxThumbnailBytes {
			t.Fatalf("thumbnail exceeded cap: %d > %d", len(raw), MaxThumbnailBytes)
		}
	} else if !errors.Is(err, ErrThumbnailTooLarge) {
		t.Fatalf("unexpected error for noisy image: %v", err)
	}
}

func TestValidateThumbnailMagicAndAllowlist(t *testing.T) {
	jpegBytes := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}
	webpBytes := append([]byte("RIFF\x24\x00\x00\x00WEBP"), make([]byte, 8)...)

	if _, _, err := ValidateThumbnail(base64.StdEncoding.EncodeToString(jpegBytes), "image/jpeg"); err != nil {
		t.Fatalf("valid jpeg rejected: %v", err)
	}
	if _, _, err := ValidateThumbnail(base64.StdEncoding.EncodeToString(webpBytes), "image/webp"); err != nil {
		t.Fatalf("valid webp rejected: %v", err)
	}
	if _, _, err := ValidateThumbnail(base64.StdEncoding.EncodeToString(jpegBytes), "image/png"); !errors.Is(err, ErrThumbnailBadMIME) {
		t.Fatalf("expected ErrThumbnailBadMIME for image/png, got %v", err)
	}
	if _, _, err := ValidateThumbnail(base64.StdEncoding.EncodeToString(jpegBytes), "image/svg+xml"); !errors.Is(err, ErrThumbnailBadMIME) {
		t.Fatalf("expected ErrThumbnailBadMIME for image/svg+xml, got %v", err)
	}
	if _, _, err := ValidateThumbnail(base64.StdEncoding.EncodeToString(webpBytes), "image/jpeg"); !errors.Is(err, ErrThumbnailBadMagic) {
		t.Fatalf("expected ErrThumbnailBadMagic for spoofed jpeg, got %v", err)
	}
	if _, _, err := ValidateThumbnail(base64.StdEncoding.EncodeToString(jpegBytes), "image/webp"); !errors.Is(err, ErrThumbnailBadMagic) {
		t.Fatalf("expected ErrThumbnailBadMagic for spoofed webp, got %v", err)
	}
	oversized := make([]byte, MaxThumbnailBytes+1)
	oversized[0], oversized[1], oversized[2] = 0xFF, 0xD8, 0xFF
	if _, _, err := ValidateThumbnail(base64.StdEncoding.EncodeToString(oversized), "image/jpeg"); !errors.Is(err, ErrThumbnailTooLarge) {
		t.Fatalf("expected ErrThumbnailTooLarge, got %v", err)
	}

	m := &Manifest{
		ThumbnailB64:  base64.StdEncoding.EncodeToString([]byte("not-a-jpeg")),
		ThumbnailMIME: "image/jpeg",
	}
	SanitizeManifestThumbnail(m)
	if m.ThumbnailB64 != "" || m.ThumbnailMIME != "" {
		t.Fatalf("expected SanitizeManifestThumbnail to strip invalid thumbnail, got %+v", m)
	}
}

func TestGenerateThumbnailPixelBombGuard(t *testing.T) {
	dir := t.TempDir()
	bombPath := filepath.Join(dir, "bomb.png")

	var buf bytes.Buffer
	buf.WriteString("\x89PNG\r\n\x1a\n")
	var ihdr [13]byte
	binary.BigEndian.PutUint32(ihdr[0:4], 20000)
	binary.BigEndian.PutUint32(ihdr[4:8], 20000)
	ihdr[8] = 8
	ihdr[9] = 6
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(ihdr)))
	buf.Write(lenBuf[:])
	chunk := append([]byte("IHDR"), ihdr[:]...)
	buf.Write(chunk)
	var crcBuf [4]byte
	binary.BigEndian.PutUint32(crcBuf[:], crc32.ChecksumIEEE(chunk))
	buf.Write(crcBuf[:])

	if err := os.WriteFile(bombPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, _, err := GenerateThumbnail(bombPath, "image/png"); !errors.Is(err, ErrThumbnailBadBounds) {
		t.Fatalf("expected ErrThumbnailBadBounds, got %v", err)
	}
}

func TestGenerateThumbnailGracefulFallback(t *testing.T) {
	dir := t.TempDir()
	badPath := filepath.Join(dir, "corrupt.jpg")
	if err := os.WriteFile(badPath, []byte("not really a jpeg file"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := GenerateThumbnail(badPath, "image/jpeg"); err == nil {
		t.Fatalf("expected error for corrupt image")
	}
	m, err := BuildManifest([]string{badPath}, 64*1024, false)
	if err != nil {
		t.Fatalf("BuildManifest should never fail on thumbnail error: %v", err)
	}
	if m.ThumbnailB64 != "" || m.ThumbnailMIME != "" {
		t.Fatalf("expected empty thumbnail on corrupt image, got %q %q", m.ThumbnailB64, m.ThumbnailMIME)
	}
}
