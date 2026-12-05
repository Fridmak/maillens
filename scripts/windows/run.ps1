# Run MailLens. Extra arguments are passed to the executable.
#
# -Hidden starts the server without a console window and returns immediately.
param(
    [switch]$Hidden,
    [Parameter(ValueFromRemainingArguments = $true)]
    [string[]]$Arguments
)
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$exe = Join-Path $root 'dist\maillens.exe'
if (-not (Test-Path $exe)) {
    & (Join-Path $PSScriptRoot 'build.ps1')
}
$config = Join-Path $root 'config.json'
if ($Hidden) {
    $startArgs = @('--open', '--background', '--config', ('"' + $config + '"'))
    if ($Arguments) {
        $startArgs += $Arguments
    }
    Start-Process -FilePath $exe -ArgumentList $startArgs -WorkingDirectory $root -WindowStyle Hidden
    Write-Host 'MailLens запущен в фоне.'
    exit 0
}
if ($Arguments) {
    & $exe --open --config $config @Arguments
} else {
    & $exe --open --config $config
}
exit $LASTEXITCODE
