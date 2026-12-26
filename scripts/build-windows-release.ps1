# Build a Windows release archive (dist\pharmacy-pos-<version>-windows-amd64.zip).
# Requires Go 1.26+ and a 64-bit GCC (see README.md).
$ErrorActionPreference = "Stop"

$root = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
Set-Location $root

$version = (Get-Content VERSION -Raw).Trim()
if (-not $version) { throw "VERSION is empty" }

$name = "pharmacy-pos-$version-windows-amd64"
$out = Join-Path "dist" $name
if (Test-Path $out) { Remove-Item $out -Recurse -Force }
New-Item -ItemType Directory -Force -Path $out | Out-Null

$env:CGO_ENABLED = "1"
go build -trimpath -ldflags "-s -w -H=windowsgui -X main.version=$version" -o (Join-Path $out "pharmacy-pos.exe") ./cmd/pharmacy-pos
if ($LASTEXITCODE -ne 0) { throw "build failed" }
go build -trimpath -ldflags "-s -w" -o (Join-Path $out "resetpw.exe") ./tools/resetpw
if ($LASTEXITCODE -ne 0) { throw "build failed" }

Copy-Item README.md, LICENSE -Destination $out
Copy-Item "docs/USER_GUIDE.md" -Destination $out

$zip = Join-Path "dist" "$name.zip"
if (Test-Path $zip) { Remove-Item $zip -Force }
Compress-Archive -Path $out -DestinationPath $zip -Force
$hash = (Get-FileHash $zip -Algorithm SHA256).Hash.ToLower()
"$hash  $name.zip" | Set-Content -NoNewline -Path "$zip.sha256"

Write-Host "Built $zip"
