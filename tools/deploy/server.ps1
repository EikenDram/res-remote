# deploy.ps1 - cross-compile res-remote for Linux and SCP to VPS
# Usage: .\deploy.ps1 -VPS user@vps [-Dest ~/res-remote]
param(
    [string]$VPS = "root@eikendram.duckdns.org",
    [string]$Dest = "~/res-remote"
)

$ErrorActionPreference = "Stop"
$env:GOOS = "linux"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"

Write-Host "building linux/amd64..."
Push-Location "$PSScriptRoot\..\..\core"
try {
    go build -ldflags="-s -w" -trimpath -o res-remote .\cmd\res-remote\
} finally {
    Pop-Location
}

$bin = "$PSScriptRoot\..\..\core\res-remote"
$tgz = "$bin.tar.gz"

Write-Host "compressing..."
tar -czf $tgz -C "$PSScriptRoot\..\..\core" res-remote

Write-Host "copying to ${VPS}..."
scp $tgz "${VPS}:~/res-remote/res-remote.tar.gz"

Write-Host "decompressing on server..."
ssh $VPS "tar -xzf ~/res-remote/res-remote.tar.gz -C ~/res-remote && chmod +x ~/res-remote/res-remote && rm ~/res-remote/res-remote.tar.gz"

Remove-Item $bin
Remove-Item $tgz
Write-Host "done. restart the server in Termius to pick up the new binary."
