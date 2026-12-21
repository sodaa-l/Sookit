# 决策 126. 修复「打开文件夹」：Explorer 使用可见窗口启动

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户反馈“菜单的“打开文件夹”目前不生效，请修复”。
> 关系：修复决策 95 的完成卡片命令条「打开文件夹」；为 `internal/proc` 的默认隐藏约定增加显式可见选项（默认行为不变）。

## 根因

- `internal/proc` 的所有命令默认带 `HideWindow: true`、`CREATE_NO_WINDOW | CREATE_NEW_PROCESS_GROUP`；`desktop.openFolder` 用 `proc.Run` 启动 `explorer.exe` 时继承隐藏属性，新文件夹窗口被创建为不可见。
- 隔离目录实测：同一 `explorer.exe <dir>` 命令带 `HideWindow:true, CreationFlags: hide|createNewProcessGroup` 时，Shell COM 枚举到新增的 `Visible=False` 窗口；去掉隐藏参数后同一命令新增 `Visible=True` 窗口。用户环境中也枚举到多个 `Visible=False` 的 `D:/Downloads`、`E:/PikPakDownloads` 窗口（未关闭这些既有窗口）。Explorer 成功打开时退出码为 1，日志没有失败记录。
- `desktop.openFolder` 原先仅在 `ex.Code > 1` 时记录失败，启动失败（`Err != nil`、`Code=-1`）被静默忽略。

## 决策

1. `internal/proc.Command` 增加 `ShowWindow bool`。`platformProcAttr(showWindow bool)`：默认仍 `HideWindow:true` + `CREATE_NO_WINDOW | CREATE_NEW_PROCESS_GROUP`；`ShowWindow:true` 仅保留 `CREATE_NEW_PROCESS_GROUP`（不隐藏、不建控制台）。`Start`、`CaptureBytes`、`CaptureBytesTimeout`、`CaptureBytesContext` 统一传入 `c.ShowWindow`；`killTree` 仍隐藏；非 Windows 忽略该字段。
2. `desktop.openFolder` 改经 `openFolderCommand(p)` 构造命令：普通目录/未知路径为 `explorer.exe <cleaned path>`，已存在文件为 `explorer.exe /select,<cleaned file>`，两种都设 `ShowWindow: true`（保留原 `/select,` 与目录传入语义）。
3. `openFolder` 的失败日志条件改为 `ex.Err != nil || ex.Code > 1`，同时记录 Err 与退出码；其余子进程（yt-dlp/ffmpeg/版本探测等）不带 `ShowWindow`，仍默认无控制台/隐藏。

## 验证

- `internal/proc/proc_windows_test.go` 新增 `TestShowWindowProcAttributes`：默认属性隐藏且 `CREATE_NO_WINDOW`；`ShowWindow` 时无 `HideWindow`、无 `CREATE_NO_WINDOW`。
- `desktop_openfolder_test.go` 新增 `TestOpenFolderCommandShowsExplorerWindow`：目录、文件 `/select,`、不存在路径三种命令均为 `explorer.exe` 且 `ShowWindow:true`，参数符合上条。
- 实测：临时程序调用 `proc.Run(proc.Command{Path:"explorer.exe", Args:[]string{实验目录}, ShowWindow:true}, nil)`；Shell COM 枚举到 `Visible=True` 的实验目录新窗口（修复前隐藏参数实验为 `Visible=False`）。实验窗口已关闭、临时实验目录已删除，未动用户既有窗口。
- `CGO_ENABLED=0 go test -count=1 . ./internal/proc/... ./internal/ui/pages/queuepage/...`、`CGO_ENABLED=0 go build ./...`、`go vet ./internal/proc/... .` 通过；`gofmt` 与 `git diff --check` 无差异。未升版、未 push、未发布。
