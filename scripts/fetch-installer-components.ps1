#Requires -Version 5.1
<#
.SYNOPSIS
  Downloads the components embedded by our NSIS installer.
.DESCRIPTION
  Binaries are never committed. FFmpeg and aria2c are pinned; yt-dlp and Deno
  are always the latest official GitHub release at build time. GitHub's asset
  SHA-256 digest is checked for yt-dlp/Deno, and pinned SHA-256 values for
  FFmpeg and aria2c. Any checksum mismatch removes the download and stops
  packaging.
#>
[CmdletBinding()]
param(
    [string]$PayloadDir = ""
)

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"
$Root = Split-Path -Parent $PSScriptRoot
if (-not $PayloadDir) { $PayloadDir = Join-Path $Root "build/installer-payload" }
$CacheDir = Join-Path $Root "build/installer-cache"

# FFmpeg is a fixed, immutable release asset.
$FFmpegUrl = "https://github.com/GyanD/codexffmpeg/releases/download/8.1.1/ffmpeg-8.1.1-essentials_build.zip"
$FFmpegHash = "6f58ce889f59c311410f7d2b18895b33c03456463486f3b1ebc93d97a0f54541"

# aria2c is a fixed, immutable release asset. Its release has no GitHub
# digest, so this is the published archive SHA-256 (also used by the old
# PyQt6 installer).
$Aria2Url = "https://github.com/aria2/aria2/releases/download/release-1.37.0/aria2-1.37.0-win-64bit-build1.zip"
$Aria2Hash = "67d015301eef0b612191212d564c5bb0a14b5b9c4796b76454276a4d28d9b288"

function Get-GitHubLatestAsset {
    param([string]$Repo, [string]$Name)
    $headers = @{ "Accept" = "application/vnd.github+json"; "User-Agent" = "sookit-installer-build" }
    if ($env:GH_TOKEN) { $headers["Authorization"] = "Bearer $env:GH_TOKEN" }
    $release = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers $headers
    $asset = @($release.assets) | Where-Object { $_.name -eq $Name } | Select-Object -First 1
    if (-not $asset) { throw "The latest $Repo release ($($release.tag_name)) has no asset named $Name" }
    $digest = [string]$asset.digest
    if ($digest -notmatch '^sha256:([0-9a-fA-F]{64})$') { throw "The latest $Repo asset $Name has no GitHub SHA-256 digest" }
    return [pscustomobject]@{
        Version = [string]$release.tag_name
        Url = [string]$asset.browser_download_url
        Sha256 = $Matches[1].ToLowerInvariant()
    }
}

