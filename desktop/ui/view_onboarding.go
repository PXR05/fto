package desktopui

import (
	"strings"

	"fto/internal/config"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const onboardingTotalSteps = 4

func (a *App) openOnboarding(cfg config.DaemonConfig) {
	sig := strings.TrimSpace(cfg.SignalURL)
	enabled := sig != ""
	urlVal := sig
	if urlVal == "" {
		urlVal = config.DefaultSignalURL
	}

	auto := false
	uiAuto := false
	if a.backend != nil {
		auto = a.backend.AutostartEnabled()
		uiAuto = a.backend.UIAutostartEnabled()
	}

	a.post(func() {
		a.applyingConfig = true
		defer func() { a.applyingConfig = false }()
		a.cfgDeviceName.Set(cfg.DeviceName)
		a.cfgOutputDir.Set(cfg.OutputDir)
		a.cfgPolicy.Set(cfg.Policy)
		a.cfgSignalURL.Set(cfg.SignalURL)
		a.cfgDiscoverable.Set(cfg.Discoverable)
		a.cfgEnableLAN.Set(cfg.EnableLAN)
		a.cfgAutostart.Set(auto)
		a.cfgUIAutostart.Set(uiAuto)
		a.onboardingSignalEnabled.Set(enabled)
		a.onboardingSignalURL.Set(urlVal)
		a.onboardingStep.Set(0)
		a.onboardingOpen.Set(true)
	})
}

func (a *App) resolvedOnboardingSignalURL() string {
	if !a.onboardingSignalEnabled.Peek() {
		return ""
	}
	return strings.TrimSpace(a.onboardingSignalURL.Peek())
}

func (a *App) finishOnboarding(openPair bool) {
	signalURL := a.resolvedOnboardingSignalURL()
	a.cfgSignalURL.Set(signalURL)

	base := config.DefaultDaemonConfig()
	if a.backend != nil {
		if loaded, err := a.backend.LoadConfig(); err == nil {
			base = loaded
		}
	}
	base.DeviceName = strings.TrimSpace(a.cfgDeviceName.Peek())
	base.OutputDir = strings.TrimSpace(a.cfgOutputDir.Peek())
	base.Policy = a.cfgPolicy.Peek()
	base.SignalURL = signalURL
	base.Discoverable = a.cfgDiscoverable.Peek()
	base.EnableLAN = a.cfgEnableLAN.Peek()
	base.EnableNATMap = a.cfgEnableNATMap.Peek()
	base.EnableBirthdayPunch = a.cfgEnableBirthdayPunch.Peek()
	base.OnboardingCompleted = true
	wantAuto := a.cfgAutostart.Peek()
	wantUIAuto := a.cfgUIAutostart.Peek()

	a.onboardingOpen.Set(false)
	if openPair {
		a.tab.Set("peers")
		a.openAddPeerDialog()
	} else {
		a.tab.Set("send")
	}

	if a.backend == nil {
		return
	}
	go func() {
		if err := a.backend.SaveConfig(base); err != nil {
			a.setNotice("err", err.Error())
		}
		if wantAuto != a.backend.AutostartEnabled() {
			if err := a.backend.SetAutostart(wantAuto); err != nil {
				a.post(func() { a.cfgAutostart.Set(!wantAuto) })
				a.setNotice("err", err.Error())
			}
		}
		if wantUIAuto != a.backend.UIAutostartEnabled() {
			if err := a.backend.SetUIAutostart(wantUIAuto); err != nil {
				a.post(func() { a.cfgUIAutostart.Set(!wantUIAuto) })
				a.setNotice("err", err.Error())
			}
		}
	}()
}

func (a *App) skipOnboarding() {
	a.onboardingOpen.Set(false)
	if a.backend == nil {
		return
	}
	base, err := a.backend.LoadConfig()
	if err != nil {
		base = config.DefaultDaemonConfig()
	}
	base.OnboardingCompleted = true
	go func() {
		if err := a.backend.SaveConfig(base); err != nil {
			a.setNotice("err", err.Error())
		}
	}()
}

func (a *App) nextOnboardingStep() {
	step := a.onboardingStep.Peek()
	if step == 1 && a.onboardingSignalEnabled.Peek() && strings.TrimSpace(a.onboardingSignalURL.Peek()) == "" {
		a.setNotice("err", "Enter a server URL or turn off signaling")
		return
	}
	if step < onboardingTotalSteps-1 {
		a.onboardingStep.Set(step + 1)
	}
}

func (a *App) prevOnboardingStep() {
	step := a.onboardingStep.Peek()
	if step > 0 {
		a.onboardingStep.Set(step - 1)
	}
}

func (a *App) viewOnboarding() {
	ui.Show(a.onboardingOpen.Get, func() {
		ui.Box().Style(
			s.Position(s.Absolute),
			s.Top(0),
			s.Left(0),
			s.Right(0),
			s.Bottom(0),
			s.ZIndex(60),
			s.Background(colorBg),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Padding(28),
		).Children(func() {
			ui.Column().Style(
				styleBentoTile,
				s.Width(640),
				s.MaxHeight(620),
				s.Padding(28),
				s.Gap(20),
				ui.Animate(trModal),
			).Children(func() {
				// Header: 4-bar progress indicator + Skip
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
					ui.Row().Style(s.Grow(1), s.Gap(6), s.Align(s.Center)).Children(func() {
						for i := 0; i < onboardingTotalSteps; i++ {
							idx := i
							ui.Box().Style(
								s.Grow(1),
								s.Height(4),
								s.Radius(999),
								s.Background(func() s.Color {
									if a.onboardingStep.Get() >= idx {
										return colorAccent
									}
									return colorLineStrong
								}),
								ui.Animate(trFast),
							)
						}
					})
					ghostTextButton("Skip", styleLabel, a.skipOnboarding)
				})

				// Body
				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
					ui.DynamicOn(a.onboardingStep.Get, func(step int) {
						switch step {
						case 1:
							a.viewOnboardingSignaling()
						case 2:
							a.viewOnboardingDevice()
						case 3:
							a.viewOnboardingReady()
						default:
							a.viewOnboardingWelcome()
						}
					})
				})

				// Footer (steps 0..2)
				ui.Show(func() bool { return a.onboardingStep.Get() < onboardingTotalSteps-1 }, func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.PaddingTop(4)).Children(func() {
						ui.Show(func() bool { return a.onboardingStep.Get() > 0 }, func() {
							iconButton(nil, 0, "Back", a.prevOnboardingStep, styleSecondaryBtn, s.PaddingX(18), s.PaddingY(10))
						})
						ui.Spacer()
						iconButton(nil, 0, "Continue", a.nextOnboardingStep, stylePrimaryBtn, s.PaddingX(24), s.PaddingY(10))
					})
				})
			})
		})
	})
}

