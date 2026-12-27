<p>
  <img src="./docs/favicon.svg" width="48" height="48" alt="fto logo" />
</p>

# fto

Direct peer-to-peer file transfer in Go. Sends files over QUIC and TLS 1.3 with ephemeral Ed25519 fingerprint pinning, background daemon & LAN/WAN peer auto-discovery, NAT-PMP/UPnP port mapping, ICE/STUN hole punching, and default 1-step signaling (`https://signal.fto.pxr0.dev`). No file relay server is required.

[Site](https://fto.pxr0.dev)

## Screenshots

| Main Menu | Send |
| :---: | :---: |
| ![fto main menu](./media/main.png) | ![fto send screen](./media/send.png) |

| Receive | Peers & Inbox |
| :---: | :---: |
| ![fto receive screen](./media/receive.png) | ![fto peers and inbox screen](./media/peers.png) |

## Install

Download an installer or standalone binary from [Releases](https://github.com/PXR05/fto/releases) (`amd64` / `arm64`):

- **Windows:** `fto-windows-<arch>-setup.exe` (adds `fto` to `PATH`)
- **macOS:** `fto-darwin-<arch>.pkg` (installs to `/usr/local/bin` and adds `/etc/paths.d/fto`)
- **Linux:** `fto-linux-<arch>.deb`, `fto-linux-<arch>.rpm` (installs to `/usr/bin/fto`), or `fto-linux-<arch>.AppImage`
- **Standalone binaries:** `fto-<os>-<arch>` (`.exe` on Windows)

Or build from source:

```bash
go build -o fto .
```

## Update

Update the binary in place from the latest GitHub release:

```bash
fto update
fto update --check
```

In the TUI menu, press `u` when an update is available.

## Usage

```bash
fto                              # Launch TUI (Send / Receive)
fto send report.pdf              # Send a file
fto send --compress ./folder     # Send a gzipped folder bundle
fto receive ABCD-2345            # Receive via code (internet or LAN)
fto receive --yes fto:...        # Receive via offer ticket
fto signal --addr :3000          # Optional signaling-only server
```

Common flags: `--stun`, `--turn`, `--signal`, `--no-signal`, `--chunk-size`, `--output`, `--compress`, `--no-upnp`, `--no-lan`, `--force-ice`.

## Signaling

By default, `fto` uses `https://signal.fto.pxr0.dev` (signaling only — no file bytes pass through it) to enable 1-step codes over the internet.

- Override with `--signal <url>` or `FTO_SIGNAL_URL=<url>`
- Disable with `--no-signal` or `FTO_SIGNAL_URL=off` (LAN and manual tickets only)
- If the signaling server is unreachable, `fto` automatically falls back to LAN discovery and manual `fto:...` / `fta:...` tickets.
- Self-host with `fto signal --addr :3000` or deploy the Cloudflare Worker in [`worker/`](./worker).

## Background Daemon & Auto-Discovery

Run `fto` in the background to automatically discover other `fto` instances on your LAN or saved peer list:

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
