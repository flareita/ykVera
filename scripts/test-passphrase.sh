#!/bin/bash
# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0

# Integration test for AppModel's in-memory passphrase timeout.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="${TMPDIR:-/tmp}/ykvera-passphrase-test"
trap 'rm -f "$OUT"' EXIT

if [ "$(uname -s)" != "Darwin" ]; then
    echo "error: this test uses macOS AppKit/IOKit" >&2
    exit 1
fi

ARCH="$(uname -m)"
swiftc \
    -O \
    -parse-as-library \
    -target "${ARCH}-apple-macos13.0" \
    -o "$OUT" \
    "$ROOT/gui/AppModel.swift" \
    "$ROOT/gui/HelperRunner.swift" \
    "$ROOT/gui/YubiKeyHID.swift" \
    "$ROOT/gui/modeltest/PassphraseIntegrationTest.swift" \
    -framework SwiftUI \
    -framework AppKit \
    -framework IOKit \
    -framework Foundation

"$OUT"
