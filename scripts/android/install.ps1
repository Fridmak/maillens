# Installs the debug MailLens APK on the connected phone and starts it.
#
# adb must see exactly one device. Enable USB debugging on the phone first.
[CmdletBinding()]
param(
    [string]$Apk = ""
)

$ErrorActionPreference = "Stop"

$repo = (Resolve-Path (Join-Path $PSScriptRoot "..\..")).Path
if (-not $Apk) {
    $Apk = Join-Path $repo "dist\maillens-debug.apk"
}
if (-not (Test-Path $Apk)) {
    throw "APK not found: $Apk. Run scripts\android\build-apk.ps1 first."
}

$adb = $null
if (-not $env:ANDROID_HOME -and (Test-Path "C:\Android\sdk\platform-tools\adb.exe")) {
    $env:ANDROID_HOME = "C:\Android\sdk"
}
if ($env:ANDROID_HOME) {
    $adb = Join-Path $env:ANDROID_HOME "platform-tools\adb.exe"
}
if (-not $adb -or -not (Test-Path $adb)) {
    $adb = (Get-Command adb -ErrorAction SilentlyContinue).Source
}
if (-not $adb) {
    throw "adb not found. Install platform-tools or set ANDROID_HOME."
}

$devices = & $adb devices | Select-String "^\S+\s+device$"
if (-not $devices) {
    throw "No Android device is connected. Enable USB debugging and confirm the prompt on the phone."
}

& $adb install -r $Apk
if ($LASTEXITCODE -ne 0) { throw "adb install failed with $LASTEXITCODE" }

& $adb shell am start -n "com.fridmak.maillens/.MainActivity"
if ($LASTEXITCODE -ne 0) { throw "adb start failed with $LASTEXITCODE" }

Write-Host "MailLens is running on the phone. Logs: adb logcat -s MailLens AndroidRuntime"
