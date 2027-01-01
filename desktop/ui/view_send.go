package desktopui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"fto/internal/app"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) viewSend() {
	bentoPage(func() {
		a.viewSendDropTile()
		ui.Show(func() bool {
			return len(a.selectedPaths.Get()) > 0 || a.oneOffActive.Get() || len(a.transfers.Get()) > 0
		}, func() {
			bentoSideColumn(func() {
				ui.Show(func() bool { return len(a.selectedPaths.Get()) > 0 || a.oneOffActive.Get() }, func() {
					a.viewSendViaTile()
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

func (a *App) viewSendDropTile() {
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
			a.viewSendEmptyState()
		}, func() {
			a.viewSendQueue()
		})
	})
}

func (a *App) viewSendEmptyState() {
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
			actionCardButton(true, iconFile, "Pick files", func() {
				a.pickFiles(false)
			}, s.Grow(1), s.PaddingY(12), s.Justify(s.Center))
			actionCardButton(false, iconFolder, "Pick folder", func() {
				a.pickFiles(true)
			}, s.Grow(1), s.PaddingY(12), s.Justify(s.Center))
		})
	})
}

func (a *App) viewSendQueue() {
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Gap(12)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(func() string {
				return fmt.Sprintf("Queued (%d)", len(a.selectedPaths.Get()))
			}).Style(styleTileTitle)
			ui.Spacer()
			iconButton(iconPlus, 13, "Add", func() { a.pickFiles(false) }, styleSecondaryBtn, s.PaddingX(10), s.PaddingY(6))
			iconButton(iconFolder, 13, "Folder", func() { a.pickFiles(true) }, styleSecondaryBtn, s.PaddingX(10), s.PaddingY(6))
			ghostTextButton("Clear", styleMonoDim, a.clearPaths)
		})

		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.For(a.selectedPaths, func(p string) string { return p }, func(p string) {
					pathCopy := p
					ui.Row().Style(
						styleTileInner,
						s.Width(s.Fill),
						s.Align(s.Center),
						s.Gap(10),
						styleItemMotion,
					).Children(func() {
						ui.Icon(iconFile).Style(s.Width(15), s.Height(15), s.TextColor(colorMuted))
						ui.Text(filepath.Base(pathCopy)).Style(s.Font(fontDisplay), s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(colorInk), s.Grow(1))
						ghostIconButton(iconClose, 14, func() { a.removePath(pathCopy) })
					})
				})
			})
		})
	})
}

func (a *App) viewSendViaTile() {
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
			a.viewOneOffPanel()
		}, func() {
			a.viewSendTargets()
		})
	})
}

func (a *App) viewOneOffPanel() {
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(16)).Children(func() {
		ui.Show(func() bool {
			tid := a.oneOffTransferID.Get()
			if tid == "" {
				return false
			}
			st := a.transferSignal(tid).Get().State
			return st == "handshaking" || st == "transferring" || st == "verifying" || st == "completed"
		}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
				ui.Text(func() string {
					tr := a.transferSignal(a.oneOffTransferID.Get()).Get()
					if tr.FileName != "" {
						return tr.FileName
					}
					return "Sending..."
				}).Style(s.Font(fontDisplay), s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(colorInk), s.SingleLine(true))
				ui.ProgressBar(func() float64 {
					tr := a.transferSignal(a.oneOffTransferID.Get()).Get()
					if tr.TotalBytes > 0 {
						return transferProgress(tr)
					}
					return -1
				}).Style(s.Width(s.Fill), s.Height(5), s.Background(colorLine), s.TextColor(colorAccent))
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(func() string {
						tr := a.transferSignal(a.oneOffTransferID.Get()).Get()
						if tr.TotalBytes > 0 {
							return fmt.Sprintf("%s / %s", formatBytes(tr.BytesTransferred), formatBytes(tr.TotalBytes))
						}
						return "Connecting..."
					}).Style(styleMonoDim)
					ui.Spacer()
					ui.Text(func() string {
						tr := a.transferSignal(a.oneOffTransferID.Get()).Get()
						if tr.SpeedBps > 0 {
							return formatSpeed(tr.SpeedBps)
						}
						return ""
					}).Style(styleMonoGood)
				})
			})
		}, func() {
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
							iconButton(iconCopy, 13, "Code", func() {
								a.copyText(a.oneOffCode.Peek(), "Code")
							}, styleSecondaryBtn, s.Grow(1))
						})
						ui.Show(func() bool { return a.oneOffTicket.Get() != "" }, func() {
							label := "Ticket"
							if strings.HasPrefix(a.oneOffTicket.Get(), "https://") {
								label = "Link"
							}
							iconButton(iconCopy, 13, label, func() {
								a.copyText(a.oneOffTicket.Peek(), label)
							}, styleSecondaryBtn, s.Grow(1))
						})
					})
				})
			})
		})
		iconButton(nil, 0, "Cancel", a.cancelOneOffHost, styleDangerBtn, s.Width(s.Fill))
	})
}

