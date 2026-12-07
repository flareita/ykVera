#!/bin/bash
# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0

# Populate third_party/fuse-t from the official FUSE-T installer.
#
#   bash scripts/vendor-fuse-t.sh
#   bash scripts/vendor-fuse-t.sh --from /path/to/expanded/pkg
#
# third_party/fuse-t is not tracked by git because go-nfsv4 is about 20 MB.
# The build scripts copy go-nfsv4 into internal/mount/bin before compiling.

set -euo pipefail

VERSION="1.2.9"
SHA256="a1b893740ded8ea034f1acc522ded1144f4a567a1f416daef8c1441cf2662f7f"
URL="https://github.com/macos-fuse-t/fuse-t/releases/download/$VERSION/fuse-t-macos-installer-$VERSION.pkg"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DEST="$ROOT/third_party/fuse-t"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

from=""
case "${1:-}" in
    "")
        ;;
    --from)
        from="${2:-}"
        [ -n "$from" ] || { echo "error: --from needs a directory" >&2; exit 2; }
        [ -d "$from" ] || { echo "error: not a directory: $from" >&2; exit 1; }
        ;;
    *)
        echo "usage: $0 [--from DIR]" >&2
        exit 2
        ;;
esac

if [ -z "$from" ]; then
    pkg="$WORK/fuse-t.pkg"
    cached="$HOME/Library/Caches/Homebrew/Cask/fuse-t--$VERSION.pkg"
    if [ -f "$cached" ]; then
        echo "Using the Homebrew cache: $cached"
        pkg="$cached"
    else
        echo "Downloading FUSE-T $VERSION..."
        curl -L --fail --show-error -o "$pkg" "$URL"
    fi
    actual="$(shasum -a 256 "$pkg" | awk '{print $1}')"
    if [ "$actual" != "$SHA256" ]; then
        echo "error: SHA-256 mismatch for $pkg" >&2
        echo "       expected $SHA256" >&2
        echo "       got      $actual" >&2
        exit 1
    fi
    pkgutil --expand-full "$pkg" "$WORK/pkg"
    from="$WORK/pkg"
fi

find_one() {
    local found
    found="$(find "$from" -type f -name "$1" -print -quit)"
    if [ -z "$found" ] && [ -n "${2:-}" ]; then
        found="$(find "$from" -type f -name "$2" -print -quit)"
    fi
    if [ -z "$found" ]; then
        echo "error: $1 not found under $from" >&2
        exit 1
    fi
    printf '%s\n' "$found"
}

lib="$(find_one 'libfuse-t-*.a' 'libfuse-t.a')"
server="$(find_one 'go-nfsv4-*' 'go-nfsv4')"
license="$(find_one 'LICENSE.rtf' 'License.txt')"
include="$(dirname "$(find "$from" -type d -path '*/include/fuse' -print -quit)")"
if [ ! -f "$include/fuse/fuse.h" ] || [ ! -f "$include/fuse3/fuse.h" ]; then
    echo "error: FUSE headers not found under $from" >&2
    exit 1
fi

mkdir -p "$DEST/lib" "$DEST/include" "$DEST/bin"
cp "$lib" "$DEST/lib/libfuse-t.a"
rm -rf "$DEST/include/fuse" "$DEST/include/fuse3"
cp -R "$include/fuse" "$DEST/include/fuse"
cp -R "$include/fuse3" "$DEST/include/fuse3"
cp "$server" "$DEST/bin/go-nfsv4"
chmod 755 "$DEST/bin/go-nfsv4"
cp "$license" "$DEST/LICENSE.rtf"

echo "Vendored FUSE-T $VERSION into $DEST:"
echo "  lib/libfuse-t.a"
echo "  include/fuse, include/fuse3"
echo "  bin/go-nfsv4"
echo "  LICENSE.rtf"
