<p>
  <img src="./docs/favicon.svg" width="48" height="48" alt="fto logo" />
</p>

# fto

Direct peer-to-peer file transfer in Go. Sends files over QUIC and TLS 1.3 with ephemeral Ed25519 fingerprint pinning, background daemon & LAN/WAN peer auto-discovery, NAT-PMP/UPnP port mapping, ICE/STUN hole punching, and default 1-step signaling (`https://signal.fto.pxr0.dev`). No file relay server is required.

[Site](https://fto.pxr0.dev)

## Screenshots

|             Main Menu              |                 Send                 |
| :--------------------------------: | :----------------------------------: |
| ![fto main menu](./media/main.png) | ![fto send screen](./media/send.png) |

|                  Receive                   |                  Peers & Inbox                   |
| :----------------------------------------: | :----------------------------------------------: |
| ![fto receive screen](./media/receive.png) | ![fto peers and inbox screen](./media/peers.png) |

## Install

Download an installer or standalone binary from [Releases](https://github.com/PXR05/fto/releases) (`amd64` / `arm64`). All platform installers bundle both **`fto`** (CLI/TUI) and **`fto-ui`** (native desktop GUI):

- **Windows:** `fto-windows-<arch>-setup.exe` (installs `fto.exe` + `fto-ui.exe`, adds to `PATH`, creates Start Menu shortcut)
- **macOS:** `fto-darwin-<arch>.pkg` (installs `fto` + `fto-ui` to `/usr/local/bin`, `FTO.app` to `/Applications`, and `/etc/paths.d/fto`)
- **Linux:** `fto-linux-<arch>.deb`, `fto-linux-<arch>.rpm` (installs `/usr/bin/fto`, `/usr/bin/fto-ui`, and desktop entry), or `fto-linux-<arch>.AppImage`
- **Standalone binaries (separate):** `fto-<os>-<arch>` (CLI/TUI) and `fto-ui-<os>-<arch>` (Desktop GUI) (`.exe` on Windows)

Or build from source:

```bash
# CLI / TUI
go build -o fto .

# Desktop GUI
cd desktop && mygo build

# Or plain Go build (Windows example)
go build -ldflags="-H windowsgui -s -w" -o fto-ui.exe ./desktop
```

## Update

Update the CLI binary in place from the latest GitHub release:

```bash
fto update
fto update --check
```

In the TUI menu, press `u` when an update is available.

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

Common flags: `--stun`, `--turn`, `--signal`, `--no-signal`, `--chunk-size`, `--output`, `--compress`, `--no-upnp`, `--no-lan`, `--force-ice`.

## Signaling

By default, `fto` uses `https://signal.fto.pxr0.dev` (signaling only — no file bytes pass through it) to enable 1-step codes over the internet. It runs on Cloudflare Workers SQLite Durable Objects with Hibernatable WebSockets for instant answer and connect pushes (with automatic HTTP fallback).

- Override with `--signal <url>` or `FTO_SIGNAL_URL=<url>`
- Disable with `--no-signal` or `FTO_SIGNAL_URL=off` (LAN and manual tickets only)
- One-off `fto send` waits ~2s before opening `/sessions/{code}/ws`, so LAN/UPnP transfers make zero signaling wait requests.
- If the signaling server is unreachable, `fto` automatically falls back to LAN discovery and manual `fto:...` / `fta:...` tickets.
- Self-host with `fto signal --addr :3000` or deploy the Cloudflare Worker in [`worker/`](./worker).

## Background Daemon & Auto-Discovery

Run `fto` in the background to automatically discover other `fto` instances through a pluggable discovery layer (`LAN`, `Direct`, `Signal`):

- Makes **0** signaling requests when `peers.json` is empty.
- Holds 1 Hibernatable WebSocket (`/v1/ws/{peer_id}`) when at least one peer is saved — no periodic presence heartbeats or inbox polling.
- Queries WAN presence strictly on demand when running `fto peers`, opening the TUI Peers screen, or running `fto send --to <peer>` (only for saved peers not already seen on LAN).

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
