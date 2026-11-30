param(
    [ValidateSet('x64', 'arm64')]
    [string]$Arch = 'x64',

    [switch]$SkipTidy,
    [switch]$SkipTests,
    [switch]$Installer
)

$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
$goarch = if ($Arch -eq 'arm64') { 'arm64' } else { 'amd64' }
$out = Join-Path $repo "dist/windows-$Arch"
$driverOut = Join-Path $out 'driver'

$env:GOOS = 'windows'
$env:GOARCH = $goarch
$env:CGO_ENABLED = '0'

python "$repo/scripts/vendor-veracrypt-driver.py" --arch $Arch
if ($LASTEXITCODE -ne 0) { throw "vendor-veracrypt-driver.py failed" }

if (-not $SkipTests) {
    Push-Location $repo
    try {
        go test ./internal/vc ./internal/yk ./internal/winioctl ./internal/windriver ./internal/winmount
        if ($LASTEXITCODE -ne 0) { throw "go test failed" }
    }
    finally {
        Pop-Location
    }
}

New-Item -ItemType Directory -Force -Path $out | Out-Null
New-Item -ItemType Directory -Force -Path $driverOut | Out-Null

Push-Location "$repo/cmd/ykvera-win"
try {
    go build -trimpath -ldflags "-s -w" -o "$out/ykvera-win.exe" .
    if ($LASTEXITCODE -ne 0) { throw "ykvera-win build failed" }
}
finally {
    Pop-Location
}

Push-Location "$repo/platform/windows/gui"
try {
    if (-not $SkipTidy) {
        go mod tidy
        if ($LASTEXITCODE -ne 0) { throw "go mod tidy failed" }
    }
    go build -trimpath -ldflags "-s -w -H=windowsgui" -o "$out/ykVera.exe" .
    if ($LASTEXITCODE -ne 0) { throw "ykVera GUI build failed" }
}
finally {
    Pop-Location
}

$driverSrc = Join-Path $repo "third_party/veracrypt-driver/$Arch"
Copy-Item "$driverSrc/veracrypt.sys" "$driverOut/veracrypt.sys" -Force
Copy-Item "$driverSrc/License.txt" "$driverOut/License.txt" -Force
Copy-Item "$driverSrc/NOTICE" "$driverOut/NOTICE" -Force

if ($Installer) {
    $iscc = (Get-Command iscc.exe -ErrorAction SilentlyContinue).Source
    if (-not $iscc) {
        $candidate = "C:\Program Files (x86)\Inno Setup 6\ISCC.exe"
        if (Test-Path $candidate) { $iscc = $candidate }
    }
    if (-not $iscc) {
        throw "ISCC (Inno Setup 6.3+) not found"
    }
    & $iscc "/DSourceDir=$out" "/DArch=$Arch" "$repo/platform/windows/installer/ykVera.iss"
    if ($LASTEXITCODE -ne 0) { throw "ISCC failed" }
}

Write-Host "built: $out"
