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

The dedicated script builds the payload and the installer:

```powershell
python scripts\build-installer.py --arch x64
```

From WSL, with the repo under `/mnt/c`:

```bash
python3 scripts/build-installer.py --arch x64
```

It needs Inno Setup 6.3+ (install it from <https://jrsoftware.org/isdl.php>).
If the repo is in the WSL filesystem, build the payload here, copy
`dist/windows-x64` to Windows, and run the script there.

Manual steps:

```powershell
python scripts\build-windows.py --arch x64
```

Then compile the installer:

```powershell
iscc /DSourceDir="C:\path\to\ykVera\dist\windows-x64" /DArch=x64 "C:\path\to\ykVera\platform\windows\installer\ykVera.iss"
```

For ARM64:

```powershell
python scripts\build-windows.py --arch arm64
iscc /DSourceDir="C:\path\to\ykVera\dist\windows-arm64" /DArch=arm64 "C:\path\to\ykVera\platform\windows\installer\ykVera.iss"
```

Or let the build script do it on Windows:

```powershell
powershell -File scripts\build-windows.ps1 -Arch x64 -Installer
```

The resulting `ykVera-1.0.0-<arch>-setup.exe` is written to `dist\`.

If the payload is built in WSL, copy `dist\windows-x64` to a Windows path
before running `ISCC`, or run `ISCC.exe` from WSL using Windows paths under
`/mnt/c/...`.
Sign the installer with Authenticode before distribution; the bundled driver is
already signed by IDRIX and must not be modified.
