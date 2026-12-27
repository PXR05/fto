#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -ne 4 ]; then
  echo "usage: $0 <version> <arch> <binary-path> <output-pkg>" >&2
  exit 1
fi

VERSION="$1"
ARCH="$2"
BINARY_PATH="$3"
OUTPUT_PKG="$4"

if [ ! -f "$BINARY_PATH" ]; then
  echo "binary not found: $BINARY_PATH" >&2
  exit 1
fi

WORK_DIR="$(mktemp -d)"
trap 'rm -rf "$WORK_DIR"' EXIT

ROOT_DIR="$WORK_DIR/root"
COMP_PKG="$WORK_DIR/fto-${ARCH}-component.pkg"

mkdir -p "$ROOT_DIR/usr/local/bin" "$ROOT_DIR/etc/paths.d"
cp "$BINARY_PATH" "$ROOT_DIR/usr/local/bin/fto"
chmod 755 "$ROOT_DIR/usr/local/bin/fto"

printf '/usr/local/bin\n' > "$ROOT_DIR/etc/paths.d/fto"
chmod 644 "$ROOT_DIR/etc/paths.d/fto"

mkdir -p "$(dirname "$OUTPUT_PKG")"

pkgbuild \
  --root "$ROOT_DIR" \
  --identifier "dev.pxr0.fto" \
  --version "$VERSION" \
  --install-location "/" \
  "$COMP_PKG"

productbuild \
  --package "$COMP_PKG" \
  "$OUTPUT_PKG"
