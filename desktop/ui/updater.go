package desktopui

import (
	"context"
	"errors"
	"fmt"
	"time"

	"fto/internal/cli"
	"fto/internal/config"
	"fto/internal/daemon"
	"fto/internal/service"
	"fto/internal/updater"
)

func (a *App) SetRelaunchFunc(fn func()) {
	a.mu.Lock()
	a.onRelaunch = fn
	a.mu.Unlock()
}

func (a *App) currentVersion() string {
	if v := cli.VersionString(); v != "" {
		return v
	}
	return "dev"
}

func (a *App) checkForUpdates(silent bool) {
	if a.updateState.Peek() == "checking" || a.updateState.Peek() == "downloading" {
		return
	}
	ver := cli.Version
	if ver == "" {
		if !silent {
			a.post(func() {
				a.updateState.Set("uptodate")
				a.updateMessage.Set("Dev build")
			})
		}
		return
	}

	if !silent {
		a.post(func() {
			a.updateState.Set("checking")
			a.updateMessage.Set("Checking...")
		})
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()

		info, err := updater.Check(ctx, ver)
		if err != nil {
			if !silent {
				a.post(func() {
					a.updateState.Set("error")
					a.updateMessage.Set("Check failed")
				})
				a.setNotice("err", "Update check failed: "+err.Error())
			}
			return
		}
		if !info.HasUpdate {
			a.post(func() {
				a.updateState.Set("uptodate")
				a.updateLatest.Set("")
				a.updateMessage.Set("Up to date")
			})
			return
		}

		layout := updater.DetectCurrentLayout()
		a.post(func() {
			a.updateLatest.Set(info.Latest)
			if !layout.Writable {
				a.updateState.Set("managed")
				a.updateMessage.Set(info.Latest + " available (managed install)")
			} else {
				a.updateState.Set("available")
				a.updateMessage.Set(info.Latest + " available")
			}
		})
		if silent {
			a.setNotice("ok", "Update available: "+info.Latest)
		}
	}()
}

func (a *App) applyDesktopUpdate() {
	if a.updateState.Peek() == "downloading" {
		return
	}
	ver := cli.Version
	if ver == "" {
		return
	}

	a.post(func() {
		a.updateState.Set("downloading")
		a.updateProgress.Set(0)
		a.updateMessage.Set("Downloading update...")
	})

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()

		layout := updater.DetectCurrentLayout()
		configDir, _ := config.ConfigDir()
		daemonWasRunning := false

		res, err := updater.ApplyUnified(ctx, ver, updater.ApplyOptions{
			Layout: &layout,
			OnProgress: func(comp updater.Component, done, total int64) {
				pct := 0.0
				if total > 0 {
					pct = float64(done) / float64(total)
				}
				label := fmt.Sprintf("Downloading %s (%d%%)", comp, int(pct*100))
				a.post(func() {
					a.updateProgress.Set(pct)
					a.updateMessage.Set(label)
				})
			},
			BeforeSwap: func(ctx context.Context) error {
				a.post(func() {
					a.updateMessage.Set("Installing update...")
				})
				if a.backend != nil && a.backend.Mode() == "local" {
					_ = a.backend.Close()
					return nil
				}
				if configDir == "" {
					return nil
				}
				client := daemon.NewClient(configDir)
				stCtx, stCancel := context.WithTimeout(ctx, 1500*time.Millisecond)
				st, err := client.Status(stCtx)
				stCancel()
				if err != nil || st == nil || !st.Running {
					return nil
				}
				daemonWasRunning = true
				stopCtx, stopCancel := context.WithTimeout(ctx, 4*time.Second)
				_ = client.Stop(stopCtx)
				stopCancel()
				deadline := time.Now().Add(3 * time.Second)
				for time.Now().Before(deadline) {
					c, cc := context.WithTimeout(context.Background(), 300*time.Millisecond)
					s, serr := client.Status(c)
					cc()
					if serr != nil || s == nil || !s.Running {
						time.Sleep(250 * time.Millisecond)
						break
					}
					time.Sleep(150 * time.Millisecond)
				}
				return nil
			},
			AfterSwap: func(_ context.Context, _ []updater.Target) error {
				if !daemonWasRunning {
					return nil
				}
				exe := layout.CLIPath
				if exe == "" {
					return nil
				}
				_, err := service.SpawnBackground(exe)
				return err
			},
		})
		if err != nil {
			a.post(func() {
				if errors.Is(err, updater.ErrManagedInstall) {
					a.updateState.Set("managed")
					a.updateMessage.Set("Managed install — update via package manager")
				} else {
					a.updateState.Set("error")
					a.updateMessage.Set("Update failed")
				}
			})
			a.setNotice("err", err.Error())
			return
		}
		if !res.Info.HasUpdate {
			a.post(func() {
				a.updateState.Set("uptodate")
				a.updateMessage.Set("Up to date")
			})
			return
		}

		a.post(func() {
			a.updateState.Set("ready")
			a.updateMessage.Set("Restarting...")
		})
		a.mu.Lock()
		relaunch := a.onRelaunch
		a.mu.Unlock()
		if relaunch != nil {
			relaunch()
		}
	}()
}
