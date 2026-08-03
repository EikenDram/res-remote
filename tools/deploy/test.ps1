# test.ps1 - build connect-test and run it against the deployed VPS
# Usage: .\test.ps1 [-VPS user@vps] [-Client name] [-Addr host:port]
param(
    [string]$VPS     = "root@eikendram.duckdns.org",
    [string]$Client  = "dev",
    [string]$Addr    = "eikendram.duckdns.org:7777",
    [string]$Submit  = "",
    [switch]$Capture,
    [string[]]$Key   = @()
)

$ErrorActionPreference = "Stop"

$bundle = "$PSScriptRoot\$Client.bundle"
$exe    = "$PSScriptRoot\..\..\core\connect-test.exe"

if (-not (Test-Path $bundle)) {
    Write-Host "fetching bundle from ${VPS}..."
    scp "${VPS}:~/res-remote/clients/$Client/$Client.bundle" $bundle
} else {
    Write-Host "using existing bundle: $bundle"
}

Write-Host "building connect-test..."
$env:GOOS = "windows"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"
Push-Location "$PSScriptRoot\..\..\core"
try {
    go build -o connect-test.exe .\tools\connect-test\
} finally {
    Pop-Location
}

$extraArgs = @()
if ($Submit)  { $extraArgs += "--submit", $Submit }
if ($Capture) { $extraArgs += "--capture" }
foreach ($k in $Key) { $extraArgs += "--key", $k }

Write-Host "connecting to ${Addr}..."
try {
    & $exe --addr $Addr --bundle $bundle @extraArgs
} finally {
    Remove-Item $exe -ErrorAction SilentlyContinue
}
