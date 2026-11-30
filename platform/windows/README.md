# ykVera for Windows

Status: early scaffold on the `ykVera-win` branch.

## Architecture

- `gui/` — native Win32 GUI in Go, using `github.com/rodrigocfd/windigo`.
  No .NET, no CGo, no web view.
- The GUI will import the existing Go core (`internal/vc`, `internal/yk`) and a
  new `internal/winioctl` directly, so there is no JSON helper on Windows.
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

```powershell
python scripts\vendor-veracrypt-driver.py --arch x64
cd platform\windows\gui
go mod tidy
go build -trimpath -ldflags "-s -w -H=windowsgui" -o ..\..\..\dist\ykVera.exe .
```

Or:

```powershell
powershell -File scripts\build-windows.ps1 -Arch x64
```

## Driver loading (next step)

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

## Not implemented yet

- `internal/winioctl` (`MOUNT_STRUCT`, IOCTL codes, mount/unmount/list).
- Windows YubiKey HID transport.
- GUI actions, secure passphrase fields and real volume list.
- Installer/service custom action and uninstall/ownership tracking.
- Windows 10/11 x64 and ARM64 integration tests.

## Licensing

The driver is redistributed unmodified under VeraCrypt's Apache-2.0/TrueCrypt
dual license. Keep `License.txt` and `NOTICE` next to the vendored files and in
the installer. Do not use the VeraCrypt trademark in the product name; a
factual "includes the VeraCrypt driver" attribution is fine. Legal review is
recommended before distribution.
