#!/usr/bin/env python3
# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0

"""Build the Windows GUI and CLI, and stage the pinned VeraCrypt driver.

    python3 scripts/build-windows.py --arch x64
    python3 scripts/build-windows.py --arch all
    python3 scripts/build-windows.py --arch arm64 --no-vendor

Outputs in dist/windows-<arch>/: ykVera.exe, ykvera-win.exe, driver/,
licenses/, THIRD_PARTY_NOTICES.md. The installer is built by
scripts/build-installer.py.
"""

from __future__ import annotations

import argparse
import os
import shutil
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
DEFAULT_DEST = ROOT / "dist"
ARCHES = {"x64": "amd64", "arm64": "arm64"}


def say(message: str) -> None:
    print(f"==> {message}", flush=True)


def run(cmd: list[str], cwd: Path, env: dict[str, str] | None = None) -> None:
    print("    $", " ".join(str(part) for part in cmd), flush=True)
    subprocess.run(cmd, cwd=cwd, env=env, check=True)


# License texts shipped with the Windows build (see
# platform/windows/THIRD_PARTY_NOTICES.md). The shared ones come from LICENSES/,
# the Windows-only ones from platform/windows/licenses/.
LICENSE_FILES = (
    ROOT / "LICENSES/BSD-3-Clause-Go.txt",
    ROOT / "LICENSES/BSD-3-Clause-go-encryptions-serpent.txt",
    ROOT / "LICENSES/BSD-3-Clause-go-encryptions-xts.txt",
    ROOT / "LICENSES/BSD-2-Clause-ykpers.txt",
    ROOT / "LICENSES/VeraCrypt-License.txt",
    ROOT / "platform/windows/licenses/MIT-windigo.txt",
)


def build_arch(arch: str, dest: Path, vendor: bool, skip_tidy: bool) -> Path:
    goarch = ARCHES[arch]
    out = dest / f"windows-{arch}"
    driver_out = out / "driver"

    if vendor:
        run([sys.executable, str(ROOT / "scripts/vendor-veracrypt-driver.py"), "--arch", arch], ROOT)

    out.mkdir(parents=True, exist_ok=True)
    driver_out.mkdir(parents=True, exist_ok=True)

    env = os.environ.copy()
    env.update({"GOOS": "windows", "GOARCH": goarch, "CGO_ENABLED": "0"})

    run(
        ["go", "build", "-trimpath", "-ldflags", "-s -w",
         "-o", str(out / "ykvera-win.exe"), "./cmd/ykvera-win"],
        ROOT, env,
    )

    gui_dir = ROOT / "platform/windows/gui"
    if not skip_tidy:
        run(["go", "mod", "tidy"], gui_dir, env)
    run(
        ["go", "build", "-trimpath", "-ldflags", "-s -w -H=windowsgui",
         "-o", str(out / "ykVera.exe"), "."],
        gui_dir, env,
    )

    driver_src = ROOT / "third_party/veracrypt-driver" / arch
    for name in ("veracrypt.sys", "License.txt", "NOTICE"):
        shutil.copy2(driver_src / name, driver_out / name)

    licenses_out = out / "licenses"
    licenses_out.mkdir(exist_ok=True)
    for path in LICENSE_FILES:
        shutil.copy2(path, licenses_out / path.name)
    shutil.copy2(ROOT / "platform/windows/THIRD_PARTY_NOTICES.md", out / "THIRD_PARTY_NOTICES.md")

    say(f"built {out}")
    return out


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--arch", choices=["x64", "arm64", "all"], default="x64")
    parser.add_argument("--dest", type=Path, default=DEFAULT_DEST)
    parser.add_argument("--no-vendor", action="store_true", help="use existing third_party driver files")
    parser.add_argument("--skip-tidy", action="store_true", help="skip go mod tidy in the GUI module")
    args = parser.parse_args()

    if not shutil.which("go"):
        print("error: go not found in PATH", file=sys.stderr)
        return 1

    arches = list(ARCHES) if args.arch == "all" else [args.arch]
    for arch in arches:
        build_arch(arch, args.dest.resolve(), not args.no_vendor, args.skip_tidy)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
