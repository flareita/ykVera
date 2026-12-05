# ykVera for Windows

Windows port on the `ykVera-win` branch. Release notes:
[RELEASE_NOTES.md](RELEASE_NOTES.md).

## Branch policy

The Windows port lives on its own branch. `main` is the macOS app.

- Merge `main` into `ykVera-win`, never the other way. Shared fixes in
  `internal/vc` and `internal/yk` reach Windows, Windows code stays off `main`
- Windows code stays in Windows-only paths:
  - `cmd/ykvera-win/`
  - `internal/win*`, `internal/yk/hid_windows*.go`
  - `platform/windows/`
  - `scripts/build-windows.py`, `scripts/build-installer.py`,
    `scripts/make-windows-icon.py`, `scripts/vendor-veracrypt-driver.py`
  - `third_party/veracrypt-driver/`
- The root `README.md` and `RELEASE_NOTES.md` belong to the macOS app. Windows
  docs and release notes are in this folder
- Shared files changed by the branch: `.gitignore` (Windows build output),
  `internal/yk/hid_other.go` (build tag), `internal/yk/proto.go`
  (`yk.Present`). Keep the list short. Changes to the shared core go to `main`
  first
- The GUI is a separate Go module (`platform/windows/gui/go.mod`). Its
  dependencies never enter the root `go.mod`
- Windows has its own version: `AppVersion` in the installer, `buildVersion` in
  the GUI, `VERSION` in `scripts/build-installer.py`

## Architecture

- `platform/windows/gui/`: native Win32 GUI in Go with
  `github.com/rodrigocfd/windigo`. No .NET, no CGo, no web view
- `internal/winioctl`: packed `MOUNT_STRUCT`/`MOUNT_LIST_STRUCT` encoding and
  the VeraCrypt IOCTLs (mount, unmount, list, driver version)
- `internal/windriver`: pinned driver hash check, reuse of an existing
  `veracrypt` service or install as a kernel service, start, version check
- `internal/winmount`: salt read, password derivation, drive selection, mount
  and unmount
- `internal/winformat`: `format.com` wrapper for exFAT/NTFS
- `internal/yk/hid_windows.go`: Win32 HID transport for the YubiKey OTP
  interface (CfgMgr32 enumeration, `HidD_*` feature reports)
- `scripts/vendor-veracrypt-driver.py`: downloads the pinned MSI, checks its
  SHA-256 and extracts the driver files into
  `third_party/veracrypt-driver/<arch>/` (gitignored)

The GUI calls these packages directly. There is no JSON helper on Windows.

The unmodified, signed `veracrypt.sys` runs as the kernel service `veracrypt`.
It exposes a virtual disk and Windows mounts exFAT/NTFS with its own
filesystem drivers. No kernel-mode signing is needed: IDRIX already signed the
driver. Do not edit or repackage the `.sys`. Any change invalidates the
signature.

## Pinned driver

VeraCrypt 1.26.31.

| Arch | MSI SHA-256 | `veracrypt.sys` SHA-256 |
|---|---|---|
| x64 | `6b0dbcc1d6910ec9f045689dd29172b4ae825b5fdcdae1a2d5f1e5b692782265` | `7745b5194e5b4659cf3f8dd57096a18ee4c810899dad69081168d43e3683501e` |
| arm64 | `5b1dc8286f00c147c8d18a20e3da4c3d6680bd23552d533c5c4d88a6352e8bf8` | `59b41024e549ebeb49d5caf22bb8986e43d1d2bad472ba8ac39b3f91985a418a` |

The MSI hashes match the signed `veracrypt-1.26.31-sha256sum.txt` of the
release. The extracted `.sys` files carry an embedded Authenticode signature,
so the service starts without the INF or the catalog.

## Build

Requirements: Go 1.27.1, Python 3, 7-Zip or msitools for MSI extraction
(`msiexec` on Windows as fallback).

```sh
python3 scripts/build-windows.py --arch x64
python3 scripts/build-windows.py --arch all      # x64 + arm64
```

On Windows use `python` instead of `python3`. The script vendors the pinned
driver, builds `ykVera.exe` and `ykvera-win.exe` and copies the driver, the
license texts and `THIRD_PARTY_NOTICES.md` to `dist/windows-<arch>/`.

Icon: `scripts/make-windows-icon.py` converts `gui/AppIcon.icns` into
`platform/windows/installer/ykVera.ico` and the `rsrc_windows_<arch>.syso`
resources that Go links into both executables. Run it again after changing the
macOS icon and commit the outputs.

Installer (needs Inno Setup 6.3+, see [installer/README.md](installer/README.md)):

```powershell
python scripts\build-installer.py --arch x64
```

Output: `dist\ykVera-1.1.0-<arch>-setup.exe`.

## Driver loading

Same steps as VeraCrypt's `DoDriverInstall()` (`src/Common/Dlgcode.c`):

1. Verify the `.sys` signature and pinned SHA-256
2. Copy it to `%SystemRoot%\System32\drivers\veracrypt.sys`
3. `CreateService`: type `SERVICE_KERNEL_DRIVER`, start `SERVICE_SYSTEM_START`,
   binary `System32\drivers\veracrypt.sys`
