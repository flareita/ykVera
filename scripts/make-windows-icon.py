#!/usr/bin/env python3
# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0

"""Build the Windows icon from the macOS one.

    python3 scripts/make-windows-icon.py

Reads gui/AppIcon.icns and writes:

- platform/windows/installer/ykVera.ico: installer and shortcut icon
- rsrc_windows_<arch>.syso in platform/windows/gui and cmd/ykvera-win: the
  icon as a Win32 resource. Go links a .syso in the package directory into
  the executable, so Explorer, the taskbar and the window show the icon

The .syso is a COFF object with one .rsrc section, the format the Go linker
reads (cmd/link/internal/loadpe). Only Pillow is needed. Run the script again
after changing the macOS icon and commit the outputs.
"""

from __future__ import annotations

import io
import struct
from pathlib import Path

from PIL import Image

ROOT = Path(__file__).resolve().parent.parent
ICNS = ROOT / "gui/AppIcon.icns"
ICO = ROOT / "platform/windows/installer/ykVera.ico"
PACKAGES = (ROOT / "platform/windows/gui", ROOT / "cmd/ykvera-win")
SIZES = (16, 20, 24, 32, 40, 48, 64, 128, 256)
ICON_GROUP_ID = 1  # the GUI loads this ID as the window class icon

MACHINES = {  # arch: (IMAGE_FILE_MACHINE, IMAGE_REL_*_ADDR32NB)
    "amd64": (0x8664, 0x0003),
    "arm64": (0xAA64, 0x0002),
}

RT_ICON = 3
RT_GROUP_ICON = 14
LANG_EN_US = 0x0409


def load_master() -> Image.Image:
    icns = Image.open(ICNS)
    # sizes are (width, height, scale), pick the largest bitmap.
    width, height, scale = max(icns.info.get("sizes", [(*icns.size, 1)]),
                               key=lambda s: s[0] * s[2])
    icns.size = (width, height)
    icns.load(scale=scale)
    return icns.convert("RGBA")


