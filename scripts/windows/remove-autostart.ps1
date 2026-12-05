# Remove the Startup shortcut. Works even without config.json.
$ErrorActionPreference = 'Stop'
$startup = [Environment]::GetFolderPath('Startup')
$shortcut = Join-Path $startup 'MailLens.lnk'
if (Test-Path $shortcut) {
    Remove-Item -LiteralPath $shortcut -Force
    Write-Host "Removed $shortcut"
} else {
    Write-Host "Shortcut not found: $shortcut"
}
