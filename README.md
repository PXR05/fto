<p>
  <img src="./docs/favicon.svg" width="48" height="48" alt="fto logo" />
</p>

# fto

Direct peer-to-peer file transfer in Go. Sends files over QUIC and TLS 1.3 with ephemeral Ed25519 fingerprint pinning, LAN UDP broadcast discovery, NAT-PMP/UPnP port mapping, and ICE/STUN hole punching. No relay server is required.

[Site](https://fto.pxr0.dev)

## Install

Download a binary for Windows, macOS, Linux, or Linux AppImage (`amd64` / `arm64`) from [Releases](https://github.com/PXR05/ft_0/releases), or build from source:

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
fto receive abcd-2345            # Receive via LAN code
fto receive --yes fto:...        # Receive via offer ticket
fto signal --addr :3000          # Optional signaling-only server
```

Common flags: `--stun`, `--turn`, `--signal`, `--chunk-size`, `--output`, `--compress`, `--no-upnp`, `--no-lan`, `--force-ice`.

## License

[MIT](LICENSE)
