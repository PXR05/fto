package desktopui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"fto/internal/app"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) viewSend() {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Gap(12),
	).Children(func() {
		dropTile := ui.Column().Style(
			styleBentoTile,
			s.Grow(1),
			s.Height(s.Fill),
			s.Gap(16),
			s.Background(func() s.Color {
				if a.dragHover.Get() {
					return colorAccentTint
				}
				return colorSurface
			}),
			s.BorderColor(func() s.Color {
				if a.dragHover.Get() {
					return colorAccent
				}
				return colorLine
			}),
			ui.Animate(trMorphPrimary),
		)
		dropTile.OnFileDragHover(func(over bool) {
			a.dragHover.Set(over)
		})
		dropTile.OnFileDrop(func(files []string) {
			a.dragHover.Set(false)
			a.addPaths(files)
		})
		dropTile.Children(func() {
			ui.Show(func() bool { return len(a.selectedPaths.Get()) == 0 }, func() {
				ui.Column().Style(
					s.Width(s.Fill),
					s.Grow(1),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Gap(24),
				).Children(func() {
					ui.Column().Style(s.Align(s.Center), s.Gap(14)).Children(func() {
						ui.Box().Style(
							s.Width(60),
							s.Height(60),
							s.Radius(14),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.BorderWidth(1),
							s.Background(func() s.Color {
								if a.dragHover.Get() {
									return colorAccent
								}
								return colorSurface2
							}),
							s.BorderColor(func() s.Color {
								if a.dragHover.Get() {
									return colorAccent
								}
								return colorLineStrong
							}),
							s.TextColor(func() s.Color {
								if a.dragHover.Get() {
									return colorAccentInk
								}
								return colorMuted
							}),
							s.Scale(func() float32 {
								if a.dragHover.Get() {
									return 1.06
								}
								return 1.0
							}),
							ui.Animate(trFast),
						).Children(func() {
							ui.Icon(iconUpload).Style(s.Width(28), s.Height(28))
						})
						ui.Text(func() string {
							if a.dragHover.Get() {
								return "Release to queue"
							}
							return "Drop files here"
						}).Style(
							s.Font(fontDisplay),
							s.FontSize(22),
							s.FontWeight(s.Bold),
							s.LetterSpacing(-0.5),
							s.TextColor(colorInk),
						)
					})

					ui.Row().Style(s.Gap(12), s.Width(360)).Children(func() {
						ui.ButtonBase().OnClick(func() {
							a.pickFiles(false)
						}).Style(styleActionCard, s.Grow(1), s.Justify(s.Center)).Children(func() {
							ui.Icon(iconFile).Style(s.Width(18), s.Height(18), s.TextColor(colorMuted))
							ui.Text("Pick files").Style(s.Font(fontDisplay), s.FontSize(14), s.FontWeight(s.Semibold))
						})
						ui.ButtonBase().OnClick(func() {
							a.pickFiles(true)
						}).Style(styleActionCard, s.Grow(1), s.Justify(s.Center)).Children(func() {
							ui.Icon(iconFolder).Style(s.Width(18), s.Height(18), s.TextColor(colorMuted))
							ui.Text("Pick folder").Style(s.Font(fontDisplay), s.FontSize(14), s.FontWeight(s.Semibold))
						})
					})
				})
			}, func() {
				ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Gap(12)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text(func() string {
							return fmt.Sprintf("Queued (%d)", len(a.selectedPaths.Get()))
						}).Style(styleTileTitle)
						ui.Spacer()
						ui.ButtonBase().OnClick(func() {
							a.pickFiles(false)
						}).Style(styleSecondaryBtn, s.PaddingX(10), s.PaddingY(6)).Children(func() {
							ui.Icon(iconPlus).Style(s.Width(13), s.Height(13))
							ui.Text("Add")
						})
						ui.ButtonBase().OnClick(func() {
							a.pickFiles(true)
						}).Style(styleSecondaryBtn, s.PaddingX(10), s.PaddingY(6)).Children(func() {
							ui.Icon(iconFolder).Style(s.Width(13), s.Height(13))
							ui.Text("Folder")
						})
						ui.ButtonBase().OnClick(func() {
							a.selectedPaths.Set(nil)
						}).Style(styleGhostIconBtn).Children(func() {
							ui.Text("Clear").Style(styleMonoDim)
						})
					})

					ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
							ui.For(a.selectedPaths, func(p string) string { return p }, func(p string) {
								ui.Row().Style(
									styleTileInner,
									s.Width(s.Fill),
									s.Align(s.Center),
									s.Gap(10),
									styleItemMotion,
								).Children(func() {
									ui.Icon(iconFile).Style(s.Width(15), s.Height(15), s.TextColor(colorMuted))
									ui.Text(filepath.Base(p)).Style(s.Font(fontDisplay), s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(colorInk), s.Grow(1))
									pathCopy := p
									ui.ButtonBase().OnClick(func() {
										a.removePath(pathCopy)
									}).Style(styleGhostIconBtn).Children(func() {
										ui.Icon(iconClose).Style(s.Width(14), s.Height(14))
									})
								})
							})
						})
					})
				})
			})
		})

		ui.Show(func() bool {
			return len(a.selectedPaths.Get()) > 0 || a.oneOffActive.Get() || len(a.transfers.Get()) > 0
		}, func() {
			ui.Column().Style(
				s.Width(sideColWidth),
				s.Height(s.Fill),
				s.Gap(12),
				s.NoShrink(true),
			).Children(func() {

				ui.Show(func() bool { return len(a.selectedPaths.Get()) > 0 || a.oneOffActive.Get() }, func() {
					ui.Column().Style(styleBentoTile, s.Width(s.Fill), s.Grow(1), s.Gap(14), ui.Animate(trMorphSecondary)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.PaddingRight(0)).Children(func() {
							ui.Text(func() string {
								if a.oneOffActive.Get() {
									return "Transfer code"
								}
								return "Send via"
							}).Style(styleTileTitle)
							ui.Box().DragWindow().Style(s.Grow(1), s.Height(22))
							ui.Show(func() bool { return !a.oneOffActive.Get() }, func() {
								ui.Switch(a.compress, "Compress")
							})
						})

						ui.Show(func() bool { return a.oneOffActive.Get() }, func() {
							ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(16)).Children(func() {
								ui.Show(func() bool { return a.oneOffCode.Get() == "" && a.oneOffTicket.Get() == "" }, func() {
									ui.Column().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
										ui.Spinner().Style(s.TextColor(colorAccent), s.FontSize(22))
										ui.Text("Creating session...").Style(styleMuted)
									})
								}, func() {
									ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(14), styleItemMotion).Children(func() {
										ui.Show(func() bool { return a.oneOffQR.Get() != nil }, func() {
											ui.Box().Style(s.Radius(8)).Children(func() {
												ui.Image(func() ui.ImageSource { return a.oneOffQR.Get() }).Style(s.Width(216), s.Height(216), s.Radius(8))
											})
										})
										ui.Show(func() bool { return a.oneOffCode.Get() != "" }, func() {
											ui.Text(a.oneOffCode.Get).Style(styleMonoCode)
										})
										ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
											ui.Show(func() bool { return a.oneOffCode.Get() != "" }, func() {
												ui.ButtonBase().OnClick(func() {
													a.copyText(a.oneOffCode.Peek(), "Code")
												}).Style(styleSecondaryBtn, s.Grow(1)).Children(func() {
													ui.Icon(iconCopy).Style(s.Width(13), s.Height(13))
													ui.Text("Code")
												})
											})
											ui.Show(func() bool { return a.oneOffTicket.Get() != "" }, func() {
												ui.ButtonBase().OnClick(func() {
													a.copyText(a.oneOffTicket.Peek(), "Ticket")
												}).Style(styleSecondaryBtn, s.Grow(1)).Children(func() {
													ui.Icon(iconCopy).Style(s.Width(13), s.Height(13))
													ui.Text("Ticket")
												})
											})
										})
									})
								})
								ui.ButtonBase().OnClick(func() {
									a.cancelOneOffHost()
								}).Style(styleDangerBtn, s.Width(s.Fill)).Children(func() {
									ui.Text("Cancel")
								})
							})
						}, func() {
							ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Gap(10)).Children(func() {
								ui.Show(func() bool { return len(a.peers.Get()) > 0 }, func() {
									ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
										ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
											ui.For(a.peers, func(p app.PeerView) string { return p.ID + ":" + p.Name }, func(p app.PeerView) {
												peer := p
												ui.ButtonBase().OnClick(func() {
													a.targetPeer.Set(peer.Name)
													a.startSendToPeer()
												}).Style(styleActionCard, s.Width(s.Fill), s.PaddingX(12), s.PaddingY(8), s.Gap(10), styleItemMotion).Children(func() {
													dotColor := colorDim
													if peer.Online {
														dotColor = colorGood
													}
													ui.Box().Style(s.Width(7), s.Height(7), s.Radius(999), s.Background(dotColor), s.NoShrink(true))
													ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Gap(8)).Children(func() {
														ui.Text(peer.Name).Style(s.Font(fontDisplay), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colorInk), s.SingleLine(true))
														if peer.Source != "" {
															ui.Text(peer.Source).Style(styleMonoDim, s.SingleLine(true))
														}
													})
													ui.Icon(iconSend).Style(s.Width(14), s.Height(14), s.TextColor(colorMuted), s.NoShrink(true))
												})
											})
										})
									})
								})

								ui.ButtonBase().OnClick(func() {
									a.startOneOffHost()
								}).Style(styleActionCardPrimary, s.Width(s.Fill)).Children(func() {
									ui.Icon(iconQR).Style(s.Width(20), s.Height(20))
									ui.Text("Create transfer code").Style(s.Font(fontDisplay), s.FontSize(14), s.FontWeight(s.Bold), s.Grow(1))
									ui.Icon(iconSend).Style(s.Width(16), s.Height(16))
								})
							})
						})
					})
				})

				ui.Show(func() bool { return len(a.transfers.Get()) > 0 && !a.oneOffActive.Get() }, func() {
					ui.Show(func() bool { return len(a.selectedPaths.Get()) > 0 }, func() {
						ui.Box().Style(s.Width(s.Fill), s.Height(224), s.NoShrink(true)).Children(func() {
							a.viewActivityTile(trMorphTertiary, false)
						})
					}, func() {
						ui.Box().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
							a.viewActivityTile(trMorphTertiary, true)
						})
					})
				})
			})
		})
	})
}

