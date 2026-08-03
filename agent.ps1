$ErrorActionPreference = "Stop"

$dest = "$env:USERPROFILE\.res-remote\bin\res-remote-agent.exe"
$coreDir = Join-Path $PSScriptRoot "core"

Write-Host "Building res-remote-agent..."
Push-Location $coreDir
try {
    go build `
        -ldflags "-X github.com/EikenDram/res-remote/core/pkg/agent/routes.Version=0.1.0-dev" `
        -o res-remote-agent.exe `
        ./cmd/res-remote-agent
} finally {
    Pop-Location
}

$binDir = Split-Path $dest
if (-not (Test-Path $binDir)) {
    New-Item -ItemType Directory -Force $binDir | Out-Null
}

Move-Item -Force "$coreDir\res-remote-agent.exe" $dest
Write-Host "Agent placed at $dest"
