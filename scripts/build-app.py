#!/usr/bin/env python3
# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0

"""Build ykVera.app: SwiftUI frontend plus the bundled Go helper.

    python3 scripts/build-app.py
    python3 scripts/build-app.py --identity "ykVera Self Signed"
    python3 scripts/build-app.py --no-sign

Without a signing keychain (scripts/make-signing-cert.sh was never run) the app
is signed ad-hoc: no keychain and no password are needed, but macOS asks for
Input Monitoring and Network Volumes again after every rebuild. With the
maintainer's keychain, the ykVera Self Signed identity is used, and the build
stops when it is missing.
"""

from __future__ import annotations

import argparse
import os
import platform
import shutil
import subprocess
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import fuset  # noqa: E402

ROOT = Path(__file__).resolve().parent.parent
APP = ROOT / "dist" / "ykVera.app"
CONTENTS = APP / "Contents"
MACOS = CONTENTS / "MacOS"
RESOURCES = CONTENTS / "Resources"
GUI = ROOT / "gui"

SIGNING_KEYCHAIN = Path.home() / "Library/Keychains/ykvera-signing.keychain-db"
DEFAULT_IDENTITY = "ykVera Self Signed"


def run(cmd: list[str], env: dict[str, str] | None = None) -> None:
    print("==>", " ".join(str(part) for part in cmd), flush=True)
    subprocess.run(cmd, cwd=ROOT, env=env, check=True)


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
        help=f'codesign identity (default: "{DEFAULT_IDENTITY}" when the signing keychain exists, else ad-hoc "-")',
    )
    parser.add_argument("--no-sign", action="store_true", help="skip codesign")
    args = parser.parse_args()

    identity = args.identity or os.environ.get("YKVERA_SIGN_IDENTITY")
    if not args.no_sign and not identity:
        identity = DEFAULT_IDENTITY if SIGNING_KEYCHAIN.exists() else "-"
    if not args.no_sign and identity == "-":
        print(
            "warning: signing ad-hoc: macOS asks for Input Monitoring and Network Volumes again after every rebuild.\n"
            "         Maintainers: scripts/make-signing-cert.sh creates a stable identity.",
            file=sys.stderr,
        )

    if sys.platform != "darwin":
        print("error: ykVera.app is macOS-only", file=sys.stderr)
        return 1
    swift = shutil.which("swiftc")
    if not swift:
        print("error: swiftc not found; install Xcode Command Line Tools", file=sys.stderr)
        return 1

    try:
        fuset.prepare()
    except fuset.FuseTError as exc:
        print(f"error: {exc}", file=sys.stderr)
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

    # Integration test: the real AppModel must expire the shared passphrase
    # after the configured lifetime, and restart the timer when it is edited.
    passphrase_test = build_dir / "yk-passphrase-test"
    run_quiet(
        [
            swift,
            "-O",
            "-parse-as-library",
            "-target",
            target,
            "-o",
            str(passphrase_test),
            "gui/AppModel.swift",
            "gui/HelperRunner.swift",
            "gui/YubiKeyHID.swift",
            "gui/modeltest/PassphraseIntegrationTest.swift",
            "-framework",
            "SwiftUI",
            "-framework",
            "AppKit",
            "-framework",
            "IOKit",
            "-framework",
            "Foundation",
        ]
    )
    run_quiet([str(passphrase_test)])

    # Build the helper after Swift: swiftc clears the directory containing its
    # -o path when that path is inside an app bundle.
    # Use a distinct name: macOS volumes are case-insensitive, so "ykvera" and
    # the app executable "ykVera" are the same file.
    build_env = os.environ.copy()
    build_env["CGO_ENABLED"] = "1"  # cgofuse needs cgo for the static FUSE-T link
    run(
        [
            "go",
            "build",
            "-trimpath",
            "-ldflags=-s -w",
            "-o",
            str(MACOS / "ykvera-helper"),
            "./cmd/ykvera",
        ],
        env=build_env,
    )

    icon = GUI / "AppIcon.icns"
    if not icon.exists():
        run(["swift", "scripts/make-icon.swift"])
        run([sys.executable, "scripts/make-icns.py"])
    RESOURCES.mkdir(parents=True)
    shutil.copy2(icon, RESOURCES / "AppIcon.icns")
    shutil.copy2(GUI / "Info.plist", CONTENTS / "Info.plist")
    licenses = RESOURCES / "Licenses"
    licenses.mkdir()
    for name in ("FUSE-T.txt", "LGPL-2.1.txt", "MIT-cgofuse.txt"):
        shutil.copy2(ROOT / "LICENSES" / name, licenses / name)
    shutil.copy2(ROOT / "THIRD_PARTY_NOTICES.md", RESOURCES / "THIRD_PARTY_NOTICES.md")

    if not args.no_sign:
        if identity != "-":
            print(
                "If macOS asks for the keychain password, enter it. "
                "If it asks whether codesign may use the key, choose Always Allow (not Allow)."
            )
        # Sign the helper and the app in one codesign process: it asks for the
        # key once, and the app seal is computed after the helper is final.
        # Avoid extra security/find-identity calls: each one can prompt for the
        # keychain password before codesign gets a chance to ask only once.
        try:
            run(["codesign", "--force", "--sign", identity, str(MACOS / "ykvera-helper"), str(APP)])
            run(["codesign", "--verify", "--deep", "--strict", str(APP)])
        except subprocess.CalledProcessError:
            print(
                f'error: signing failed with identity "{identity}".\n'
                f"       Check that it is in {SIGNING_KEYCHAIN} and trusted for code signing.",
                file=sys.stderr,
            )
            if identity != "-":
                print(
                    "       Or pass --identity - to sign ad-hoc; this resets the macOS permissions for ykVera.",
                    file=sys.stderr,
                )
            return 1

    print(f"Built {APP}")
    print(f"Run: open {APP}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
