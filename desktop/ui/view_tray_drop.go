package desktopui

import (
	"fto/internal/app"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) ViewQuickDrop() {
	ui.Themed(ftoTheme()).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().
			OnShortcut(0, ui.KeyEscape, a.dismissQuickDrop).
			Style(
				s.Width(s.Fill),
				s.Height(s.Fill),
				s.Background(colorSurface),
				s.BorderWidth(1),
				s.BorderColor(colorLineStrong),
				s.Radius(12),
				s.Padding(14),
				s.Gap(10),
			).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Image(brandMarkBitmap()).Style(s.Width(18), s.Height(18), s.Radius(4))
				ui.Text("Quick Drop").Style(
					s.Font(fontDisplay),
					s.FontSize(14),
					s.FontWeight(s.Bold),
					s.TextColor(colorInk),
				)
				ui.Box().DragWindow().Style(s.Grow(1), s.Height(20))
				ghostIconButton(iconClose, 14, a.dismissQuickDrop)
			})

			ui.Text("Drop files onto a peer").Style(styleMonoDim)

			ui.Show(func() bool {
				return len(RankTrayPeers(a.peers.Get(), 6)) == 0
			}, func() {
				ui.Box().Style(
					styleTileInner,
					s.Width(s.Fill),
					s.Grow(1),
					s.Align(s.Center),
					s.Justify(s.Center),
				).Children(func() {
					ui.Text("No online saved peers").Style(styleMuted)
				})
			}, func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
						ui.For(func() []app.PeerView {
							return RankTrayPeers(a.peers.Get(), 6)
						}, func(p app.PeerView) string { return p.ID }, func(p app.PeerView) {
							a.quickDropPeerChip(p)
						})
					})
				})
			})
		})
	})
}

func (a *App) quickDropPeerChip(peer app.PeerView) {
	hover := ui.NewSignal(false)
	chip := ui.ButtonBase().
		OnClick(func() {
			a.SendFilesDialogToPeer(peer.ID)
			a.dismissQuickDrop()
		}).
		Style(
			s.Width(s.Fill),
			s.PaddingX(12),
			s.PaddingY(10),
			s.Radius(10),
			s.BorderWidth(1),
			s.Align(s.Center),
			s.Gap(10),
			s.Cursor(s.CursorPointer),
			s.Background(func() s.Color {
				if hover.Get() {
					return colorAccentTint
				}
				return colorSurface2
			}),
			s.BorderColor(func() s.Color {
				if hover.Get() {
					return colorAccent
				}
				return colorLineStrong
			}),
			s.Hover(s.BorderColor(colorAccent)),
			s.Pressed(s.Scale(0.98)),
			ui.Animate(trFast),
		)
	chip.OnFileDragHover(func(over bool) {
		hover.Set(over)
	})
	chip.OnFileDrop(func(files []string) {
		hover.Set(false)
		a.handleQuickDropFiles(peer.ID, files)
	})
	chip.Children(func() {
		statusDot(colorGood, 7)
		ui.Text(peer.Name).Style(
			s.Font(fontDisplay),
			s.FontSize(14),
			s.FontWeight(s.Semibold),
			s.TextColor(colorInk),
			s.Grow(1),
			s.SingleLine(true),
		)
		if peer.TrustTier != "" {
			ui.Text(peer.TrustTier).Style(styleMonoDim)
		}
		ui.Icon(iconSend).Style(s.Width(13), s.Height(13), s.TextColor(colorMuted), s.NoShrink(true))
	})
}
