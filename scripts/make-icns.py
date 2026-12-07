#!/usr/bin/env python3
# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0

"""Assemble gui/AppIcon.icns from dist/AppIcon.iconset.

macOS's iconutil can be unavailable or broken in restricted sessions, so this
writes the ICNS container directly: a header plus one PNG chunk per size.
Run scripts/make-icon.swift first to produce the PNGs.
"""

from __future__ import annotations

import struct
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
ICONSET = ROOT / "dist" / "AppIcon.iconset"
OUTPUT = ROOT / "gui" / "AppIcon.icns"

# (ICNS type, expected pixels, iconset file)
CHUNKS = [
    ("icp4", 16, "icon_16x16.png"),
    ("icp5", 32, "icon_32x32.png"),
    ("icp6", 64, "icon_32x32@2x.png"),
    ("ic07", 128, "icon_128x128.png"),
    ("ic08", 256, "icon_128x128@2x.png"),
    ("ic09", 512, "icon_256x256@2x.png"),
    ("ic10", 1024, "icon_512x512@2x.png"),
    ("ic11", 32, "icon_16x16@2x.png"),
    ("ic12", 64, "icon_32x32@2x.png"),
    ("ic13", 256, "icon_128x128@2x.png"),
    ("ic14", 512, "icon_256x256@2x.png"),
]


def png_size(data: bytes) -> tuple[int, int]:
    if data[:8] != b"\x89PNG\r\n\x1a\n" or data[12:16] != b"IHDR":
        raise ValueError("not a PNG")
    return struct.unpack(">II", data[16:24])


def main() -> int:
    if not ICONSET.is_dir():
        print(f"missing {ICONSET}; run scripts/make-icon.swift first", file=sys.stderr)
        return 1

    body = bytearray()
    for kind, pixels, name in CHUNKS:
        path = ICONSET / name
        if not path.is_file():
            print(f"missing {path}", file=sys.stderr)
            return 1
        data = path.read_bytes()
        width, height = png_size(data)
        if (width, height) != (pixels, pixels):
            print(f"{path}: {width}x{height}, want {pixels}x{pixels}", file=sys.stderr)
            return 1
        body += kind.encode("ascii")
        body += struct.pack(">I", 8 + len(data))
        body += data

    icns = b"icns" + struct.pack(">I", 8 + len(body)) + bytes(body)
    OUTPUT.write_bytes(icns)
    print(f"wrote {OUTPUT} ({len(icns)} bytes)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
