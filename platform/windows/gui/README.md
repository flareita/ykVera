# ykVera Windows GUI (Win32, Go + windigo)

Native Win32 GUI written in Go. No .NET, no CGo, no web view. `windigo` uses
only Win32 syscalls and native common controls.

```powershell
cd platform\windows\gui
go mod tidy
go build -trimpath -ldflags "-s -w -H=windowsgui" -o ..\..\..\dist\ykVera.exe .
```

On a non-Windows host the package is excluded by its `//go:build windows`
constraint.

The dashboard mirrors the macOS layout: header with YubiKey presence, status
card, the four action buttons (Create, Mount, Change password, Permissions),
mounted-volumes list, log and footer. The actions use `internal/windriver`,
`internal/winmount` and `internal/yk` directly:

- **Mount** derives the password from the YubiKey and mounts through the driver.
  A legacy v1 volume with a passphrase is updated to v2 on read-write mount.
- **Create** writes the container, mounts it and formats it with `format.com`;
  the passphrase is asked twice.
- **Change password** rekeys the volume with `internal/vc`.
- **Permissions** checks the service, offers install/start and a YubiKey test,
  and can restart the app elevated.
- **Mounted volumes** lists drive, file and size. Unmount the selected volume
  with the button, the Delete key or the right-click menu (Open in Explorer,
  Unmount, Force unmount, Unmount all); double-click or Enter opens the drive.
  When files stay open the app names the programs that hold them and asks
  before forcing.

`theme.go` holds the palette (taken from `gui/YkVeraApp.swift`), fonts and the
owner-drawn buttons; cards are painted in `WM_PAINT`.

Windows supports exFAT and NTFS for new volumes; HFS+/APFS are not usable on
Windows and are not offered.
