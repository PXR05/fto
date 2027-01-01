#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -ne 5 ]; then
  echo "usage: $0 <version> <arch> <cli-binary-path> <ui-app-path> <output-pkg>" >&2
  exit 1
fi

VERSION="$1"
ARCH="$2"
CLI_BINARY="$3"
UI_APP="$4"
OUTPUT_PKG="$5"

if [ ! -f "$CLI_BINARY" ]; then
  echo "CLI binary not found: $CLI_BINARY" >&2
  exit 1
fi
if [ ! -d "$UI_APP" ]; then
  echo "UI app bundle not found: $UI_APP" >&2
  exit 1
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
WORKFLOW_SRC="$SCRIPT_DIR/Send with FTO.workflow"

WORK_DIR="$(mktemp -d)"
trap 'rm -rf "$WORK_DIR"' EXIT

ROOT_DIR="$WORK_DIR/root"
SCRIPTS_DIR="$WORK_DIR/scripts"
COMP_PKG="$WORK_DIR/fto-${ARCH}-component.pkg"

mkdir -p "$ROOT_DIR/usr/local/bin" "$ROOT_DIR/etc/paths.d" "$ROOT_DIR/Applications" "$ROOT_DIR/Library/Services" "$SCRIPTS_DIR"
cp "$CLI_BINARY" "$ROOT_DIR/usr/local/bin/fto"
chmod 755 "$ROOT_DIR/usr/local/bin/fto"

cp -R "$UI_APP" "$ROOT_DIR/Applications/FTO.app"
ln -s "/Applications/FTO.app/Contents/MacOS/FTO" "$ROOT_DIR/usr/local/bin/fto-ui"

APP_PLIST="$ROOT_DIR/Applications/FTO.app/Contents/Info.plist"
if [ -f "$APP_PLIST" ] && [ -x /usr/libexec/PlistBuddy ]; then
  if ! /usr/libexec/PlistBuddy -c "Print :CFBundleDocumentTypes" "$APP_PLIST" >/dev/null 2>&1; then
    /usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes array" "$APP_PLIST"
    /usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0 dict" "$APP_PLIST"
    /usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0:CFBundleTypeName string 'FTO Transfer Item'" "$APP_PLIST"
    /usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0:CFBundleTypeRole string 'Viewer'" "$APP_PLIST"
    /usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0:LSHandlerRank string 'Alternate'" "$APP_PLIST"
    /usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0:LSItemContentTypes array" "$APP_PLIST"
    /usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0:LSItemContentTypes:0 string 'public.item'" "$APP_PLIST"
  fi
fi

if [ -d "$WORKFLOW_SRC" ]; then
  cp -R "$WORKFLOW_SRC" "$ROOT_DIR/Library/Services/Send with FTO.workflow"
fi

cat > "$SCRIPTS_DIR/postinstall" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [ -d "/Library/Services/Send with FTO.workflow" ]; then
  chmod -R a+rX "/Library/Services/Send with FTO.workflow"
fi
/System/Library/CoreServices/pbs -flush >/dev/null 2>&1 || true
EOF
chmod 755 "$SCRIPTS_DIR/postinstall"

printf '/usr/local/bin\n' > "$ROOT_DIR/etc/paths.d/fto"
chmod 644 "$ROOT_DIR/etc/paths.d/fto"

mkdir -p "$(dirname "$OUTPUT_PKG")"

pkgbuild \
  --root "$ROOT_DIR" \
  --scripts "$SCRIPTS_DIR" \
  --identifier "dev.pxr0.fto" \
  --version "$VERSION" \
  --install-location "/" \
  "$COMP_PKG"

productbuild \
  --package "$COMP_PKG" \
  "$OUTPUT_PKG"
