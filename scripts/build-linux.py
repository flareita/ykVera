#!/usr/bin/env python3
# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0

"""Build ykVera for Linux: the CLI, the GNOME app and the files to install them.

    python3 scripts/build-linux.py            # CLI + GUI into dist/linux
    python3 scripts/build-linux.py --cli-only

The CLI is pure Go and builds here. The GUI uses GTK4 and libadwaita through
cgo, so it builds in a Debian 13 container (platform/linux/gui/
Dockerfile.build) with this machine's Go toolchain and module cache, mounted
read-only. Go's build cache lives in the Docker volume ykvera-gtk-cache: the
first build compiles the GTK bindings and takes about 15 minutes, later ones
take seconds.

The app needs GTK 4.12 and libadwaita 1.5 or newer at run time: Ubuntu 24.04,
Debian 13, Fedora 40 and later.

Outputs in dist/linux/: ykVera, ykvera-linux, icons/, the desktop entry, the
MIME type, the udev rules and install.sh.
"""

from __future__ import annotations

import argparse
import os
import shutil
import struct
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
GUI = ROOT / "platform" / "linux" / "gui"
PLATFORM = ROOT / "platform" / "linux"
IMAGE = "ykvera-gtk-build"
CACHE_VOLUME = "ykvera-gtk-cache"


def say(message: str) -> None:
    print(f"==> {message}", flush=True)


def run(cmd: list[str], cwd: Path = ROOT, env: dict[str, str] | None = None, capture: bool = False) -> str:
    print("    $", " ".join(str(part) for part in cmd), flush=True)
    result = subprocess.run(cmd, cwd=cwd, env=env, check=True, text=True,
                            stdout=subprocess.PIPE if capture else None)
    return result.stdout.strip() if capture else ""


def build_cli(out: Path) -> None:
    say("CLI (ykvera-linux)")
    env = dict(os.environ, CGO_ENABLED="0", GOOS="linux")
    run(["go", "build", "-trimpath", "-ldflags=-s -w", "-o", str(out / "ykvera-linux"), "./cmd/ykvera-linux"], env=env)


def build_gui(out: Path) -> None:
    say("GUI (ykVera, GTK4 + libadwaita)")
    goroot = run(["go", "env", "GOROOT"], capture=True)
    modcache = run(["go", "env", "GOMODCACHE"], capture=True)
    # The container has no write access to the module cache: fetch here.
    run(["go", "mod", "download"], cwd=GUI)
    run(["docker", "build", "-q", "-t", IMAGE, "-f", str(GUI / "Dockerfile.build"), str(GUI)])
    run(["docker", "volume", "create", CACHE_VOLUME])
    uid, gid = os.getuid(), os.getgid()
    script = (
        "set -e; cd /src/platform/linux/gui; "
        "go vet ./...; "
        "go build -trimpath -ldflags='-s -w' -o /out/ykVera .; "
        f"chown {uid}:{gid} /out/ykVera"
    )
    run([
        "docker", "run", "--rm",
        "-v", f"{goroot}:/usr/local/go:ro",
        "-v", f"{modcache}:/gomod:ro",
        "-v", f"{CACHE_VOLUME}:/gocache",
        "-v", f"{ROOT}:/src:ro",
        "-v", f"{out}:/out",
        "-e", "GOMODCACHE=/gomod", "-e", "GOCACHE=/gocache",
        "-e", "GOFLAGS=-buildvcs=false -mod=readonly", "-e", "GOPROXY=off",
        "-e", "PATH=/usr/local/go/bin:/usr/bin:/bin", "-e", "HOME=/tmp",
        IMAGE, "sh", "-c", script,
    ])


def extract_icons(out: Path) -> None:
    """Take the 256 and 512 px PNGs out of the macOS icon (ic08, ic09)."""
    say("icons")
    data = (ROOT / "gui" / "AppIcon.icns").read_bytes()
    if data[:4] != b"icns":
        sys.exit("gui/AppIcon.icns is not an icns file")
    chunks, off = {}, 8
    while off < len(data):
        kind = data[off:off + 4].decode("latin1")
        size = struct.unpack(">I", data[off + 4:off + 8])[0]
        chunks[kind] = data[off + 8:off + size]
        off += size
    for kind, px in (("ic08", 256), ("ic09", 512)):
        png = chunks.get(kind, b"")
        if png[:8] != b"\x89PNG\r\n\x1a\n":
            sys.exit(f"gui/AppIcon.icns has no {px} px PNG ({kind})")
        dest = out / "icons" / str(px) / "it.flare.ykVera.png"
        dest.parent.mkdir(parents=True, exist_ok=True)
        dest.write_bytes(png)


def stage(out: Path) -> None:
    say("desktop entry, MIME type, udev rules, installer")
    for name in ("it.flare.ykVera.desktop", "it.flare.ykVera.xml", "70-ykvera-yubikey.rules", "90-ykvera-loop.rules", "install.sh"):
        shutil.copy2(PLATFORM / name, out / name)
    shutil.copy2(PLATFORM / "README.md", out / "README.md")


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--cli-only", action="store_true", help="build only ykvera-linux (no Docker)")
    ap.add_argument("--out", type=Path, default=ROOT / "dist" / "linux")
    args = ap.parse_args()

    out = args.out.resolve()
    out.mkdir(parents=True, exist_ok=True)
    build_cli(out)
    if not args.cli_only:
        build_gui(out)
    extract_icons(out)
    stage(out)
    say(f"done: {out}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
