# Build the MailLens executable into dist/maillens.exe.
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
Push-Location $root
$syso = Join-Path $root 'cmd\maillens\resource_windows_amd64.syso'
try {
    New-Item -ItemType Directory -Force -Path dist | Out-Null
    $icon = Join-Path $root 'build\windows\maillens.ico'
    $info = Join-Path $root 'build\windows\versioninfo.json'
    if ((Test-Path $icon) -and (Test-Path $info)) {
        go run github.com/josephspurrier/goversioninfo/cmd/goversioninfo@v1.4.0 `
            -64 -icon $icon -o $syso $info
        if ($LASTEXITCODE -ne 0) { throw "goversioninfo failed" }
    }
    go build -o dist\maillens.exe .\cmd\maillens
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
    Write-Host "Built $root\dist\maillens.exe"
} finally {
    if (Test-Path $syso) { Remove-Item $syso -Force }
    Pop-Location
}
