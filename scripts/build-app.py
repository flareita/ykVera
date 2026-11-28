#!/usr/bin/env python3
"""Build ykVera.app: SwiftUI frontend plus the bundled Go helper.

    python3 scripts/build-app.py
    python3 scripts/build-app.py --identity "ykVera Self Signed"
    python3 scripts/build-app.py --no-sign

If the ykVera Self Signed identity created by scripts/make-signing-cert.sh is
available, it is used automatically. Otherwise the app is signed ad-hoc ("-");
TCC then treats every rebuild as a new app, so a stable identity is preferable.
"""

from __future__ import annotations

import argparse
import os
import platform
import shutil
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
APP = ROOT / "dist" / "ykVera.app"
CONTENTS = APP / "Contents"
MACOS = CONTENTS / "MacOS"
RESOURCES = CONTENTS / "Resources"
GUI = ROOT / "gui"

SIGNING_KEYCHAIN = Path.home() / "Library/Keychains/ykvera-signing.keychain-db"
SIGNING_PASSFILE = Path.home() / ".ykvera-signing-pass"
DEFAULT_IDENTITY = "ykVera Self Signed"


def run(cmd: list[str]) -> None:
    print("==>", " ".join(str(part) for part in cmd), flush=True)
    subprocess.run(cmd, cwd=ROOT, check=True)


def unlock_signing_keychain() -> None:
    if SIGNING_KEYCHAIN.exists() and SIGNING_PASSFILE.exists():
        password = SIGNING_PASSFILE.read_text(encoding="utf-8").strip()
        if password:
            subprocess.run(
                ["security", "unlock-keychain", "-p", password, str(SIGNING_KEYCHAIN)],
                capture_output=True,
            )


def has_identity(name: str) -> bool:
    result = subprocess.run(
        ["security", "find-identity", "-v", "-p", "codesigning"],
        capture_output=True,
        text=True,
    )
    return name in result.stdout


def run_quiet(cmd: list[str]) -> None:
    result = subprocess.run(cmd, cwd=ROOT, text=True, capture_output=True)
    if result.returncode != 0:
        print("test failed:", " ".join(str(part) for part in cmd), file=sys.stderr)
        if result.stdout:
            print(result.stdout, end="")
        if result.stderr:
            print(result.stderr, end="", file=sys.stderr)
        raise SystemExit(result.returncode)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--identity",
        default=None,
        help='codesign identity (default: "ykVera Self Signed" if installed, else ad-hoc "-")',
    )
    parser.add_argument("--no-sign", action="store_true", help="skip codesign")
    args = parser.parse_args()

    identity = args.identity or os.environ.get("YKVERA_SIGN_IDENTITY")
    if not args.no_sign and not identity:
        unlock_signing_keychain()
        if has_identity(DEFAULT_IDENTITY):
            identity = DEFAULT_IDENTITY
    if not args.no_sign and not identity:
        identity = "-"
        print(
            "warning: signing ad-hoc; macOS may forget permissions after a rebuild.\n"
            "         run scripts/make-signing-cert.sh once for a stable identity.",
            file=sys.stderr,
        )

    if sys.platform != "darwin":
        print("error: ykVera.app is macOS-only", file=sys.stderr)
        return 1
    swift = shutil.which("swiftc")
    if not swift:
        print("error: swiftc not found; install Xcode Command Line Tools", file=sys.stderr)
        return 1

    shutil.rmtree(APP, ignore_errors=True)
    MACOS.mkdir(parents=True)

    swift_files = sorted(str(path) for path in GUI.glob("*.swift"))
    if not swift_files:
        print("error: no Swift sources in gui/", file=sys.stderr)
        return 1
    target = f"{platform.machine()}-apple-macos13.0"
    build_dir = ROOT / "dist" / ".swift-build"
    shutil.rmtree(build_dir, ignore_errors=True)
    build_dir.mkdir(parents=True)
    swift_out = build_dir / "ykVera"
    swift_cmd = [
        swift,
        "-O",
        "-parse-as-library",
        "-target",
        target,
        "-o",
        str(swift_out),
        *swift_files,
        "-framework",
        "SwiftUI",
        "-framework",
        "AppKit",
        "-framework",
        "IOKit",
    ]
    run(swift_cmd)
    shutil.copy2(swift_out, MACOS / "ykVera")

    # Regression test: the helper emits many NDJSON lines during create/mount.
    # Feed it a fake helper and make sure the line reader does not trap.
    test_runner = build_dir / "yk-helpertest"
    run_quiet(
        [
            swift,
            "-O",
            "-o",
            str(test_runner),
            "gui/YubiKeyHID.swift",
            "gui/HelperRunner.swift",
            "gui/helpertest/main.swift",
            "-framework",
            "IOKit",
            "-framework",
            "Foundation",
        ]
    )
    run_quiet([str(test_runner), str(GUI / "helpertest" / "fake-helper.sh")])

    # Build the helper after Swift: swiftc clears the directory containing its
    # -o path when that path is inside an app bundle.
    # Use a distinct name: macOS volumes are case-insensitive, so "ykvera" and
    # the app executable "ykVera" are the same file.
    run(
        [
            "go",
            "build",
            "-trimpath",
            "-ldflags=-s -w",
            "-o",
            str(MACOS / "ykvera-helper"),
            "./cmd/ykvera",
        ]
    )

    icon = GUI / "AppIcon.icns"
    if not icon.exists():
        run(["swift", "scripts/make-icon.swift"])
        run([sys.executable, "scripts/make-icns.py"])
    RESOURCES.mkdir(parents=True)
    shutil.copy2(icon, RESOURCES / "AppIcon.icns")
    shutil.copy2(GUI / "Info.plist", CONTENTS / "Info.plist")

    if not args.no_sign:
        run(["codesign", "--force", "--sign", identity, str(MACOS / "ykvera-helper")])
        run(["codesign", "--force", "--sign", identity, str(APP)])
        run(["codesign", "--verify", "--deep", "--strict", str(APP)])

    print(f"Built {APP}")
    print(f"Run: open {APP}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
