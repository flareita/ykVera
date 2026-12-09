#!/usr/bin/env python3
# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0
"""Run the linuxmount integration tests against a real udisks2 in Docker.

The test binary is built here (no cgo) and run in a privileged container with
udisks2, udev and the system bus. The container shares the host kernel: it
loads dm_crypt from the host's /lib/modules, and the loop and dm devices it
creates are the host's, so the tests tear down everything they set up.

    python3 platform/linux/test/run.py [-run REGEXP]
"""
import argparse
import os
import subprocess
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
HERE = os.path.dirname(os.path.abspath(__file__))
IMAGE = "ykvera-udisks-test"


def main():
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("-run", help="only tests matching this regexp")
    args = ap.parse_args()

    out = os.path.join(ROOT, "dist", "linux-test")
    os.makedirs(out, exist_ok=True)
    binary = os.path.join(out, "linuxmount.test")
    env = dict(os.environ, CGO_ENABLED="0", GOOS="linux")
    subprocess.run(["go", "test", "-c", "-tags", "integration", "-o", binary, "./internal/linuxmount"],
                   cwd=ROOT, env=env, check=True)
    # Context: platform/linux, for the udev rule the install step adds.
    subprocess.run(["docker", "build", "-q", "-t", IMAGE, "-f", os.path.join(HERE, "Dockerfile"), os.path.dirname(HERE)], check=True, stdout=subprocess.DEVNULL)

    test_args = ["/test/linuxmount.test", "-test.v", "-test.count=1"]
    if args.run:
        test_args.append("-test.run=" + args.run)
    cmd = ["docker", "run", "--rm", "--privileged",
           "-v", "/lib/modules:/lib/modules:ro",
           # The kernel's /dev: new loop and dm nodes appear in it.
           "-v", "/dev:/dev",
           "-v", out + ":/test:ro",
           "-v", os.path.join(ROOT, "internal", "vc", "testdata") + ":/testdata:ro",
           "-e", "YKVERA_TESTDATA=/testdata",
           IMAGE] + test_args
    return subprocess.run(cmd).returncode


if __name__ == "__main__":
    sys.exit(main())
