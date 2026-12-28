package desktopui

import (
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"strings"

	"fto/internal/peers"
	"fto/internal/signaling"

	"github.com/boombuler/barcode/qr"
	"github.com/egoist/mygo/ui"
)

func compactBarcodePayload(content string) []byte {
	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, peers.PairPrefix) {
		if t, err := peers.DecodePairTicket(trimmed); err == nil {
			if bin, err := peers.EncodePairTicketBinary(t); err == nil {
				return bin
			}
		}
	}
	if strings.HasPrefix(trimmed, signaling.OfferPrefix) {
		rawB64 := strings.TrimPrefix(trimmed, signaling.OfferPrefix)
		if dec, err := base64.RawURLEncoding.DecodeString(rawB64); err == nil && len(dec) > 0 {
			out := make([]byte, 4+len(dec))
			copy(out[:4], "fto\x00")
			copy(out[4:], dec)
			return out
		}
	}
	return []byte(content)
}

func renderQRBitmap(content string, size int) (*ui.Bitmap, error) {
	if size <= 0 {
		size = 200
	}
	payload := compactBarcodePayload(content)
	code, err := qr.Encode(string(payload), qr.L, qr.Unicode)
	if err != nil {
		return nil, err
	}
	b := code.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, nil
	}

	const quiet = 2
	totalW := w + quiet*2
	totalH := h + quiet*2
	target := max(size*2, 360)
	cell := max(target/max(totalW, totalH), 4)

	bg := color.RGBA{0x0b, 0x0c, 0x0f, 0xff}
	fg := color.RGBA{0xec, 0xeb, 0xe6, 0xff}

	img := image.NewRGBA(image.Rect(0, 0, totalW*cell, totalH*cell))
	draw.Draw(img, img.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, _, _, _ := code.At(b.Min.X+x, b.Min.Y+y).RGBA()
			if r >= 0x8000 {
				continue
			}
			x0, y0 := (x+quiet)*cell, (y+quiet)*cell
			draw.Draw(img, image.Rect(x0, y0, x0+cell, y0+cell), &image.Uniform{fg}, image.Point{}, draw.Src)
		}
	}

	return ui.NewBitmap(img).Pixelated(), nil
}
