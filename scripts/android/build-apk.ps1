# Builds the MailLens Android APK.
#
# The Go server is compiled into an AAR for arm64 phones, then the Gradle
# project wraps it in a WebView activity. Requirements: JDK 17, Android SDK
# with platform 35, build-tools 35 and NDK 27, and gomobile on PATH.
#
# The script never signs a release build. assembleDebug uses the Android debug
# keystore, which is enough for a personal install over adb.
[CmdletBinding()]
param(
    [switch]$SkipAar,
    [string]$Abi = "arm64-v8a",
    [string]$VersionName = "",
    [int]$VersionCode = 0
)

$ErrorActionPreference = "Stop"

$repo = (Resolve-Path (Join-Path $PSScriptRoot "..\..")).Path
$android = Join-Path $repo "mobile\android"
$aar = Join-Path $android "app\libs\maillens.aar"
$goTarget = "android/arm64"
if ($Abi -ne "arm64-v8a") {
    throw "Only arm64-v8a is wired: got $Abi"
}

function Resolve-Tool([string]$name, [string[]]$candidates) {
    foreach ($candidate in $candidates) {
        if ($candidate -and (Test-Path $candidate)) {
            return $candidate
        }
    }
    $command = Get-Command $name -ErrorAction SilentlyContinue
    if ($command) {
        return $command.Source
    }
    throw "$name not found. Install the Android toolchain or set the matching environment variable."
}

if (-not $env:JAVA_HOME) {
    if (Test-Path "C:\Android\jdk\bin\java.exe") { $env:JAVA_HOME = "C:\Android\jdk" }
    else { throw "JAVA_HOME is not set. Install JDK 17 first." }
}
if (-not $env:ANDROID_HOME) {
    if (Test-Path "C:\Android\sdk\platform-tools\adb.exe") { $env:ANDROID_HOME = "C:\Android\sdk" }
    else { throw "ANDROID_HOME is not set. Install the Android SDK first." }
}
if (-not $env:ANDROID_NDK_HOME) {
    $ndk = Get-ChildItem (Join-Path $env:ANDROID_HOME "ndk") -Directory -ErrorAction SilentlyContinue |
        Sort-Object Name -Descending | Select-Object -First 1
    if ($ndk) { $env:ANDROID_NDK_HOME = $ndk.FullName }
}
$env:Path = (Join-Path $env:JAVA_HOME "bin") + ";" + $env:Path

$gomobile = Resolve-Tool "gomobile" @(
    (Join-Path (go env GOPATH) "bin\gomobile.exe"),
    (Join-Path (go env GOPATH) "bin\gomobile")
)
$gradleCandidates = @(
    "C:\Android\gradle-8.14.3\bin\gradle.bat",
    (Join-Path $android "gradlew.bat")
)
if ($env:GRADLE_HOME) {
    $gradleCandidates = @((Join-Path $env:GRADLE_HOME "bin\gradle.bat")) + $gradleCandidates
}
$gradle = Resolve-Tool "gradle" $gradleCandidates

if (-not $SkipAar) {
    Write-Host "Building the Go AAR for $goTarget..."
    New-Item -ItemType Directory -Force (Split-Path $aar) | Out-Null
    Push-Location $repo
    try {
        & $gomobile bind "-target=$goTarget" "-o" $aar "./mobile"
        if ($LASTEXITCODE -ne 0) { throw "gomobile bind failed with $LASTEXITCODE" }
    } finally {
        Pop-Location
    }
}
if (-not (Test-Path $aar)) {
    throw "AAR is missing: $aar. Run without -SkipAar."
}

# sdk.dir needs escaped backslashes and a colon.
$sdkDir = $env:ANDROID_HOME.Replace("\", "\\").Replace(":", "\:")
Set-Content -Path (Join-Path $android "local.properties") -Value "sdk.dir=$sdkDir" -Encoding ascii

Write-Host "Building the debug APK..."
Push-Location $android
try {
    # OneDrive can keep the previous APK open; Gradle then appends a new zip
    # after the old one instead of truncating it. Start from a clean file.
    Remove-Item (Join-Path $android "app\build\outputs\apk\debug\*.apk") -Force -ErrorAction SilentlyContinue
    $gradleArgs = @()
    if ($VersionName) { $gradleArgs += "-PversionName=$VersionName" }
    if ($VersionCode -gt 0) { $gradleArgs += "-PversionCode=$VersionCode" }
    # Gradle writes javac warnings to stderr. PowerShell with Stop treats that
    # as a terminating error even when the build succeeds, so merge the streams
    # through cmd and let the process exit code decide.
    $gradleCommand = '"' + $gradle + '" assembleDebug --no-daemon ' + ($gradleArgs -join ' ') + ' 2>&1'
    & cmd.exe /c $gradleCommand
    if ($LASTEXITCODE -ne 0) { throw "gradle assembleDebug failed with $LASTEXITCODE" }
} finally {
    Pop-Location
}

$apk = Get-ChildItem (Join-Path $android "app\build\outputs\apk\debug") -Filter "*.apk" |
    Sort-Object LastWriteTime -Descending | Select-Object -First 1
if (-not $apk) { throw "Gradle did not produce an APK" }

$dist = Join-Path $repo "dist"
New-Item -ItemType Directory -Force $dist | Out-Null
$target = Join-Path $dist "maillens-debug.apk"
Copy-Item $apk.FullName $target -Force
$hash = (Get-FileHash $target -Algorithm SHA256).Hash

Write-Host ""
Write-Host "APK:    $target"
Write-Host "Size:   $([math]::Round((Get-Item $target).Length / 1MB, 1)) MB"
Write-Host "SHA256: $hash"
Write-Host "Install: scripts\android\install.ps1"