func (a *App) viewOnboardingWelcome() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(20)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(14)).Children(func() {
			ui.Image(brandMarkBitmap()).Style(s.Width(44), s.Height(44), s.Radius(10))
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Text("FTO").Style(
					s.Font(fontDisplay),
					s.FontSize(26),
					s.FontWeight(s.Bold),
					s.LetterSpacing(-0.5),
					s.TextColor(colorInk),
				)
				ui.Text("Direct file transfers between your devices.").Style(styleMuted, s.FontSize(14))
			})
		})

		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			onboardingFeatureCard(
				iconSend,
				"Quick transfer",
				"Send with a short code or QR. Works without pairing.",
			)
			onboardingFeatureCard(
				iconPeers,
				"Paired devices",
				"Save your phone or computer once to send in one tap.",
			)
		})
	})
}

func onboardingFeatureCard(ic *ui.SVG, title, desc string) {
	ui.Row().Style(
		styleTileInner,
		s.Width(s.Fill),
		s.Padding(16),
		s.Gap(14),
		s.Align(s.Start),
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
			s.TextColor(colorAccent),
		).Children(func() {
			ui.Icon(ic).Style(s.Width(18), s.Height(18))
		})
		ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
			ui.Text(title).Style(s.Font(fontDisplay), s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(colorInk))
			ui.Text(desc).Style(s.Font(fontDisplay), s.FontSize(14), s.TextColor(colorMuted), s.LineHeight(1.45))
		})
	})
}

