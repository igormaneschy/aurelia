#!/usr/bin/env bash
# Build (release) and install ~/Applications/Aurelia.app from desktop-rune.
# Ad-hoc signed local install for personal use (not notarized). The previous
# bundle, if any, is kept beside the new one as .Aurelia.app.bak-<timestamp>.
set -euo pipefail

cd "$(dirname "$0")/.."

cargo build --release

APP_NAME="Aurelia"
BUNDLE_ID="com.aurelia.desktop"
EXE="aurelia-desktop-rune"
DEST="$HOME/Applications/$APP_NAME.app"
STAGE="$(mktemp -d)/$APP_NAME.app"

mkdir -p "$STAGE/Contents/MacOS" "$STAGE/Contents/Resources"
cp "target/release/$EXE" "$STAGE/Contents/MacOS/$EXE"
cp assets/icon.icns "$STAGE/Contents/Resources/icon.icns"

# Native notification helper (click focuses the matching chat). Optional: when
# swiftc is unavailable the client falls back to osascript notifications.
if command -v swiftc >/dev/null 2>&1; then
    if swiftc scripts/notify.swift -o "$STAGE/Contents/MacOS/aurelia-rune-notify" \
        -framework AppKit -framework Foundation >/dev/null 2>&1; then
        codesign --force --sign - "$STAGE/Contents/MacOS/aurelia-rune-notify" >/dev/null 2>&1 || true
    else
        echo "aviso: helper de notificações não compilou; usando fallback osascript" >&2
    fi
else
    echo "aviso: swiftc ausente; notificações usarão fallback sem clique" >&2
fi
cat > "$STAGE/Contents/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleName</key><string>Aurelia</string>
    <key>CFBundleDisplayName</key><string>Aurelia</string>
    <key>CFBundleIdentifier</key><string>com.aurelia.desktop</string>
    <key>CFBundleExecutable</key><string>aurelia-desktop-rune</string>
    <key>CFBundleIconFile</key><string>icon</string>
    <key>CFBundlePackageType</key><string>APPL</string>
    <key>CFBundleShortVersionString</key><string>0.0.1</string>
    <key>LSMinimumSystemVersion</key><string>13.0</string>
    <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PLIST
codesign --force --sign - "$STAGE"

# Ask a running instance to quit so the bundle can be swapped.
if pgrep -f "$DEST/Contents/MacOS/$EXE" >/dev/null; then
    osascript -e 'quit app "Aurelia"' >/dev/null 2>&1 || true
    for _ in $(seq 1 20); do
        pgrep -f "$DEST/Contents/MacOS/$EXE" >/dev/null || break
        sleep 0.5
    done
    pkill -f "$DEST/Contents/MacOS/$EXE" >/dev/null 2>&1 || true
fi

BACKUP=""
if [ -d "$DEST" ]; then
    BACKUP="$HOME/Applications/.Aurelia.app.bak-$(date +%Y%m%d%H%M%S)"
    mv "$DEST" "$BACKUP"
fi
if ! mv "$STAGE" "$DEST"; then
    echo "falha ao instalar; restaurando o bundle anterior" >&2
    [ -n "$BACKUP" ] && mv "$BACKUP" "$DEST"
    exit 1
fi
rmdir "$(dirname "$STAGE")" 2>/dev/null || true

open "$DEST"
echo "Aurelia.app instalado em $DEST"
[ -n "$BACKUP" ] && echo "bundle anterior mantido em $BACKUP"