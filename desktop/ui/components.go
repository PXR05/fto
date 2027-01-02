package desktopui

import (
	"fto/internal/app"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func bentoPage(body func()) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Gap(12),
	).Children(body)
}

func bentoSideColumn(body func()) {
	ui.Column().Style(
		s.Width(sideColWidth),
		s.Height(s.Fill),
		s.Gap(12),
		s.NoShrink(true),
	).Children(body)
}

func formField(label string, body func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Text(label).Style(styleLabel)
		body()
	})
}

func iconButton(icon *ui.SVG, iconSize float32, label string, onClick func(), styles ...s.Attr) {
	ui.ButtonBase().OnClick(onClick).Style(styles...).Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(iconSize), s.Height(iconSize))
		}
		if label != "" {
			ui.Text(label)
		}
	})
}

func actionCardButton(primary bool, icon *ui.SVG, label string, onClick func(), styles ...s.Attr) {
	base := styleActionCard
	fontSize := float32(14)
	fontWeight := s.Semibold
	if primary {
		base = styleActionCardPrimary
		fontSize = 15
		fontWeight = s.Bold
	}
	allStyles := make([]s.Attr, 0, len(styles)+1)
	allStyles = append(allStyles, base)
	allStyles = append(allStyles, styles...)
	ui.ButtonBase().OnClick(onClick).Style(allStyles...).Children(func() {
		if icon != nil {
			if primary {
				ui.Icon(icon).Style(s.Width(18), s.Height(18))
			} else {
				ui.Icon(icon).Style(s.Width(18), s.Height(18), s.TextColor(colorMuted))
			}
		}
		ui.Text(label).Style(s.Font(fontDisplay), s.FontSize(fontSize), s.FontWeight(fontWeight))
	})
}

func ghostIconButton(icon *ui.SVG, size float32, onClick func(), extra ...s.Attr) {
	allStyles := make([]s.Attr, 0, len(extra)+1)
	allStyles = append(allStyles, styleGhostIconBtn)
	allStyles = append(allStyles, extra...)
	ui.ButtonBase().OnClick(onClick).Style(allStyles...).Children(func() {
		ui.Icon(icon).Style(s.Width(size), s.Height(size))
	})
}

func ghostTextButton(label string, textStyle s.Attr, onClick func()) {
	ui.ButtonBase().OnClick(onClick).Style(styleGhostIconBtn, s.NoShrink(true)).Children(func() {
		ui.Text(label).Style(textStyle)
	})
}

func statusDot(c s.Color, size float32) {
	ui.Box().Style(s.Width(size), s.Height(size), s.Radius(999), s.Background(c), s.NoShrink(true))
}

func statusPill(label string, active bool) {
	col := colorDim
	if active {
		col = colorGood
	}
	ui.Row().Style(
		s.Align(s.Center),
		s.Gap(6),
		s.PaddingX(10),
		s.PaddingY(4),
		s.Radius(999),
		s.Background(colorSurface),
		s.BorderWidth(1),
		s.BorderColor(colorLine),
		s.NoShrink(true),
	).Children(func() {
		statusDot(col, 7)
		ui.Text(label).Style(s.Font(fontMono), s.FontSize(12), s.LetterSpacing(-0.3), s.TextColor(col))
	})
}

func isTransferActive(state string) bool {
	switch state {
	case "transferring", "reconnecting", "resuming", "connecting", "waiting_for_peer", "handshaking":
		return true
	default:
		return false
	}
}

func transferProgress(tr app.TransferProgressEvent) float64 {
	if tr.TotalBytes > 0 {
		pct := float64(tr.BytesTransferred) / float64(tr.TotalBytes)
		if pct > 1 {
			return 1
		}
		return pct
	}
	if tr.State == "connecting" || tr.State == "handshaking" || tr.State == "waiting_for_peer" {
		return -1
	}
	return 0
}

func transferStateColor(tr app.TransferProgressEvent) s.Color {
	switch {
	case tr.Error != "" || tr.State == "failed":
		return colorDanger
	case tr.State == "completed":
		return colorGood
	default:
		return colorAccent
	}
}
