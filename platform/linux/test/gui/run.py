#!/usr/bin/env python3
# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0
"""Smoke-test the GNOME app against a real udisks2, on a virtual display.

    python3 scripts/build-linux.py               # builds dist/linux/ykVera
    python3 platform/linux/test/gui/run.py

Screenshots go to dist/linux-test/shots. Like the integration tests, the
container is privileged and shares the host kernel (loop, dm-crypt).
"""
import os
import subprocess
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", "..", ".."))
HERE = os.path.dirname(os.path.abspath(__file__))


def main():
    app = os.path.join(ROOT, "dist", "linux", "ykVera")
    if not os.path.exists(app):
        sys.exit("dist/linux/ykVera is missing: run scripts/build-linux.py first")
    shots = os.path.join(ROOT, "dist", "linux-test", "shots")
    os.makedirs(shots, exist_ok=True)
    subprocess.run(["docker", "build", "-q", "-t", "ykvera-udisks-test",
                    "-f", os.path.join(os.path.dirname(HERE), "Dockerfile"), os.path.dirname(os.path.dirname(HERE))],
                   check=True, stdout=subprocess.DEVNULL)
    subprocess.run(["docker", "build", "-q", "-t", "ykvera-gui-test", HERE], check=True, stdout=subprocess.DEVNULL)
    cmd = ["docker", "run", "--rm", "--privileged",
           "-v", "/lib/modules:/lib/modules:ro", "-v", "/dev:/dev",
           "-v", os.path.dirname(app) + ":/app:ro",
           "-v", HERE + ":/smoke:ro",
           "-v", os.path.join(ROOT, "internal", "vc", "testdata") + ":/testdata:ro",
           "-v", shots + ":/out",
           "ykvera-gui-test", "sh", "/smoke/smoke.sh"]
    rc = subprocess.run(cmd).returncode
    print("screenshots:", shots)
    return rc


if __name__ == "__main__":
    sys.exit(main())
