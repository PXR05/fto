# FTO Desktop

Native desktop GUI (`fto-ui`) for [FTO](../README.md), written in Go with [MyGo](https://github.com/egoist/mygo). It connects to the same background daemon, peer list, and QUIC transfer core as the CLI, so anything you pair or transfer stays in sync between both.

## Install

Download a platform installer from [Releases](https://github.com/PXR05/fto/releases) to get both `fto` and `fto-ui`, or grab the standalone `fto-ui-<os>-<arch>` binary on its own. Once installed, open FTO from your app menu or launch it from a terminal with `fto ui`.

## Build from Source

Make sure your Go toolchain matches the version in the root [`go.mod`](../go.mod).

Using MyGo produces the full platform bundle under `desktop/build/`:

```bash
MYGO_VER="$(go list -m -f '{{.Version}}' github.com/egoist/mygo)"
go install "github.com/egoist/mygo/cmd/mygo@${MYGO_VER}"

cd desktop
mygo build
```

If you only want a plain Go binary without packaging, build the `desktop` package directly:

```bash
# Windows
go build -ldflags="-H windowsgui -s -w" -o fto-ui.exe ./desktop

# macOS / Linux
go build -ldflags="-s -w" -o fto-ui ./desktop
```

## Test

```bash
go test ./desktop/...
```
