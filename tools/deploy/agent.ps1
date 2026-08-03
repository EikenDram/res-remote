$ErrorActionPreference = "Stop"

$dest = "$env:USERPROFILE\.res-remote\bin\res-remote-agent.exe"

Write-Host "Building res-remote-agent..."
Push-Location "$PSScriptRoot\..\..\core"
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

$agentName = [System.IO.Path]::GetFileNameWithoutExtension($dest)
Stop-Process -Name $agentName -Force -ErrorAction SilentlyContinue

Move-Item -Force "$PSScriptRoot\..\..\core\res-remote-agent.exe" $dest
Write-Host "Agent placed at $dest"
