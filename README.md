# Sookit（纯 Go + MyGo 原生重构版）

Sookit 是原 PyQt6/Fluent 桌面工具「Sookit 音视频工具箱」的独立重构版本：**纯 Go（CGO_ENABLED=0）+ MyGo Native UI**，不携带 WebView、Bun 或 Python 运行时。功能覆盖视频嗅探/字幕/格式选择、直播与首映监控、X 动图转 GIF、字幕烧录、音频覆盖、音频提取、任务队列、设置/工具更新，以及托盘、单实例、系统通知、浏览器本机桥接与 Chrome 扩展。

- 许可证：GPL-3.0-or-later（见 [LICENSE](LICENSE)；原项目为同一许可证）。
- 数据目录：默认沿用旧版 `%APPDATA%\Sookit`、`%LOCALAPPDATA%\Sookit\{covers,log}`，支持原 `VIDEOTOOLBOX_*` 环境变量覆盖；不修改旧程序目录。
- 原版 Sookit 图标、托盘图标、Chrome 扩展与 GPL 许可证均来自旧仓库。
- 版本号沿用旧版 PyQt6 规则：应用/标题/发布 tag 为 `build.YYMMDD.rev`，`mygo.json` 打包版本为 `YYMMDD.rev`（当前 `build.261220.13` / `261220.13`），详见 [开发文档](docs/DEVELOPMENT.md)。

## 快速开始

需要 **Go 1.27.5+**（Windows 10/11 x64）。MyGo 以 `go tool` 形式锁定在 `go.mod`（v1.0.0-beta.14），不需要 Bun。

Windows 下可直接双击仓库根目录的 [启动Sookit.bat](启动Sookit.bat) 启动源码版：脚本检查 `go` 后在最小化窗口内执行 `CGO_ENABLED=0 go run .`（首次编译需数秒；失败时保留窗口并暂停显示错误）。

```powershell
# 开发/测试（全程无 CGO）
$env:CGO_ENABLED = "0"
go test ./...
go vet ./...
go tool mygo vet ./...

# 完整发布（宿主二进制 → MyGo Release → dist 便携目录与安装包）
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/build-release.ps1
```

构建脚本先编译 `packaging/sookit-native-host.exe`，再执行 `go tool mygo build -skip-installer`，得到：

- `build/windows-amd64/Sookit.exe`、`sookit-native-host.exe`（浏览器 Native Messaging 宿主）、`browser-extension/` 和 `.mygo-files`
- MyGo 生成的签名更新归档/清单（`-upload` 时上传；不再构建或发布 MyGo 自带 NSIS 安装器）
- `dist/Sookit-<YYMMDD.rev>-windows-amd64/` 便携目录与 zip（含 docs/DEVELOPMENT.md 与 docs/decisions/）
- `dist/Sookit-Setup-<YYMMDD.rev>.exe` 与 `.sha256`：由 `scripts/build-installer.ps1` 编译的自维护 NSIS 安装器（未签名；默认 Program Files，自定义组件页，可选 FFmpeg/ffprobe 与 yt-dlp/Deno，卸载时可选删 %APPDATA% 或 %LOCALAPPDATA% 的 Sookit 数据，默认保留）。组件不进仓库：FFmpeg 8.1.1 固定哈希，yt-dlp/Deno 每次取 GitHub latest release 并用该 release 的 SHA-256 摘要校验。 检测到旧 PyQt6/Inno Setup 安装时沿用旧目录，保留 `tools`（用户已更新的组件也不覆盖）及用户数据，清理旧 PyQt6 文件、旧卸载器和旧卸载登记，不运行旧卸载器。


### 线上发布（需先获得明确授权）