func (a *App) viewSendTargets() {
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Gap(10)).Children(func() {
		ui.Show(func() bool { return a.sending.Get() }, func() {
			ui.Row().Style(styleTileInner, s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Spinner().Style(s.TextColor(colorAccent), s.FontSize(14))
				ui.Text("Connecting to peer...").Style(styleMuted)
			})
		})
		ui.Show(func() bool { return len(a.peers.Get()) > 0 }, func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.For(a.peers, func(p app.PeerView) string { return p.ID }, func(p app.PeerView) {
						peer := p
						ui.ButtonBase().OnClick(func() {
							a.targetPeer.Set(peer.ID)
							a.startSendToPeer()
						}).Style(styleActionCard, s.Width(s.Fill), s.PaddingX(12), s.PaddingY(8), s.Gap(10)).Children(func() {
							dotColor := colorDim
							if peer.Online {
								dotColor = colorGood
							}
							statusDot(dotColor, 7)
							ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Gap(8)).Children(func() {
								ui.Text(peer.Name).Style(s.Font(fontDisplay), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(colorInk), s.SingleLine(true))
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
		ui.ButtonBase().OnClick(func() {
			a.startWebShareHost()
		}).Style(styleActionCard, s.Width(s.Fill), s.PaddingX(12), s.PaddingY(10), s.Gap(10)).Children(func() {
			ui.Icon(iconLink).Style(s.Width(16), s.Height(16), s.TextColor(colorMuted))
			ui.Text("Web link").Style(s.Font(fontDisplay), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colorInk), s.Grow(1))
			ui.Text("browser").Style(styleMonoDim)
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
	a.launchOneOffHost()
}

func (a *App) startWebShareHost() {
	if a.backend == nil || a.oneOffActive.Peek() {
		return
	}
	paths := append([]string(nil), a.selectedPaths.Peek()...)
	if len(paths) == 0 {
		return
	}
	a.launchShareHost(func(ctx context.Context) (*OneOffHandle, error) {
		return a.backend.HostWebShare(ctx, paths)
	})
}

func (a *App) invalidateOneOff() *OneOffHandle {
	a.mu.Lock()
	a.oneOffGen++
	h := a.activeOneOf
	a.activeOneOf = nil
	a.mu.Unlock()
	return h
}

func (a *App) resetOneOffSignals(active bool) {
	a.oneOffActive.Set(active)
	a.oneOffCode.Set("")
	a.oneOffTicket.Set("")
	a.oneOffQR.Set(nil)
	a.oneOffTransferID.Set("")
}

func (a *App) restartOneOffHost() {
	if a.backend == nil {
		return
	}
	if h := a.invalidateOneOff(); h != nil {
		go func() { _ = h.Close() }()
	}
	a.launchOneOffHost()
}

func (a *App) launchOneOffHost() {
	paths := append([]string(nil), a.selectedPaths.Peek()...)
	if len(paths) == 0 {
		a.cancelOneOffHost()
		return
	}
	compress := a.compress.Peek()
	a.launchShareHost(func(ctx context.Context) (*OneOffHandle, error) {
		return a.backend.HostOneOff(ctx, paths, compress)
	})
}

func (a *App) launchShareHost(hostFn func(context.Context) (*OneOffHandle, error)) {
	a.mu.Lock()
	a.oneOffGen++
	gen := a.oneOffGen
	a.mu.Unlock()

	a.resetOneOffSignals(true)

	go func() {
		handle, err := hostFn(a.ctx())
		if err != nil {
			a.mu.Lock()
			stale := a.oneOffGen != gen
			a.mu.Unlock()
			if stale {
				return
			}
			a.post(func() { a.oneOffActive.Set(false) })
			a.setNotice("err", err.Error())
			return
		}
		a.mu.Lock()
		if a.oneOffGen != gen {
			a.mu.Unlock()
			_ = handle.Close()
			return
		}
		a.activeOneOf = handle
		a.mu.Unlock()

		qrContent := handle.Ticket
		if qrContent == "" {
			qrContent = handle.Code
		}
		bmp, _ := renderQRBitmap(qrContent, 200)
		a.post(func() {
			a.mu.Lock()
			stale := a.oneOffGen != gen
			a.mu.Unlock()
			if stale {
				return
			}
			a.oneOffTransferID.Set(handle.TransferID)
			a.oneOffCode.Set(handle.Code)
			a.oneOffTicket.Set(handle.Ticket)
			a.oneOffQR.Set(bmp)
		})

		res, err := handle.Wait(a.ctx())
		a.mu.Lock()
		stale := a.oneOffGen != gen
		canceledByUser := stale || a.activeOneOf != handle
		if a.activeOneOf == handle {
			a.activeOneOf = nil
		}
		a.mu.Unlock()
		if !stale {
			a.post(func() {
				a.mu.Lock()
				stillCurrent := a.oneOffGen == gen
				a.mu.Unlock()
				if !stillCurrent {
					return
				}
				a.resetOneOffSignals(false)
			})
		}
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
	if h := a.invalidateOneOff(); h != nil {
		_ = h.Close()
	}
	a.post(func() {
		a.resetOneOffSignals(false)
	})
}
