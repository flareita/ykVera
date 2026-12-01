# ykVera for Windows

Status: Windows port on the `ykVera-win` branch. Release notes:
[RELEASE_NOTES.md](RELEASE_NOTES.md).

## Branch policy

The Windows port lives on its own branch; `main` is the macOS app.

- Merge `main` into `ykVera-win`, never the other way, so shared fixes in
  `internal/vc` and `internal/yk` reach Windows without Windows code reaching
  `main`.
- Windows code stays in Windows-only paths: `cmd/ykvera-win/`,
  `internal/win*`, `internal/yk/hid_windows*.go`, `platform/windows/`,
  `scripts/*windows*`, `scripts/build-installer.py`,
  `scripts/vendor-veracrypt-driver.py`, `third_party/veracrypt-driver/`.
- Do not edit the root `README.md` or `RELEASE_NOTES.md` here: they belong to
  the macOS app. Windows docs and release notes are in this folder.
- The branch changes only three shared files: `.gitignore` (Windows build
  output), `internal/yk/hid_other.go` (build tag) and `internal/yk/proto.go`
  (`yk.Present`). Keep it that way; a change to the shared core belongs on
  `main` first.
- The Windows GUI is a separate Go module (`platform/windows/gui/go.mod`), so
  its dependencies never enter the root `go.mod`.
- Windows has its own version (`AppVersion` in the installer,
  `buildVersion` in the GUI, `VERSION` in `scripts/build-installer.py`).

## Architecture

- `gui/` — native Win32 GUI in Go, using `github.com/rodrigocfd/windigo`.
  No .NET, no CGo, no web view.
- `internal/winioctl` — packed `MOUNT_STRUCT`/`MOUNT_LIST_STRUCT` encoding and
  the VeraCrypt IOCTLs (mount, unmount, list, driver version).
- `internal/windriver` — verifies the pinned driver hash, reuses an existing
  `veracrypt` service or installs the driver as a kernel service, starts it and
  checks its version.
- `internal/yk/hid_windows.go` — pure Win32 HID transport for the YubiKey OTP
  interface (CfgMgr32 enumeration, `HidD_*` feature reports).
- The GUI imports those packages directly; there is no JSON helper on Windows.
- The unmodified, signed `veracrypt.sys` is installed as a kernel service named
  `veracrypt`. It exposes a virtual disk; Windows mounts exFAT/NTFS with its own
  filesystem drivers.
- `scripts/vendor-veracrypt-driver.py` downloads the pinned official MSI,
  verifies its SHA-256, extracts `veracrypt.sys`, `veracrypt.cat`,
  `veracrypt.inf`, `License.txt` and `NOTICE` into
  `third_party/veracrypt-driver/<arch>/` (gitignored).

No kernel-mode signing is required for ykVera: the driver is already signed by
IDRIX. Do not edit or repackage the `.sys`; changing it invalidates its
signature.

## Pinned driver

VeraCrypt 1.26.31.

| Arch | MSI SHA-256 | `veracrypt.sys` SHA-256 |
|---|---|---|
| x64 | `6b0dbcc1d6910ec9f045689dd29172b4ae825b5fdcdae1a2d5f1e5b692782265` | `7745b5194e5b4659cf3f8dd57096a18ee4c810899dad69081168d43e3683501e` |
| arm64 | `5b1dc8286f00c147c8d18a20e3da4c3d6680bd23552d533c5c4d88a6352e8bf8` | `59b41024e549ebeb49d5caf22bb8986e43d1d2bad472ba8ac39b3f91985a418a` |

The MSI hashes match the signed `veracrypt-1.26.31-sha256sum.txt` published with
the release. The extracted `.sys` files have embedded Authenticode signatures,
so the service can start without installing the INF or catalog.

## Build

Prerequisites: Go 1.27.1, Python 3, and 7-Zip or msitools for MSI extraction
(on Windows, `msiexec` is a fallback).

Cross-platform (any OS with Go):

```sh
python3 scripts/build-windows.py --arch x64
python3 scripts/build-windows.py --arch all      # x64 + arm64
```

Windows PowerShell:

```powershell
powershell -File scripts\build-windows.ps1 -Arch x64
```

