# ykVera for Windows

ykVera for Windows creates and mounts VeraCrypt volumes that are unlocked with a YubiKey (HMAC-SHA1 challenge-response) instead of a typed password.

The volumes are ordinary VeraCrypt volumes, the same as on macOS: a volume created on one system opens on the other with the same YubiKey. Program two YubiKeys with the same secret: either key opens them, so a lost or broken key costs nothing (see [YubiKey setup](#yubikey-setup)). Stock VeraCrypt volumes can also be opened with their password, without a YubiKey (see [Opening a volume without the YubiKey](#opening-a-volume-without-the-yubikey)). The port runs on Windows 10 and 11, x64 and ARM64. For daily use, the app `ykVera.exe` is the easiest way in (see [The Windows app](#the-windows-app)).

This is the `ykVera-win` branch. The macOS app and its documentation are in the root [README](../../README.md). Release notes: [RELEASE_NOTES.md](RELEASE_NOTES.md).

## Scope

| Supported | Not supported |
|---|---|
| File-hosted volumes, including adopting existing VeraCrypt volumes | Partitions and devices, system encryption, encrypting existing plaintext in place |
| AES, Serpent or Twofish in XTS mode, PBKDF2-HMAC-SHA512 | Other ciphers and cascades, other hashes, Argon2 |
| Normal volumes with an optional PIM | Hidden volumes, keyfiles |
| exFAT and NTFS, created and mounted by Windows | HFS+ and APFS: mounted read-only only (see [Volumes from a Mac](#volumes-from-a-mac)) |
| TrueCrypt 6.0+ volumes with RIPEMD-160 or SHA-512, converted to VeraCrypt (see [TrueCrypt volumes](#truecrypt-volumes)) | Mounting TrueCrypt volumes unconverted, TrueCrypt Whirlpool, TrueCrypt before 6.0 |
| Windows 10 and 11, x64 and ARM64 | |

ykVera does not encrypt existing files in place: create a volume and copy the data into it. It can also adopt an existing VeraCrypt volume, only its headers are re-encrypted (see [Adopting an existing volume](#adopting-an-existing-volume)).

## How it works

```
salt (first 64 bytes of the volume, unencrypted)
   │  YubiKey HMAC-SHA1, slot 1 (Win32 HID feature reports)
   ▼
20-byte response
   │  no passphrase:   hex(response), 40 characters
   │  with passphrase: hex(PBKDF2-SHA512(passphrase, "ykvera-v2" || response, 500k)), 64 characters
   ▼
VeraCrypt password
   │  TC_IOCTL_MOUNT_VOLUME
   ▼
veracrypt.sys (signed by IDRIX, unmodified) ──► virtual disk
   │  Windows exFAT / NTFS driver
   ▼
X:
```

* The password is derived exactly as on macOS, so the same volume opens on both systems. The challenge is the volume's own salt, so each volume has its own password and no extra file is needed.
* The VeraCrypt driver decrypts the volume in the kernel and exposes it as a disk. Windows mounts it with its own filesystem drivers. There is no background process: the volume stays mounted until you unmount it.
* Before the driver sees a volume, ykVera opens its header in Go: it stops on TrueCrypt volumes, which the driver no longer mounts, and mounts HFS+ and APFS read-only.
* `unmount` closes the Explorer windows on the drive and retries for a moment while files are open. If files stay open, it names the programs that hold them.

## Requirements

To run ykVera, the CLI or the app:

* Windows 10 or 11, x64 or ARM64.
* The VeraCrypt 1.26.31 driver. It is bundled with ykVera and installed once, as a kernel service. If VeraCrypt is already installed, ykVera reuses its driver.
* A YubiKey with the OTP application enabled and an HMAC-SHA1 secret in slot 1 or 2. Program a second key with the same secret: it is the backup ([YubiKey setup](#yubikey-setup)). Mounting with a VeraCrypt password (`-no-yubikey`) needs no key.

To build from source you also need:

* Go 1.27.1 or newer.
* Python 3.
* 7-Zip or msitools, to extract the driver from the VeraCrypt MSI (`msiexec` on Windows as fallback).
* Inno Setup 6.3+, for the installer only.

### Permissions on Windows

* **Administrator**: needed to install or start the driver (the installer does it once) and by Create, because `format.com` needs elevation. Mount, unmount and change password work without it once the driver runs. The app's Permissions dialog shows the state and has **Restart as administrator**.
* **YubiKey**: Windows needs no special permission to talk to the YubiKey over HID.

## Build from source

```sh
python3 scripts/build-windows.py --arch x64
python3 scripts/build-windows.py --arch all      # x64 + arm64
go test ./cmd/ykvera-win ./internal/vc ./internal/yk ./internal/win...
```

On Windows use `python` instead of `python3`. The script vendors the pinned driver, builds `ykVera.exe` and `ykvera-win.exe` and copies the driver, the license texts and `THIRD_PARTY_NOTICES.md` to `dist/windows-<arch>/`.

## The Windows app

`ykVera.exe` is a native Win32 app with the same layout as the macOS app: status, **Create…**, **Mount**, **Change password…** and **Permissions…**, the mounted volumes and a log. It calls the Go packages directly: there is no helper process on Windows.

```powershell
python scripts\build-installer.py --arch x64     # dist\ykVera-1.1.0-x64-setup.exe
.\dist\windows-x64\ykVera.exe                    # or run it without installing
```

The installer copies the app, the CLI and the driver, installs the driver service, and registers `.hc`, `.tc` and `.vc` for **Open with**. Uninstalling removes the driver only if ykVera installed it. See [installer/README.md](installer/README.md).

Drag a `.hc`, `.tc` or `.vc` volume onto the open window, or choose ykVera in Explorer's **Open with**, to open the Mount dialog with the path already filled.

In the mounted-volumes list, Delete or the right-click menu unmounts, and a double-click opens the drive in Explorer. See [gui/README.md](gui/README.md) for the interface.

## For maintainers

### Branch policy

The Windows port lives on its own branch. `main` is the macOS app.

* Merge `main` into `ykVera-win`, never the other way. Shared fixes in `internal/vc` and `internal/yk` reach Windows, Windows code stays off `main`.
* Windows code stays in Windows-only paths:
  * `cmd/ykvera-win/`
  * `internal/win*`, `internal/yk/hid_windows*.go`
  * `platform/windows/`
  * `scripts/build-windows.py`, `scripts/build-installer.py`, `scripts/make-windows-icon.py`, `scripts/vendor-veracrypt-driver.py`
  * `third_party/veracrypt-driver/`
* The root `README.md` and `RELEASE_NOTES.md` belong to the macOS app. Windows docs and release notes are in this folder.
* Shared files changed by the branch: `.gitignore` (Windows build output and the vendored driver), `internal/yk/hid_other.go` (build tag), `internal/yk/proto.go` (`yk.Present`). Keep the list short. Changes to the shared core go to `main` first.
* The GUI is a separate Go module (`platform/windows/gui/go.mod`). Its dependencies never enter the root `go.mod`.
* Windows has its own version: `AppVersion` in the installer, `buildVersion` in the GUI, `VERSION` in `scripts/build-installer.py`.

### Architecture

* `platform/windows/gui/`: native Win32 GUI in Go with `github.com/rodrigocfd/windigo`. No .NET, no CGo, no web view.
* `internal/winioctl`: packed `MOUNT_STRUCT`/`MOUNT_LIST_STRUCT` encoding and the VeraCrypt IOCTLs (mount, unmount, list, driver version).
* `internal/windriver`: pinned driver hash check, reuse of an existing `veracrypt` service or install as a kernel service, start, version check.
* `internal/winmount`: salt read, password derivation, header checks before the driver (TrueCrypt, macOS filesystems), drive selection, mount and unmount.
* `internal/winformat`: `format.com` wrapper for exFAT and NTFS.
* `internal/yk/hid_windows.go`: Win32 HID transport for the YubiKey OTP interface (SetupAPI enumeration, `HidD_*` feature reports).
* `scripts/vendor-veracrypt-driver.py`: downloads the pinned MSI, checks its SHA-256 and extracts the driver files into `third_party/veracrypt-driver/<arch>/` (not tracked by git).

The unmodified, signed `veracrypt.sys` runs as the kernel service `veracrypt`. No kernel-mode signing is needed: IDRIX already signed the driver. Do not edit or repackage the `.sys`: any change invalidates the signature.

### Pinned driver

VeraCrypt 1.26.31.

| Arch | MSI SHA-256 | `veracrypt.sys` SHA-256 |
|---|---|---|
| x64 | `6b0dbcc1d6910ec9f045689dd29172b4ae825b5fdcdae1a2d5f1e5b692782265` | `7745b5194e5b4659cf3f8dd57096a18ee4c810899dad69081168d43e3683501e` |
| arm64 | `5b1dc8286f00c147c8d18a20e3da4c3d6680bd23552d533c5c4d88a6352e8bf8` | `59b41024e549ebeb49d5caf22bb8986e43d1d2bad472ba8ac39b3f91985a418a` |

The MSI hashes match the signed `veracrypt-1.26.31-sha256sum.txt` of the release. The extracted `.sys` files carry an embedded Authenticode signature, so the service starts without the INF or the catalog.

### Driver loading

Same steps as VeraCrypt's `DoDriverInstall()` (`src/Common/Dlgcode.c`):

1. Verify the `.sys` signature and pinned SHA-256.
2. Copy it to `%SystemRoot%\System32\drivers\veracrypt.sys`.
3. `CreateService`: type `SERVICE_KERNEL_DRIVER`, start `SERVICE_SYSTEM_START`, binary `System32\drivers\veracrypt.sys`.
4. `StartService`.
5. Open `\\.\VeraCrypt` and check `TC_IOCTL_GET_DRIVER_VERSION`.
6. Mount with `TC_IOCTL_MOUNT_VOLUME`.

File-hosted volumes need no INF, catalog, filter registration or reboot. VeraCrypt's installer does the same. The ownership marker `%ProgramData%\ykVera\driver-owned.json` records a driver installed by ykVera, so uninstalling never removes VeraCrypt's own driver.

### Unmount

Same steps as VeraCrypt's `UnmountVolume`:

1. Close the Explorer windows on the drive.
2. Announce the drive as removed, so Explorer drops its handles.
3. Dismount, retrying for about 1.5 s while files are open.
4. On failure, announce the drive again.

If files stay open, the Restart Manager names the programs that hold them.

### Icon

`scripts/make-windows-icon.py` converts `gui/AppIcon.icns` into `platform/windows/installer/ykVera.ico` and the `rsrc_windows_<arch>.syso` resources that Go links into both executables. Run it again after changing the macOS icon and commit the outputs.

## YubiKey setup

The setup is the same as on macOS, see the root [README](../../README.md#yubikey-setup) for the details and the reasons. `ykman` (YubiKey Manager CLI) runs on Windows too; the commands below are for PowerShell.

A volume's password depends on the secret in the key's slot. **Program two YubiKeys with the same secret**: either one opens every volume, and a lost or broken key costs nothing. If the only key is lost, the volumes are lost too, unless you saved a password for stock VeraCrypt offline.

* Do **not** run `ykman otp chalresp --generate` on the second key: it creates a different secret, and the backup will not open volumes created with the first key.
* Do **not** run the programming command twice with the same key plugged in: it only overwrites the first key, and you still have no backup.

Generate the secret, then program YubiKey 1:

```powershell
$b = [byte[]]::new(20); [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b)
$SECRET = ($b | ForEach-Object { $_.ToString('x2') }) -join ''
ykman otp chalresp --touch 1 $SECRET
```

Keep this window open. **Unplug YubiKey 1, plug in YubiKey 2**, and run the **same** `ykman` command again with the **same** `$SECRET`.

Verify that both keys give the same response, once with each key inserted:

```powershell
ykman otp calculate 1 ('00' * 64)
```

When they match, clear the secret (`Remove-Variable SECRET, b`), or write it down and keep it offline if you want to program a spare later. Use `--touch`: without it, any program that can access the key's HID interface can unlock a volume without you touching the key.

## Usage

Installing the driver (first run or `install-driver`) and `create` need an elevated console.

```powershell
ykvera-win create -size 20G -fs exfat -label Vault C:\vault.hc   # touch the key when asked
ykvera-win mount C:\vault.hc                                      # → first free drive letter
ykvera-win change-password C:\vault.hc                            # new passphrase or PIM, new salt
ykvera-win list
ykvera-win unmount D:
ykvera-win mount -no-yubikey C:\old.hc                            # stock VeraCrypt volume, typed password
ykvera-win status                                                 # driver service and version
```

Aliases: `passwd` and `change` for `change-password`, `password` and `display-password` for `show-password`, `ls` for `list`.

Flags shared by `create`, `mount` and `change-password`:

* `-slot 1|2`: YubiKey slot (default 1).
* `-passphrase[=VALUE]`: add a second factor. With no value you are prompted, and `create` asks twice. **Recommended**: if the key is stolen, the passphrase is what still protects the volume. A value on the command line is visible to other processes and in the shell history, so prefer the prompt.
* `-pim N`: VeraCrypt PIM (default 0).
* `-driver PATH`: driver to use instead of `driver\veracrypt.sys` next to the executable (not `change-password`).
* `-no-install`: use the running driver, do not install or start it (not `change-password`).

`create`:

* `-size N`: volume size such as `500M` or `20G` (required).
* `-cipher aes|serpent|twofish` (default `aes`).
* `-fs exfat|ntfs` (default `exfat`). exFAT also works on macOS and Linux, so use it for volumes you share.
* `-label NAME` (default `YKVERA`).
* `-quick`: skip filling the volume with encrypted zeros. Faster, but the unused space stays visibly zero.
* `-no-format`: create only the encrypted container.

`mount`:

* `-ro`: read-only.
* `-drive D`: drive letter (default: the first free one).
* `-label NAME`: volume label.
* `-backup`: open with the backup header.
* `-no-yubikey`: unlock with a typed VeraCrypt password instead of the YubiKey (see [Opening a volume without the YubiKey](#opening-a-volume-without-the-yubikey)). It cannot be combined with `-slot` or `-passphrase`.

`change-password`:

* `-passphrase`: the current passphrase, prompted. It is kept unless you choose otherwise.
* `-new-passphrase`: set a new passphrase (prompted twice).
* `-no-new-passphrase`: remove the passphrase.
* `-new-pim N`: new PIM (default: keep the current one).
* `-no-yubikey`: the current password is a typed VeraCrypt password, prompted, not the YubiKey. This is how you adopt an existing volume.
* `-old-password-stdin`: like `-no-yubikey`, but read the current password from stdin.
* `-new-no-yubikey`: set a typed VeraCrypt password (prompted twice) instead of the YubiKey. The volume no longer needs the key (see [Releasing a volume](#releasing-a-volume)).

`unmount` takes a drive letter and `-force` to dismount even when files are open. `install-driver` and `uninstall-driver` manage the driver service, `hid-diagnose` lists the YubiKey HID interfaces.

## Changing the password

`ykvera-win change-password` generates a new salt, derives the new password from the YubiKey (plus the passphrase, if any) and rewrites the primary and backup headers. The master key and the data do not change, so it is fast. The volume must be unmounted. Volumes of ykVera 1.0.0 and 1.0.1 with a passphrase are updated to password format v2 on the way, and also on the first read-write mount (see [Password format](../../README.md#password-format)).

Do not change the password with stock VeraCrypt: it picks its own salt, and the YubiKey password would no longer open the volume.

## Adopting an existing volume

`change-password -no-yubikey` (or `-old-password-stdin`) adopts a VeraCrypt volume that uses a supported cipher and KDF. The data is not touched: only the headers are re-encrypted, with a new salt and the YubiKey password. In the app, choose **VeraCrypt password** as the current access and **YubiKey** as the new one. The new passphrase then has only two choices, **None (YubiKey only)** and **Set new**: a passphrase typed while **None** is selected is ignored, so choose **Set new** if you want one.

```powershell
ykvera-win change-password -no-yubikey C:\old.hc    # prompts for the current password
```

From then on, `ykvera-win mount C:\old.hc` unlocks it with the YubiKey. If the volume uses an unsupported cipher or KDF, adoption fails and the volume is left unchanged.

## TrueCrypt volumes

ykVera reads TrueCrypt 6.0 and later volumes whose header key uses RIPEMD-160 (TrueCrypt's default) or SHA-512, with AES, Serpent or Twofish. TrueCrypt has no PIM: leave `-pim` at 0.

Unlike on macOS, they cannot be mounted unconverted: VeraCrypt 1.26 removed TrueCrypt mode, so the bundled driver no longer opens them. `mount` recognises them and stops with an explanation instead of a wrong-password error.

* `change-password -no-yubikey` converts the volume to VeraCrypt while adopting it: both headers are rewritten in the VeraCrypt format (SHA-512, 500000 iterations or the `-new-pim`), the data is not touched.
* `change-password -no-yubikey -new-no-yubikey` converts it and keeps a typed password instead of the YubiKey.

Copy the volume file before converting it: after the conversion TrueCrypt no longer opens it, stock VeraCrypt does. Whirlpool, cascades and volumes from TrueCrypt before 6.0 are not supported.

## Releasing a volume

`change-password -new-no-yubikey` does the opposite of adopting: the volume gets a typed VeraCrypt password, with a new salt, and no longer needs the YubiKey. Stock VeraCrypt and `ykvera-win mount -no-yubikey` open it. In the app, choose **VeraCrypt password** as the new access and confirm. Use a long password: anyone who has it can open the volume.

```powershell
ykvera-win change-password -passphrase -new-no-yubikey C:\vault.hc   # -passphrase only if the volume has one
```

## Opening a volume without the YubiKey

`ykvera-win mount -no-yubikey vol.hc` asks for a VeraCrypt password and never uses the YubiKey. In the app, tick **Use VeraCrypt password (no YubiKey)** in the Mount dialog; the option is off again the next time the dialog opens. The volume is not changed. Use it for:

* stock VeraCrypt volumes. Keyfiles are not supported;
* recovery: if no YubiKey can be used, the password printed by `show-password` (below) opens the volume in ykVera too.

Add `-pim N` if the volume has a PIM. A wrong password fails with a hint that the volume may need the YubiKey.

## Opening a volume with stock VeraCrypt

The backup is a second YubiKey with the same secret (see [YubiKey setup](#yubikey-setup)). A saved password for stock VeraCrypt covers the case where neither key can be used.

`ykvera-win show-password vol.hc` prints the password to type into stock VeraCrypt: 40 characters, or 64 if the volume has a passphrase (add `-passphrase`; add `-pim N` only if you changed the PIM). Save the PIM with the password, stock VeraCrypt asks for both. The command is CLI-only, runs only in an interactive console, asks for an explicit `REVEAL` confirmation, and needs the YubiKey. Clear the console when you are done and do not redirect the output to a file.

## Volumes from a Mac

Volumes formatted on a Mac with HFS+ or APFS are mounted read-only, with a warning. Windows cannot read these filesystems, sees the drive as RAW and may offer to format it: choose **Cancel**. Read-only keeps a click on Format from erasing the volume. ykVera recognises them before the driver mounts the volume, whether it is unlocked with the YubiKey or a password, if the filesystem starts at the beginning of the volume as macOS creates it.

Use exFAT for volumes shared between macOS and Windows: it is the default on both.

## Security notes

* Use a passphrase on important volumes. The YubiKey is only a possession factor: if the key is stolen and the volume has no passphrase, whoever has the key and the volume can decrypt it. Use a strong passphrase, the KDF slows guessing but does not rescue a short one.
* The secret stored in the YubiKey is what unlocks the volume. Program a second YubiKey with the same secret, and keep any written copy of the secret offline.
* A password printed for stock VeraCrypt, or set with `-new-no-yubikey`, opens the volume by itself, without the YubiKey. Keep it offline, and use a long one: ykVera warns below 20 characters, as VeraCrypt does.
* Use `--touch` (see [YubiKey setup](#yubikey-setup)).
* The decryption runs in `veracrypt.sys`, kernel code signed by IDRIX. ykVera loads only the pinned version and checks its hash before installing it.
* A mounted volume stays mounted until you unmount it. There is no automatic unmount on sleep or screen lock yet.
* XTS does not authenticate data. Someone with write access to the volume file can move or copy sectors without being detected. VeraCrypt has the same property.

## Status

Done:

* Driver download, hash check and extraction; driver service detection, install and start; ownership marker for uninstall.
* YubiKey HID transport, tested with a real key on x64.
* Mount, unmount, list, status, create, change password, show password, install and uninstall driver, from the CLI and the app.
* Password format v2 and the automatic update of v1 volumes, without an extra touch.
* Unlock without the YubiKey, adoption and release, TrueCrypt conversion, read-only mount of HFS+ and APFS.
* Installer: `platform/windows/installer/ykVera.iss` (Inno Setup 6.3+).

Not implemented or not tested yet:

* Create without elevation (`format.com` needs administrator rights).
* Windows test of Create. The "format this disk" dialog may appear before `format.com` runs.
* Windows test of unlocking without the YubiKey, TrueCrypt conversion and the HFS+/APFS read-only mount.
* Installer run and code signing on a Windows host.
* Integration tests on Windows 10/11 x64 and ARM64.

## Tests

On Windows run `go test ./cmd/ykvera-win ./internal/vc ./internal/yk ./internal/win...`: `cmd/ykvera` and `internal/mount` are the macOS CLI and FUSE code and do not build there. The `internal/vc`, `internal/yk` and `internal/win*` tests also run on macOS and Linux. Besides the shared tests listed in the root [README](../../README.md#tests), the Windows tests cover:

* the IOCTL codes, the packed mount structure against VeraCrypt's offsets and the mounted-volume list (`internal/winioctl`),
* the pinned driver hashes per architecture and the file hash check (`internal/windriver`),
* mount and unmount through a fake driver: password formats and the v1 update, drive selection, unmount retries, the TrueCrypt refusal with real TrueCrypt volumes, the read-only mount of HFS+ and APFS (`internal/winmount`),
* the `-passphrase` flag parsing (`cmd/ykvera-win`, Windows only).

`GOOS=windows go vet ./cmd/ykvera-win ./internal/...` and `go vet ./...` in `platform/windows/gui` check the Windows code from another system.

## Layout

```
cmd/ykvera-win               Windows CLI
platform/windows/gui         ykVera.exe: Win32 GUI (separate Go module)
platform/windows/installer   Inno Setup script and icon
internal/winioctl            VeraCrypt driver structures and IOCTLs
internal/windriver           driver service install, start and hash check
internal/winmount            mount, unmount, header checks before the driver
internal/winformat           format.com wrapper
internal/yk                  YubiKey HMAC-SHA1 challenge-response (Win32 HID on Windows)
internal/vc                  VeraCrypt and TrueCrypt header formats, rekey (shared with macOS)
third_party/veracrypt-driver vendored driver (not tracked by git, except its README)
scripts/                     build-windows.py, build-installer.py, vendor-veracrypt-driver.py, make-windows-icon.py
```

## License

ykVera is licensed under the Apache License, Version 2.0, see `LICENSE` and `NOTICE`. Third-party components are documented in `THIRD_PARTY_NOTICES.md` and in this folder's `THIRD_PARTY_NOTICES.md`.

The driver is redistributed unmodified under VeraCrypt's Apache-2.0/TrueCrypt dual license. Keep `License.txt` and `NOTICE` next to the vendored files and in the installer. Do not use the VeraCrypt trademark in the product name. A factual "includes the VeraCrypt driver" attribution is fine. Legal review is recommended before distribution.

VeraCrypt and TrueCrypt are trademarks of their respective owners. ykVera is not affiliated with, endorsed by, or sponsored by IDRIX, AM Crypto, or the VeraCrypt and TrueCrypt projects.
