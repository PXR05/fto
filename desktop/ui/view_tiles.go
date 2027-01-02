package desktopui

import (
	"fmt"

	"fto/internal/app"
	"fto/internal/protocol"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) viewIncomingToast() {
	items := a.inbox.Get()
	if len(items) == 0 {
		return
	}
	it := items[0]
	ui.Row().Style(
		s.Background(colorSurface2),
		s.BorderWidth(1),
		s.BorderColor(colorLineStrong),
		s.Radius(10),
		s.PaddingX(12),
		s.PaddingY(8),
		s.Align(s.Center),
		s.Gap(10),
		styleItemMotion,
	).Children(func() {
		if thumb := a.inboxThumb(it.ID); thumb != nil {
			ui.Image(thumb).Style(
				s.Width(28),
				s.Height(28),
				s.Radius(6),
				s.BorderWidth(1),
				s.BorderColor(colorLineStrong),
				s.NoShrink(true),
			)
		} else {
			statusDot(colorAccent, 6)
		}
		ui.Text(fmt.Sprintf("%s from %s", it.Name, it.PeerName)).Style(
			s.Font(fontDisplay),
			s.FontSize(13),
			s.FontWeight(s.Semibold),
			s.TextColor(colorInk),
			s.NoWrap(true),
		)
		ui.Text(formatBytes(it.TotalSize)).Style(styleMonoDim, s.NoWrap(true), s.NoShrink(true))
		if len(items) > 1 {
			ui.Text(fmt.Sprintf("+%d", len(items)-1)).Style(styleMonoDim, s.NoWrap(true), s.NoShrink(true))
		}
		iconButton(iconCheck, 12, "Accept", func() {
			a.respondInbox(it.ID, true, "")
		}, stylePrimaryBtn, s.PaddingX(10), s.PaddingY(5), s.NoShrink(true))
		iconButton(nil, 0, "View", func() {
			a.tab.Set("receive")
		}, styleSecondaryBtn, s.PaddingX(10), s.PaddingY(5), s.NoShrink(true))
		ghostIconButton(iconClose, 13, func() {
			a.respondInbox(it.ID, false, "")
		}, s.NoShrink(true))
	})
}

func (a *App) viewActivityTile(slot *ui.Transition, _ bool) {
	ui.Column().Style(styleBentoTile, s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(12), ui.Animate(slot)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text("Activity").Style(styleTileTitle)
			ui.Box().DragWindow().Style(s.Grow(1), s.Height(22))
			ghostTextButton("Clear", styleMonoDim, a.clearTransfers)
		})

		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.For(a.transferIDs, func(id string) string { return id }, func(id string) {
					a.viewTransferRow(id)
				})
			})
		})
	})
}

