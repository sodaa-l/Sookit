# 决策 139. 日志同步输出到 stderr 控制台并清理日志面板残留

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-22　来源：用户要求“日志应该像原仓一样打印到控制台上”，随后补充“界面已经没有日志面板了，请去掉有关这部分的冗余代码”。
> 关系：修订决策 81（页面日志移除）；对齐旧仓 `src/sookit/__main__.py` 的 `logging.StreamHandler()`（默认 stderr）+ `RotatingFileHandler` 双处理器行为。

## 决策

- `internal/applog/applog.go`：每条日志按现有行格式 `HH:MM:SS [级别] 消息` 同步写入 `os.Stderr`（`New` → `newLogger(path, os.Stderr)`），保持旧仓 StreamHandler 的控制台可见性；随后仍写 `1MB×3` 轮转文件，格式与文件一致。控制台写入失败/无控制台（窗口化构建）被忽略，文件打开失败时退化为仅控制台输出，均不影响应用启动与运行。`Close` 后控制台与文件都不再输出；`Nop()` 丢弃全部日志。
- 删除只服务已移除 UI 日志面板的代码：`Entry` 类型、`Subscribe`、`subs` 订阅者表、`nextID`、每订阅者每条日志的异步 goroutine 分发、`Recent` 与最近 500 行内存缓存。`Logger` 仅保留 `path/out/file/size/closed` 与并发锁。
- `internal/ui/kit/components.go`：删除无人调用的 `LogView` 泛型组件；`kit_test.go` 删除其静态/信号测试与 `slices` 导入。`MonoStyle` 仍被工具页使用而保留。页面既有“不得渲染日志面板”的测试保持不变。
- 不改控制台行格式（不恢复 Python 的 `[Sookit] INFO:` 前缀），不改 UI 布局、队列事件订阅或其他日志调用点。
- 边界：源码运行（`go run .`、`启动Sookit.bat`）时 stderr 可见；`go tool mygo build` 产出的 GUI 子系统 exe 从终端启动不会自动附着父控制台（旧仓 PyInstaller `console=False` 同样如此），本次不引入 `AttachConsole`。

## 验证

- `internal/applog/applog_test.go`：`TestWritesToConsoleAndFile`（控制台与文件逐行一致、时间/级别前缀、多行拆分）、`TestConsoleOnlyWhenFileUnavailable`（文件路径不可用仍写控制台）、`TestClosedLoggerIsSilent`（Close 后不再写控制台/文件）、`TestNopIsSilent`、`TestRotatesAtOneMegabyte`（1MB×3 轮转不变）。
- `CGO_ENABLED=0 go test -count=1 ./internal/applog ./internal/ui/kit` 通过。
- 全量验证结果见 docs/progress.md 对应条目。未升版、未 push、未发布。
