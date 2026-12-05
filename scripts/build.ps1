# Builds bin\tsumiki.exe with the web editor embedded (Windows).
#   powershell -ExecutionPolicy Bypass -File scripts\build.ps1 [-Version 0.1.0] [-SkipWeb]
param(
    [string]$Version = "dev",
    [switch]$SkipWeb
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot

if (-not $SkipWeb) {
    Push-Location (Join-Path $root "web")
    try {
        npm ci
        if ($LASTEXITCODE -ne 0) { throw "npm ci failed" }
        npm run build
        if ($LASTEXITCODE -ne 0) { throw "npm run build failed" }
    } finally {
        Pop-Location
    }
}

Push-Location $root
try {
    go build -trimpath -ldflags "-s -w -X main.version=$Version" -o bin\tsumiki.exe .\cmd\tsumiki
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
    Write-Host "Built $(Join-Path $root "bin\tsumiki.exe")"
} finally {
    Pop-Location
}