Both scripts vendor the pinned driver, build `ykVera.exe` and
`ykvera-win.exe`, and stage the driver plus its license notices under
`dist\windows-<arch>\`.

With Inno Setup 6.3+ installed, build the installer with:

```powershell
python scripts\build-installer.py --arch x64
```

or add `--installer` / `-Installer` to the build scripts. The result is
`dist\ykVera-1.0.0-<arch>-setup.exe`.

## Driver loading

Mirror VeraCrypt's `DoDriverInstall()` (`src/Common/Dlgcode.c`):

1. verify the `.sys` signature and pinned SHA-256;
2. copy it to `%SystemRoot%\System32\drivers\veracrypt.sys`;
3. `CreateService` with type `SERVICE_KERNEL_DRIVER`, start
   `SERVICE_SYSTEM_START`, binary `System32\drivers\veracrypt.sys`;
4. `StartService`;
5. open `\\.\VeraCrypt` and check `TC_IOCTL_GET_DRIVER_VERSION`;
6. mount with `TC_IOCTL_MOUNT_VOLUME`.

No INF, catalog, filter registration or reboot is needed for file-hosted
volumes; VeraCrypt's own installer does the same. If VeraCrypt is already
installed, reuse its service and version instead of replacing it.

## Current status

- Pinned driver download, hash verification and extraction: done.
- `internal/winioctl`: mount/unmount/list/version encoding and tests: done.
- `internal/windriver`: service detection, install/start, pinned hash check: done.
- `internal/yk` Windows HID transport: done (compile-checked, not yet tested on hardware).
- `internal/winmount`: salt read, password format v2, legacy v1 detection and
  automatic header update on read-write mount, drive selection and IOCTL bridge: done.
- `internal/winformat`: `format.com` wrapper for exFAT/NTFS.
- `cmd/ykvera-win`: `mount`, `unmount`, `list`, `status`, `create`,
  `change-password`, `show-password`, `install-driver`, `uninstall-driver`.
- Driver ownership marker: `%ProgramData%\ykVera\driver-owned.json`; uninstall removes only a driver installed by ykVera.
- `platform/windows/installer/ykVera.iss`: Inno Setup 6.3+ installer.
- Password format v2: `hex(PBKDF2-SHA512(passphrase, "ykvera-v2" || response, 500k))`; Create asks for the passphrase twice and refuses to overwrite an existing file.
- Legacy v1 volumes with a passphrase are updated to v2 on read-write mount or
  change-password, without an extra YubiKey touch.
- GUI: native Win32 dashboard with the macOS look and the four macOS actions
  (Create, Mount, Change password, Permissions), modal sheets, mounted-volumes
  list and log.
- Unmount follows VeraCrypt's `UnmountVolume`: it closes the Explorer windows
  on the drive, announces the drive as removed so Explorer drops its handles,
  retries for about 1.5 s while files are open and announces the drive again
  if the dismount fails. When files stay open, the Restart Manager names the
  programs that hold them.

## Usage

```powershell
# GUI
.\dist\windows-x64\ykVera.exe

# CLI: elevated, first run installs/starts the pinned driver
.\dist\windows-x64\ykvera-win.exe mount -passphrase -ro C:\vault.hc
.\dist\windows-x64\ykvera-win.exe create -size 20G -fs exfat -label Vault C:\vault.hc
.\dist\windows-x64\ykvera-win.exe change-password -passphrase C:\vault.hc
.\dist\windows-x64\ykvera-win.exe show-password -passphrase C:\vault.hc
.\dist\windows-x64\ykvera-win.exe list
.\dist\windows-x64\ykvera-win.exe unmount D:
.\dist\windows-x64\ykvera-win.exe status
```

`-driver PATH` overrides the default `driver\veracrypt.sys` lookup next to the
executable; `-no-install` uses an already running driver.

## Not implemented yet

- Volumes with a plain password and no YubiKey.
- Create without elevation: `format.com` needs administrator rights.
- Formatting a new volume uses `format.com` after mounting it through the driver,
  so it needs a Windows test; the unformatted-volume dialog may appear first.
- Installer execution and code signing on a Windows host.
- Windows 10/11 x64 and ARM64 integration tests with real YubiKeys and volumes.

## Licensing

The driver is redistributed unmodified under VeraCrypt's Apache-2.0/TrueCrypt
dual license. Keep `License.txt` and `NOTICE` next to the vendored files and in
the installer. Do not use the VeraCrypt trademark in the product name; a
factual "includes the VeraCrypt driver" attribution is fine. Legal review is
recommended before distribution.
