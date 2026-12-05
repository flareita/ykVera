# ykVera for Windows: release notes

Windows port only. The macOS release notes are in the root `RELEASE_NOTES.md`
on `main`.

## 1.1.0

### Unlock without the YubiKey

Ported from the macOS 1.1.0 changes.

* **Mount** has a "Use VeraCrypt password (no YubiKey)" option, and the CLI
  has `ykvera-win mount -no-yubikey`. It opens:
  * stock VeraCrypt volumes;
  * a ykVera volume whose key is lost, using the password saved from
    `ykvera-win show-password`.

  The volume is never changed. The option is off every time the Mount dialog
  opens. Switching it clears the field, so the typed password is never mixed
  with the YubiKey passphrase.
* **Change password** has a choice for the current and the new access:
  YubiKey or VeraCrypt password.
  * VeraCrypt password → YubiKey adopts an existing volume, as
    `-old-password-stdin` already did from the CLI.
  * YubiKey → VeraCrypt password releases a volume, so it no longer needs the
    key. This needs an explicit confirmation, and passwords shorter than 20
    characters get VeraCrypt's warning.
  * The CLI has `change-password -no-yubikey` and `-new-no-yubikey`.
    `-old-password-stdin` still works.
* New volumes always use the YubiKey.
* A rejected VeraCrypt password hints that the volume may need the YubiKey.

### TrueCrypt volumes

* Change password converts TrueCrypt 6.0+ volumes (RIPEMD-160 or SHA-512,
  AES, Serpent or Twofish) to VeraCrypt while adopting or re-keying them. Only
  the headers are rewritten; copy the file first.
* Unlike on macOS, they cannot be mounted unconverted: the VeraCrypt 1.26
  driver has no TrueCrypt mode. Mount recognises them and says how to convert
  them instead of failing with a wrong-password error.

### macOS filesystems

* Volumes that hold HFS+ or APFS are mounted read-only, with a warning.
  Windows cannot read them and may offer to format the drive: choose Cancel.
  Read-only keeps that click from erasing the volume. Use exFAT for volumes
  shared with a Mac.

## 1.0.0-beta

First public test release. Not yet tested on every Windows version: use test
volumes or keep a backup.

### Features

* Native Win32 app with the macOS look: Create, Mount, Change password,
  Permissions, mounted-volumes list, log
* Unmodified, signed VeraCrypt 1.26.31 driver. The installer sets it up once.
  Mount and unmount need no administrator rights
* Password format v2. v1 volumes are updated on read-write mount
* Mounted-volumes list: double-click opens the volume in Explorer. Unmount
  with the button, the Delete key or the list's right-click menu (also
  Unmount all). No ykVera entry in Explorer's menus
* Unmount closes the Explorer windows on the drive and waits briefly for
  programs to release it. If files stay open, it names the programs before
  offering to force
* Same icon as the macOS app, in the app, the installer and the shortcuts
* About ykVera: window menu (Alt+Space) or the version in the header
* CLI `ykvera-win`: mount, unmount, list, status, create, change-password,
  show-password, install-driver, uninstall-driver

### Fixes since the first test builds

* Mount and Create always picked drive A:, so a second volume failed with
  "drive not found". They now use the first free letter from C:
* Create no longer fails when Windows opens the new drive right after
  formatting

### Known limits

* Create needs administrator rights (`format.com`)
* Volumes with a plain password and no YubiKey are not supported yet (added
  in 1.1.0)