func (a *App) viewOnboardingSignaling() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text("Signaling server").Style(
				s.Font(fontDisplay),
				s.FontSize(22),
				s.FontWeight(s.Bold),
				s.LetterSpacing(-0.4),
				s.TextColor(colorInk),
			)
			ui.Text("Optional. Helps devices find each other across different networks.").Style(styleMuted, s.FontSize(14))
		})

		a.toggleCard(a.onboardingSignalEnabled, "Use signaling server")

		formField("Server URL", func() {
			ui.TextInput(a.onboardingSignalURL).
				Placeholder(config.DefaultSignalURL).
				Label("Server URL").
				ReadOnly(func() bool { return !a.onboardingSignalEnabled.Get() }).
				Style(
					s.Width(s.Fill),
					styleInputMono,
					s.Dynamic(func() s.Attr {
						if !a.onboardingSignalEnabled.Get() {
							return s.Opacity(0.4)
						}
						return s.Opacity(1)
					}),
				)
		})

		ui.Column().Style(
			s.Width(s.Fill),
			s.Padding(14),
			s.Radius(10),
			s.Background(colorAccentTint),
			s.BorderWidth(1),
			s.BorderColor(colorWarn),
			s.Gap(4),
		).Children(func() {
			ui.Text("Files never pass through this server").Style(
				s.Font(fontDisplay),
				s.FontSize(14),
				s.FontWeight(s.Bold),
				s.TextColor(colorWarn),
			)
			ui.Text("On: internet transfers work, server sees your IP.").Style(
				s.Font(fontDisplay),
				s.FontSize(13),
				s.TextColor(colorMuted),
			)
			ui.Text("Off: same Wi-Fi only.").Style(
				s.Font(fontDisplay),
				s.FontSize(13),
				s.TextColor(colorMuted),
			)
		})

		ui.Text("Change anytime in Settings.").Style(styleMonoDim, s.FontSize(12))
	})
}

func (a *App) viewOnboardingDevice() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
		ui.Text("This device").Style(
			s.Font(fontDisplay),
			s.FontSize(22),
			s.FontWeight(s.Bold),
			s.LetterSpacing(-0.4),
			s.TextColor(colorInk),
		)

		formField("Device name", func() {
			ui.TextInput(a.cfgDeviceName).Placeholder("fto-device").Label("Device name").Style(styleInput)
		})

		formField("Download folder", func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.TextInput(a.cfgOutputDir).Placeholder("~/Downloads/fto").Label("Download folder").Style(s.Grow(1), styleInputMono)
				iconButton(iconFolder, 15, "", a.pickOutputDir, styleSecondaryBtn, s.Padding(10))
			})
		})

		formField("Incoming transfers", func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				a.policyTile(config.PolicyAsk, "Ask")
				a.policyTile(config.PolicyTrusted, "Trusted")
			})
		})

		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			a.toggleCard(a.cfgDiscoverable, "Discoverable on LAN")
			ui.Column().Style(styleTileInner, s.Width(s.Fill), s.PaddingX(14), s.PaddingY(12), s.Gap(4)).Children(func() {
				ui.Switch(a.cfgAutostart, "Start daemon at login")
				ui.Text("Stay reachable in the background when this window is closed.").Style(
					s.Font(fontDisplay),
					s.FontSize(13),
					s.TextColor(colorDim),
				)
			})
			ui.Column().Style(styleTileInner, s.Width(s.Fill), s.PaddingX(14), s.PaddingY(12), s.Gap(4)).Children(func() {
				ui.Switch(a.cfgUIAutostart, "Launch in tray at login")
				ui.Text("Keep Quick Drop ready in your system tray.").Style(
					s.Font(fontDisplay),
					s.FontSize(13),
					s.TextColor(colorDim),
				)
			})
		})
	})
}

func (a *App) viewOnboardingReady() {
	ui.Column().Style(
		s.Width(s.Fill),
		s.PaddingY(40),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(16),
	).Children(func() {
		ui.Image(brandMarkBitmap()).Style(s.Width(48), s.Height(48), s.Radius(10))

		ui.Column().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text("Ready to transfer.").Style(
				s.Font(fontDisplay),
				s.FontSize(34),
				s.FontWeight(s.Bold),
				s.LetterSpacing(-0.7),
				s.TextColor(colorInk),
			)
			ui.Text("Pair another device now, or start using FTO.").Style(
				s.Font(fontDisplay),
				s.FontSize(14),
				s.TextColor(colorMuted),
			)
		})

		ui.Column().Style(s.Width(320), s.Gap(10), s.PaddingTop(16)).Children(func() {
			actionCardButton(true, iconPlus, "Pair a device", func() { a.finishOnboarding(true) }, s.Width(s.Fill), s.PaddingY(13), s.Justify(s.Center))
			actionCardButton(false, iconSend, "Done", func() { a.finishOnboarding(false) }, s.Width(s.Fill), s.PaddingY(12), s.Justify(s.Center))
		})
	})
}