def dib(image: Image.Image) -> bytes:
    """32-bit BGRA DIB with an AND mask, the classic icon image format."""
    w, h = image.size
    header = struct.pack("<IiiHHIIiiII", 40, w, h * 2, 1, 32, 0, 0, 0, 0, 0, 0)
    rows = []
    for y in range(h - 1, -1, -1):  # bottom-up
        row = bytearray()
        for x in range(w):
            r, g, b, a = image.getpixel((x, y))
            row += bytes((b, g, r, a))
        rows.append(bytes(row))
    mask_stride = ((w + 31) // 32) * 4
    mask = bytes(mask_stride * h)  # all zero: alpha decides transparency
    return header + b"".join(rows) + mask


def icon_images(master: Image.Image) -> list[tuple[int, bytes]]:
    images = []
    for size in SIZES:
        img = master.resize((size, size), Image.LANCZOS)
        if size >= 256:
            buf = io.BytesIO()
            img.save(buf, format="PNG", optimize=True)
            data = buf.getvalue()
        else:
            data = dib(img)
        images.append((size, data))
    return images


def dir_entry(size: int, data: bytes) -> bytes:
    """Width, height, colors, reserved, planes, bit count, bytes."""
    dim = 0 if size >= 256 else size
    return struct.pack("<BBBBHHI", dim, dim, 0, 0, 1, 32, len(data))


def write_ico(images: list[tuple[int, bytes]]) -> None:
    out = bytearray(struct.pack("<HHH", 0, 1, len(images)))
    offset = 6 + 16 * len(images)
    blobs = b""
    for size, data in images:
        out += dir_entry(size, data) + struct.pack("<I", offset + len(blobs))
        blobs += data
    ICO.write_bytes(bytes(out) + blobs)


def group_icon(images: list[tuple[int, bytes]]) -> bytes:
    out = bytearray(struct.pack("<HHH", 0, 1, len(images)))
    for index, (size, data) in enumerate(images, start=1):
        out += dir_entry(size, data) + struct.pack("<H", index)
    return bytes(out)


def align(buf: bytearray, n: int = 8) -> None:
    buf += bytes(-len(buf) % n)


def resource_section(resources: dict[int, dict[int, bytes]]) -> tuple[bytes, list[int]]:
    """Builds the three-level resource tree (type, ID, language).

    Returns the section bytes and the offsets of the OffsetToData fields,
    which need an ADDR32NB relocation against the section.
    """
    types = sorted(resources)
    n_ids = sum(len(resources[t]) for t in types)

    # Layout: root dir, type dirs, language dirs, data entries, data.
    root_size = 16 + 8 * len(types)
    type_dirs_size = sum(16 + 8 * len(resources[t]) for t in types)
    lang_dirs_size = n_ids * (16 + 8)
    entries_offset = root_size + type_dirs_size + lang_dirs_size
    data_offset = entries_offset + 16 * n_ids
    data_offset += -data_offset % 8

    sect = bytearray()
    relocs: list[int] = []

    def directory(count: int) -> bytes:
        return struct.pack("<IIHHHH", 0, 0, 0, 0, 0, count)

    # Root
    sect += directory(len(types))
    type_dir_offset = root_size
    for t in types:
        sect += struct.pack("<II", t, 0x80000000 | type_dir_offset)
        type_dir_offset += 16 + 8 * len(resources[t])

    # Type directories (one entry per ID)
    lang_dir_offset = root_size + type_dirs_size
    for t in types:
        sect += directory(len(resources[t]))
        for rid in sorted(resources[t]):
            sect += struct.pack("<II", rid, 0x80000000 | lang_dir_offset)
            lang_dir_offset += 16 + 8

    # Language directories (one language each)
    entry_offset = entries_offset
    for t in types:
        for _ in resources[t]:
            sect += directory(1)
            sect += struct.pack("<II", LANG_EN_US, entry_offset)
            entry_offset += 16

    # Data entries
    blobs = bytearray()
    for t in types:
        for rid in sorted(resources[t]):
            data = resources[t][rid]
            relocs.append(len(sect))
            sect += struct.pack("<IIII", data_offset + len(blobs), len(data), 0, 0)
            blobs += data
            align(blobs)

    align(sect)
    assert len(sect) == data_offset, (len(sect), data_offset)
    return bytes(sect + blobs), relocs


def coff(section: bytes, relocs: list[int], machine: int, reloc_type: int) -> bytes:
    header_size = 20 + 40
    reloc_offset = header_size + len(section)
    symtab_offset = reloc_offset + 10 * len(relocs)

    out = bytearray()
    out += struct.pack("<HHIIIHH", machine, 1, 0, symtab_offset, 1, 0, 0)
    out += struct.pack(
        "<8sIIIIIIHHI",
        b".rsrc",
        0,
        0,
        len(section),
        header_size,
        reloc_offset,
        0,
        len(relocs),
        0,
        0x40000040,  # IMAGE_SCN_CNT_INITIALIZED_DATA | IMAGE_SCN_MEM_READ
    )
    out += section
    for offset in relocs:
        out += struct.pack("<IIH", offset, 0, reloc_type)
    # Section symbol .rsrc: value 0, section 1, type 0, class STATIC, no aux.
    out += struct.pack("<8sIhHBB", b".rsrc", 0, 1, 0, 3, 0)
    out += struct.pack("<I", 4)  # empty string table
    return bytes(out)


def main() -> int:
    master = load_master()
    images = icon_images(master)
    write_ico(images)
    print(f"wrote {ICO.relative_to(ROOT)}")

    resources = {
        RT_ICON: {index: data for index, (_, data) in enumerate(images, start=1)},
        RT_GROUP_ICON: {ICON_GROUP_ID: group_icon(images)},
    }
    section, relocs = resource_section(resources)
    for arch, (machine, reloc_type) in MACHINES.items():
        obj = coff(section, relocs, machine, reloc_type)
        for package in PACKAGES:
            path = package / f"rsrc_windows_{arch}.syso"
            path.write_bytes(obj)
            print(f"wrote {path.relative_to(ROOT)}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
