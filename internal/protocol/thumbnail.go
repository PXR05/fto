package protocol

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	MaxThumbnailBytes        = 16 * 1024
	MaxThumbnailB64Len       = ((MaxThumbnailBytes + 2) / 3) * 4
	MaxThumbnailEdge         = 256
	MaxThumbnailDecodeDim    = 16384
	MaxThumbnailDecodePixels = 100_000_000
)

var (
	ErrThumbnailTooLarge  = errors.New("thumbnail exceeds maximum size")
	ErrThumbnailBadMIME   = errors.New("unsupported thumbnail MIME type")
	ErrThumbnailBadMagic  = errors.New("thumbnail magic bytes do not match MIME type")
	ErrThumbnailBadBounds = errors.New("image dimensions exceed safe decode limits")
)

func ValidateThumbnail(b64, mimeType string) ([]byte, string, error) {
	if b64 == "" && mimeType == "" {
		return nil, "", nil
	}
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if mt != "image/jpeg" && mt != "image/webp" {
		return nil, "", fmt.Errorf("%w: %q", ErrThumbnailBadMIME, mimeType)
	}
	if len(b64) == 0 || len(b64) > MaxThumbnailB64Len {
		return nil, "", fmt.Errorf("%w: base64 length %d", ErrThumbnailTooLarge, len(b64))
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, "", fmt.Errorf("decode thumbnail base64: %w", err)
	}
	if len(raw) == 0 || len(raw) > MaxThumbnailBytes {
		return nil, "", fmt.Errorf("%w: %d bytes", ErrThumbnailTooLarge, len(raw))
	}
	switch mt {
	case "image/jpeg":
		if len(raw) < 3 || raw[0] != 0xFF || raw[1] != 0xD8 || raw[2] != 0xFF {
			return nil, "", ErrThumbnailBadMagic
		}
	case "image/webp":
		if len(raw) < 12 || string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WEBP" {
			return nil, "", ErrThumbnailBadMagic
		}
	}
	return raw, mt, nil
}

func SanitizeManifestThumbnail(m *Manifest) {
	if m == nil {
		return
	}
	if m.ThumbnailB64 == "" && m.ThumbnailMIME == "" {
		return
	}
	if _, _, err := ValidateThumbnail(m.ThumbnailB64, m.ThumbnailMIME); err != nil {
		m.ThumbnailB64 = ""
		m.ThumbnailMIME = ""
	}
}

func GenerateThumbnail(path string, mimeType string) (string, string, error) {
	if mimeType != "" && !strings.HasPrefix(strings.ToLower(mimeType), "image/") {
		return "", "", fmt.Errorf("unsupported source MIME type %q", mimeType)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()

	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		return "", "", fmt.Errorf("decode image config: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > MaxThumbnailDecodeDim || cfg.Height > MaxThumbnailDecodeDim ||
		int64(cfg.Width)*int64(cfg.Height) > MaxThumbnailDecodePixels {
		return "", "", fmt.Errorf("%w: %dx%d", ErrThumbnailBadBounds, cfg.Width, cfg.Height)
	}

	orientation := 1
	if format == "jpeg" {
		if _, serr := f.Seek(0, io.SeekStart); serr == nil {
			orientation = readJPEGEXIFOrientation(f)
		}
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", "", err
	}
	src, _, err := image.Decode(f)
	if err != nil {
		return "", "", fmt.Errorf("decode image: %w", err)
	}

	encoded, err := encodeThumbnailAtEdge(src, MaxThumbnailEdge, orientation, []int{72, 50, 35})
	if err != nil {
		encoded, err = encodeThumbnailAtEdge(src, 160, orientation, []int{35})
		if err != nil {
			return "", "", err
		}
	}
	return base64.StdEncoding.EncodeToString(encoded), "image/jpeg", nil
}

func encodeThumbnailAtEdge(src image.Image, maxEdge int, orientation int, qualities []int) ([]byte, error) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, ErrThumbnailBadBounds
	}
	dstW, dstH := fitWithinEdge(w, h, maxEdge)
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	draw.BiLinear.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	dst = applyEXIFOrientation(dst, orientation)

	var buf bytes.Buffer
	for _, q := range qualities {
		buf.Reset()
		if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: q}); err != nil {
			return nil, err
		}
		if buf.Len() <= MaxThumbnailBytes {
			out := make([]byte, buf.Len())
			copy(out, buf.Bytes())
			return out, nil
		}
	}
	return nil, fmt.Errorf("%w: %d bytes", ErrThumbnailTooLarge, buf.Len())
}

func fitWithinEdge(w, h, maxEdge int) (int, int) {
	if w <= maxEdge && h <= maxEdge {
		return w, h
	}
	if w >= h {
		nh := (h*maxEdge + w/2) / w
		if nh < 1 {
			nh = 1
		}
		return maxEdge, nh
	}
	nw := (w*maxEdge + h/2) / h
	if nw < 1 {
		nw = 1
	}
	return nw, maxEdge
}

func applyEXIFOrientation(src *image.RGBA, orientation int) *image.RGBA {
	if orientation != 3 && orientation != 6 && orientation != 8 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	switch orientation {
	case 3:
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetRGBA(w-1-x, h-1-y, src.RGBAAt(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	case 6:
		dst := image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetRGBA(h-1-y, x, src.RGBAAt(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	case 8:
		dst := image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetRGBA(y, w-1-x, src.RGBAAt(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	default:
		return src
	}
}

func readJPEGEXIFOrientation(r io.Reader) int {
	var soi [2]byte
	if _, err := io.ReadFull(r, soi[:]); err != nil || soi[0] != 0xFF || soi[1] != 0xD8 {
		return 1
	}
	for i := 0; i < 16; i++ {
		var marker [2]byte
		if _, err := io.ReadFull(r, marker[:]); err != nil || marker[0] != 0xFF {
			return 1
		}
		if marker[1] == 0xDA || marker[1] == 0xD9 {
			return 1
		}
		var lenBuf [2]byte
		if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(lenBuf[:])) - 2
		if segLen <= 0 || segLen > 65535 {
			return 1
		}
		if marker[1] == 0xE1 && segLen >= 14 {
			data := make([]byte, segLen)
			if _, err := io.ReadFull(r, data); err != nil {
				return 1
			}
			if orient := parseEXIFOrientation(data); orient > 0 {
				return orient
			}
			return 1
		}
		if _, err := io.CopyN(io.Discard, r, int64(segLen)); err != nil {
			return 1
		}
	}
	return 1
}

func parseEXIFOrientation(app1 []byte) int {
	if len(app1) < 14 || string(app1[:6]) != "Exif\x00\x00" {
		return 0
	}
	tiff := app1[6:]
	var bo binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 0
	}
	if bo.Uint16(tiff[2:4]) != 0x002A {
		return 0
	}
	ifdOff := int(bo.Uint32(tiff[4:8]))
	if ifdOff < 8 || ifdOff+2 > len(tiff) {
		return 0
	}
	numEntries := int(bo.Uint16(tiff[ifdOff : ifdOff+2]))
	pos := ifdOff + 2
	for i := 0; i < numEntries && pos+12 <= len(tiff); i++ {
		tag := bo.Uint16(tiff[pos : pos+2])
		typ := bo.Uint16(tiff[pos+2 : pos+4])
		cnt := bo.Uint32(tiff[pos+4 : pos+8])
		if tag == 0x0112 && typ == 3 && cnt == 1 {
			v := int(bo.Uint16(tiff[pos+8 : pos+10]))
			if v >= 1 && v <= 8 {
				return v
			}
			return 0
		}
		pos += 12
	}
	return 0
}