function Get-PinnedFile {
    param([string]$Url, [string]$Path, [string]$Sha256)
    if (Test-Path -LiteralPath $Path) {
        $current = (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($current -eq $Sha256) { return }
    }
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $Path) | Out-Null
    $tmp = "$Path.download"
    if (Test-Path -LiteralPath $tmp) { Remove-Item -LiteralPath $tmp -Force }
    Write-Host "Downloading $Url"
    try {
        Invoke-WebRequest -Uri $Url -OutFile $tmp -UseBasicParsing
        $got = (Get-FileHash -LiteralPath $tmp -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($got -ne $Sha256) {
            throw "SHA-256 mismatch for $Url (expected $Sha256, got $got)"
        }
        Move-Item -LiteralPath $tmp -Destination $Path -Force
    } finally {
        if (Test-Path -LiteralPath $tmp) { Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue }
    }
}

New-Item -ItemType Directory -Force -Path $PayloadDir, $CacheDir, (Join-Path $PayloadDir "ffmpeg"), (Join-Path $PayloadDir "yt-dlp"), (Join-Path $PayloadDir "aria2c") | Out-Null

$ffZip = Join-Path $CacheDir "ffmpeg-8.1.1-essentials_build.zip"
Get-PinnedFile -Url $FFmpegUrl -Path $ffZip -Sha256 $FFmpegHash
$aria2Zip = Join-Path $CacheDir "aria2-1.37.0-win-64bit-build1.zip"
Get-PinnedFile -Url $Aria2Url -Path $aria2Zip -Sha256 $Aria2Hash
$ytdlpLatest = Get-GitHubLatestAsset -Repo "yt-dlp/yt-dlp" -Name "yt-dlp.exe"
$denoLatest = Get-GitHubLatestAsset -Repo "denoland/deno" -Name "deno-x86_64-pc-windows-msvc.zip"
Write-Host ("Latest yt-dlp release: {0}; latest Deno release: {1}" -f $ytdlpLatest.Version, $denoLatest.Version)
$denoZip = Join-Path $CacheDir "deno-latest-windows-x64.zip"
Get-PinnedFile -Url $denoLatest.Url -Path $denoZip -Sha256 $denoLatest.Sha256
$ytdlpDest = Join-Path $PayloadDir "yt-dlp/yt-dlp.exe"
Get-PinnedFile -Url $ytdlpLatest.Url -Path $ytdlpDest -Sha256 $ytdlpLatest.Sha256

$ffWork = Join-Path $env:TEMP ("sookit-installer-ff-" + [guid]::NewGuid().ToString("N"))
$denoWork = Join-Path $env:TEMP ("sookit-installer-deno-" + [guid]::NewGuid().ToString("N"))
$aria2Work = Join-Path $env:TEMP ("sookit-installer-aria2-" + [guid]::NewGuid().ToString("N"))
try {
    New-Item -ItemType Directory -Force -Path $ffWork, $denoWork, $aria2Work | Out-Null
    Expand-Archive -LiteralPath $ffZip -DestinationPath $ffWork -Force
    $ffmpeg = Get-ChildItem -LiteralPath $ffWork -Recurse -File -Filter "ffmpeg.exe" | Select-Object -First 1
    $ffprobe = Get-ChildItem -LiteralPath $ffWork -Recurse -File -Filter "ffprobe.exe" | Select-Object -First 1
    if (-not $ffmpeg -or -not $ffprobe) { throw "FFmpeg archive did not contain ffmpeg.exe and ffprobe.exe" }
    Copy-Item -LiteralPath $ffmpeg.FullName -Destination (Join-Path $PayloadDir "ffmpeg/ffmpeg.exe") -Force
    Copy-Item -LiteralPath $ffprobe.FullName -Destination (Join-Path $PayloadDir "ffmpeg/ffprobe.exe") -Force
    Expand-Archive -LiteralPath $denoZip -DestinationPath $denoWork -Force
    $deno = Get-ChildItem -LiteralPath $denoWork -Recurse -File -Filter "deno.exe" | Select-Object -First 1
    if (-not $deno) { throw "Deno archive did not contain deno.exe" }
    Copy-Item -LiteralPath $deno.FullName -Destination (Join-Path $PayloadDir "yt-dlp/deno.exe") -Force
    Expand-Archive -LiteralPath $aria2Zip -DestinationPath $aria2Work -Force
    $aria2 = Get-ChildItem -LiteralPath $aria2Work -Recurse -File -Filter "aria2c.exe" | Select-Object -First 1
    if (-not $aria2) { throw "aria2 archive did not contain aria2c.exe" }
    Copy-Item -LiteralPath $aria2.FullName -Destination (Join-Path $PayloadDir "aria2c/aria2c.exe") -Force
} finally {
    Remove-Item -LiteralPath $ffWork, $denoWork, $aria2Work -Recurse -Force -ErrorAction SilentlyContinue
}

$needed = @("ffmpeg/ffmpeg.exe", "ffmpeg/ffprobe.exe", "yt-dlp/yt-dlp.exe", "yt-dlp/deno.exe", "aria2c/aria2c.exe")
foreach ($item in $needed) {
    $path = Join-Path $PayloadDir $item
    if (-not (Test-Path -LiteralPath $path)) { throw "Payload file missing after fetch: $path" }
    Write-Host ("  {0}  ({1:N1} MB)" -f $item, ((Get-Item -LiteralPath $path).Length / 1MB))
}
Write-Host "Component payload ready: $PayloadDir"
