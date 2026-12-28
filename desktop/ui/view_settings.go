package desktopui

import (
	"strings"

	"fto/internal/config"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) viewSettings() {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Gap(12),
	).Children(func() {
		ui.Column().Style(styleBentoTile, s.Grow(1), s.Height(s.Fill), s.Gap(16), ui.Animate(trMorphPrimary)).Children(func() {
			ui.Text("General").Style(styleTileTitle)

			ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Gap(14)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text("Device name").Style(styleLabel)
					ui.TextInput(a.cfgDeviceName).Placeholder("fto-device").Label("Device name").Style(s.Width(s.Fill))
				})

				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text("Download folder").Style(styleLabel)
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.TextInput(a.cfgOutputDir).Placeholder("~/Downloads/fto").Label("Output folder").Style(s.Grow(1), s.Font(fontMono), s.FontSize(12))
						ui.ButtonBase().OnClick(func() {
							a.pickOutputDir()
						}).Style(styleSecondaryBtn).Children(func() {
							ui.Icon(iconFolder).Style(s.Width(14), s.Height(14))
						})
					})
				})

				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text("Accept policy").Style(styleLabel)
					ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						a.policyTile(config.PolicyAsk, "Ask")
						a.policyTile(config.PolicyTrusted, "Trusted")
						a.policyTile(config.PolicyManual, "Manual")
					})
				})

				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text("Signaling URL").Style(styleLabel)
					ui.TextInput(a.cfgSignalURL).Placeholder("https://...").Label("Signaling URL").Style(s.Width(s.Fill), s.Font(fontMono), s.FontSize(12))
				})
			})

			ui.ButtonBase().OnClick(func() {
				a.saveSettings()
			}).Style(styleActionCardPrimary, s.Width(s.Fill), s.PaddingY(12), s.Justify(s.Center)).Children(func() {
				ui.Icon(iconCheck).Style(s.Width(16), s.Height(16))
				ui.Text("Save").Style(s.Font(fontDisplay), s.FontSize(14), s.FontWeight(s.Bold))
			})
		})

		ui.Column().Style(s.Width(sideColWidth), s.Height(s.Fill), s.Gap(12), s.NoShrink(true)).Children(func() {
			ui.Column().Style(styleBentoTile, s.Width(s.Fill), s.Grow(1), s.Gap(12), ui.Animate(trMorphSecondary)).Children(func() {
				ui.Text("Network").Style(styleTileTitle)

				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					a.toggleCard(a.cfgDiscoverable, "Discoverable on LAN")
					a.toggleCard(a.cfgEnableLAN, "LAN discovery")
					a.toggleCard(a.cfgEnableNATMap, "UPnP / NAT-PMP")
					a.toggleCard(a.cfgEnableBirthdayPunch, "Symmetric NAT punch")
				})
			})

			ui.Column().Style(styleBentoTile, s.Width(s.Fill), s.Padding(16), s.Gap(8), ui.Animate(trMorphTertiary)).Children(func() {
				ui.Text("Runtime").Style(styleTileTitle)
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
					ui.Text("Mode").Style(styleLabel)
					ui.Spacer()
					ui.Text(a.backendMode.Get).Style(styleMonoDim)
				})
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
					ui.Text("Short ID").Style(styleLabel)
					ui.Spacer()
					ui.Text(func() string {
						if id := a.status.Get().ShortID; id != "" {
							return id
						}
						return "--"
					}).Style(styleMonoDim)
				})
			})
		})
	})
}

func (a *App) policyTile(val, label string) {
	ui.ButtonBase().OnClick(func() {
		a.cfgPolicy.Set(val)
	}).Style(
		s.Grow(1),
		s.PaddingY(10),
		s.Radius(8),
		s.BorderWidth(1),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Cursor(s.CursorPointer),
		s.Background(func() s.Color {
			if a.cfgPolicy.Get() == val {
				return colorSurface2
			}
			return colorSurface2
		}),
		s.BorderColor(func() s.Color {
			if a.cfgPolicy.Get() == val {
				return colorLineStrong
			}
			return colorLine
		}),
		s.TextColor(func() s.Color {
			if a.cfgPolicy.Get() == val {
				return colorInk
			}
			return colorMuted
		}),
		s.Pressed(s.Scale(0.98)),
		ui.Animate(trFast),
	).Children(func() {
		ui.Text(label).Style(s.Font(fontDisplay), s.FontSize(13), s.FontWeight(s.Semibold))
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

func (a *App) saveSettings() {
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
	base.EnableNATMap = a.cfgEnableNATMap.Peek()
	base.EnableBirthdayPunch = a.cfgEnableBirthdayPunch.Peek()

	go func() {
		if err := a.backend.SaveConfig(base); err != nil {
			a.setNotice("err", err.Error())
			return
		}
		a.setNotice("ok", "Saved")
	}()
}
