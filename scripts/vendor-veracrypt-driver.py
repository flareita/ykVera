#!/usr/bin/env python3
# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0

"""Vendor the pinned, signed VeraCrypt driver for ykVera on Windows.

Downloads the official VeraCrypt MSI for the requested architecture, verifies
its SHA-256, extracts the unmodified driver package, verifies each extracted
file, and writes it to third_party/veracrypt-driver/<arch>/.

The driver is not tracked by git. Re-run after changing VERSION or hashes.

Examples:
    python3 scripts/vendor-veracrypt-driver.py --arch x64
    python3 scripts/vendor-veracrypt-driver.py --arch all
"""

from __future__ import annotations

import argparse
import hashlib
import json
import shutil
import subprocess
import sys
import tempfile
import urllib.request
from datetime import datetime, timezone
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
DEFAULT_DEST = ROOT / "third_party" / "veracrypt-driver"
VERSION = "1.26.31"
RELEASE_TAG = f"VeraCrypt_{VERSION}"
BASE_URL = f"https://github.com/veracrypt/VeraCrypt/releases/download/{RELEASE_TAG}"

DRIVERS = {
    "x64": {
        "msi": f"VeraCrypt_Setup_x64_{VERSION}.msi",
        "msi_sha256": "6b0dbcc1d6910ec9f045689dd29172b4ae825b5fdcdae1a2d5f1e5b692782265",
        "files": {
            "veracrypt.sys": "7745b5194e5b4659cf3f8dd57096a18ee4c810899dad69081168d43e3683501e",
            "veracrypt.cat": "3c16a5e76bfad0509701da833b894bc94425cd2a948d46862504fd681a47b55a",
            "veracrypt.inf": "941a8b7f7962691eba1c419017d059327d5fc7944e7c9fa754ed2d7cdc26cc75",
            "License.txt": "a57c81748a85c12a26bafd3d7e397374ea0f5ea39de1bfcb942d39398416aa5f",
            "NOTICE": "d96f80c40d5821af10a31e0667f62c97a68d38106fa092daa3a228d1ce203212",
        },
    },
    "arm64": {
        "msi": f"VeraCrypt_Setup_arm64_{VERSION}.msi",
        "msi_sha256": "5b1dc8286f00c147c8d18a20e3da4c3d6680bd23552d533c5c4d88a6352e8bf8",
        "files": {
            "veracrypt.sys": "59b41024e549ebeb49d5caf22bb8986e43d1d2bad472ba8ac39b3f91985a418a",
            "veracrypt.cat": "e0fd88434529aa98756437cbd0b35730b292f714a4e0ad345a1190009e31f0e3",
            "veracrypt.inf": "941a8b7f7962691eba1c419017d059327d5fc7944e7c9fa754ed2d7cdc26cc75",
            "License.txt": "a57c81748a85c12a26bafd3d7e397374ea0f5ea39de1bfcb942d39398416aa5f",
            "NOTICE": "d96f80c40d5821af10a31e0667f62c97a68d38106fa092daa3a228d1ce203212",
        },
    },
}


def say(message: str) -> None:
    print(f"==> {message}", flush=True)


def fail(message: str) -> None:
    raise SystemExit(f"error: {message}")


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


def download(url: str, dest: Path, expected: str) -> None:
    if dest.exists():
        actual = sha256_file(dest)
        if actual == expected:
            say(f"using cached {dest.name}")
            return
        say(f"cached {dest.name} has the wrong hash, downloading again")
        dest.unlink()

    dest.parent.mkdir(parents=True, exist_ok=True)
    tmp = dest.with_name(dest.name + ".part")
    say(f"downloading {url}")
    request = urllib.request.Request(url, headers={"User-Agent": "ykVera-vendor-driver/1"})
    with urllib.request.urlopen(request, timeout=120) as response, tmp.open("wb") as handle:
        shutil.copyfileobj(response, handle, length=1 << 20)

    actual = sha256_file(tmp)
    if actual != expected:
        tmp.unlink(missing_ok=True)
        fail(f"{dest.name}: sha256 {actual}, expected {expected}")
    tmp.replace(dest)
    say(f"verified {dest.name} sha256 {actual}")


