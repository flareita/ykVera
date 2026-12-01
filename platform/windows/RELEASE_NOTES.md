# ykVera for Windows: release notes

These notes cover the Windows port only. The macOS app has its own notes in
the root `RELEASE_NOTES.md` on `main`.

## 1.0.0 (unreleased)

### Features

- Native Win32 app with the macOS look: Create, Mount, Change password,
  Permissions, mounted-volumes list and log.
- Uses the unmodified, signed VeraCrypt 1.26.31 driver; the installer sets it
  up once, later starts need no administrator rights to mount and unmount.
- Password format v2, with automatic update of v1 volumes on read-write mount.
- Mounted volumes: open in Explorer with a double-click, unmount with the
  button, the Delete key or the right-click menu, Unmount all.
- Unmount closes the Explorer windows on the drive and waits briefly for
  programs to release it; when files stay open it names the programs that
  hold them before offering to force.
- CLI `ykvera-win`: mount, unmount, list, status, create, change-password,
  show-password, install-driver, uninstall-driver.

### Fixes since the first test builds

- Mount and Create picked drive A: every time, so a second volume failed with
  "drive not found"; they now use the first free letter from C:.
- Create no longer fails when Windows opens the new drive right after
  formatting.

### Known limits

- Create needs administrator rights (`format.com`).
- Volumes with a plain password and no YubiKey are not supported yet.
