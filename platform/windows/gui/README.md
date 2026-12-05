# ykVera Windows GUI (Win32, Go + windigo)

Native Win32 GUI in Go. No .NET, no CGo, no web view. `windigo` uses only Win32
syscalls and native common controls.

```powershell
cd platform\windows\gui
go mod tidy
go build -trimpath -ldflags "-s -w -H=windowsgui" -o ..\..\..\dist\ykVera.exe .
```

The package has a `//go:build windows` constraint and is skipped on other
hosts.

The dashboard follows the macOS layout: header with YubiKey status, status
card, action buttons, mounted-volumes list, log and footer. The actions call
`internal/windriver`, `internal/winmount` and `internal/yk` directly.

* **Mount**: derives the password from the YubiKey and mounts through the
  driver. Updates a v1 volume with a passphrase to v2 on read-write mount.
  "Use VeraCrypt password (no YubiKey)" mounts with a typed password instead
  and never changes the volume; it is off every time the dialog opens
* **Create**: writes the container, mounts it and formats it with `format.com`.
  Asks for the passphrase twice
* **Change password**: rekeys the volume with `internal/vc`. The current and
  the new access are each YubiKey or VeraCrypt password: password → YubiKey
  adopts a volume, YubiKey → password releases it after a confirmation. When
  adopting, the new passphrase offers only **None (YubiKey only)** and
  **Set new**; the field is disabled under None
* **Permissions**: service status, driver install/start, YubiKey test, restart
  as administrator
* **Mounted volumes**: drive, file and size

Mounted-volumes list:

* Unmount: button, Delete key or right-click menu
* Right-click menu: Open in Explorer, Unmount, Force unmount, Unmount all
* Double-click or Enter: open the drive in Explorer
* Files still open: the app names the programs that hold them and asks before
  forcing

ykVera adds nothing to Explorer's menus.

`theme.go` holds the palette (from `gui/YkVeraApp.swift`), the fonts and the
owner-drawn buttons. Cards are painted in `WM_PAINT`.

New volumes use exFAT or NTFS. HFS+ and APFS are not offered on Windows.
