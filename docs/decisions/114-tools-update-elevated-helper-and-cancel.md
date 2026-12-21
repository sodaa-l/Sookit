# 决策 114. 组件（yt-dlp/Deno）更新提权助手与可取消流程（D-06）

> 日期：2026-12-21　来源：用户要求参照 Sookit 自动更新的提权机制，保证 Program Files 等受限目录下也能成功更新 yt-dlp/Deno；完成 D-06。
> 关系：沿用决策 111 的“普通权限主进程 + 同 exe 固定参数 UAC helper + 状态/取消标记文件”模式，作用于 `paths.YTDLPDir()` 的 yt-dlp/Deno。

## 提权助手

- 新增固定参数 `--sookit-tools-update-helper`（`internal/update.ToolsUpdateHelperArg`）；`main.main` 在自更新 helper、单实例锁之前识别并调用 `update.RunToolsUpdateHelper()` 后退出，不创建窗口。该模式不接受 CLI 传入目录/URL/版本，目标目录始终由安装 exe 推导的 `paths.YTDLPDir()` 决定。
- `StartToolsUpdateHelper`（Windows）清空旧状态/取消标记、写 starting，然后 `ShellExecute(runas)` 启动同 exe + 固定参数；失败返回“无法启动管理员组件更新器（已取消 UAC 或权限不足）: …”。其他平台返回不支持错误，helper 入口返回 1。
- 状态文件：`%APPDATA%/Sookit/updates/tools-update-status.json`（`paths.UpdatesDir()`），字段 `phase, component, percent, message, ytdlpStatus, ytdlpError, denoStatus, denoError, updatedAt`；取消标记 `tools-update-cancel` 与自更新文件分离，互不干扰。原子写（tmp+rename，Windows 读占用时 remove+rename 重试）。
- `phase`：starting/checking/downloading/extracting/done/failed/cancelled。`runToolsUpdateSequence` 在互斥保护下发布完整快照：先 yt-dlp 再 Deno，进度按组件/百分比/“正在解压 Deno…”回传；每个组件独立记录 updated/up-to-date/completed/failed/cancelled 与错误。任一组件非取消失败仍继续另一组件（保留部分更新可读性）；用户取消时当前/未开始组件标 cancelled，phase=cancelled。`RunToolsUpdateHelper` 每 200ms 检查取消标记（启动时先查一次），取消 context 由 `DownloadYtdlp/DownloadDeno/DownloadFile` 传递并清理临时文件/aria2 子进程；helper 返回非零仅表示 failed/cancelled。
- 配置：helper 读取 `config.New(paths.DataDir()).LoadDownloadConfig()` 的 UseAria2c/Aria2cConnections，与设置页相同；`DownloadDeno` 在下载完成后、解压前额外检查 ctx，取消时移除 zip/临时文件并保留旧版本。

## 设置页 UI 与回退顺序

- 每次手动检查/下载创建可取消 context（`beginToolsRunContext`）；新增取消按钮 `tools-update-cancel`（标签“取消组件更新”/可见文本“取消更新”）。进程内路径取消 context，aria2c/下载清理 .part/.aria2，UI 等 worker 返回后复位并显示逐组件“已取消”结果；取消后不再启动 Deno，也不触发提权。取消于检查阶段给出“已取消：本次更新检查已取消，可随时重新发起。”
- 下载前先 `ProbeToolsDir`（默认 `update.EnsureWritableDir(dir)`）：若包装 `ErrNeedsElevation` 直接进入提权 helper，不浪费下载；进程内路径若仍收到 `ErrNeedsElevation`（竞态/注入）也自动转入 helper。可写目录（便携版）仍走进程内 `DownloadYtdlp/DownloadDeno`，不额外请求 UAC。
- helper 路径 `runToolsHelper`：标记 active kind=helper，写进度后启动助手，像自更新一样每 160ms 读状态文件、40 分钟超时；读取到 starting/checking/downloading/extracting 更新 `ytdlp-progress`（如“正在下载 yt-dlp：64%”“正在下载 Deno：37%”），终态 done/failed/cancelled 映射回 `finishToolsDownload` 的现有通知体系（全最新/完成/部分更新失败及错误/取消）。取消按钮在 helper 模式写取消标记并显示“正在取消更新…”。启动失败显示“无法启动管理员组件更新器：…”。
- 取消与部分结果：`finishToolsDownload` 显式区分取消与失败；全取消提示“已取消：yt-dlp 已取消；Deno 已取消。可随时重新发起更新。”；部分成功（如 yt-dlp 已更新、Deno 取消/失败）保留逐组件状态与错误，不丢失已完成部分。仅非取消更新通知“组件更新完成”，成功后刷新版本探测与现有通知路由。
- 页面关闭/应用退出（`App.AddCleanup`）会取消进程内 context 或写 helper 取消标记，避免留下更新进程/临时文件。

## 验证与边界

- 新增/更新测试：`internal/update/tools_helper_test.go`（状态往返/清空/取消、全成功进度、部分失败且继续另一组件、yt-dlp 失败仍尝试 Deno、yt-dlp 中取消不启 Deno、组件之间取消保留已更新）、`internal/ui/pages/settingspage/deps_helper_test.go`（受限目录预检直接走 helper 且进程内下载 0 次、helper 进度/取消、进程内取消不发 Deno/不触发 helper、helper 部分失败可读、启动错误可读），并更新 `deps_test.go` 旧提权断言注入假助手避免真实 UAC。
- 未做真实 Program Files 写入、真实 UAC 接受/拒绝端到端及真实 GitHub 下载升级（需人工在 Windows 真机/发布构建验证，见 MANUAL_FOLLOWUPS）。跨平台仅 Windows 实现提权；其他平台 stub 返回不支持。
- 关联：FEATURE_PARITY_CHECKLIST D-06；DELIVERY；MANUAL_FOLLOWUPS；internal/update/{tools_helper.go,tools_helper_windows.go,tools_helper_other.go,tools_download.go,tools.go}。
