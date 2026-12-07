#!/bin/bash
# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0

# Build a drag-to-Applications DMG from dist/ykVera.app.
# Run python3 scripts/build-app.py first, so the app has the final signature.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
APP="$ROOT/dist/ykVera.app"
PLIST="$APP/Contents/Info.plist"

if [ ! -d "$APP" ]; then
    echo "error: $APP not found; run python3 scripts/build-app.py first" >&2
    exit 1
fi

VERSION="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$PLIST" 2>/dev/null || echo "1.1.0")"
DMG="$ROOT/dist/ykVera-$VERSION.dmg"
STAGE="$(mktemp -d "${TMPDIR:-/tmp}/ykvera-dmg.XXXXXX")"
trap 'rm -rf "$STAGE"' EXIT

/usr/bin/ditto "$APP" "$STAGE/ykVera.app"
ln -s /Applications "$STAGE/Applications"

rm -f "$DMG"
if ! /usr/bin/hdiutil create \
    -quiet \
    -volname "ykVera $VERSION" \
    -srcfolder "$STAGE" \
    -ov \
    -format UDZO \
    "$DMG" 2>/dev/null; then
    # Some restricted sessions cannot create a disk-image device. A hybrid
    # HFS image converted to UDZO is still a normal compressed DMG.
    echo "hdiutil create unavailable; using makehybrid fallback" >&2
    HYBRID_DIR="$(mktemp -d "${TMPDIR:-/tmp}/ykvera-hybrid.XXXXXX")"
    HYBRID="$HYBRID_DIR/image.dmg"
    /usr/bin/hdiutil makehybrid \
        -quiet \
        -hfs \
        -hfs-volume-name "ykVera $VERSION" \
        -o "$HYBRID" \
        "$STAGE"
    /usr/bin/hdiutil convert -quiet "$HYBRID" -format UDZO -o "$DMG"
    rm -rf "$HYBRID_DIR"
fi

echo "Created $DMG"
