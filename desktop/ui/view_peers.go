package desktopui

import (
	"context"
	"strings"

	"fto/internal/app"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) viewPeers() {
	bentoPage(func() {
		ui.Column().Style(styleBentoTile, s.Grow(1), s.Height(s.Fill), s.Gap(20), ui.Animate(trMorphPrimary)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text("Peers").Style(styleTileTitle, s.FontSize(18))
				ui.Spacer()
				iconButton(iconRefresh, 15, "Refresh", a.refreshPeers, styleSecondaryBtn, s.PaddingX(14), s.PaddingY(8), s.FontSize(14))
				iconButton(iconPlus, 15, "Add peer", a.openAddPeerDialog, stylePrimaryBtn, s.PaddingX(16), s.PaddingY(8), s.FontSize(14))
			})

			ui.Show(func() bool { return len(a.peers.Get()) == 0 }, func() {
				ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(20)).Children(func() {
					ui.Box().Style(
						s.Width(64),
						s.Height(64),
						s.Radius(14),
						s.Background(colorSurface2),
						s.BorderWidth(1),
						s.BorderColor(colorLineStrong),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.TextColor(colorMuted),
					).Children(func() {
						ui.Icon(iconPeers).Style(s.Width(28), s.Height(28))
					})
					actionCardButton(true, iconPlus, "Pair a device", a.openAddPeerDialog, s.PaddingX(28), s.PaddingY(14))
				})
			}, func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
						ui.For(a.peers, func(p app.PeerView) string { return p.ID }, func(p app.PeerView) {
							a.viewPeerRow(p)
						})
					})
				})
			})
		})
	})
}

func (a *App) viewPeerRow(peer app.PeerView) {
	peerRef := peer.ID
	if peerRef == "" {
		peerRef = peer.Name
	}
	statusLabel := "Offline"
	if peer.Online {
		statusLabel = "Online"
	}
	meta := make([]string, 0, 2)
	if peer.Source != "" {
		meta = append(meta, peer.Source)
	}
	if peer.TrustState == "pending_inbound" {
		meta = append(meta, "trust request")
	} else if peer.TrustState == "pending_outbound" {
		meta = append(meta, "pending approval")
	} else if peer.Trusted {
		tier := peer.TrustTier
		if tier == "" {
			if peer.AutoAccept {
				tier = "trusted"
			} else {
				tier = "ask"
			}
		}
		meta = append(meta, tier)
	}
	if len(meta) == 0 {
		meta = append(meta, shortHash(peer.Fingerprint))
	}

	ui.Row().Style(
		styleTileInner,
		s.Width(s.Fill),
		s.Radius(10),
		s.PaddingX(16),
		s.PaddingY(14),
		s.Align(s.Center),
		s.Gap(14),
		s.Hover(s.BorderColor(colorLineStrong)),
	).Children(func() {
		ui.Box().Style(
			s.Width(44),
			s.Height(44),
			s.Radius(10),
			s.Background(colorSurface),
			s.BorderWidth(1),
			s.BorderColor(colorLineStrong),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.NoShrink(true),
			s.TextColor(func() s.Color {
				if peer.Online {
					return colorGood
				}
				return colorDim
			}),
		).Children(func() {
			ui.Icon(iconPeers).Style(s.Width(20), s.Height(20))
		})

		ui.Column().Style(s.Grow(1), s.Gap(5)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text(peer.Name).Style(s.Font(fontDisplay), s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(colorInk), s.SingleLine(true))
				statusPill(statusLabel, peer.Online)
			})
			ui.Text(strings.Join(meta, " · ")).Style(styleMonoDim, s.FontSize(13), s.SingleLine(true))
		})

		ui.Row().Style(s.Align(s.Center), s.Gap(10), s.NoShrink(true)).Children(func() {
			if peer.TrustState == "pending_inbound" {
				iconButton(iconCheck, 13, "Accept", func() {
					a.respondTrustRequest(peerRef, true)
				}, stylePrimaryBtn, s.PaddingX(12), s.PaddingY(7), s.FontSize(13))
				iconButton(iconClose, 13, "Decline", func() {
					a.respondTrustRequest(peerRef, false)
				}, styleSecondaryBtn, s.PaddingX(12), s.PaddingY(7), s.FontSize(13))
				return
			}
			if peer.Trusted || peer.TrustState == "pending_outbound" {
				activeTier := peer.TrustTier
				if activeTier == "" {
					if peer.AutoAccept {
						activeTier = "trusted"
					} else {
						activeTier = "ask"
					}
				}
				a.viewTrustTierSelector(peerRef, activeTier)
			} else {
				iconButton(nil, 0, "Trust", func() {
					a.trustDiscoveredPeer(peerRef)
				}, styleSecondaryBtn, s.PaddingX(14), s.PaddingY(8), s.FontSize(13))
			}

			iconButton(iconSend, 14, "Send", func() {
				a.targetPeer.Set(peerRef)
				a.tab.Set("send")
				a.prewarm()
			}, stylePrimaryBtn, s.PaddingX(14), s.PaddingY(8), s.FontSize(14))

			if peer.Trusted || peer.TrustState == "pending_outbound" {
				ghostIconButton(iconClose, 16, func() {
					a.removePeer(peerRef)
				}, s.Padding(8))
			}
		})
	})
}

