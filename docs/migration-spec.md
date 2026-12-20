# Sookit MyGo 迁移规格（契约，Phase 1 冻结草案）

> 唯一旧版功能基准：D:\VideoToolBox（只读）。MyGo API 基准：D:\project\_ref\mygo（v1.0.0-beta.14）。
> 详尽的旧版契约见 docs/research/old-repo-spec.md；MyGo 能力见 docs/research/mygo-capabilities.md。

## 1. 架构

- 单个 Go 模块 `sookit`，入口根目录 main.go；纯原生 UI（mygo/ui + mygo/style），无 WebView、无 JS 前端、无 cgo。
- 分层：`internal/<domain>` 纯 Go 领域包（无 mygo/ui 依赖，可无头单测）→ `internal/app` 应用状态/服务接线 → `internal/ui`（或 ui_*.go）页面组合。
- 外部程序只通过 `internal/proc` 启动（CREATE_NO_WINDOW + 隐藏窗口；taskkill /T /F 杀进程树；NtSuspend/NtResume 暂停恢复）。
- 主线程规则：外部进程、磁盘、网络一律在 goroutine；结果通过 `c.Post(...)` / `Window.Update` 回主线程写 signal。

## 2. 包所有权（并行开发时互斥）

| 包 | 职责 | 负责人 |
|---|---|---|
| internal/paths | 兼容旧版的路径解析与环境变量覆盖（已实现） | lead |
| internal/config | config.json 兼容读写、未知键保留（已实现） | lead |
| internal/proc | 子进程启动、逐行输出、暂停/恢复、进程树终止（已实现） | lead |
| internal/media | ffmpeg/ffprobe 定位与版本、媒体操作：字幕烧录、音频替换、音频提取、时长、抽帧 | core-media |
| internal/sniff | yt-dlp 定位与调用、信息解析、格式档位归并（build_view_options）、缩略图、频道、直播状态 | core-sniff |
| internal/subtitle | 字幕/评论轨道分类、下载、SRT/TXT/VTT 导出与严格校验 | core-subtitle |
| internal/gifconv | MP4→GIF 质量档/自动参数、动图条目抓取与转换 | core-gif |
| internal/queue | 任务队列、状态/并发、暂停/恢复/取消、workspace/registry、完成记录持久化、进度解析 | core-queue |
| internal/browser | 浏览器协议校验/帧编解码、Native Messaging host、本机 IPC 服务与注册诊断 | core-browser |
| internal/update | 版本比较、releases 重定向检查、sha256 校验、下载/更新状态、yt-dlp/deno 下载 | core-update |
| internal/autostart | HKCU Run 注册表开机自启（与旧版一致） | lead |
| internal/app | 应用模型、任务编排、页面状态 signals | lead + ui 成员 |
| internal/ui / ui_*.go | 壳层、主题、共享组件、各页面 | ui-shell, ui-pages-* |

## 3. 数据兼容

- 运行时路径与 `VIDEOTOOLBOX_*` 覆盖沿用旧版（见 internal/paths）。
- config.json：读取旧键（download.*、QFluentWidgets.ThemeColor、update.ignore_version、general.close_action/task_complete_action/toast_notification/sniff_view/browser_extension_enabled/autostart），未知键在保存时保留。
- 旧用户真实数据（%APPDATA%/Sookit）不得被开发/测试修改；一切 E2E 用隔离环境变量指向临时副本。
- 任务记录 completed_tasks.json / active_workspaces.json 保持旧 JSON 形状，以便新旧版本互读。

## 4. 功能优先级（保核心、不静默删功能）

P0：视频嗅探+音视频/字幕下载（默认视图+表格视图+语言档位）、任务队列（进度/暂停/恢复/取消/并发/历史）、字幕烧录、音频覆盖、音频提取、设置（下载并发/aria2c/主题/关闭行为/任务完成动作/通知/浏览器扩展开关/版本检查）、单实例、关闭确认、日志、配置。
P1：MP4→GIF 与动图下载页、直播监控、Windows 通知、托盘、开机自启、yt-dlp/deno 版本检查与下载、自动更新（原生 updater 插件，缺签名密钥时降级为检查并提示）、浏览器扩展协议 + Native Messaging host + 注册/诊断。
P2：QSS 级像素细节、Fluent 动效、历史 Fluent 主题设置个项（可在文档说明差异）。

## 5. 验证门禁

- 每个包：`CGO_ENABLED=0 go test ./internal/<pkg>` 绿，gofmt 干净。
- 全局：`CGO_ENABLED=0 go test ./...`、`CGO_ENABLED=0 go build ./...`、`go tool mygo vet .`。
- Release：`CGO_ENABLED=0 go tool mygo build` 成功，产物不含 e2e/automation 能力；grep 无 ui.WebView、无 import "C"。
