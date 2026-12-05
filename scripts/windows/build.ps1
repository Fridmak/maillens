# Build the MailLens executable into dist/maillens.exe.
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
Push-Location $root
try {
    New-Item -ItemType Directory -Force -Path dist | Out-Null
    go build -o dist\maillens.exe .\cmd\maillens
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
    Write-Host "Built $root\dist\maillens.exe"
} finally {
    Pop-Location
}
