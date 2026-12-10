#!/bin/bash
# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0

# Build ykVera for Linux and pack a release archive.
#
#     scripts/build.sh              # CLI + GTK app, tests, tar.gz
#     scripts/build.sh --cli-only   # skip the GTK app (no Docker)
#     scripts/build.sh --no-test    # skip go vet and go test
#
# The binaries come from scripts/build-linux.py (the GTK app builds in
# Docker, see there). The archive lands in dist/:
#
#     dist/ykVera-<version>-linux-<arch>.tar.gz
#     dist/ykVera-<version>-linux-<arch>.tar.gz.sha256
#
# It unpacks into ykVera-<version>-linux-<arch>/, and install.sh inside it
# installs the app for the current user.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

cli_only=0
run_tests=1
for arg in "$@"; do
    case "$arg" in
        --cli-only) cli_only=1 ;;
        --no-test) run_tests=0 ;;
        -h|--help) sed -n '5,18p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 0 ;;
        *) echo "error: unknown option $arg (see --help)" >&2; exit 2 ;;
    esac
done

say() { printf '==> %s\n' "$*"; }
need() {
    command -v "$1" >/dev/null 2>&1 || { echo "error: $1 not found in PATH" >&2; exit 1; }
}

need go
need python3
need tar
need sha256sum
[ "$cli_only" -eq 1 ] || need docker

VERSION="$(sed -n 's/^[[:space:]]*buildVersion[[:space:]]*=[[:space:]]*"\(.*\)"/\1/p' platform/linux/gui/main.go)"
if [ -z "$VERSION" ]; then
    echo "error: buildVersion not found in platform/linux/gui/main.go" >&2
    exit 1
fi

case "$(go env GOARCH)" in
    amd64) ARCH=x64 ;;
    arm64) ARCH=arm64 ;;
    *) ARCH="$(go env GOARCH)" ;;
esac

# License texts shipped with the Linux build (see
# platform/linux/THIRD_PARTY_NOTICES.md). The shared ones come from LICENSES/,
# the Linux-only ones from platform/linux/licenses/.
LICENSE_FILES=(
    LICENSES/BSD-3-Clause-Go.txt
    LICENSES/BSD-3-Clause-go-encryptions-serpent.txt
    LICENSES/BSD-3-Clause-go-encryptions-xts.txt
    LICENSES/BSD-2-Clause-ykpers.txt
    platform/linux/licenses/BSD-2-Clause-godbus.txt
)
GUI_LICENSE_FILES=(
    platform/linux/licenses/MPL-2.0-gotk4.txt
    platform/linux/licenses/BSD-3-Clause-go4-unsafe.txt
)

NAME="ykVera-$VERSION-linux-$ARCH"
[ "$cli_only" -eq 1 ] && NAME="ykVera-$VERSION-linux-$ARCH-cli"
OUT="$ROOT/dist/linux"
ARCHIVE="$ROOT/dist/$NAME.tar.gz"

if [ "$run_tests" -eq 1 ]; then
    say "go vet and go test"
    go vet ./...
    go test ./...
fi

say "build ($NAME)"
rm -rf "$OUT"
build_args=(--out "$OUT")
[ "$cli_only" -eq 1 ] && build_args+=(--cli-only)
python3 scripts/build-linux.py "${build_args[@]}"

if [ "$cli_only" -eq 1 ]; then
    # Without the GTK app, install.sh and the desktop files have nothing to install.
    rm -f "$OUT/install.sh" "$OUT/it.flare.ykVera.desktop" "$OUT/it.flare.ykVera.xml"
    rm -rf "$OUT/icons"
fi

say "stage"
STAGE="$(mktemp -d "${TMPDIR:-/tmp}/ykvera-release.XXXXXX")"
trap 'rm -rf "$STAGE"' EXIT
cp -a "$OUT" "$STAGE/$NAME"
cp LICENSE NOTICE platform/linux/THIRD_PARTY_NOTICES.md "$STAGE/$NAME/"
mkdir "$STAGE/$NAME/licenses"
cp "${LICENSE_FILES[@]}" "$STAGE/$NAME/licenses/"
if [ "$cli_only" -eq 0 ]; then
    cp "${GUI_LICENSE_FILES[@]}" "$STAGE/$NAME/licenses/"
fi

say "pack $ARCHIVE"
rm -f "$ARCHIVE" "$ARCHIVE.sha256"
tar -C "$STAGE" --owner=0 --group=0 --numeric-owner --sort=name -czf "$ARCHIVE" "$NAME"
(cd "$ROOT/dist" && sha256sum "$NAME.tar.gz" > "$NAME.tar.gz.sha256")

say "done"
ls -lh "$ARCHIVE"
cat "$ARCHIVE.sha256"