func (a *App) viewTransferRow(id string) {
	sig := a.transferSignal(id)
	dirColor := func() s.Color { return transferStateColor(sig.Get()) }

	ui.Column().Style(styleTileInner, s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Show(func() bool { return sig.Get().Direction == "receive" }, func() {
				ui.Icon(iconReceive).Style(s.Width(14), s.Height(14), s.TextColor(dirColor), s.NoShrink(true))
			}, func() {
				ui.Icon(iconSend).Style(s.Width(14), s.Height(14), s.TextColor(dirColor), s.NoShrink(true))
			})
			ui.Text(func() string {
				tr := sig.Get()
				if tr.FileName != "" {
					return tr.FileName
				}
				return tr.ID
			}).Style(
				s.Font(fontDisplay),
				s.FontSize(14),
				s.FontWeight(s.Semibold),
				s.TextColor(colorInk),
				s.Grow(1),
				s.SingleLine(true),
			)
			ui.Show(func() bool {
				tr := sig.Get()
				return tr.State == "completed" && tr.PayloadType == "url" && protocol.IsSafeWebURL(tr.TextContent)
			}, func() {
				ui.ButtonBase().OnClick(func() {
					a.openURL(sig.Peek().TextContent)
				}).Style(styleGhostIconBtn, s.Gap(6), s.PaddingX(8), s.PaddingY(4), s.NoShrink(true)).Children(func() {
					ui.Text("Open Link").Style(s.Font(fontDisplay), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(colorAccent))
				})
			})
			ui.Show(func() bool {
				tr := sig.Get()
				return tr.State == "completed" && (tr.PayloadType == "text" || tr.PayloadType == "url") && tr.TextContent != ""
			}, func() {
				ui.ButtonBase().OnClick(func() {
					a.copyText(sig.Peek().TextContent, "Text")
				}).Style(styleGhostIconBtn, s.Gap(6), s.PaddingX(8), s.PaddingY(4), s.NoShrink(true)).Children(func() {
					ui.Icon(iconCopy).Style(s.Width(12), s.Height(12), s.TextColor(colorInk))
					ui.Text("Copy").Style(s.Font(fontDisplay), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(colorInk))
				})
			})
			ui.Show(func() bool {
				tr := sig.Get()
				return tr.State == "completed" && tr.SavedPath != ""
			}, func() {
				ui.Row().Style(s.Gap(4), s.NoShrink(true)).Children(func() {
					ui.ButtonBase().OnClick(func() {
						a.openPath(sig.Peek().SavedPath)
					}).Style(styleGhostIconBtn, s.Gap(5), s.PaddingX(8), s.PaddingY(4), s.NoShrink(true)).Children(func() {
						ui.Text("Open").Style(s.Font(fontDisplay), s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(colorInk))
					})
					ui.ButtonBase().OnClick(func() {
						a.revealPath(sig.Peek().SavedPath)
					}).Style(styleGhostIconBtn, s.Gap(5), s.PaddingX(6), s.PaddingY(4), s.NoShrink(true)).Children(func() {
						ui.Icon(iconFolder).Style(s.Width(12), s.Height(12), s.TextColor(colorMuted))
					})
				})
			})
			ui.Show(func() bool { return isTransferActive(sig.Get().State) }, func() {
				ghostIconButton(iconClose, 13, func() {
					if a.backend != nil {
						go func() { _ = a.backend.CancelTransfer(a.ctx(), id) }()
					}
				}, s.NoShrink(true))
			})
		})

		ui.Show(func() bool { return sig.Get().State != "completed" }, func() {
			ui.ProgressBar(func() float64 { return transferProgress(sig.Get()) }).Style(
				s.Width(s.Fill),
				s.Height(4),
				s.Background(colorLine),
				s.TextColor(colorAccent),
			)
		})

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(func() string {
				tr := sig.Get()
				if tr.State == "completed" {
					return formatBytes(tr.BytesTransferred)
				}
				if tr.State == "reconnecting" {
					return fmt.Sprintf("Reconnecting… (%s / %s)", formatBytes(tr.BytesTransferred), formatBytes(tr.TotalBytes))
				}
				if tr.State == "resuming" {
					return fmt.Sprintf("Resuming… (%s / %s)", formatBytes(tr.BytesTransferred), formatBytes(tr.TotalBytes))
				}
				return fmt.Sprintf("%s / %s", formatBytes(tr.BytesTransferred), formatBytes(tr.TotalBytes))
			}).Style(styleMonoDim, s.NoWrap(true), s.NoShrink(true))
			ui.Show(func() bool {
				tr := sig.Get()
				return tr.State != "completed" && tr.SpeedBps > 0
			}, func() {
				ui.Text(func() string { return formatSpeed(sig.Get().SpeedBps) }).Style(styleMonoDim, s.NoWrap(true), s.NoShrink(true))
			})
			ui.Spacer()
			ui.Show(func() bool { return sig.Get().SHA256 != "" }, func() {
				ui.Text(func() string { return shortHash(sig.Get().SHA256) }).Style(styleMonoGood, s.NoWrap(true), s.NoShrink(true))
			}, func() {
				ui.Show(func() bool { return sig.Get().Error != "" }, func() {
					ui.Text(func() string { return sig.Get().Error }).Style(s.Font(fontDisplay), s.FontSize(11), s.TextColor(colorDanger), s.SingleLine(true))
				})
			})
		})
	})
}

func (a *App) viewInboxTile(slot *ui.Transition) {
	ui.Column().Style(styleBentoTile, s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.BorderColor(colorLineStrong), s.Gap(12), ui.Animate(slot)).Children(func() {
		ui.Text("Incoming").Style(styleTileTitle)

		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.For(a.inbox, func(it app.InboxItem) string { return it.ID }, func(it app.InboxItem) {
					a.viewInboxRow(it)
				})
			})
		})
	})
}

func (a *App) viewInboxRow(it app.InboxItem) {
	thumb := a.inboxThumb(it.ID)
	ui.Column().Style(styleTileInner, s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			if thumb != nil {
				ui.Image(thumb).Style(
					s.Width(44),
					s.Height(44),
					s.Radius(8),
					s.BorderWidth(1),
					s.BorderColor(colorLineStrong),
					s.NoShrink(true),
				)
			}
			ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
				ui.Text(fmt.Sprintf("%s from %s", it.Name, it.PeerName)).Style(s.Font(fontDisplay), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colorInk), s.SingleLine(true))
				ui.Text(formatBytes(it.TotalSize)).Style(styleMonoDim, s.NoWrap(true), s.NoShrink(true))
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			iconButton(iconCheck, 13, "Accept", func() {
				a.respondInbox(it.ID, true, "")
			}, stylePrimaryBtn, s.Grow(1), s.PaddingX(10), s.PaddingY(6))
			iconButton(iconFolder, 13, "", func() {
				a.acceptInboxWithFolder(it.ID)
			}, styleSecondaryBtn, s.PaddingX(10), s.PaddingY(6))
			iconButton(nil, 0, "Reject", func() {
				a.respondInbox(it.ID, false, "")
			}, styleDangerBtn, s.PaddingX(10), s.PaddingY(6))
		})
	})
}