4. `StartService`
5. Open `\\.\VeraCrypt` and check `TC_IOCTL_GET_DRIVER_VERSION`
6. Mount with `TC_IOCTL_MOUNT_VOLUME`

File-hosted volumes need no INF, catalog, filter registration or reboot.
VeraCrypt's installer does the same. If VeraCrypt is already installed, ykVera
reuses its service.

## Unmount

Same steps as VeraCrypt's `UnmountVolume`:

1. Close the Explorer windows on the drive
2. Announce the drive as removed, so Explorer drops its handles
3. Dismount, retrying for about 1.5 s while files are open
4. On failure, announce the drive again

If files stay open, the Restart Manager names the programs that hold them.

## Status

- Driver download, hash check and extraction: done
- `internal/winioctl`: mount, unmount, list, version, with tests: done
- `internal/windriver`: service detection, install/start, hash check: done
- YubiKey HID transport: done, tested with a real key on x64
- `internal/winmount`: password format v2, v1 update on read-write mount and
  change-password (no extra touch), drive selection, unmount as above: done
- `cmd/ykvera-win`: `mount`, `unmount`, `list`, `status`, `create`,
  `change-password`, `show-password`, `install-driver`, `uninstall-driver`
- Driver ownership marker `%ProgramData%\ykVera\driver-owned.json`. Uninstall
  removes only a driver installed by ykVera
- Installer: `platform/windows/installer/ykVera.iss` (Inno Setup 6.3+)
- GUI: macOS look, Create, Mount, Change password, Permissions,
  mounted-volumes list, log
- Create asks for the passphrase twice and refuses to overwrite an existing
  file
- Unlock without the YubiKey: `mount -no-yubikey`, `change-password
  -no-yubikey` / `-new-no-yubikey`, and the matching GUI options. Done, as on
  macOS; not yet tested on a Windows host

Password format v2:
`hex(PBKDF2-SHA512(passphrase, "ykvera-v2" || response, 500k))`.

## Usage

```powershell
# GUI
.\dist\windows-x64\ykVera.exe

# CLI. Installing the driver (first run or install-driver) needs elevation
.\dist\windows-x64\ykvera-win.exe mount -passphrase -ro C:\vault.hc
.\dist\windows-x64\ykvera-win.exe create -size 20G -fs exfat -label Vault C:\vault.hc
.\dist\windows-x64\ykvera-win.exe change-password -passphrase C:\vault.hc
.\dist\windows-x64\ykvera-win.exe show-password -passphrase C:\vault.hc
.\dist\windows-x64\ykvera-win.exe mount -no-yubikey C:\stock-veracrypt.hc
.\dist\windows-x64\ykvera-win.exe change-password -no-yubikey C:\old.hc       # adopt
.\dist\windows-x64\ykvera-win.exe change-password -new-no-yubikey C:\vault.hc # release
.\dist\windows-x64\ykvera-win.exe list
.\dist\windows-x64\ykvera-win.exe unmount D:
.\dist\windows-x64\ykvera-win.exe status
```

- `-driver PATH`: driver to use instead of `driver\veracrypt.sys` next to the
  executable
- `-no-install`: use the running driver
- `-no-yubikey` (mount, change-password): the volume is opened with a typed
  VeraCrypt password, never with the YubiKey. Not with `-slot` or
  `-passphrase`. Use it for stock VeraCrypt volumes, or for recovery with the
  password printed by `show-password`. Add `-pim N` if the volume has a PIM.
  Keyfiles are not supported
- `-new-no-yubikey` (change-password): the volume gets a typed VeraCrypt
  password, prompted twice, and no longer needs the YubiKey. Use a long
  password: anyone who has it can open the volume

TrueCrypt volumes (TrueCrypt 6.0 and later, RIPEMD-160 or SHA-512 header key,
AES, Serpent or Twofish) cannot be mounted directly: VeraCrypt 1.26 removed
TrueCrypt mode, so the bundled driver no longer opens them. `mount
-no-yubikey` recognises them and stops before the driver. Convert one first
with `change-password -no-yubikey` (to the YubiKey) or `change-password
-no-yubikey -new-no-yubikey` (to a VeraCrypt password): only the two headers
are rewritten, in the VeraCrypt format, and the data is not touched. Copy the
file first; after the conversion TrueCrypt no longer opens it.

## Not implemented yet

- Create without elevation (`format.com` needs administrator rights)
- Windows test of Create. The "format this disk" dialog may appear before
  `format.com` runs
- Installer run and code signing on a Windows host
- Integration tests on Windows 10/11 x64 and ARM64

## Licensing

The driver is redistributed unmodified under VeraCrypt's Apache-2.0/TrueCrypt
dual license. Keep `License.txt` and `NOTICE` next to the vendored files and in
the installer. Do not use the VeraCrypt trademark in the product name. A
factual "includes the VeraCrypt driver" attribution is fine. Legal review is
recommended before distribution.
