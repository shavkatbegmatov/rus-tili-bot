$ErrorActionPreference = "Stop"

New-Item -ItemType Directory -Force -Path "dist" | Out-Null

$env:GOOS = "linux"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"

Write-Host "Building static Linux amd64 binary..."
go build -trimpath -ldflags="-s -w" -o dist/rus-tili-bot-linux-amd64 ./cmd/bot

Write-Host "Built: dist/rus-tili-bot-linux-amd64"
