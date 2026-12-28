<p>
  <img src="./docs/favicon.svg" width="48" height="48" alt="FTO logo" />
</p>

# FTO

Direct peer-to-peer file transfer written in Go. FTO sends files over QUIC and TLS 1.3 with ephemeral Ed25519 fingerprint pinning, so your transfers go straight between devices without a relay server. It handles LAN and WAN peer discovery through a background daemon, tries NAT-PMP/UPnP port mapping first, and falls back to ICE/STUN hole punching with 1-step signaling through `https://signal.fto.pxr0.dev`.

[Site](https://fto.pxr0.dev) · [Desktop README](./desktop/README.md) · [Android README](./android/README.md)

## Clients

FTO runs from the same Go core across three clients. The `fto` binary gives you a terminal UI, scriptable CLI commands, and a background daemon. For a windowed interface on Windows, macOS, and Linux, use `fto-ui` ([Desktop README](./desktop/README.md)). On mobile, the Android app packages the Go core with Jetpack Compose ([Android README](./android/README.md)).

## Install

Grab an installer, APK, or standalone binary from [Releases](https://github.com/PXR05/fto/releases) (`amd64` and `arm64`). Desktop installers bundle both `fto` and `fto-ui`, while standalone binaries keep them separate.

- Windows `fto-windows-<arch>-setup.exe` installs `fto.exe` and `fto-ui.exe`, adds them to `PATH`, and creates a Start Menu shortcut.
- macOS `fto-darwin-<arch>.pkg` installs `fto` and `fto-ui` to `/usr/local/bin`, `FTO.app` to `/Applications`, and `/etc/paths.d/fto`.
- Linux `fto-linux-<arch>.deb` and `fto-linux-<arch>.rpm` install `/usr/bin/fto`, `/usr/bin/fto-ui`, and a desktop entry. A portable `fto-linux-<arch>.AppImage` is also included.
- Android `fto-android-universal.apk` runs on Android 8.0 (API 26) and newer, bundling `arm64-v8a`, `armeabi-v7a`, and `x86_64`.
- Standalone binaries are published as `fto-<os>-<arch>` for the CLI/TUI and `fto-ui-<os>-<arch>` for the desktop GUI (`.exe` on Windows).

To build the CLI/TUI from source, run:

```bash
go build -o fto .
```

Desktop and Android build steps live in [`desktop/README.md`](./desktop/README.md) and [`android/README.md`](./android/README.md).

## Update

You can update the CLI binary in place from the latest GitHub release with `fto update`, or check first with `fto update --check`. Inside the TUI menu, press `u` when a new version shows up. On Android, open Settings and tap Check update to download and install the latest APK directly.

## Usage

```bash
fto                              # Launch interactive TUI (Send / Receive / Peers)
fto ui                           # Launch native desktop GUI (fto-ui)
fto send report.pdf              # Send a file
fto send --compress ./folder     # Send a gzipped folder bundle
fto receive ABCD-2345            # Receive via code (internet or LAN)
fto receive --yes fto:...        # Receive via offer ticket
fto signal --addr :3000          # Optional signaling-only server
```

Common flags include `--stun`, `--turn`, `--signal`, `--no-signal`, `--chunk-size`, `--output`, `--compress`, `--no-upnp`, `--no-lan`, and `--force-ice`.

## Signaling

By default, FTO talks to `https://signal.fto.pxr0.dev` so short codes work over the internet in one step. That service runs on Cloudflare Workers SQLite Durable Objects with Hibernatable WebSockets for quick answer and connect pushes.

You can point it elsewhere with `--signal <url>` or `FTO_SIGNAL_URL=<url>`, or turn it off with `--no-signal` or `FTO_SIGNAL_URL=off`. A one-off `fto send` waits about 2 seconds before opening `/sessions/{code}/ws`, so transfers over LAN or UPnP never hit the signaling server. When signaling is unreachable, FTO falls back to LAN discovery and manual `fto:...` / `fta:...` tickets. If you want to self-host it, run `fto signal --addr :3000` or deploy the Worker in [`worker/`](./worker).

## Background Daemon & Auto-Discovery

Running the background daemon lets FTO find other instances over LAN, direct addresses, or signaling. When `peers.json` is empty it makes zero signaling requests. Once you save at least one peer, it holds a single Hibernatable WebSocket (`/v1/ws/{peer_id}`) and only checks WAN presence when you run `fto peers`, open the Peers screen, or send with `fto send --to <peer>`.

```bash
fto daemon start                 # Start background daemon (or: fto daemon install for login autostart)
fto daemon status                # Check daemon status and online peers
fto peers                        # List nearby (LAN) and saved peers
fto pair                         # Print this device's pairing ticket (ftp:...)
fto peer add <ftp-ticket>        # Save and trust a remote/LAN peer
fto peer trust <name|id>         # Trust a nearby LAN peer
fto send --to <peer> report.pdf  # Send directly to a saved peer
fto inbox                        # Inspect/accept/reject pending incoming transfers
```

## License

[MIT](LICENSE)
