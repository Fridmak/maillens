# Install the Startup shortcut through the executable.
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$exe = Join-Path $root 'dist\maillens.exe'
if (-not (Test-Path $exe)) {
    & (Join-Path $PSScriptRoot 'build.ps1')
}
& $exe --config (Join-Path $root 'config.json') --install-autostart
exit $LASTEXITCODE
