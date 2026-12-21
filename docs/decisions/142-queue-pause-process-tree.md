# 决策 142. 修复任务队列暂停：挂起/恢复 Windows 整棵进程树

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-22　来源：用户反馈“任务队列的暂停不生效，请排查”，并补充“但现在的状态是 aria2c 不存在啊”。
> 关系：修订决策 5 在本仓的边界（旧实现和新仓此前都只对主 PID 调 NtSuspendProcess/NtResumeProcess）；`proc.Running` 改为管理整棵进程树，决策 140/141 的封面布局不变。

## 根因

- 用户配置虽然 `download.use_aria2c=true`，但应用运行根 `D:\project\sookit-mygo` 下没有 `tools/aria2c/aria2c.exe`（也没有 `tools/yt-dlp/yt-dlp.exe`）；`internal/download` 仅在 bundled aria2c 文件实际存在时才把它传给 yt-dlp，所以本次下载用的是 yt-dlp 内置下载器，不是 aria2c。
- 因为没有 bundled yt-dlp，`internal/sniff.YTDLPStatus` 按约定回退到 PATH：`D:\scoop\shims\yt-dlp.exe`（136192 字节的启动器）→ 真正的 `D:\scoop\apps\yt-dlp\2026.12.12\yt-dlp.exe`（23676803 字节）→ PyInstaller 启动的子进程。真实慢速下载探针抓到三行进程：shim PID 96580 → yt-dlp PID 90680 → yt-dlp PID 97196。
- `proc.Start` 登记和返回的是最外层 shim PID；`Running.Pause()` 此前只对这一个 PID 调用 `NtSuspendProcess`。后两层 yt-dlp（以及可能存在的 ffmpeg/aria2c 子进程）继续运行并继承同一 stdout/stderr 管道，队列仍收到 `[download] ...%` 进度，所以用户看到“暂停不生效”。修复前用 `cmd.exe /c ping.exe` 子进程复现：暂停后 1.8 秒内进度行数仍 3→5；仅挂起父进程不会冻结子进程。

## 决策

1. **Running 管理整棵进程树**：`internal/proc/runner.go` 的 `Running` 新增 `pauseMu` 与平台 `pauseState`。`Pause()` 在 Windows 先挂起根进程（阻止继续创建子进程），再通过 `CreateToolhelp32Snapshot/Process32First/Process32Next` 枚举全部后代，按 BFS 递归挂起子进程与孙进程并重复快照直到一轮没有新进程（最多 64 轮）。所有被挂起进程的句柄以 `PROCESS_SUSPEND_RESUME|SYNCHRONIZE` 打开并保留到恢复，避免 PID 复用时误操作其他进程；打开时发现已退出/无效 PID 跳过，其他失败用逆序恢复回滚本次已挂起的进程后返回错误。根进程在暂停前已结束则返回“进程已结束”，不再假成功。
2. **逆序恢复、幂等与资源释放**：`Resume()` 先恢复后发现的子/孙进程，最后恢复根进程，避免 yt-dlp 主进程先运行却看到仍冻结的下载器；之后关闭并清空所有句柄。同一 Running 重复 Pause/Resume 为幂等 no-op。`Wait()` 在 `cmd.Wait()` 返回后立刻设置 done 并调用 `closePause()` 释放句柄（不再恢复被杀死时仍暂停的进程），防止 PID 复用窗口；`Pause()` 见 done 直接 no-op。非 Windows 平台用同一接口保留原单进程信号行为。
3. **队列不再吞掉暂停错误**：`internal/queue/manager.go` 的 `setPaused` 在 `p.Pause()`/`p.Resume()` 失败时撤回状态转换（Paused↔Running）、发布 `EventTaskUpdated` 纠正 UI，并追加 `EventTaskLog`：`暂停失败: <err>` / `继续失败: <err>`，返回 false；若任务同时已完成/取消则不覆盖终态。这样即使枚举或权限失败，界面也不会继续显示“已暂停”。
4. **保持边界不变**：不安装 aria2c，不改 yt-dlp/aria2c 参数、进度解析或任务执行逻辑；同一用户的子进程树由已有 ntdll 挂起 API 控制，不新增 Job Object/系统配置/常驻组件。队列其它操作 Key、封面、取消/workspace 清理不变。

## 验证

- **真实 yt-dlp 探针**：临时 Go 程序起本地慢速 HTTP 下载，用 PATH 上的 `yt-dlp.exe` 经 `proc.Start` 下载；抓到三层进程树（见根因）。修复后 `Running.Pause()` 期间进度行数 8→8（1.8 秒无新增），`Resume()` 后继续出现第 9、10 行；临时探针和文件已删除。
- **`internal/proc/proc_windows_test.go`**：`TestPauseResumeProcessTree` 用 cmd.exe→ping.exe 子进程输出回归（修复前暂停后输出继续；修复后 1.5 秒无新增，恢复后继续输出，重复 Pause/Resume 幂等）；`TestDescendantPIDsIncludesAllLevelsAndStopsAtCycles` 覆盖孙进程与异常环；原 `TestPauseResumeProcess` 等保留。
- **`internal/queue/process_windows_test.go`**：`TestPauseResumeRealProcessTree` 改为 Manager 层真实父子树（暂停期间无进度、状态 Paused、Resume 后输出恢复、取消清理 workspace）；`TestPauseFailureRevertsToRunning` 等已结束进程确定返回暂停失败，断言状态保持 Running、事件含 `暂停失败: `，随后可取消；重复 10 次通过。
- 全仓验证结果见 `docs/progress.md` 对应条目。
