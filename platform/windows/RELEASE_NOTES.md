# ykVera for Windows: release notes

Windows port only. The macOS release notes are in the root `RELEASE_NOTES.md`
on `main`.

## 1.0.0-beta

First public test release. Not yet tested on every Windows version: use test
volumes or keep a backup.

### Features

- Native Win32 app with the macOS look: Create, Mount, Change password,
  Permissions, mounted-volumes list, log
- Unmodified, signed VeraCrypt 1.26.31 driver. The installer sets it up once.
  Mount and unmount need no administrator rights
- Password format v2. v1 volumes are updated on read-write mount
- Mounted-volumes list: double-click opens the volume in Explorer. Unmount
  with the button, the Delete key or the list's right-click menu (also
  Unmount all). No ykVera entry in Explorer's menus
- Unmount closes the Explorer windows on the drive and waits briefly for
  programs to release it. If files stay open, it names the programs before
  offering to force
- Same icon as the macOS app, in the app, the installer and the shortcuts
- About ykVera: window menu (Alt+Space) or the version in the header
- CLI `ykvera-win`: mount, unmount, list, status, create, change-password,
  show-password, install-driver, uninstall-driver

### Fixes since the first test builds

- Mount and Create always picked drive A:, so a second volume failed with
  "drive not found". They now use the first free letter from C:
- Create no longer fails when Windows opens the new drive right after
  formatting

### Known limits

- Create needs administrator rights (`format.com`)
- Volumes with a plain password and no YubiKey are not supported yet
