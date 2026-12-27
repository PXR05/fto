package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"fto/internal/transport"
)

const (
	ColorAccent  = "#d9ff4d"
	ColorSuccess = "#4ade80"
	ColorWarning = "#f59e0b"
	ColorError   = "#ff5f5f"
	ColorMuted   = "#6c6c6c"
	ColorText    = "#e4e4e4"
	ColorBgBadge = "#262626"
)

var (
	styleTitle = lipgloss.NewStyle().
			Padding(0, 1).
			Foreground(lipgloss.Color("#000000")).
			Background(lipgloss.Color(ColorAccent)).
			Bold(true)

	styleSubtitle = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorMuted)).
			PaddingLeft(1)

	styleContainer = lipgloss.NewStyle().
			Padding(1, 2)

	styleHelp = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorMuted)).
			Padding(0, 2)

	styleAccent = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorAccent)).
			Bold(true)

	styleSuccess = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorSuccess)).
			Bold(true)

	styleWarning = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorWarning)).
			Bold(true)

	styleError = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorError)).
			Bold(true)

	styleMuted = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorMuted))

	styleBox = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color(ColorMuted)).
			Padding(0, 1)
)

func PathBadge(pt transport.PathType) string {
	color := ColorAccent
	switch pt {
	case transport.PathDirectLAN, transport.PathDirectUPnP, transport.PathICEP2P:
		color = ColorSuccess
	case transport.PathTURNRelay:
		color = ColorWarning
	}
	return lipgloss.NewStyle().
		Foreground(lipgloss.Color("#000000")).
		Background(lipgloss.Color(color)).
		Padding(0, 1).
		Bold(true).
		Render(pt.String())
}

func AppFrame(subtitle, content, help string, w, h int) string {
	header := lipgloss.NewStyle().Margin(1, 2, 0, 2).Render(
		styleTitle.Render("FTO") + styleSubtitle.Render(subtitle),
	)
	footer := styleHelp.Render(help)

	if w <= 0 {
		w = 80
	}
	contentHeight := h - lipgloss.Height(header) - lipgloss.Height(footer) - 2
	if contentHeight < 1 {
		contentHeight = 1
	}

	body := lipgloss.NewStyle().
		Width(w).
		Height(contentHeight).
		Render(content)

	return lipgloss.JoinVertical(lipgloss.Left, header, body, footer)
}

func WrapText(s string, maxWidth int) string {
	if maxWidth < 20 {
		maxWidth = 60
	}
	var b strings.Builder
	for i := 0; i < len(s); i += maxWidth {
		end := i + maxWidth
		if end > len(s) {
			end = len(s)
		}
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(s[i:end])
	}
	return b.String()
}

func FormatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func FormatSpeed(bps float64) string {
	if bps <= 0 {
		return "0.0 B/s"
	}
	return FormatBytes(int64(bps)) + "/s"
}

func FormatETA(d time.Duration) string {
	if d <= 0 {
		return "--"
	}
	d = d.Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	m := int(d.Minutes())
	s := int(d.Seconds()) % 60
	return fmt.Sprintf("%dm%02ds", m, s)
}
