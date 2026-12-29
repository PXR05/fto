# FTO End-to-End (E2E) Test Suite

Modular, stdlib-only Python 3 E2E test suite covering Go core, CLI daemons, Windows Desktop, Android (ADB), and live Desktop to Android transfers.

## Prerequisites

- Python 3.10+
- Go toolchain
- For Android / cross-device suites: `adb` with a single connected device (or pass `--serial`), and `dev.pxr0.fto.debug` installed
- For `--build`: `gomobile` and Android SDK/NDK + Gradle wrapper
- For `--remote`: passwordless SSH access to a Linux host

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
python e2e/run.py --suite cli --remote user@203.0.113.88

# Specify ADB device serial or keep temp dirs for debugging
python e2e/run.py --suite cross --serial 203.0.113.88:37213 --keep-temp
```

## Isolation & Cleanup

- Every CLI/Desktop/cross-device daemon runs with an isolated temp `FTO_CONFIG_DIR`, `APPDATA`, `XDG_CONFIG_HOME`, and output directory.
- All spawned daemon/UI processes, temp directories, and test media pushed to `/sdcard/Pictures/FTO` or `/sdcard/Download/FTO` are cleaned up in `finally` blocks.

## Suites

| Suite     | File                       | Coverage                                                                                                                 |
| --------- | -------------------------- | ------------------------------------------------------------------------------------------------------------------------ |
| `go`      | `e2e/test_go_suite.py`     | Go unit tests and Track 2 / BLE / P2P / IPC checks                                                                       |
| `worker`  | `e2e/test_worker.py`       | Worker typecheck and local API, auth, and SSRF tests                                                                     |
| `cli`     | `e2e/test_cli.py`          | LAN discovery, trust/tiers, inbox, file/text/URL/stdin/bundle/folder transfers, one-off tickets, and optional `--remote` |
| `desktop` | `e2e/test_desktop.py`      | `fto-ui.exe` build, toast notification, launch smoke test, and `--send` IPC forwarding                                   |
| `android` | `e2e/test_android.py`      | Cold start, manifest/permissions, shortcuts, share intents, settings UI, Doze wake-up, and logcat audit                  |
| `cross`   | `e2e/test_cross_device.py` | Live Desktop and Android discovery, trust, Direct Share reverse send, text/URL/PNG/bundle transfers, and logcat audit    |
