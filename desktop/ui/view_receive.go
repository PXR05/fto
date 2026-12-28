package desktopui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"fto/internal/app"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) viewReceive() {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Gap(12),
	).Children(func() {
		ui.Column().Style(styleBentoTile, s.Grow(1), s.Height(s.Fill), s.Gap(20), ui.Animate(trMorphPrimary)).Children(func() {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Grow(1),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Gap(20),
			).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.MaxWidth(480), s.Gap(14)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
						ui.Box().Style(
							s.Width(44),
							s.Height(44),
							s.Radius(10),
							s.Background(colorSurface2),
							s.BorderWidth(1),
							s.BorderColor(colorLineStrong),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.TextColor(colorInk),
						).Children(func() {
							ui.Icon(iconReceive).Style(s.Width(20), s.Height(20))
						})
						ui.Text("Receive").Style(
							s.Font(fontDisplay),
							s.FontSize(22),
							s.FontWeight(s.Bold),
							s.LetterSpacing(-0.5),
							s.TextColor(colorInk),
						)
					})

					ui.TextInput(a.receiveInput).
						Placeholder("ABCD-2345 or fto:...").
						OnSubmit(func() { a.startReceive() }).
						Label("Transfer code or ticket").
						Style(s.Width(s.Fill), s.Font(fontMono), s.FontSize(18), s.PaddingY(14))

					ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
						ui.ButtonBase().OnClick(func() {
							a.pasteIntoReceive()
						}).Style(styleActionCard, s.PaddingY(12), s.PaddingX(16)).Children(func() {
							ui.Icon(iconPaste).Style(s.Width(16), s.Height(16), s.TextColor(colorMuted))
							ui.Text("Paste").Style(s.Font(fontDisplay), s.FontSize(14), s.FontWeight(s.Semibold))
						})
						ui.ButtonBase().OnClick(func() {
							a.startReceive()
						}).Style(styleActionCardPrimary, s.Grow(1), s.PaddingY(12), s.Justify(s.Center)).Children(func() {
							ui.Icon(iconReceive).Style(s.Width(18), s.Height(18))
							ui.Text(func() string {
								if a.receiving.Get() {
									return "Connecting..."
								}
								return "Receive"
							}).Style(s.Font(fontDisplay), s.FontSize(15), s.FontWeight(s.Bold))
						})
					})
				})
			})

			ui.Row().Style(
				s.Width(s.Fill),
				s.Align(s.Center),
				s.Gap(8),
				s.Background(colorSurface2),
				s.BorderWidth(1),
				s.BorderColor(colorLine),
				s.Radius(8),
				s.PaddingX(12),
				s.PaddingY(8),
			).Children(func() {
				ui.Icon(iconFolder).Style(s.Width(14), s.Height(14), s.TextColor(colorDim), s.NoShrink(true))
				ui.Text(func() string {
					dir := a.cfgOutputDir.Get()
					if dir == "" {
						return "Downloads/fto"
					}
					return dir
				}).Style(styleMonoDim, s.Grow(1), s.SingleLine(true))
				ui.ButtonBase().OnClick(func() {
					a.pickOutputDir()
				}).Style(styleGhostIconBtn, s.NoShrink(true)).Children(func() {
					ui.Text("Change").Style(s.Font(fontDisplay), s.FontSize(12), s.TextColor(colorInk))
				})
			})
		})

		ui.Show(func() bool {
			return len(a.inbox.Get()) > 0 || len(a.transfers.Get()) > 0
		}, func() {
			ui.Column().Style(s.Width(sideColWidth), s.Height(s.Fill), s.Gap(12), s.NoShrink(true)).Children(func() {
				ui.Show(func() bool { return len(a.inbox.Get()) > 0 }, func() {
					ui.Show(func() bool { return len(a.transfers.Get()) > 0 }, func() {
						ui.Box().Style(s.Width(s.Fill), s.Height(148), s.NoShrink(true)).Children(func() {
							a.viewInboxTile(trMorphSecondary)
						})
					}, func() {
						ui.Box().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
							a.viewInboxTile(trMorphSecondary)
						})
					})
				})

				ui.Show(func() bool { return len(a.transfers.Get()) > 0 }, func() {
					ui.Box().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
						a.viewActivityTile(trMorphTertiary, len(a.inbox.Get()) == 0)
					})
				})
			})
		})
	})
}

func (a *App) pasteIntoReceive() {
	text := strings.TrimSpace(mygo.Clipboard.ReadText())
	if text == "" {
		return
	}
	a.receiveInput.Set(text)
}

func (a *App) startReceive() {
	if a.backend == nil || a.receiving.Peek() {
		return
	}
	code := strings.TrimSpace(a.receiveInput.Peek())
	if code == "" {
		a.setNotice("err", "Enter a code or ticket")
		return
	}
	a.receiving.Set(true)

	go func() {
		defer a.post(func() { a.receiving.Set(false) })
		res, err := a.backend.JoinOneOff(a.ctx(), code, func(tp app.TransferProgressEvent) {
			a.upsertTransfer(tp)
		})
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			a.setNotice("err", err.Error())
			return
		}
		id := res.TransferID
		if id == "" {
			id = "rx-" + res.Name
		}
		a.upsertTransfer(app.TransferProgressEvent{
			ID:               id,
			Direction:        "receive",
			FileName:         res.Name,
			State:            "completed",
			BytesTransferred: res.BytesTransferred,
			TotalBytes:       res.BytesTransferred,
			PathType:         res.PathType,
			SHA256:           res.SHA256,
			SavedPath:        res.SavedPath,
		})
		a.post(func() {
			a.receiveInput.Set("")
		})
		a.setNotice("ok", fmt.Sprintf("Received %s", res.Name))
	}()
}
