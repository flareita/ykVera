#!/usr/bin/env python3
"""Build ykvera: check the toolchain, download modules, build, vet and test.

Run from anywhere:

    python3 scripts/build.py
    python3 scripts/build.py --bench
    python3 scripts/build.py --help

The script only uses the Python standard library. It never installs system
packages: if something is missing it prints the command to run.
"""

from __future__ import annotations

import argparse
import os
import platform
import re
import shutil
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
GO_MOD = ROOT / "go.mod"
DEFAULT_OUTPUT = ROOT / "ykvera"

# cgofuse looks in these directories on macOS. FUSE-T uses /usr/local/include/fuse;
# macFUSE uses /usr/local/include/osxfuse/fuse. The Homebrew prefixes are there
# for completeness.
FUSE_INCLUDE_CANDIDATES = (
    Path("/usr/local/include/fuse"),
    Path("/usr/local/include/osxfuse/fuse"),
    Path("/opt/homebrew/include/fuse"),
    Path("/opt/homebrew/include/osxfuse/fuse"),
)

FUSE_LIB_CANDIDATES = (
    Path("/usr/local/lib/libfuse-t.dylib"),
    Path("/usr/local/lib/libfuse.2.dylib"),
    Path("/usr/local/lib/libosxfuse.2.dylib"),
    Path("/opt/homebrew/lib/libfuse-t.dylib"),
    Path("/opt/homebrew/lib/libfuse.2.dylib"),
    Path("/opt/homebrew/lib/libosxfuse.2.dylib"),
)


class BuildError(Exception):
    pass


def say(msg: str) -> None:
    print(f"==> {msg}", flush=True)


def detail(msg: str) -> None:
    print(f"    {msg}", flush=True)


def run(cmd: list[str], env: dict[str, str] | None = None, capture: bool = False) -> str:
    printable = " ".join(shlex_quote(part) for part in cmd)
    detail(f"$ {printable}")
    try:
        result = subprocess.run(
            cmd,
            cwd=ROOT,
            env=env,
            text=True,
            capture_output=capture,
        )
    except FileNotFoundError:
        raise BuildError(f"command not found: {cmd[0]}") from None
    if result.returncode != 0:
        if capture:
            if result.stdout:
                print(result.stdout, end="")
            if result.stderr:
                print(result.stderr, end="", file=sys.stderr)
        raise BuildError(f"command failed with exit code {result.returncode}: {printable}")
    return result.stdout.strip() if capture else ""


def shlex_quote(s: str) -> str:
    # Small local helper so the script has no shell-quoting surprises.
    if s and all(c.isalnum() or c in "@%_+=:,./-" for c in s):
        return s
    return "'" + s.replace("'", "'\\''") + "'"


def read_required_go() -> str:
    text = GO_MOD.read_text(encoding="utf-8")
    match = re.search(r"^go\s+([0-9]+(?:\.[0-9]+){1,2})\s*$", text, re.MULTILINE)
    if not match:
        raise BuildError(f"cannot find the go directive in {GO_MOD}")
    return match.group(1)


def version_tuple(v: str) -> tuple[int, ...]:
    return tuple(int(part) for part in v.split("."))


def check_platform() -> None:
    if sys.platform != "darwin":
        raise BuildError("ykvera is macOS-only; run this script on macOS")
    machine = platform.machine()
    if machine not in ("arm64", "x86_64"):
        raise BuildError(f"unsupported architecture: {machine}")
    detail(f"macOS {platform.mac_ver()[0]} ({machine})")


def find_tool(name: str) -> str:
    path = shutil.which(name)
    if not path:
        raise BuildError(f"{name} not found in PATH")
    return path


def check_go(required: str) -> str:
    go = find_tool("go")
    raw = run([go, "version"], capture=True)
    match = re.search(r"go([0-9]+\.[0-9]+(?:\.[0-9]+)?)", raw)
    if not match:
        raise BuildError(f"cannot parse Go version: {raw}")
    installed = match.group(1)
    detail(f"Go {installed} (go.mod requires {required})")
    if version_tuple(installed) < version_tuple(required):
        raise BuildError(
            f"Go {required} or newer is required, found {installed}. "
            "Upgrade with: brew upgrade go"
        )
    return go


def check_clang() -> None:
    try:
        clang = run(["xcrun", "--find", "clang"], capture=True)
    except BuildError:
        clang = ""
    if not clang:
        clang = shutil.which("clang") or ""
    if not clang:
        raise BuildError(
            "clang not found. Install the Xcode Command Line Tools with: "
            "xcode-select --install"
        )
    detail(f"clang: {clang}")