func (a *App) pickFiles(dir bool) {
	a.mu.Lock()
	win := a.win
	a.mu.Unlock()
	go func() {
		title := "Select files"
		if dir {
			title = "Select folder"
		}
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    win,
			Title:     title,
			Multiple:  !dir,
			Directory: dir,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.addPaths(paths)
	}()
}

func (a *App) startSendToPeer() {
	if a.backend == nil || a.sending.Peek() {
		return
	}
	paths := a.selectedPaths.Peek()
	if len(paths) == 0 {
		a.setNotice("err", "Queue files first")
		return
	}
	target := a.targetPeer.Peek()
	if target == "" {
		a.setNotice("err", "Select a peer")
		return
	}
	compress := a.compress.Peek()
	a.sending.Set(true)
	a.setNotice("info", "Sending to "+target)

	go func() {
		defer a.post(func() { a.sending.Set(false) })
		res, err := a.backend.SendToPeer(a.ctx(), app.SendRequest{
			To:       target,
			Paths:    paths,
			Compress: compress,
		})
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			a.setNotice("err", err.Error())
			return
		}
		a.setNotice("ok", fmt.Sprintf("Sent %s to %s", formatBytes(res.BytesSent), res.PeerName))
	}()
}

func (a *App) startOneOffHost() {
	if a.backend == nil || a.oneOffActive.Peek() {
		return
	}
	paths := a.selectedPaths.Peek()
	if len(paths) == 0 {
		a.setNotice("err", "Queue files first")
		return
	}
	compress := a.compress.Peek()
	a.oneOffActive.Set(true)
	a.oneOffCode.Set("")
	a.oneOffTicket.Set("")
	a.oneOffQR.Set(nil)

	go func() {
		handle, err := a.backend.HostOneOff(a.ctx(), paths, compress)
		if err != nil {
			a.post(func() { a.oneOffActive.Set(false) })
			a.setNotice("err", err.Error())
			return
		}
		a.mu.Lock()
		a.activeOneOf = handle
		a.mu.Unlock()

		qrContent := handle.Ticket
		if qrContent == "" {
			qrContent = handle.Code
		}
		bmp, _ := renderQRBitmap(qrContent, 200)
		a.post(func() {
			a.oneOffCode.Set(handle.Code)
			a.oneOffTicket.Set(handle.Ticket)
			a.oneOffQR.Set(bmp)
		})

		res, err := handle.Wait(a.ctx())
		a.mu.Lock()
		canceledByUser := a.activeOneOf != handle
		if a.activeOneOf == handle {
			a.activeOneOf = nil
		}
		a.mu.Unlock()
		a.post(func() {
			a.oneOffActive.Set(false)
			a.oneOffCode.Set("")
			a.oneOffTicket.Set("")
			a.oneOffQR.Set(nil)
		})
		if err != nil {
			if canceledByUser || errors.Is(err, context.Canceled) {
				return
			}
			a.setNotice("err", err.Error())
			return
		}
		if res != nil {
			a.setNotice("ok", fmt.Sprintf("Delivered %s", formatBytes(res.BytesTransferred)))
		}
	}()
}

func (a *App) cancelOneOffHost() {
	a.mu.Lock()
	h := a.activeOneOf
	a.activeOneOf = nil
	a.mu.Unlock()
	if h != nil {
		_ = h.Close()
	}
	a.post(func() {
		a.oneOffActive.Set(false)
		a.oneOffCode.Set("")
		a.oneOffTicket.Set("")
		a.oneOffQR.Set(nil)
	})
}
