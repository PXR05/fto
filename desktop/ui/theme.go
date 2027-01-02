package desktopui

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"sync"
	"time"

	"fto/internal/config"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type bentoSlot string

const (
	slotPrimary   bentoSlot = "bento-primary"
	slotSecondary bentoSlot = "bento-secondary"
	slotTertiary  bentoSlot = "bento-tertiary"
)

const sideColWidth float32 = 390

var (
	colorBg            = s.Hex("#050507")
	colorSurface       = s.Hex("#0b0c0f")
	colorSurface2      = s.Hex("#111318")
	colorLine          = s.Hex("#181b22")
	colorLineStrong    = s.Hex("#242832")
	colorInk           = s.Hex("#ecebe6")
	colorMuted         = s.Hex("#888d98")
	colorDim           = s.Hex("#5a5f6c")
	colorAccent        = s.Hex("#d9ff4d")
	colorAccentHover   = s.Hex("#e4ff73")
	colorAccentPressed = s.Hex("#c4eb3b")
	colorAccentInk     = s.Hex("#050507")
	colorGood          = s.Hex("#4ade80")
	colorWarn          = s.Hex("#fbbf24")
	colorDanger        = s.Hex("#f87171")
	colorDangerBg      = s.Hex("#231215")
	colorAccentTint    = s.Hex("#14190a")
)

const (
	fontDisplay = "Satoshi"
	fontMono    = "JetBrains Mono"
)

var (
	trFast = &ui.Transition{
		Animation: ui.Animation{
			Duration: 130 * time.Millisecond,
			Oklab:    true,
		},
	}
	trPanel = &ui.Transition{
		Animation: ui.Animation{
			Duration: 220 * time.Millisecond,
			Oklab:    true,
		},
		ExitDuration: 120 * time.Millisecond,
	}
	trMorphPrimary   = morphTransition(slotPrimary)
	trMorphSecondary = morphTransition(slotSecondary)
	trMorphTertiary  = morphTransition(slotTertiary)
	trItem           = &ui.Transition{
		Animation: ui.Animation{
			Duration: 180 * time.Millisecond,
			Oklab:    true,
		},
		Position:     true,
		ExitDuration: 110 * time.Millisecond,
	}
	trModal = &ui.Transition{
		Animation: ui.Animation{
			Duration: 180 * time.Millisecond,
			Oklab:    true,
		},
		ExitDuration: 110 * time.Millisecond,
	}
)

func morphTransition(slot bentoSlot) *ui.Transition {
	return &ui.Transition{
		Animation: ui.Animation{
			Duration: 260 * time.Millisecond,
			Oklab:    true,
		},
		Match:        slot,
		Fly:          true,
		Size:         true,
		Position:     true,
		ExitDuration: 150 * time.Millisecond,
	}
}

var (
	styleBentoTile = s.Of(
		s.Background(colorSurface),
		s.BorderWidth(1),
		s.BorderColor(colorLine),
		s.Radius(12),
		s.Padding(20),
	)
	styleTileInner = s.Of(
		s.Background(colorSurface2),
		s.BorderWidth(1),
		s.BorderColor(colorLine),
		s.Radius(8),
		s.Padding(12),
	)
	styleTileTitle = s.Of(
		s.Font(fontDisplay),
		s.FontSize(18),
		s.FontWeight(s.Semibold),
		s.LetterSpacing(-0.3),
		s.TextColor(colorInk),
	)
	styleLabel = s.Of(
		s.Font(fontDisplay),
		s.FontSize(13),
		s.FontWeight(s.Medium),
		s.TextColor(colorMuted),
	)
	styleMuted = s.Of(
		s.Font(fontDisplay),
		s.FontSize(14),
		s.TextColor(colorMuted),
	)
	styleMonoDim = s.Of(
		s.Font(fontMono),
		s.FontSize(13),
		s.LetterSpacing(-0.4),
		s.TextColor(colorDim),
	)
	styleMonoGood = s.Of(
		s.Font(fontMono),
		s.FontSize(13),
		s.LetterSpacing(-0.4),
		s.TextColor(colorGood),
	)
	styleInput = s.Of(
		s.Width(s.Fill),
		s.Font(fontDisplay),
		s.FontSize(14),
		s.PaddingX(12),
		s.PaddingY(10),
	)
	styleInputMono = s.Of(
		s.Font(fontMono),
		s.FontSize(13),
		s.PaddingX(12),
		s.PaddingY(10),
	)
	styleMonoCode = s.Of(
		s.Font(fontMono),
		s.FontSize(28),
		s.FontWeight(s.Bold),
		s.LetterSpacing(0.4),
		s.TextColor(colorAccent),
	)
	stylePrimaryBtn = s.Of(
		s.Background(colorAccent),
		s.TextColor(colorAccentInk),
		s.Font(fontDisplay),
		s.FontWeight(s.Semibold),
		s.FontSize(14),
		s.Radius(8),
		s.PaddingX(16),
		s.PaddingY(10),
		s.Gap(8),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(colorAccentHover)),
		s.Pressed(s.Background(colorAccentPressed), s.Scale(0.99)),
		ui.Animate(trFast),
	)
	styleSecondaryBtn = s.Of(
		s.Background(colorSurface2),
		s.TextColor(colorInk),
		s.BorderWidth(1),
		s.BorderColor(colorLineStrong),
		s.Font(fontDisplay),
		s.FontWeight(s.Medium),
		s.FontSize(14),
		s.Radius(8),
		s.PaddingX(14),
		s.PaddingY(9),
		s.Gap(6),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Cursor(s.CursorPointer),
		s.Hover(s.BorderColor(colorMuted), s.Background(colorSurface)),
		s.Pressed(s.Scale(0.99)),
		ui.Animate(trFast),
	)
	styleActionCard = s.Of(
		s.Background(colorSurface2),
		s.TextColor(colorInk),
		s.BorderWidth(1),
		s.BorderColor(colorLineStrong),
		s.Radius(10),
		s.Padding(16),
		s.Gap(12),
		s.Align(s.Center),
		s.Justify(s.Start),
		s.Cursor(s.CursorPointer),
		s.Hover(s.BorderColor(colorLineStrong), s.Background(colorSurface2)),
		s.Pressed(s.Scale(0.99)),
		ui.Animate(trFast),
	)
	styleActionCardPrimary = s.Of(
		s.Background(colorAccent),
		s.TextColor(colorAccentInk),
		s.Radius(10),
		s.Padding(16),
		s.Gap(12),
		s.Align(s.Center),
		s.Justify(s.Start),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(colorAccentHover)),
		s.Pressed(s.Background(colorAccentPressed), s.Scale(0.99)),
		ui.Animate(trFast),
	)
	styleGhostIconBtn = s.Of(
		s.Background(s.Transparent),
		s.TextColor(colorMuted),
		s.Radius(6),
		s.Padding(6),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(colorSurface2), s.TextColor(colorInk)),
		s.Pressed(s.Scale(0.96)),
		ui.Animate(trFast),
	)
	styleDangerBtn = s.Of(
		s.Background(colorDangerBg),
		s.TextColor(colorDanger),
		s.BorderWidth(1),
		s.BorderColor(colorDanger),
		s.Font(fontDisplay),
		s.FontWeight(s.Medium),
		s.FontSize(14),
		s.Radius(8),
		s.PaddingX(14),
		s.PaddingY(9),
		s.Gap(6),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Cursor(s.CursorPointer),
		s.Pressed(s.Scale(0.99)),
		ui.Animate(trFast),
	)
	styleItemMotion = s.Of(
		s.Enter(s.Opacity(0), s.Translate(0, 4)),
		ui.Animate(trFast),
	)
)