func (a *App) viewTrustTierSelector(peerRef, activeTier string) {
	tiers := []struct {
		id    string
		label string
	}{
		{"self", "Self"},
		{"trusted", "Trusted"},
		{"ask", "Ask"},
	}
	ui.Row().Style(
		s.Background(colorSurface),
		s.BorderWidth(1),
		s.BorderColor(colorLineStrong),
		s.Radius(999),
		s.Padding(3),
		s.Gap(2),
		s.Align(s.Center),
	).Children(func() {
		for _, t := range tiers {
			t := t
			selected := activeTier == t.id
			bg := s.Transparent
			fg := colorMuted
			if selected {
				bg = colorAccentTint
				fg = colorAccent
			}
			ui.ButtonBase().OnClick(func() {
				if !selected {
					a.setPeerTrustTier(peerRef, t.id)
				}
			}).Style(
				s.Background(bg),
				s.Radius(999),
				s.PaddingX(10),
				s.PaddingY(5),
				s.Cursor(s.CursorPointer),
				ui.Animate(trFast),
			).Children(func() {
				ui.Text(t.label).Style(s.Font(fontDisplay), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(fg))
			})
		}
	})
}

func (a *App) setPeerTrustTier(peerRef, tier string) {
	a.mutatePeers(func(ctx context.Context) error {
		return a.backend.SetTrustTier(ctx, peerRef, tier)
	}, "Updated trust tier to "+tier, nil)
}

func (a *App) respondTrustRequest(peerRef string, accept bool) {
	label := "Declined trust request"
	if accept {
		label = "Accepted trust request"
	}
	a.mutatePeers(func(ctx context.Context) error {
		return a.backend.RespondTrustRequest(ctx, peerRef, accept)
	}, label, nil)
}

func (a *App) openAddPeerDialog() {
	a.addPeerTicket.Set("")
	a.addPeerName.Set("")
	a.addPeerAutoAccept.Set(false)
	a.addPeerOpen.Set(true)
}

