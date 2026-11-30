param(
    [ValidateSet('x64', 'arm64')]
    [string]$Arch = 'x64'
)

$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot

python "$repo/scripts/vendor-veracrypt-driver.py" --arch $Arch

Push-Location "$repo/platform/windows/gui"
try {
    go mod tidy
    go build -trimpath -ldflags "-s -w -H=windowsgui" -o "$repo/dist/ykVera.exe" .
}
finally {
    Pop-Location
}
