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

The GUI currently probes for `System32\drivers\veracrypt.sys` and for a
`ykvera-helper.exe` next to the executable. The action buttons only log that
they are not implemented yet. The next step is to import the Go core
(`internal/vc`, `internal/yk`, `internal/winioctl`) and call it directly, so no
separate JSON helper is needed on Windows.