def extractor() -> list[str]:
    for name in ("7zz", "7z", "7za"):
        path = shutil.which(name)
        if path:
            return [path]
    path = shutil.which("msiextract")
    if path:
        return [path]
    if sys.platform.startswith("win"):
        path = shutil.which("msiexec")
        if path:
            return [path]
    fail(
        "no MSI extractor found. Install 7-Zip (7z/7zz) or msitools "
        "(msiextract), or run on Windows where msiexec is available."
    )


def extract_msi(msi: Path, dest: Path) -> None:
    tool = extractor()
    exe = Path(tool[0]).name.lower()
    say(f"extracting {msi.name} with {exe}")
    if exe.startswith("7z"):
        subprocess.run([*tool, "x", "-y", f"-o{dest}", str(msi)], check=True, stdout=subprocess.DEVNULL)
    elif exe == "msiextract":
        subprocess.run([*tool, "-C", str(dest), str(msi)], check=True)
    else:
        subprocess.run(
            [*tool, "/a", str(msi), "/qn", f"TARGETDIR={dest}"],
            check=True,
        )


def find_file(root: Path, name: str) -> Path | None:
    matches = [path for path in root.rglob("*") if path.is_file() and path.name.lower() == name.lower()]
    if not matches:
        return None
    matches.sort(key=lambda path: (path.name != name, len(path.parts)))
    return matches[0]


def vendor(arch: str, dest_root: Path, msi_dir: Path | None) -> None:
    info = DRIVERS[arch]
    dest = dest_root / arch
    dest.mkdir(parents=True, exist_ok=True)

    if msi_dir is not None:
        msi = msi_dir / info["msi"]
        if not msi.is_file():
            fail(f"{msi} not found")
        actual = sha256_file(msi)
        if actual != info["msi_sha256"]:
            fail(f"{msi}: sha256 {actual}, expected {info['msi_sha256']}")
        say(f"using {msi}")
    else:
        msi = dest_root / ".cache" / info["msi"]
        download(f"{BASE_URL}/{info['msi']}", msi, info["msi_sha256"])

    with tempfile.TemporaryDirectory(prefix=f"veracrypt-{arch}-") as tmp:
        extract_root = Path(tmp)
        extract_msi(msi, extract_root)

        manifest_files: dict[str, str] = {}
        for name, expected in info["files"].items():
            source = find_file(extract_root, name)
            if source is None:
                fail(f"{name} not found in {msi.name}")
            actual = sha256_file(source)
            if actual != expected:
                fail(f"{name}: sha256 {actual}, expected {expected}")
            shutil.copy2(source, dest / name)
            manifest_files[name] = actual
            say(f"wrote {arch}/{name} sha256 {actual}")

    manifest = {
        "product": "VeraCrypt",
        "version": VERSION,
        "arch": arch,
        "source": f"{BASE_URL}/{info['msi']}",
        "msi": info["msi"],
        "msi_sha256": info["msi_sha256"],
        "files": manifest_files,
        "generated_utc": datetime.now(timezone.utc).isoformat(timespec="seconds"),
        "note": "Unmodified signed VeraCrypt driver. Do not edit these files.",
    }
    (dest / "MANIFEST.json").write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
    say(f"done: {dest}")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--arch", choices=["x64", "arm64", "all"], default="x64")
    parser.add_argument("--dest", type=Path, default=DEFAULT_DEST)
    parser.add_argument("--msi-dir", type=Path, default=None, help="use local MSI files instead of downloading")
    args = parser.parse_args()

    dest_root = args.dest.resolve()
    msi_dir = args.msi_dir.resolve() if args.msi_dir else None
    arches = list(DRIVERS) if args.arch == "all" else [args.arch]

    say(f"VeraCrypt {VERSION} driver, architectures: {', '.join(arches)}")
    for arch in arches:
        vendor(arch, dest_root, msi_dir)
    say("driver files are gitignored; see third_party/veracrypt-driver/README.md")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
