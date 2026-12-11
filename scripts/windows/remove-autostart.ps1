# Remove every MailLens autostart mechanism: scheduled tasks (logon and
# unlock), the Startup shortcut and the Start menu shortcut. Delegates to
# the executable's own --remove-autostart so the logic stays in one place.
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$exe = Join-Path $root 'dist\maillens.exe'
if (Test-Path $exe) {
    & $exe --remove-autostart --config (Join-Path $root 'config.json')
    exit $LASTEXITCODE
}

# Fallback without the executable: Startup shortcut and both scheduled tasks.
$startup = [Environment]::GetFolderPath('Startup')
$shortcut = Join-Path $startup 'MailLens.lnk'
if (Test-Path $shortcut) {
    Remove-Item -LiteralPath $shortcut -Force
    Write-Host "Removed $shortcut"
}
foreach ($task in @('MailLens', 'MailLensUnlock')) {
    & schtasks.exe /Delete /TN $task /F 2>$null | Out-Null
}
Write-Host 'Autostart removed (fallback path).'
