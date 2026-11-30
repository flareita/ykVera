param(
    [ValidateSet('x64', 'arm64')]
    [string]$Arch = 'x64'
)

$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
$dist = Join-Path $repo 'dist'
$goarch = if ($Arch -eq 'arm64') { 'arm64' } else { 'amd64' }

$env:GOOS = 'windows'
$env:GOARCH = $goarch

python "$repo/scripts/vendor-veracrypt-driver.py" --arch $Arch

New-Item -ItemType Directory -Force -Path $dist | Out-Null
New-Item -ItemType Directory -Force -Path "$dist/driver" | Out-Null

Push-Location "$repo/cmd/ykvera-win"
try {
    go build -trimpath -ldflags "-s -w" -o "$dist/ykvera-win.exe" .
}
finally {
    Pop-Location
}

Push-Location "$repo/platform/windows/gui"
try {
    go mod tidy
    go build -trimpath -ldflags "-s -w -H=windowsgui" -o "$dist/ykVera.exe" .
}
finally {
    Pop-Location
}

$driverDir = Join-Path $repo "third_party/veracrypt-driver/$Arch"
Copy-Item "$driverDir/veracrypt.sys" "$dist/driver/veracrypt.sys" -Force
Copy-Item "$driverDir/License.txt" "$dist/driver/License.txt" -Force
Copy-Item "$driverDir/NOTICE" "$dist/driver/NOTICE" -Force

Write-Host "built: $dist/ykVera.exe, $dist/ykvera-win.exe, $dist/driver/"
