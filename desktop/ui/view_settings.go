package desktopui

import (
	"strings"
	"time"

	"fto/internal/config"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type settingsSnapshot struct {
	deviceName          string
	outputDir           string
	policy              string
	signalURL           string
	discoverable        bool
	enableLAN           bool
	enableBLE           bool
	enableNATMap        bool
	enableBirthdayPunch bool
}

func (a *App) viewSettings() {
	mounted := false
	ui.Watch(func() settingsSnapshot {
		return settingsSnapshot{
			deviceName:          a.cfgDeviceName.Get(),
			outputDir:           a.cfgOutputDir.Get(),
			policy:              a.cfgPolicy.Get(),
			signalURL:           a.cfgSignalURL.Get(),
			discoverable:        a.cfgDiscoverable.Get(),
			enableLAN:           a.cfgEnableLAN.Get(),
			enableBLE:           a.cfgEnableBLE.Get(),
			enableNATMap:        a.cfgEnableNATMap.Get(),
			enableBirthdayPunch: a.cfgEnableBirthdayPunch.Get(),
		}
	}, func(v, prev settingsSnapshot) {
		if !mounted {
			mounted = true
			return
		}
		if a.applyingConfig || a.onboardingOpen.Peek() {
			return
		}
		if v.deviceName != prev.deviceName || v.outputDir != prev.outputDir || v.signalURL != prev.signalURL {
			a.scheduleAutosave(350 * time.Millisecond)
			return
		}
		a.cancelAutosave()
		a.saveSettings()
	})

	autoMounted := false
	ui.Watch(a.cfgAutostart.Get, func(v, _ bool) {
		if !autoMounted {
			autoMounted = true
			return
		}
		if a.applyingConfig || a.onboardingOpen.Peek() {
			return
		}
		a.applyAutostart(v)
	})

	uiAutoMounted := false
	ui.Watch(a.cfgUIAutostart.Get, func(v, _ bool) {
		if !uiAutoMounted {
			uiAutoMounted = true
			return
		}
		if a.applyingConfig || a.onboardingOpen.Peek() {
			return
		}
		a.applyUIAutostart(v)
	})

	bentoPage(func() {
		ui.Column().Style(styleBentoTile, s.Grow(1), s.Height(s.Fill), s.Gap(16), ui.Animate(trMorphPrimary)).Children(func() {
			ui.Text("General").Style(styleTileTitle)

			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
					formField("Device name", func() {
						ui.TextInput(a.cfgDeviceName).Placeholder("fto-device").Label("Device name").Style(styleInput)
					})

					formField("Download folder", func() {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.TextInput(a.cfgOutputDir).Placeholder("~/Downloads/fto").Label("Output folder").Style(s.Grow(1), styleInputMono)
							iconButton(iconFolder, 15, "", a.pickOutputDir, styleSecondaryBtn, s.Padding(10))
						})
					})

					formField("Accept policy", func() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
							a.policyTile(config.PolicyAsk, "Ask")
							a.policyTile(config.PolicyTrusted, "Trusted")
						})
					})

					formField("Signaling URL", func() {
						ui.TextInput(a.cfgSignalURL).Placeholder("https://...").Label("Signaling URL").Style(s.Width(s.Fill), styleInputMono)
					})
				})
			})
		})

		bentoSideColumn(func() {
			ui.Column().Style(styleBentoTile, s.Width(s.Fill), s.Grow(1), s.Gap(12), ui.Animate(trMorphSecondary)).Children(func() {
				ui.Text("Network").Style(styleTileTitle)

				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						a.toggleCard(a.cfgDiscoverable, "Discoverable on LAN")
						a.toggleCard(a.cfgEnableLAN, "LAN discovery")
						a.toggleCard(a.cfgEnableBLE, "Offline proximity (BLE)")
						ui.Show(func() bool {
							st := a.status.Get()
							return !st.BLEAvailable && st.BLEStatus != ""
						}, func() {
							ui.Text(func() string {
								return "Bluetooth: " + a.status.Get().BLEStatus
							}).Style(styleMonoDim, s.PaddingX(4))
						})
						a.toggleCard(a.cfgEnableNATMap, "UPnP / NAT-PMP")
						a.toggleCard(a.cfgEnableBirthdayPunch, "Symmetric NAT punch")
						a.toggleCard(a.cfgAutostart, "Start daemon at login")
						a.toggleCard(a.cfgUIAutostart, "Launch in tray at login")
					})
				})
			})

			ui.Column().Style(styleBentoTile, s.Width(s.Fill), s.Padding(18), s.Gap(10), ui.Animate(trMorphTertiary)).Children(func() {
				ui.Text("Runtime").Style(styleTileTitle)
				runtimeRow("Signal", func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Box().Style(
							s.Width(7),
							s.Height(7),
							s.Radius(999),
							s.Background(func() s.Color {
								if a.status.Get().SignalWSConnected {
									return colorGood
								}
								return colorDim
							}),
						)
						ui.Text(func() string {
							if a.status.Get().SignalWSConnected {
								return "Connected"
							}
							return "Offline"
						}).Style(s.Font(fontMono), s.FontSize(13), s.LetterSpacing(-0.4), s.TextColor(func() s.Color {
							if a.status.Get().SignalWSConnected {
								return colorGood
							}
							return colorDim
						}))
					})
				})
				runtimeRow("Mode", func() {
					ui.Text(a.backendMode.Get).Style(styleMonoDim)
				})
				runtimeRow("Short ID", func() {
					ui.Text(func() string {
						if id := a.status.Get().ShortID; id != "" {
							return id
						}
						return "--"
					}).Style(styleMonoDim)
				})
				runtimeRow("Version", func() {
					ui.Text(func() string {
						cur := a.currentVersion()
						if dv := a.status.Get().Version; dv != "" && dv != cur {
							return cur + " (daemon " + dv + ")"
						}
						return cur
					}).Style(s.Font(fontMono), s.FontSize(13), s.LetterSpacing(-0.4), s.TextColor(func() s.Color {
						cur := a.currentVersion()
						if dv := a.status.Get().Version; dv != "" && dv != cur {
							return colorDanger
						}
						return colorDim
					}))
				})
				ui.Show(func() bool { return a.updateMessage.Get() != "" }, func() {
					ui.Text(a.updateMessage.Get).Style(s.Font(fontMono), s.FontSize(13), s.LetterSpacing(-0.4), s.TextColor(func() s.Color {
						switch a.updateState.Get() {
						case "available":
							return colorAccent
						case "error":
							return colorDanger
						default:
							return colorMuted
						}
					}))
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.PaddingTop(4)).Children(func() {
					ui.Show(func() bool {
						dv := a.status.Get().Version
						return a.backendMode.Get() == "daemon" && dv != "" && dv != a.currentVersion()
					}, func() {
						actionCardButton(true, iconRefresh, "Restart daemon", a.restartDaemon, s.Grow(1), s.PaddingY(10), s.Justify(s.Center))
					})
					ui.Show(func() bool { return a.updateState.Get() == "available" }, func() {
						actionCardButton(true, iconRefresh, "Update & Restart", a.applyDesktopUpdate, s.Grow(1), s.PaddingY(10), s.Justify(s.Center))
					})
					ui.Show(func() bool { return a.updateState.Get() != "available" && a.updateState.Get() != "downloading" }, func() {
						actionCardButton(false, iconRefresh, "Check for updates", func() { a.checkForUpdates(false) }, s.Grow(1), s.PaddingY(10), s.Justify(s.Center))
					})
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					actionCardButton(false, iconSettings, "Setup guide", func() {
						cfg := config.DefaultDaemonConfig()
						if a.backend != nil {
							if loaded, err := a.backend.LoadConfig(); err == nil {
								cfg = loaded
							}
						}
						a.openOnboarding(cfg)
					}, s.Grow(1), s.PaddingY(10), s.Justify(s.Center))
				})
			})
		})
	})
}

