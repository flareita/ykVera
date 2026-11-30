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

The GUI imports `ykvera/internal/windriver` through a `replace` directive and
reports the `veracrypt` service state and driver version. The Windows YubiKey
HID transport lives in `internal/yk/hid_windows.go`; the action buttons still
only log that they are not implemented. The next step is to call
`internal/winioctl` for mount/unmount from the GUI, so no separate JSON helper
is needed.
