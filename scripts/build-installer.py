#!/usr/bin/env python3
"""Build the Windows payload and the Inno Setup installer.

Run on Windows:

    python scripts\\build-installer.py --arch x64

Run from WSL with the repo under /mnt/c:

    python3 scripts/build-installer.py --arch x64

The script needs Inno Setup 6.3+ (ISCC). If the repo is in the WSL filesystem
(not under /mnt/c), ISCC cannot read it: build the payload here, copy
dist/windows-<arch> to Windows, and run this script there.
"""

from __future__ import annotations

import argparse
import os
import re
import shutil
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
DIST = ROOT / "dist"
ISS = ROOT / "platform/windows/installer/ykVera.iss"
ARCHES = {"x64": "amd64", "arm64": "arm64"}
VERSION = "1.0.0"

ISCC_CANDIDATES = (
    Path(r"C:\Program Files (x86)\Inno Setup 6\ISCC.exe"),
    Path(r"C:\Program Files\Inno Setup 6\ISCC.exe"),
    Path("/mnt/c/Program Files (x86)/Inno Setup 6/ISCC.exe"),
    Path("/mnt/c/Program Files/Inno Setup 6/ISCC.exe"),
)


def say(message: str) -> None:
    print(f"==> {message}", flush=True)


def fail(message: str) -> None:
    raise SystemExit(f"error: {message}")


def run(cmd: list[str], cwd: Path | None = None) -> None:
    print("    $", " ".join(str(part) for part in cmd), flush=True)
    subprocess.run(cmd, cwd=cwd, check=True)


def to_windows_path(path: Path) -> str | None:
    if os.name == "nt":
        return str(path)
    wslpath = shutil.which("wslpath")
    if wslpath:
        result = subprocess.run(
            [wslpath, "-w", str(path)],
            text=True,
            capture_output=True,
        )
        if result.returncode == 0 and result.stdout.strip():
            converted = result.stdout.strip()
            if converted.startswith("\\\\wsl") or converted.startswith("//wsl"):
                return None
            return converted
    match = re.match(r"^/mnt/([a-zA-Z])/(.*)$", str(path))
    if match:
        return f"{match.group(1).upper()}:\\" + match.group(2).replace("/", "\\")
    return None


def to_host_path(value: str) -> str:
    if os.name == "nt":
        return value
    match = re.match(r"^([a-zA-Z]):[\\/](.*)$", value)
    if match:
        return f"/mnt/{match.group(1).lower()}/" + match.group(2).replace("\\", "/")
    return value


def find_iscc(explicit: str | None) -> str:
    if explicit:
        path = to_host_path(explicit)
        if Path(path).is_file():
            return path
        fail(f"ISCC not found at {explicit}")

    env = os.environ.get("ISCC")
    if env:
        path = to_host_path(env)
        if Path(path).is_file():
            return path

    found = shutil.which("iscc") or shutil.which("ISCC.exe")
    if found:
        return found

    for candidate in ISCC_CANDIDATES:
        if candidate.is_file():
            return str(candidate)

    fail("Inno Setup 6.3+ not found. Install it or pass --iscc PATH")


def build_payload(arch: str, no_vendor: bool) -> None:
    say(f"building payload for {arch}")
    cmd = [sys.executable, str(ROOT / "scripts/build-windows.py"), "--arch", arch]
    if no_vendor:
        cmd.append("--no-vendor")
    run(cmd, ROOT)


def build_installer(arch: str, iscc: str) -> Path:
    source = DIST / f"windows-{arch}"
    if not (source / "ykVera.exe").is_file() or not (source / "ykvera-win.exe").is_file():
        fail(f"payload missing in {source}; run scripts/build-windows.py --arch {arch}")

    source_win = to_windows_path(source)
    iss_win = to_windows_path(ISS)
    if source_win is None or iss_win is None:
        fail(
            "Inno Setup is a Windows program and cannot read this path from WSL.\n"
            "Move/clone the repo under /mnt/c, or build the payload here and run "
            "scripts/build-installer.py on Windows."
        )

    say(f"compiling installer for {arch}")
    run([iscc, f"/DSourceDir={source_win}", f"/DArch={arch}", iss_win], ROOT)

    output = DIST / f"ykVera-{VERSION}-{arch}-setup.exe"
    if not output.is_file():
        fail(f"installer was not produced at {output}")
    say(f"installer: {output}")
    return output


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--arch", choices=["x64", "arm64", "all"], default="x64")
    parser.add_argument("--iscc", help="path to ISCC.exe")
    parser.add_argument("--skip-build", action="store_true", help="use an existing dist/windows-<arch> payload")
    parser.add_argument("--no-vendor", action="store_true", help="use the existing third_party driver")
    args = parser.parse_args()

    if not shutil.which("go") and not args.skip_build:
        fail("go not found in PATH")

    iscc = find_iscc(args.iscc)
    arches = list(ARCHES) if args.arch == "all" else [args.arch]

    outputs: list[Path] = []
    for arch in arches:
        if not args.skip_build:
            build_payload(arch, args.no_vendor)
        outputs.append(build_installer(arch, iscc))

    say("done")
    for output in outputs:
        print(f"    {output}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
