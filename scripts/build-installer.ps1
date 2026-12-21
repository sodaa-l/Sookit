#Requires -Version 5.1
<#
.SYNOPSIS
  Build the self-maintained Sookit NSIS installer from MyGo's application stage.
.DESCRIPTION
  Copies only application files into a clean stage (never MyGo's old installer
  or install.ps1), obtains the pinned components (including mandatory
  aria2c), and compiles packaging/installer/installer.nsi with makensis.
  No code signing is done.
#>
[CmdletBinding()]
param(
    [string]$Version = "",
    [string]$Root = "",
    [string]$BuildDir = "",
    [string]$PayloadDir = "",
    [string]$OutputDir = "",
    [string]$Makensis = "",
    [switch]$SkipFetch
)

$ErrorActionPreference = "Stop"
if (-not $Root) { $Root = Split-Path -Parent $PSScriptRoot }
Set-Location -LiteralPath $Root
if (-not $BuildDir) { $BuildDir = Join-Path $Root "build/windows-amd64" }
if (-not $PayloadDir) { $PayloadDir = Join-Path $Root "build/installer-payload" }
if (-not $OutputDir) { $OutputDir = Join-Path $Root "dist" }
if (-not [System.IO.Path]::IsPathRooted($OutputDir)) { $OutputDir = Join-Path $Root $OutputDir }
$OutputDir = [System.IO.Path]::GetFullPath($OutputDir)
$StageDir = Join-Path $Root "build/installer-stage"

$Config = Get-Content -LiteralPath (Join-Path $Root "mygo.json") -Raw -Encoding UTF8 | ConvertFrom-Json
$ConfigVersion = [string]$Config.version
if (-not $Version) { $Version = $ConfigVersion }
$Version = $Version -replace '^build\.', ''
if ($Version -ne $ConfigVersion) { throw "-Version '$Version' does not match mygo.json version '$ConfigVersion'" }
if ($Version -notmatch '^\d{6}\.\d+$') { throw "Invalid version '$Version'" }

function Require-File {
    param([string]$Path, [string]$What)
    if (-not (Test-Path -LiteralPath $Path)) { throw "$What not found: $Path" }
}

Require-File (Join-Path $BuildDir "Sookit.exe") "MyGo application binary"
Require-File (Join-Path $BuildDir ".mygo-files") "MyGo file manifest"
Require-File (Join-Path $BuildDir "browser-extension/manifest.json") "browser extension"

if (-not $SkipFetch) {
    & (Join-Path $PSScriptRoot "fetch-installer-components.ps1") -PayloadDir $PayloadDir
    if (-not $?) { throw "fetch-installer-components.ps1 failed" }
}
Require-File (Join-Path $PayloadDir "ffmpeg/ffmpeg.exe") "FFmpeg payload"
Require-File (Join-Path $PayloadDir "ffmpeg/ffprobe.exe") "FFprobe payload"
Require-File (Join-Path $PayloadDir "yt-dlp/yt-dlp.exe") "yt-dlp payload"
Require-File (Join-Path $PayloadDir "yt-dlp/deno.exe") "Deno payload"
Require-File (Join-Path $PayloadDir "aria2c/aria2c.exe") "aria2c payload"

if (Test-Path -LiteralPath $StageDir) { Remove-Item -LiteralPath $StageDir -Recurse -Force }
New-Item -ItemType Directory -Force -Path $StageDir | Out-Null
$appFiles = @("Sookit.exe", "sookit-native-host.exe", "icon.png", "sookit.ico", "tray.png", ".mygo-files")
foreach ($f in $appFiles) {
    $src = Join-Path $BuildDir $f
    if (Test-Path -LiteralPath $src) { Copy-Item -LiteralPath $src -Destination (Join-Path $StageDir $f) -Force }
}
Copy-Item -LiteralPath (Join-Path $BuildDir "browser-extension") -Destination (Join-Path $StageDir "browser-extension") -Recurse -Force
Require-File (Join-Path $Root "packaging/com.sookit.browser.json") "Chrome host manifest template"
Copy-Item -LiteralPath (Join-Path $Root "packaging/com.sookit.browser.json") -Destination (Join-Path $StageDir "com.sookit.browser.json") -Force
foreach ($f in @("LICENSE", "README.md", "THIRD_PARTY_NOTICES")) {
    $src = Join-Path $Root $f
    if (Test-Path -LiteralPath $src) { Copy-Item -LiteralPath $src -Destination (Join-Path $StageDir $f) -Recurse -Force }
}

if (-not $Makensis) {
    if ($env:MAKENSIS) { $Makensis = $env:MAKENSIS }
}
if (-not $Makensis) {
    $cmd = Get-Command makensis.exe -ErrorAction SilentlyContinue
    if ($cmd) { $Makensis = $cmd.Source }
}
if (-not $Makensis) {
    foreach ($candidate in @(
        (Join-Path $env:LOCALAPPDATA "MyGo/nsis-3.13/Bin/makensis.exe"),
        (Join-Path $env:ProgramFiles "NSIS/makensis.exe"),
        (Join-Path ${env:ProgramFiles(x86)} "NSIS/makensis.exe")
    )) {
        if ($candidate -and (Test-Path -LiteralPath $candidate)) { $Makensis = $candidate; break }
    }
}
if (-not $Makensis) { throw "makensis.exe not found. Install NSIS or set MAKENSIS to its path." }
Require-File $Makensis "NSIS compiler"

New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null
$InstallerName = "Sookit-Setup-$Version.exe"
$OutFile = Join-Path $OutputDir $InstallerName
$Script = Join-Path $Root "packaging/installer/installer.nsi"
$mArgs = @(
    "/INPUTCHARSET", "UTF8",
    "/DVERSION=$Version",
    "/DROOT=$Root",
    "/DSTAGE=$StageDir",
    "/DPAYLOAD=$PayloadDir",
    "/DOUTFILE=$OutFile",
    "/DICON=$(Join-Path $StageDir 'sookit.ico')",
    $Script
)
Write-Host ("Using NSIS: {0}" -f $Makensis)
Write-Host ("Compiling {0} -> {1}" -f $Script, $OutFile)
& $Makensis @mArgs
if ($LASTEXITCODE -ne 0) { throw "makensis failed with exit code $LASTEXITCODE" }
Require-File $OutFile "Compiled installer"
$hash = (Get-FileHash -LiteralPath $OutFile -Algorithm SHA256).Hash.ToLowerInvariant()
"$hash  $InstallerName" | Set-Content -LiteralPath "$OutFile.sha256" -NoNewline -Encoding ascii
Write-Host ("Installer: {0} ({1:N1} MB)" -f $OutFile, ((Get-Item -LiteralPath $OutFile).Length / 1MB))
Write-Host ("SHA-256: {0}" -f $hash)