def resolve_fuse_include(explicit: str | None) -> Path:
    if explicit:
        candidate = Path(explicit).expanduser().resolve()
        if (candidate / "fuse.h").is_file():
            return candidate
        if (candidate / "fuse" / "fuse.h").is_file():
            return candidate / "fuse"
        raise BuildError(
            f"--fuse-include {explicit}: fuse.h not found. Pass the directory "
            "that contains fuse.h, for example /usr/local/include/fuse"
        )

    for candidate in FUSE_INCLUDE_CANDIDATES:
        if (candidate / "fuse.h").is_file():
            return candidate

    raise BuildError(
        "FUSE headers not found (fuse.h). Install FUSE-T (recommended, no "
        "kernel extension):\n"
        "      brew install --cask fuse-t\n"
        "    or macFUSE:\n"
        "      brew install --cask macfuse\n"
        "    Then rerun this script. If the headers are in a custom directory, "
        "pass --fuse-include DIR."
    )


def find_fuse_library() -> Path | None:
    for candidate in FUSE_LIB_CANDIDATES:
        if candidate.exists():
            return candidate
    return None


def check_runtime_library() -> None:
    lib = find_fuse_library()
    if lib:
        detail(f"FUSE library: {lib}")
        return
    print(
        "    warning: no FUSE runtime library found. The build will work, but "
        "`ykvera mount` will fail until FUSE-T or macFUSE is installed.",
        flush=True,
    )


def build_env(fuse_include: Path, custom_include: bool) -> dict[str, str]:
    env = os.environ.copy()
    env["CGO_ENABLED"] = "1"
    if custom_include:
        current = env.get("CGO_CFLAGS", "")
        if not current:
            try:
                current = run(["go", "env", "CGO_CFLAGS"], capture=True)
            except BuildError:
                current = ""
        flags = f"{current} -I{fuse_include}".strip()
        env["CGO_CFLAGS"] = flags
        detail(f"CGO_CFLAGS={flags}")
    return env


def remove_output(path: Path) -> None:
    try:
        path.unlink()
        detail(f"removed {path}")
    except FileNotFoundError:
        pass


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(
        description="Check prerequisites, download dependencies, build, vet and test ykvera.",
    )
    parser.add_argument(
        "-o",
        "--output",
        default=str(DEFAULT_OUTPUT),
        help="output binary path (default: %(default)s)",
    )
    parser.add_argument(
        "--fuse-include",
        metavar="DIR",
        help="directory containing fuse.h (for a non-standard FUSE install)",
    )
    parser.add_argument(
        "--no-test", action="store_true", help="skip go test ./..."
    )
    parser.add_argument(
        "--no-vet", action="store_true", help="skip go vet ./..."
    )
    parser.add_argument(
        "--no-download", action="store_true", help="skip go mod download"
    )
    parser.add_argument(
        "--race", action="store_true", help="run tests with the race detector"
    )
    parser.add_argument(
        "--bench", action="store_true", help="run ./ykvera bench after the build"
    )
    parser.add_argument(
        "--clean",
        action="store_true",
        help="remove the output binary and the Go test cache before building",
    )
    args = parser.parse_args(argv)

    say("ykVera build")
    check_platform()
    required = read_required_go()
    go = check_go(required)
    check_clang()

    output = Path(args.output).expanduser()
    if not output.is_absolute():
        output = ROOT / output
    output.parent.mkdir(parents=True, exist_ok=True)

    fuse_include = resolve_fuse_include(args.fuse_include)
    detail(f"FUSE headers: {fuse_include}")
    check_runtime_library()

    # cgofuse already passes -I/usr/local/include/fuse and
    # -I/usr/local/include/osxfuse/fuse, so only override CGO_CFLAGS when the
    # user supplied a custom location.
    env = build_env(fuse_include, custom_include=args.fuse_include is not None)

    if args.clean:
        say("Cleaning")
        remove_output(output)
        run([go, "clean", "-testcache"], env=env)

    steps: list[tuple[str, list[str]]] = []
    if not args.no_download:
        steps.append(("Downloading Go modules", [go, "mod", "download"]))
        steps.append(("Verifying Go modules", [go, "mod", "verify"]))
    steps.append(
        (
            "Building ykvera",
            [
                go,
                "build",
                "-trimpath",
                "-ldflags=-s -w",
                "-o",
                str(output),
                "./cmd/ykvera",
            ],
        )
    )
    if not args.no_vet:
        steps.append(("Running go vet", [go, "vet", "./..."]))
    if not args.no_test:
        test_cmd = [go, "test"]
        if args.race:
            test_cmd.append("-race")
        test_cmd.append("./...")
        steps.append(("Running tests", test_cmd))
    if args.bench:
        steps.append(("Running ykvera bench", [str(output), "bench"]))

    total = len(steps)
    for i, (label, cmd) in enumerate(steps, start=1):
        say(f"[{i}/{total}] {label}")
        run(cmd, env=env)

    size = output.stat().st_size / 1e6
    say(f"Build OK: {output} ({size:.1f} MB)")
    if not args.bench:
        detail(f"Try: {output} bench")
    detail(f"Try: {output} -h")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main(sys.argv[1:]))
    except BuildError as exc:
        print(f"\nerror: {exc}", file=sys.stderr)
        sys.exit(1)
    except KeyboardInterrupt:
        print("\ninterrupted", file=sys.stderr)
        sys.exit(130)
