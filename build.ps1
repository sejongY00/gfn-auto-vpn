param(
  [switch]$SkipFrontend,
  [string]$Version = ""
)

$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

if (-not $Version) {
  $gitTag = (& git describe --tags --abbrev=0 2>$null)
  if ($LASTEXITCODE -eq 0 -and $gitTag) {
    $Version = $gitTag.Trim().TrimStart("v", "V")
  } else {
    $Version = "1.0.0"
  }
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
go build -ldflags="$ldflags" -o "dist\GFN-Auto-VPN-windows-amd64.exe" .
if ($LASTEXITCODE -ne 0) { throw "go build failed" }

Write-Host ""
Write-Host "=== Build Complete (v$Version) ==="
Get-Item "dist\GFN-Auto-VPN-windows-amd64.exe" | Format-Table Name, Length, LastWriteTime -AutoSize
