package desktopui

import (
	"strings"

	"fto/internal/app"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) viewPeers() {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Gap(12),
	).Children(func() {
		ui.Column().Style(styleBentoTile, s.Grow(1), s.Height(s.Fill), s.Gap(16), ui.Animate(trMorphPrimary)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text("Peers").Style(styleTileTitle)
				ui.Spacer()
				ui.ButtonBase().OnClick(func() {
					a.refreshPeers()
				}).Style(styleSecondaryBtn, s.PaddingX(10), s.PaddingY(6)).Children(func() {
					ui.Icon(iconRefresh).Style(s.Width(13), s.Height(13))
					ui.Text("Refresh")
				})
				ui.ButtonBase().OnClick(func() {
					a.addPeerTicket.Set("")
					a.addPeerName.Set("")
					a.addPeerAutoAccept.Set(false)
					a.addPeerOpen.Set(true)
				}).Style(stylePrimaryBtn, s.PaddingX(12), s.PaddingY(6)).Children(func() {
					ui.Icon(iconPlus).Style(s.Width(13), s.Height(13))
					ui.Text("Add peer")
				})
			})

			ui.Show(func() bool { return len(a.peers.Get()) == 0 }, func() {
				ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(16)).Children(func() {
					ui.Box().Style(
						s.Width(52),
						s.Height(52),
						s.Radius(12),
						s.Background(colorSurface2),
						s.BorderWidth(1),
						s.BorderColor(colorLineStrong),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.TextColor(colorMuted),
					).Children(func() {
						ui.Icon(iconPeers).Style(s.Width(24), s.Height(24))
					})
					ui.ButtonBase().OnClick(func() {
						a.addPeerTicket.Set("")
						a.addPeerName.Set("")
						a.addPeerAutoAccept.Set(false)
						a.addPeerOpen.Set(true)
					}).Style(styleActionCardPrimary, s.PaddingX(24), s.PaddingY(12)).Children(func() {
						ui.Icon(iconPlus).Style(s.Width(16), s.Height(16))
						ui.Text("Pair a device").Style(s.Font(fontDisplay), s.FontSize(14), s.FontWeight(s.Bold))
					})
				})
			}, func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						ui.For(a.peers, func(p app.PeerView) string { return p.ID + ":" + p.Name }, func(p app.PeerView) {
							peer := p
							ui.Row().Style(
								styleTileInner,
								s.Width(s.Fill),
								s.Align(s.Center),
								s.Gap(12),
								s.Hover(s.BorderColor(colorLineStrong)),
								styleItemMotion,
							).Children(func() {
								ui.Box().Style(
									s.Width(36),
									s.Height(36),
									s.Radius(8),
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
									ui.Icon(iconPeers).Style(s.Width(16), s.Height(16))
								})

								ui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
									ui.Text(peer.Name).Style(s.Font(fontDisplay), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(colorInk), s.SingleLine(true))
									meta := make([]string, 0, 3)
									if peer.Source != "" {
										meta = append(meta, peer.Source)
									}
									if peer.Trusted {
										meta = append(meta, "trusted")
									}
									if peer.AutoAccept {
										meta = append(meta, "auto")
									}
									if len(meta) == 0 {
										meta = append(meta, shortHash(peer.Fingerprint))
									}
									ui.Text(strings.Join(meta, " · ")).Style(styleMonoDim, s.SingleLine(true))
								})

								ui.Row().Style(s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
									ui.ButtonBase().OnClick(func() {
										a.targetPeer.Set(peer.Name)
										a.tab.Set("send")
									}).Style(stylePrimaryBtn, s.PaddingX(10), s.PaddingY(6)).Children(func() {
										ui.Icon(iconSend).Style(s.Width(12), s.Height(12))
										ui.Text("Send")
									})

									if peer.Trusted {
										nextAuto := !peer.AutoAccept
										ui.ButtonBase().OnClick(func() {
											a.togglePeerAutoAccept(peer.Name, nextAuto)
										}).Style(styleSecondaryBtn, s.PaddingX(10), s.PaddingY(6)).Children(func() {
											ui.Text("Auto")
										})
										ui.ButtonBase().OnClick(func() {
											a.removePeer(peer.Name)
										}).Style(styleGhostIconBtn).Children(func() {
											ui.Icon(iconClose).Style(s.Width(14), s.Height(14))
										})
									} else {
										ui.ButtonBase().OnClick(func() {
											a.trustDiscoveredPeer(peer.Name)
										}).Style(styleSecondaryBtn, s.PaddingX(10), s.PaddingY(6)).Children(func() {
											ui.Text("Trust")
										})
									}
								})
							})
						})
					})
				})
			})
		})

	})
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

				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text("Pair ticket").Style(styleLabel)
					ui.TextInput(a.addPeerTicket).Placeholder("ftp:...").Label("Pair ticket").Style(s.Width(s.Fill), s.Font(fontMono))
				})

				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text("Name").Style(styleLabel)
					ui.TextInput(a.addPeerName).Placeholder("Optional").Label("Peer name").Style(s.Width(s.Fill))
				})

				ui.Switch(a.addPeerAutoAccept, "Auto-accept files")

				ui.Spacer()

				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
					ui.ButtonBase().OnClick(func() {
						a.addPeerOpen.Set(false)
					}).Style(styleSecondaryBtn).Children(func() {
						ui.Text("Cancel")
					})
					ui.ButtonBase().OnClick(func() {
						a.submitAddPeer()
					}).Style(stylePrimaryBtn).Children(func() {
						ui.Text("Trust peer")
					})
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
						ui.ButtonBase().OnClick(func() {
							a.copyText(a.pairTicket.Peek(), "Ticket")
						}).Style(styleActionCard, s.Width(s.Fill), s.PaddingY(10), s.Justify(s.Center)).Children(func() {
							ui.Icon(iconCopy).Style(s.Width(13), s.Height(13), s.TextColor(colorMuted))
							ui.Text("Copy pair ticket").Style(s.Font(fontDisplay), s.FontSize(13), s.FontWeight(s.Semibold))
						})
					})
				})
			})
		})
	})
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
		a.post(func() { a.peers.Set(ps) })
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
	go func() {
		err := a.backend.TrustPeer(a.ctx(), app.TrustRequest{
			Ticket:     ticket,
			Name:       name,
			AutoAccept: auto,
		})
		if err != nil {
			a.setNotice("err", err.Error())
			return
		}
		ps, _ := a.backend.Peers(a.ctx())
		a.post(func() {
			a.peers.Set(ps)
			a.addPeerOpen.Set(false)
		})
		a.setNotice("ok", "Peer trusted")
	}()
}

func (a *App) trustDiscoveredPeer(name string) {
	if a.backend == nil {
		return
	}
	go func() {
		if err := a.backend.TrustPeer(a.ctx(), app.TrustRequest{IDOrName: name}); err != nil {
			a.setNotice("err", err.Error())
			return
		}
		ps, _ := a.backend.Peers(a.ctx())
		a.post(func() { a.peers.Set(ps) })
		a.setNotice("ok", "Trusted "+name)
	}()
}

func (a *App) togglePeerAutoAccept(name string, enabled bool) {
	if a.backend == nil {
		return
	}
	go func() {
		if err := a.backend.SetAutoAccept(a.ctx(), name, enabled); err != nil {
			a.setNotice("err", err.Error())
			return
		}
		ps, _ := a.backend.Peers(a.ctx())
		a.post(func() { a.peers.Set(ps) })
	}()
}

func (a *App) removePeer(name string) {
	if a.backend == nil {
		return
	}
	go func() {
		if err := a.backend.RemovePeer(a.ctx(), name); err != nil {
			a.setNotice("err", err.Error())
			return
		}
		ps, _ := a.backend.Peers(a.ctx())
		a.post(func() { a.peers.Set(ps) })
	}()
}
