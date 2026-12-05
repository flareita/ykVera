; ykVera Windows installer (Inno Setup 6.3+).
;
; Build the x64 payload first, then pass its absolute Windows path:
;   python scripts/build-windows.py --arch x64 --no-vendor
;   iscc /DSourceDir="C:\path\to\ykVera\dist\windows-x64" /DArch=x64 ykVera.iss
;
; Build the ARM64 payload:
;   python scripts/build-windows.py --arch arm64 --no-vendor
;   iscc /DSourceDir="C:\path\to\ykVera\dist\windows-arm64" /DArch=arm64 ykVera.iss

#ifndef SourceDir
#define SourceDir "..\..\..\dist\windows-x64"
#endif

#ifndef Arch
#define Arch "x64"
#endif

#define AppName "ykVera"
#define AppVersion "1.1.0"
; Numeric form for the file version resource.
#define AppVersionNumeric "1.1.0.0"
#define AppPublisher "Flare"
#define AppURL "https://www.flare.it"

[Setup]
AppId={{8E3B7C1B-3F4A-4F3D-9C2E-6A1D5B7E9F20}
AppName={#AppName}
AppVersion={#AppVersion}
VersionInfoVersion={#AppVersionNumeric}
AppPublisher={#AppPublisher}
AppPublisherURL={#AppURL}
AppSupportURL={#AppURL}
DefaultDirName={autopf}\{#AppName}
DefaultGroupName={#AppName}
DisableProgramGroupPage=yes
PrivilegesRequired=admin
ArchitecturesAllowed=x64compatible arm64
ArchitecturesInstallIn64BitMode=x64compatible arm64
OutputDir=..\..\..\dist
SetupIconFile=ykVera.ico
OutputBaseFilename=ykVera-{#AppVersion}-{#Arch}-setup
Compression=lzma2/ultra64
SolidCompression=yes
WizardStyle=modern
UninstallDisplayIcon={app}\ykVera.exe
UninstallDisplayName={#AppName}
LicenseFile=..\..\..\LICENSE
ChangesAssociations=yes

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "Create a desktop shortcut"; GroupDescription: "Additional icons:"; Flags: unchecked

[Files]
Source: "{#SourceDir}\ykVera.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\ykvera-win.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\driver\*"; DestDir: "{app}\driver"; Flags: ignoreversion
Source: "..\..\..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\..\NOTICE"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\THIRD_PARTY_NOTICES.md"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\licenses\*"; DestDir: "{app}\Licenses"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\{#AppName}"; Filename: "{app}\ykVera.exe"
Name: "{autodesktop}\{#AppName}"; Filename: "{app}\ykVera.exe"; Tasks: desktopicon

; "Open with" for VeraCrypt volumes, as the macOS app's Alternate handler:
; ykVera is offered in Explorer's Open with menu, never made the default.
[Registry]
Root: HKLM; Subkey: "Software\Classes\ykVera.Volume"; ValueType: string; ValueName: ""; ValueData: "VeraCrypt volume"; Flags: uninsdeletekey
Root: HKLM; Subkey: "Software\Classes\ykVera.Volume\DefaultIcon"; ValueType: string; ValueName: ""; ValueData: "{app}\ykVera.exe,0"
Root: HKLM; Subkey: "Software\Classes\ykVera.Volume\shell\open\command"; ValueType: string; ValueName: ""; ValueData: """{app}\ykVera.exe"" ""%1"""
Root: HKLM; Subkey: "Software\Classes\Applications\ykVera.exe"; ValueType: string; ValueName: "FriendlyAppName"; ValueData: "{#AppName}"; Flags: uninsdeletekey
Root: HKLM; Subkey: "Software\Classes\Applications\ykVera.exe\SupportedTypes"; ValueType: string; ValueName: ".hc"; ValueData: ""
Root: HKLM; Subkey: "Software\Classes\Applications\ykVera.exe\SupportedTypes"; ValueType: string; ValueName: ".tc"; ValueData: ""
Root: HKLM; Subkey: "Software\Classes\Applications\ykVera.exe\SupportedTypes"; ValueType: string; ValueName: ".vc"; ValueData: ""
Root: HKLM; Subkey: "Software\Classes\Applications\ykVera.exe\shell\open\command"; ValueType: string; ValueName: ""; ValueData: """{app}\ykVera.exe"" ""%1"""
Root: HKLM; Subkey: "Software\Classes\.hc\OpenWithProgids"; ValueType: none; ValueName: "ykVera.Volume"; Flags: uninsdeletevalue
Root: HKLM; Subkey: "Software\Classes\.tc\OpenWithProgids"; ValueType: none; ValueName: "ykVera.Volume"; Flags: uninsdeletevalue
Root: HKLM; Subkey: "Software\Classes\.vc\OpenWithProgids"; ValueType: none; ValueName: "ykVera.Volume"; Flags: uninsdeletevalue

[UninstallRun]
Filename: "{app}\ykvera-win.exe"; Parameters: "uninstall-driver"; RunOnceId: "RemoveYkVeraDriver"; Flags: runhidden waituntilterminated

[Code]
procedure CurStepChanged(CurStep: TSetupStep);
var
  ResultCode: Integer;
begin
  if CurStep = ssPostInstall then
  begin
    if not Exec(ExpandConstant('{app}\ykvera-win.exe'),
      'install-driver -driver "' + ExpandConstant('{app}\driver\veracrypt.sys') + '"',
      '', SW_HIDE, ewWaitUntilTerminated, ResultCode) or (ResultCode <> 0) then
    begin
      MsgBox('The VeraCrypt driver could not be installed automatically.' + #13#10 +
        'Open ykVera and use Permissions > Install / start driver.',
        mbError, MB_OK);
    end;
  end;
end;