func runtimeRow(label string, value func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Text(label).Style(styleLabel)
		ui.Spacer()
		value()
	})
}

func (a *App) policyTile(val, label string) {
	ui.ButtonBase().OnClick(func() {
		a.cfgPolicy.Set(val)
	}).Style(
		s.Grow(1),
		s.PaddingY(11),
		s.Radius(8),
		s.BorderWidth(1),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Cursor(s.CursorPointer),
		s.Background(func() s.Color {
			if a.cfgPolicy.Get() == val {
				return colorAccentTint
			}
			return colorSurface
		}),
		s.BorderColor(func() s.Color {
			if a.cfgPolicy.Get() == val {
				return colorAccent
			}
			return colorLineStrong
		}),
		s.TextColor(func() s.Color {
			if a.cfgPolicy.Get() == val {
				return colorAccent
			}
			return colorMuted
		}),
		s.Pressed(s.Scale(0.98)),
		ui.Animate(trFast),
	).Children(func() {
		ui.Text(label).Style(s.Font(fontDisplay), s.FontSize(14), s.FontWeight(s.Semibold))
	})
}

func (a *App) toggleCard(sig *ui.Signal[bool], label string) {
	ui.Box().Style(
		styleTileInner,
		s.Width(s.Fill),
		s.PaddingX(14),
		s.PaddingY(12),
	).Children(func() {
		ui.Switch(sig, label)
	})
}