func ftoTheme() *ui.Theme {
	return &ui.Theme{
		Dark:              true,
		Background:        colorBg,
		Surface:           colorSurface2,
		SurfaceHover:      colorLine,
		SurfacePressed:    colorLineStrong,
		Border:            colorLine,
		BorderStrong:      colorLineStrong,
		Text:              colorInk,
		TextMuted:         colorMuted,
		Accent:            colorAccent,
		AccentHover:       colorAccentHover,
		AccentPressed:     colorAccentPressed,
		AccentText:        colorAccentInk,
		Danger:            colorDanger,
		Warning:           colorWarn,
		Success:           colorGood,
		Selection:         colorAccentTint,
		Focus:             colorAccent,
		FocusRingWidth:    2,
		FocusRingOffset:   1,
		Scrollbar:         colorLineStrong,
		ScrollbarWidth:    6,
		Inverse:           colorInk,
		InverseText:       colorBg,
		MenuHighlight:     colorSurface2,
		MenuHighlightText: colorAccent,
		Radius:            8,
		FontSize:          14,
		Font:              fontDisplay,
		Spacing:           4,
		TooltipDelay:      250 * time.Millisecond,
	}
}

func renderBrandImage(size int) *image.RGBA {
	if size < 16 {
		size = 16
	}
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	isDev := config.IsDev()
	bg := color.RGBA{0x09, 0x0a, 0x0c, 0xff}
	ink := color.RGBA{0xf3, 0xf2, 0xee, 0xff}
	accent := color.RGBA{0xd9, 0xff, 0x4d, 0xff}
	if isDev {
		bg = accent
		ink = color.RGBA{0x09, 0x0a, 0x0c, 0xff}
	}
	draw.Draw(img, img.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)

	sc := func(v int) int { return v * size / 64 }
	fillRect := func(x0, y0, x1, y1 int, c color.RGBA) {
		r := image.Rect(sc(x0), sc(y0), sc(x1), sc(y1))
		draw.Draw(img, r, &image.Uniform{c}, image.Point{}, draw.Src)
	}
	fillRect(12, 12, 52, 20, ink)
	fillRect(12, 20, 20, 52, ink)
	fillRect(20, 28, 44, 36, ink)
	if !isDev {
		fillRect(44, 44, 52, 52, accent)
	}
	return img
}

var (
	brandBitmapOnce sync.Once
	brandBitmap     *ui.Bitmap
)

func brandMarkBitmap() *ui.Bitmap {
	brandBitmapOnce.Do(func() {
		brandBitmap = ui.NewBitmap(renderBrandImage(64)).Pixelated()
	})
	return brandBitmap
}

func BrandIconPNG(size int) []byte {
	var buf bytes.Buffer
	_ = png.Encode(&buf, renderBrandImage(size))
	return buf.Bytes()
}
