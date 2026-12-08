#!/bin/sh
# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0
#
# Install ykVera from dist/linux for the current user (~/.local), or for all
# users with sudo and PREFIX=/usr/local. The system settings (VeraCrypt
# support in udisks, the YubiKey udev rule) are made from the app's Setup
# dialog, or by hand as the README explains.
set -e
here=$(cd "$(dirname "$0")" && pwd)
prefix=${PREFIX:-$HOME/.local}

install -Dm755 "$here/ykVera" "$prefix/bin/ykVera"
install -Dm755 "$here/ykvera-linux" "$prefix/bin/ykvera-linux"
install -Dm644 "$here/it.flare.ykVera.desktop" "$prefix/share/applications/it.flare.ykVera.desktop"
install -Dm644 "$here/it.flare.ykVera.xml" "$prefix/share/mime/packages/it.flare.ykVera.xml"
for size in 256 512; do
    install -Dm644 "$here/icons/$size/it.flare.ykVera.png" \
        "$prefix/share/icons/hicolor/${size}x${size}/apps/it.flare.ykVera.png"
done

update-mime-database "$prefix/share/mime" 2>/dev/null || true
update-desktop-database "$prefix/share/applications" 2>/dev/null || true
gtk-update-icon-cache -q -t "$prefix/share/icons/hicolor" 2>/dev/null || true

echo "Installed ykVera in $prefix."
case ":$PATH:" in
    *":$prefix/bin:"*) ;;
    *) echo "Add $prefix/bin to PATH to run ykvera-linux from a terminal." ;;
esac
