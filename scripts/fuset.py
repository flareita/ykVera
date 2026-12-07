# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0

"""Locate the vendored FUSE-T files and stage the embedded NFS server.

ykvera does not use a system-wide FUSE-T: it links libfuse-t.a statically and
embeds go-nfsv4, which it installs under ~/.fuse-t when a volume is mounted.
Both files live in third_party/fuse-t, which is not tracked by git; see
README.md for how to populate it.
"""

from __future__ import annotations

import shutil
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
FUSE_T = ROOT / "third_party" / "fuse-t"
LIBRARY = FUSE_T / "lib" / "libfuse-t.a"
INCLUDE = FUSE_T / "include" / "fuse"
NFS_SERVER = FUSE_T / "bin" / "go-nfsv4"
EMBED_DIR = ROOT / "internal" / "mount" / "bin"
EMBEDDED = EMBED_DIR / "go-nfsv4"


class FuseTError(Exception):
    pass


def prepare() -> None:
    """Check the vendored FUSE-T files and refresh the embedded NFS server."""
    missing = [
        str(path)
        for path in (LIBRARY, INCLUDE / "fuse.h", NFS_SERVER)
        if not path.is_file()
    ]
    if missing:
        raise FuseTError(
            "FUSE-T files not found:\n"
            + "\n".join(f"      {path}" for path in missing)
            + "\n    Copy libfuse-t.a, include/fuse and bin/go-nfsv4 from a FUSE-T "
            "installation into third_party/fuse-t (see README.md)."
        )
    if EMBEDDED.is_file() and EMBEDDED.read_bytes() == NFS_SERVER.read_bytes():
        return
    EMBED_DIR.mkdir(parents=True, exist_ok=True)
    shutil.copy2(NFS_SERVER, EMBEDDED)
    EMBEDDED.chmod(0o755)


if __name__ == "__main__":
    prepare()
