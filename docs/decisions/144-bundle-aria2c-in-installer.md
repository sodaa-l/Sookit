# 决策 144. 安装包核心恢复内置 aria2c

> 日期：2026-12-22　来源：用户追问 README 中“aria2c 不随安装包提供”，并要求补上。
> 关系：补充并修订决策 111 的安装器组件清单；下载器运行时逻辑不变。

## 背景

- 旧仓 `.github/workflows/release.yml` 下载 aria2 1.37.0 的 `aria2-1.37.0-win-64bit-build1.zip`，校验 SHA-256 `67d015301eef0b612191212d564c5bb0a14b5b9c4796b76454276a4d28d9b288` 后放入 `dist/Sookit/tools/aria2c/aria2c.exe`。旧仓 `packaging/installer.iss` 的主文件规则只排除 yt-dlp/ffmpeg 可选组件，因此 aria2c 在完整/精简/自定义安装中都会安装。
- 新仓自维护 NSIS 迁移后只抓取 FFmpeg、yt-dlp、Deno，没有抓取或安装 aria2c；旧 Inno 原地迁移只保留旧 tools 里已有的 aria2c，全新安装没有。默认开启的 aria2c 加速因此在全新安装中会被禁用，是功能回归，不是应保留的差异。

## 决策

- `scripts/fetch-installer-components.ps1`：新增 `$Aria2Url`（release-1.37.0 官方 win-64bit-build1 zip）与 `$Aria2Hash`；走现有 `Get-PinnedFile` 下载到 `build/installer-cache` 并校验 SHA-256（不匹配即中止），解压到独立临时目录，只复制 `aria2c.exe` 到 `build/installer-payload/aria2c/aria2c.exe`；将其加入最终必需载荷检查；临时解压目录在 finally 中清理。
- `scripts/build-installer.ps1`：在 NSIS 编译前强制 `Require-File` aria2c 载荷，缺失直接失败。CI 与 release 的 `build-installer.ps1` 调用链因此自动获取 aria2c，无需新增工作流步骤。
- `packaging/installer/installer.nsi`：aria2c 不设为可选组件，在 `SecCore` 必需核心段直接 `File "${PAYLOAD}\aria2c\aria2c.exe"` 到 `$INSTDIR\tools\aria2c\aria2c.exe`，所以完整/精简/自定义和静默安装都会得到它；FFmpeg/yt-dlp 可选组件继续跳过已存在文件，aria2c 随核心安装包更新（与原仓一致）。组件页说明改为“Sookit 核心程序与 aria2c 始终安装”，升级提示同步。旧 Inno 迁移仍先保留 tools，再由核心段写入固定版本 aria2c。
- 文档与许可：README 说明 aria2c 随安装包提供，源码运行才需自行放置；DEVELOPMENT、FEATURE_PARITY_CHECKLIST、MANUAL_FOLLOWUPS、DELIVERY 更新；`THIRD_PARTY_NOTICES/README.md` 更正为“安装包内置外部工具”并说明组件许可；从官方 zip 提取 `aria2/COPYING`、`aria2/LICENSE.OpenSSL`、`aria2/AUTHORS`，随 `THIRD_PARTY_NOTICES/` 进入安装器，声明 aria2c 1.37.0 为 GPL-2.0-or-later（含 OpenSSL 链接例外）。

## 验证

- 真实执行 `pwsh -NoProfile -File scripts/fetch-installer-components.ps1 -PayloadDir build/installer-payload` 成功：FFmpeg/ffprobe、yt-dlp、Deno、aria2c 全部通过校验并输出尺寸；直接运行载荷 `aria2c --version` 为 1.37.0，aria2c 二进制 SHA-256 为 `be2099c214f63a3cb4954b09a0becd6e2e34660b886d4c898d260febfe9d70c2`。
- 真实执行 `pwsh -NoProfile -File scripts/build-installer.ps1 -SkipFetch -OutputDir .tmp/aria2-installer-test` 成功（NSIS 3.13）：`Sookit-Setup-261220.13.exe` 110.3 MB，SHA-256 `4ac9bd62447498b8e1d83dd8561e7356782766d2ac723ec4b0b22532067a90bd` 与 `.sha256` 一致；`7z l` 确认包含 `tools\aria2c\aria2c.exe` 及 `THIRD_PARTY_NOTICES\aria2\{AUTHORS,COPYING,LICENSE.OpenSSL}`；从安装器解出的 aria2c 与载荷哈希一致且可运行（版本 1.37.0）。临时测试安装器、载荷、缓存与解包目录已清理；未在真实 Program Files 执行安装/UAC，安装器真实写入待人工验证。
