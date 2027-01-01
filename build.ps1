param(
  [switch]$SkipFrontend,
  [switch]$SkipInstaller,
  [string]$Version = ""
)

$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

function Find-InnoSetupCompiler {
  $cmd = Get-Command ISCC.exe -ErrorAction SilentlyContinue
  if ($cmd -and $cmd.Source -and (Test-Path $cmd.Source)) {
    return $cmd.Source
  }

  $candidates = @(
    "C:\Program Files (x86)\Inno Setup 6\ISCC.exe",
    "C:\Program Files\Inno Setup 6\ISCC.exe",
    (Join-Path $env:LOCALAPPDATA "Programs\Inno Setup 6\ISCC.exe")
  )
  foreach ($candidate in $candidates) {
    if ($candidate -and (Test-Path $candidate)) {
      return $candidate
    }
  }
  return $null
}

if (-not $Version) {
  $gitTag = (& git describe --tags --abbrev=0 2>$null)
  if ($LASTEXITCODE -eq 0 -and $gitTag) {
    $Version = $gitTag.Trim().TrimStart("v", "V")
  } else {
    $Version = "1.0.0"
  }
} else {
  $Version = $Version.Trim().TrimStart("v", "V")
}

New-Item -ItemType Directory -Force -Path "dist" | Out-Null

if (-not $SkipFrontend) {
  Write-Host "=== 1. Building Frontend (Vite -> ./ui) ==="
  Push-Location frontend
  try {
    if (-not (Test-Path "node_modules")) {
      npm ci
      if ($LASTEXITCODE -ne 0) { throw "npm ci failed" }
    }
    npm run build
    if ($LASTEXITCODE -ne 0) { throw "npm run build failed" }
  } finally {
    Pop-Location
  }
}

Write-Host "=== 2. Generating Windows Icon & Manifest Resource (.syso) ==="
go run scripts/gen_winres.go
if ($LASTEXITCODE -ne 0) { throw "gen_winres.go failed" }

Write-Host "=== 3. Running Go Vet & Tests ==="
go vet ./...
if ($LASTEXITCODE -ne 0) { throw "go vet failed" }
go test -v ./...
if ($LASTEXITCODE -ne 0) { throw "go test failed" }

Write-Host "=== 4. Building Windows Native GUI Executable (v$Version, WebView2) ==="
$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
$ldflags = "-H=windowsgui -s -w -X main.AppVersion=$Version"
$appExe = "dist\GFN-Auto-VPN.exe"
go build -ldflags="$ldflags" -o $appExe .
if ($LASTEXITCODE -ne 0) { throw "go build failed" }

$outputs = @($appExe)

if (-not $SkipInstaller) {
  Write-Host "=== 5. Building Windows Installer (Inno Setup 6) ==="
  $iscc = Find-InnoSetupCompiler
  if (-not $iscc) {
    throw @"
Inno Setup 6 compiler (ISCC.exe) was not found.
Install Inno Setup 6 using one of:
  winget install -e --id JRSoftware.InnoSetup
  choco install innosetup -y
  https://jrsoftware.org/isinfo.php
Or re-run with -SkipInstaller to build only $appExe.
"@
  }

  $issPath = Join-Path $PSScriptRoot "scripts\installer.iss"
  if (-not (Test-Path $issPath)) {
    throw "Installer script not found: $issPath"
  }

  $setupBaseName = "GFN-Auto-VPN-v$Version-windows-amd64-setup"
  $setupExe = Join-Path "dist" "$setupBaseName.exe"
  $appExeFull = (Resolve-Path $appExe).Path
  $distDirFull = (Resolve-Path "dist").Path

  Write-Host "Using ISCC: $iscc"
  & $iscc `
    "/DMyAppVersion=$Version" `
    "/DMyAppExePath=$appExeFull" `
    "/DMyOutputDir=$distDirFull" `
    "/DMyOutputBaseFilename=$setupBaseName" `
    $issPath
  if ($LASTEXITCODE -ne 0) { throw "ISCC.exe failed with exit code $LASTEXITCODE" }
  if (-not (Test-Path $setupExe)) { throw "Expected installer output not found: $setupExe" }

  $outputs += $setupExe
}

Write-Host ""
Write-Host "=== Build Complete (v$Version) ==="
Get-Item $outputs | Format-Table Name, Length, LastWriteTime -AutoSize
