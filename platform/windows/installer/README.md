# Windows installer

`ykVera.iss` is an Inno Setup 6.3+ script. It installs:

- `ykVera.exe`: native Win32 GUI
- `ykvera-win.exe`: CLI
- `driver\veracrypt.sys`, `License.txt`, `NOTICE`: pinned VeraCrypt driver
- `LICENSE`, `NOTICE`, `THIRD_PARTY_NOTICES.md`, `Licenses\`: ykVera and
  third-party licenses
- desktop shortcut (optional)

The installer runs elevated and then calls:

```text
ykvera-win.exe install-driver -driver "<app>\driver\veracrypt.sys"
```

`install-driver` reuses an existing VeraCrypt service. Otherwise it copies the
verified driver, creates the kernel service and writes the ownership marker
`%ProgramData%\ykVera\driver-owned.json`.

Uninstall calls `ykvera-win.exe uninstall-driver`. It removes the service and
the driver only if ykVera installed them. A pre-existing VeraCrypt driver is
left untouched.

## Build

Requirements: Go, Python 3, Inno Setup 6.3+ (`winget install --id JRSoftware.InnoSetup -e`
or <https://jrsoftware.org/isdl.php>).

```powershell
python scripts\build-installer.py --arch x64      # Windows
```

```bash
python3 scripts/build-installer.py --arch x64     # WSL
```

The script builds the payload, compiles the installer and writes
`dist/ykVera-1.0.0-beta-<arch>-setup.exe`. Inno Setup cannot read the WSL
filesystem. When the repo is there, the script copies the inputs to
`%TEMP%\ykvera-installer-build`, compiles there and copies the installer back.

Options:

- `--arch x64|arm64|all`
- `--no-vendor`: use the driver already in `third_party/veracrypt-driver`
- `--skip-build`: use the existing `dist/windows-<arch>` payload
- `--iscc PATH`: path to `ISCC.exe`

Manual build:

```powershell
python scripts\build-windows.py --arch x64
iscc /DSourceDir="C:\path\to\ykVera\dist\windows-x64" /DArch=x64 "C:\path\to\ykVera\platform\windows\installer\ykVera.iss"
```

Sign the installer with Authenticode before distribution. The bundled driver is
already signed by IDRIX and must not be modified.