func (a *App) viewAddPeerDialog() {
	ui.Dialog(a.addPeerOpen, func(panel ui.Element) {
		panel.Style(
			s.Background(colorSurface),
			s.BorderWidth(1),
			s.BorderColor(colorLineStrong),
			s.Radius(12),
			s.Padding(24),
			s.Gap(16),
			s.Width(640),
			s.Enter(s.Opacity(0), s.Scale(0.96), s.Translate(0, 8)),
			s.Exit(s.Opacity(0), s.Scale(0.97)),
			ui.Animate(trModal),
		)

		ui.Row().Style(s.Width(s.Fill), s.Gap(24), s.Align(s.Stretch)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(16)).Children(func() {
				ui.Text("Add peer").Style(s.Font(fontDisplay), s.FontSize(18), s.FontWeight(s.Bold), s.TextColor(colorInk))

				formField("Pair ticket", func() {
					ui.TextInput(a.addPeerTicket).Placeholder("ftp:...").Label("Pair ticket").Style(s.Width(s.Fill), s.Font(fontMono))
				})
				formField("Name", func() {
					ui.TextInput(a.addPeerName).Placeholder("Optional").Label("Peer name").Style(s.Width(s.Fill))
				})

				ui.Switch(a.addPeerAutoAccept, "Auto-accept files")
				ui.Spacer()

				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
					iconButton(nil, 0, "Cancel", func() { a.addPeerOpen.Set(false) }, styleSecondaryBtn)
					iconButton(nil, 0, "Trust peer", a.submitAddPeer, stylePrimaryBtn)
				})
			})

			ui.Show(func() bool { return a.pairQR.Get() != nil || a.pairTicket.Get() != "" }, func() {
				ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(colorLine), s.NoShrink(true))

				ui.Column().Style(s.Width(212), s.NoShrink(true), s.Align(s.Center), s.Gap(12)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
						ui.Text("This device").Style(styleLabel)
					})
					ui.Show(func() bool { return a.pairQR.Get() != nil }, func() {
						ui.Image(func() ui.ImageSource { return a.pairQR.Get() }).Style(s.Width(196), s.Height(196), s.Radius(6))
					})
					ui.Show(func() bool { return a.pairTicket.Get() != "" }, func() {
						actionCardButton(false, iconCopy, "Copy pair ticket", func() {
							a.copyText(a.pairTicket.Peek(), "Ticket")
						}, s.Width(s.Fill), s.PaddingY(10), s.Justify(s.Center))
					})
				})
			})
		})
	})
}

func (a *App) mutatePeers(op func(context.Context) error, okNotice string, onDone func()) {
	if a.backend == nil {
		return
	}
	go func() {
		ctx := a.ctx()
		if err := op(ctx); err != nil {
			a.setNotice("err", err.Error())
			return
		}
		ps, _ := a.backend.Peers(ctx)
		a.setPeers(ps)
		if onDone != nil {
			a.post(onDone)
		}
		if okNotice != "" {
			a.setNotice("ok", okNotice)
		}
	}()
}

func (a *App) refreshPeers() {
	if a.backend == nil {
		return
	}
	go func() {
		ps, err := a.backend.RefreshPeers(a.ctx())
		if err != nil {
			a.setNotice("err", err.Error())
			return
		}
		a.setPeers(ps)
	}()
}

func (a *App) submitAddPeer() {
	if a.backend == nil {
		return
	}
	ticket := a.addPeerTicket.Peek()
	if ticket == "" {
		a.setNotice("err", "Paste a pair ticket")
		return
	}
	name := a.addPeerName.Peek()
	auto := a.addPeerAutoAccept.Peek()
	a.mutatePeers(func(ctx context.Context) error {
		return a.backend.TrustPeer(ctx, app.TrustRequest{
			Ticket:     ticket,
			Name:       name,
			AutoAccept: auto,
		})
	}, "Peer trusted", func() { a.addPeerOpen.Set(false) })
}

func (a *App) trustDiscoveredPeer(name string) {
	a.mutatePeers(func(ctx context.Context) error {
		return a.backend.TrustPeer(ctx, app.TrustRequest{IDOrName: name})
	}, "Trusted "+name, nil)
}

func (a *App) removePeer(name string) {
	a.mutatePeers(func(ctx context.Context) error {
		return a.backend.RemovePeer(ctx, name)
	}, "", nil)
}
