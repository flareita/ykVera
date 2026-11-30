# Windows installer

`ykVera.iss` is an Inno Setup 6.3+ script. It installs:

- `ykVera.exe` (native Win32 GUI);
- `ykvera-win.exe` (CLI);
- the pinned `driver\veracrypt.sys`, `License.txt` and `NOTICE`;
- an optional desktop shortcut.

The installer runs elevated, then calls:

```text
ykvera-win.exe install-driver -driver "<app>\driver\veracrypt.sys"
```

`install-driver` reuses an existing VeraCrypt service; otherwise it copies the
verified driver, creates the kernel service and writes an ownership marker under
`%ProgramData%\ykVera\driver-owned.json`.

Uninstall calls `ykvera-win.exe uninstall-driver`, which removes the service and
driver **only when ykVera installed them**. A pre-existing VeraCrypt driver is
left untouched.

## Build

Build the payload first:

```powershell
python scripts\build-windows.py --arch x64
```

Then compile the installer with Inno Setup 6.3+:

```powershell
iscc /DSourceDir="..\..\dist\windows-x64" /DArch=x64 platform\windows\installer\ykVera.iss
```

For ARM64:

```powershell
python scripts\build-windows.py --arch arm64
iscc /DSourceDir="..\..\dist\windows-arm64" /DArch=arm64 platform\windows\installer\ykVera.iss
```

The resulting `ykVera-1.0.0-<arch>-setup.exe` is written to `dist\`.
Sign the installer with Authenticode before distribution; the bundled driver is
already signed by IDRIX and must not be modified.