推送 `build.<version>` tag 或手动执行 `workflow_dispatch` 会触发 `.github/workflows/release.yml`：云端构建 host → `go tool mygo build -skip-installer -upload` 上传 MyGo 签名更新清单/归档/增量包 → 安装 NSIS 并运行 `scripts/build-installer.ps1` 编译自维护安装器 → 创建 draft Release 并上传规范安装器与 `.sha256`。需在仓库 Secret 配置 `MYGO_UPDATER_PRIVATE_KEY`（更新私钥内容，绝不入库）；检查草稿无误后**人工 Publish**。是否触发与发布须先得到维护者明确允许。

## 目录结构

| 路径 | 内容 |
|---|---|
| `main.go` / `desktop*.go` / `pages.go` | 入口、单实例、托盘与窗口生命周期、浏览器 IPC 接线、页面装配 |
| `internal/app` | 配置/日志/队列容器与任务入队、封面下载 |
| `internal/{media,sniff,subtitle,gifconv,queue,browser,update,download,proc}` | 纯 Go 核心领域包（ffmpeg/yt-dlp/aria2c 外部 CLI 语义与进程树管理） |
| `internal/ui/{kit,shell,pages}` | MyGo 原生 UI 套件：主题/控件、融合标题栏与 8 个页面 |
| `internal/browser/nativehost` | 浏览器 Native Messaging 宿主入口 |
| `browser-extension` | 旧版 Chrome 扩展（原样复制） |
| `resources` / `packaging` | 原始图标与打包时生成的宿主二进制 |
| `docs/` | 迁移规格、旧仓规格、调研、决策、进度、审计/QA 报告、交付与人工步骤 |

## 文档导航

- [开发文档（架构/模块/约定/版本/发布/决策索引）](docs/DEVELOPMENT.md)
- [交付说明与功能对照](docs/DELIVERY.md) · [人工后续步骤（签名/发布/商店）](docs/MANUAL_FOLLOWUPS.md)
- [决策目录 docs/decisions/](docs/decisions/README.md)（01–73 旧版行为参考适用性矩阵、74 起新仓决策） · [迁移规格](docs/migration-spec.md) · [进度记录](docs/progress.md)
- [独立审计报告 Round 1](docs/audit-report.md) · [Round 2](docs/audit-report-round2.md) · [Round 3](docs/audit-report-round3.md) · [QA E2E 报告](docs/qa-e2e-report.md)
- [旧仓行为规格](docs/research/old-repo-spec.md) · [MyGo API 速查](docs/research/mygo-ui-cheatsheet.md)
- [第三方许可声明](THIRD_PARTY_NOTICES/README.md)

## 安全与隐私

- 所有迁移/E2E/审计使用临时隔离目录 `.tmp/`；未改动真实用户配置或旧仓库。
- 浏览器桥接仅监听当前用户+SYSTEM 的命名管道，验证固定扩展 origin/URL 白名单，总闸损坏时 fail-closed。
- Sookit 普通权限主进程负责定时/手动检查版本并提醒；用户确认“下载并安装更新”后才通过 UAC 启动同一 exe 的提权 helper，由 MyGo Updater 核心做签名校验/原子替换/回滚，成功后普通主进程重启（详见决策 111）。更新私钥仅放 GitHub Secret `MYGO_UPDATER_PRIVATE_KEY`；没有 Authenticode 代码签名。yt-dlp/Deno 后台检查仍独立可用。
- 禁止 `ui.WebView`、cgo；`plugins/automation` 仅存在于 `//go:build e2e` 文件，Release 不包含。
- yt-dlp/Deno 更新在 Program Files 等受限目录会自动通过 UAC 启动同一 exe 的提权组件助手（可取消，进度/结果经状态文件回报）；可写目录保持进程内更新。真实 UAC 组件更新见人工后续步骤（决策 114）。
- 封面显示受 MyGo `ui.DecodeBitmap` 支持范围限制（PNG/JPEG/GIF）；WEBP/AVIF 等远程封面会显示“暂无封面/无法解码”等明确占位，但封面文件下载、自动保存 `标题_cover.jpg`、视频下载与转换不受影响（决策 118）。
