# 决策 106. 默认 Downloads 目录改用 Windows KnownFolder

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户提醒本机 Downloads 不在 C 盘，追问当前逻辑是否可靠。
> 状态：真实缺陷已修复并测试；未构建发布包，版本仍 .13。源码启动器重启后生效，之前构建的 dist 不包含该修复。
> 后续：决策 131 在保留本决策 Windows KnownFolder 系统默认目录的基础上，增加设置页“默认下载位置”系统/自定义切换；`App.DefaultDownloadDir()` 负责应用配置，`App.DownloadsDir()` 仍返回系统 KnownFolder。

## 实测问题

- 本机查询 HKCU `User Shell Folders` / `Shell Folders` 的 `{374DE290-123F-4565-9164-39C4925E467B}`（Downloads）与 Windows KnownFolder 结果都是 `D:\Downloads`，目录存在。
- 旧实现 `App.DownloadsDir()` 用 `os.UserHomeDir()/Downloads`：本机 USERPROFILE= `C:\Users\ZIJIAN`，且 `C:\Users\ZIJIAN\Downloads` 目录仍存在（残留/旧目录），所以不会报错，却会静默保存到错误的 C 盘目录。`queue.defaultDownloadsDir()`、gif/sniff 页在 app=nil 时的回退也同样硬拼 home/Downloads。结论：修复前不可靠。

## 实现

- 新增 `internal/paths/downloads_windows.go`（`//go:build windows`）：
  `DownloadsDir()` 调用 Windows shell API（通过 `golang.org/x/sys/windows.KnownFolderPath(windows.FOLDERID_Downloads, 0)`，内部即 SHGetKnownFolderPath 并释放 CoTaskMem），对结果 `strings.TrimSpace` + `filepath.Clean` 返回；仅当 API 返回错误或空串时，才回退到 `fallbackDownloadsDir()`。不读取 `USERPROFILE\Downloads` 猜测位置，也不写死 C/D 盘；纯 Go、CGO_ENABLED=0。
- `internal/paths/downloads.go`：`fallbackDownloadsDir()` 为 `os.UserHomeDir()/Downloads`，无 home 时 `filepath.Join(".", "Downloads")`（仅作 API 失败兜底）。`downloads_other.go`（`!windows`）直接返回 fallback；Windows 构建选 windows 文件。`paths.userHome()` 仍供 APPDATA/LOCALAPPDATA 的 Sookit 数据目录使用，未改。
- 统一调用：
  * `internal/app/app.go` `(*App).DownloadsDir()` → `paths.DownloadsDir()`（移除 os/filepath 直拼）。app.New 里的 `dl := a.DownloadsDir()` 仍同时传给 queue.NewManager.
  * `internal/queue/manager.go` `defaultDownloadsDir()` → `paths.DownloadsDir()`（调用的 Options.DownloadsDir 非空时仍由调用方覆盖，测试临时目录隔离不变）。
  * `internal/ui/pages/sniffpage/actions.go` `resolveOutDir()`：保存目录输入非空仍优先；有 app 用 `app.DownloadsDir()`；没有 app 的回退改 `paths.DownloadsDir()`（不再 home 拼接）。
  * `internal/ui/pages/gifpage/actions.go` `defaultOutDir()`：app.DownloadsDir() 优先；app=nil 的回退改 `paths.DownloadsDir()`。
- `go.mod`：`golang.org/x/sys v0.50.0` 从 indirect 变为直接 require（其余版本不变，纯 Go）。无新增运行依赖或 cgo。
- 最终默认路径=`paths.DownloadsDir()` 即 Windows 当前 Downloads 已知文件夹：本机实测为 **D:\Downloads**。用户的保存目录输入、文件夹选择器、任务 out_dir、任务元数据与真实写盘路径仍走原逻辑；只是默认值/最终回退变成正确位置。

## 测试

- `internal/paths/downloads_windows_test.go TestDownloadsDirUsesWindowsKnownFolder`：直接调用 `windows.KnownFolderPath(FOLDERID_Downloads,0)` 取独立期望值，断言 `DownloadsDir()` 返回同一 Clean 路径；若该 KnownFolder 与 home/Downloads 不同（本机 D:\Downloads ≠ C:\Users\ZIJIAN\Downloads），断言结果不是 legacy home join。
- `internal/app/downloads_windows_test.go TestAppDownloadsDirMatchesWindowsKnownFolder`：`(&App{}).DownloadsDir()==paths.DownloadsDir()` 且是绝对路径。
- `internal/queue/downloads_windows_test.go TestDefaultDownloadsDirMatchesWindowsKnownFolder`：queue.defaultDownloadsDir()==paths.DownloadsDir()。
- 定向 `CGO_ENABLED=0 go test ./internal/paths ./internal/app ./internal/queue -count=1` 全部 ok；全量 `CGO_ENABLED=0 go test -count=1 ./...` 首轮因高负载导致 internal/download 与 internal/proc 的两个进程树取消时序测试超时（与路径无关），单独复测分别 1.85s/1.33s 通过，随后全量复跑 24 个包全部 ok；`CGO_ENABLED=0 go vet ./...`、`go tool mygo vet ./...` 通过。已有页面测试使用临时 DownloadsDir 或 app override，路径优先级未变，全部通过。