func (a *App) pickOutputDir() {
	a.mu.Lock()
	win := a.win
	a.mu.Unlock()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      win,
			Title:       "Choose download folder",
			DefaultPath: a.cfgOutputDir.Peek(),
			Directory:   true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.post(func() { a.cfgOutputDir.Set(paths[0]) })
	}()
}

func (a *App) cancelAutosave() {
	a.mu.Lock()
	if a.saveTimer != nil {
		a.saveTimer.Stop()
		a.saveTimer = nil
	}
	a.mu.Unlock()
}

func (a *App) scheduleAutosave(d time.Duration) {
	a.mu.Lock()
	if a.saveTimer != nil {
		a.saveTimer.Stop()
	}
	a.saveTimer = time.AfterFunc(d, func() {
		a.saveSettings()
	})
	a.mu.Unlock()
}

func (a *App) restartDaemon() {
	if a.backend == nil {
		return
	}
	a.setNotice("info", "Restarting daemon...")
	go func() {
		if err := a.backend.RestartDaemon(a.ctx()); err != nil {
			a.setNotice("err", err.Error())
			return
		}
		if st, err := a.backend.Status(a.ctx()); err == nil {
			a.post(func() {
				a.status.Set(st)
				a.notifyTrayChanged()
			})
		}
		if ps, err := a.backend.Peers(a.ctx()); err == nil {
			a.setPeers(ps)
		}
		a.setNotice("ok", "Daemon restarted")
	}()
}

func (a *App) applyAutostart(want bool) {
	if a.backend == nil {
		return
	}
	go func() {
		if want == a.backend.AutostartEnabled() {
			return
		}
		if err := a.backend.SetAutostart(want); err != nil {
			a.post(func() {
				a.applyingConfig = true
				defer func() { a.applyingConfig = false }()
				a.cfgAutostart.Set(!want)
			})
			a.setNotice("err", err.Error())
		}
	}()
}

func (a *App) applyUIAutostart(want bool) {
	if a.backend == nil {
		return
	}
	go func() {
		if want == a.backend.UIAutostartEnabled() {
			return
		}
		if err := a.backend.SetUIAutostart(want); err != nil {
			a.post(func() {
				a.applyingConfig = true
				defer func() { a.applyingConfig = false }()
				a.cfgUIAutostart.Set(!want)
			})
			a.setNotice("err", err.Error())
		}
	}()
}

func (a *App) saveSettings() {
	a.cancelAutosave()
	if a.backend == nil {
		return
	}
	base, err := a.backend.LoadConfig()
	if err != nil {
		base = config.DefaultDaemonConfig()
	}
	base.DeviceName = strings.TrimSpace(a.cfgDeviceName.Peek())
	base.OutputDir = strings.TrimSpace(a.cfgOutputDir.Peek())
	base.Policy = a.cfgPolicy.Peek()
	base.SignalURL = strings.TrimSpace(a.cfgSignalURL.Peek())
	base.Discoverable = a.cfgDiscoverable.Peek()
	base.EnableLAN = a.cfgEnableLAN.Peek()
	base.EnableBLE = a.cfgEnableBLE.Peek()
	base.EnableNATMap = a.cfgEnableNATMap.Peek()
	base.EnableBirthdayPunch = a.cfgEnableBirthdayPunch.Peek()

	go func() {
		if err := a.backend.SaveConfig(base); err != nil {
			a.setNotice("err", err.Error())
		}
	}()
}
