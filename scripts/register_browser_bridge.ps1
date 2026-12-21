# 为源码开发生成并注册当前用户的 Chrome 本机桥接。
# 用法：pwsh -File scripts/register_browser_bridge.ps1 [-BuildOnly]
# 仅写当前用户 HKCU 注册项，不提权，不改 HKLM 或安装目录。
param([switch]$BuildOnly)
$ErrorActionPreference = 'Stop'
$Root = Split-Path -Parent $PSScriptRoot
Push-Location -LiteralPath $Root
try {
    if ($BuildOnly) {
        & go run ./cmd/browser-bridge --build-only
    } else {
        & go run ./cmd/browser-bridge
    }
    exit $LASTEXITCODE
} finally {
    Pop-Location
}