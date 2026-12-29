# FTO End-to-End (E2E) Test Suite

Modular, stdlib-only Python 3 E2E test suite covering Go core, CLI daemons, Windows Desktop, Android (ADB), and live Desktop ↔ Android transfers.

## Prerequisites
- Python 3.10+ (stdlib only — no `pip install` needed)
- Go toolchain (`go`)
- For Android / cross-device suites: `adb` with a single connected device (or pass `--serial`), and `dev.pxr0.fto.debug` installed
- For `--build`: `gomobile` and Android SDK/NDK + Gradle wrapper (`android/gradlew.bat`)
- For `--remote`: passwordless SSH access to a Linux host (e.g., `li3@100.126.208.54`)

## Usage

```powershell
# Run every suite
python e2e/run.py --suite all

# Run a single suite
python e2e/run.py --suite go
python e2e/run.py --suite cli
python e2e/run.py --suite desktop
python e2e/run.py --suite android
python e2e/run.py --suite cross

# Rebuild AAR + APK and install before Android suite
python e2e/run.py --suite android --build

# Include cross-host Linux CLI test
python e2e/run.py --suite cli --remote li3@100.126.208.54

# Specify ADB device serial or keep temp dirs for debugging
python e2e/run.py --suite cross --serial 100.93.143.22:37213 --keep-temp
```

## Isolation & Cleanup
- Every CLI/Desktop/cross-device daemon runs with an isolated temp `FTO_CONFIG_DIR`, `APPDATA`, `XDG_CONFIG_HOME`, and output directory — never touching `%APPDATA%\fto` or `%APPDATA%\fto-dev`.
- All spawned daemon/UI processes, temp directories, and test media pushed to `/sdcard/Pictures/FTO` or `/sdcard/Download/FTO` are cleaned up in `finally` blocks.

## Suites
| Suite | File | Coverage |
|---|---|---|
| `go` | `e2e/test_go_suite.py` | `go test -count=1 -timeout 60s -json ./...` + explicit verification of Track 2 and single-instance coalescing tests |
| `worker` | `e2e/test_worker.py` | `npm run typecheck` + local Cloudflare Worker integration tests (`worker/test/worker.test.mjs`) for `/health`, `/v1/presence`, `/v1/trust/*`, and `/sessions/*` |
| `cli` | `e2e/test_cli.py` | `fto.exe` build, help flags, LAN discovery, direct trust/decline/accept/mutual, manual `ask` inbox reject/accept, trust tiers, positional file, inline text/URL (0 disk files), stdin pipe, multi-file dated bundle, compressed nested folder, reverse send, standalone one-off offer ticket transfer, `peer rm` revoke, optional `--remote` |
| `desktop` | `e2e/test_desktop.py` | `fto-ui.exe` build, HKCU AUMID `dev.pxr0.fto` toast check, isolated launch smoke test, `--send` single-instance IPC forwarding, zero panics |
| `android` | `e2e/test_android.py` | Cold start + `TotalTime`, manifest share target check (only `ShareActivity`), `ShortcutService`, `ACTION_SEND` + Direct Share intents, Settings signal indicator, logcat crash/error audit |
| `cross` | `e2e/test_cross_device.py` | Live Desktop ↔ Android LAN discovery, `fto_trust` notification + in-app Accept to mutual, `self` tier, reverse Android → Desktop Direct Share, inline text (`Copy`), inline URL (`Open Link`/`Copy`), PNG to `Pictures/FTO` (`Open`/`Share`), multi-file bundle to `Download/FTO`, logcat audit |
