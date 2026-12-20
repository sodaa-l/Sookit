# Sookit MyGo 重构第三轮聚焦只读复核报告（Round 3）

- 审计对象：D:/project/sookit-mygo（只读，仅写本报告；未改业务代码、未 commit/push、未启动 GUI）
- 快照时间：2026-12-20 16:30 +08:00（桌面/Shell 修复于 16:27 写成；queuepage/queue/proc 回归测试 16:22–16:23；docs/DELIVERY.md、docs/audit-fixes.md 16:24）
- **结论：高危清零；未发现新的高/中危；Round 2 的高/中残余主路径均已修复。**
- **残余低危**：外部系统发起的退出路径仍由 OnQuit 在主线程 Queue.Close 清理且未关浏览器桥（退出阶段无死锁、进程即终止）；动作 2 复检与 shutdown 之间存在极窄 TOCTOU；Host 挂载前 pendingPost 与新投递无严格 FIFO；以及已记录的测试/文档小项。

## 一、询问的门禁结果

| 命令 | 结果 |
|---|---|
| CGO_ENABLED=0 go test -count=1 ./internal/ui/shell ./internal/ui/pages/queuepage ./internal/queue ./internal/proc . | **通过**：shell 0.130s、queuepage 0.521s、queue 7.225s、proc 5.092s、sookit(root) 0.239s |
| CGO_ENABLED=0 go vet . ./internal/ui/shell | **通过**（无输出 EXIT 0） |
| CGO_ENABLED=0 go vet ./... | 补充通过（EXIT 0） |
| CGO_ENABLED=0 go test -count=1 ./... | 补充全量通过（16:30：所有有测试的包 ok，app/nativehost 无测试文件） |

## 二、逐项复核

### 1) R2-1：Host.Post 挂载前入队，不再内联（已修复，常规路径死锁关闭）
- **位置/证据**：internal/ui/shell/shell.go:64 新增 pendingPost []func()；bind(:166-180) 持锁设 ctx/uiGID 并取走 pending，解锁后逐个 c.Post(fn)；dispatch(:181-199) 在 gid==0 || ctx==nil 时持锁 append pending 后直接 return，已挂载时只有 goroutineID()==gid 才内联，否则 ctx.Post(fn)；Host.Post(:237-243) 仅调 dispatch。
- **测试**：internal/ui/shell/post_mount_test.go TestPostBeforeMountIsDeferredToUIThread 在独立 goroutine 调 Host.Post，断言调用不阻塞、挂载前 ran==0，Tester mount/Frame 后 ran==1；本轮实跑通过。
- **结论**：启动期间浏览器 activate → handleBrowserRequest（desktop_browser.go:43-60）→ d.showMain（desktop.go:156-162）→ host.Post 只会排入 pendingPost 并返回 handler；主线程无需等待 handler 执行 UI，与 Server.Close 的 connWg.Wait 不再互等。正常及启动期 activate 都不会阻塞后台 handler 等待主线程。
- **低残余**：bind 在解锁后才逐个 c.Post(pending)；若并发新 Post 在 bind 解锁后、循环投递前到达，新 fn 可能先入队，pending 不保证严格 FIFO。showMain 幂等，仅影响极端并发下唤起/切页顺序，低危，可接受或后续在锁内统一投递。

### 2) R2-2：quitApp 后台清理/外部 OnBeforeQuit 路径（正常退出已修复；外部路径残余低）
- **位置/证据**：desktop.go:72-79 OnBeforeQuit 仅在 !quitting 时置 quitting=true + cancelAutoQuit，不再同步 CancelAll/CloseBrowserBridge；quitApp(:258-275) CAS 成功后 cancelAutoQuit、写日志，再 go func(){ closeBrowserBridge(); Queue.CancelAll(true); mygo.App.Quit() }()；OnQuit(:81-84) 仅 d.a.Close()。_ref/mygo/app.go:208-218 App.Quit 使用 postMain 异步回主循环，背景 goroutine 不阻塞主线程等 UI。
- **顺序/竞态审查（正常用户退出/关闭窗/动作 1/动作 2）**：CAS 保证单一清理者；后台先取消 bgCtx+关闭桥（handler 现均非阻塞/异步）、再同步 CancelAll（逐任务 kill/RemoveAll、与 queuepage 的 cancelTaskAsync 同经 Manager 互斥，安全）、最后才 post App.Quit；主线程 prepareQuit(OnBeforeQuit 看到 quitting 已 true 跳过)→OnQuit App.Close→Queue.Close 幂等关闭（Manager.Close:668-688 见 closed 时只 ev.close 返回）→日志关闭。OnQuit 不会早于 CancelAll 完成；UI 线程退出阶段不做任务清理。App.Quit 后 OnQuit 才执行，顺序正确。
- **残余低（外部系统退出路径）**：若退出完全由系统/MyGo 外部直接触发 OnBeforeQuit（未调用过 quitApp，如 WM_QUERYENDSESSION），OnBeforeQuit 只置标志/取消定时器，既不 cancel bgCtx/closeBrowserBridge，也不同步走后台清理；真正取消落在 OnQuit→d.a.Close()（app.go:80-90）→Queue.Close（manager.go:668-688：closed=true 后同步 cancelAll(true,false)+RemoveAll）于**主线程**执行。此时无 UI 交互且不会与 handler 死锁（浏览器桥未 Close、未 join），后台封面 job 可能跑到进程退出，applog closed 保证不会重开日志；属退出末段清理，非正常界面冻结，判低残余/接受记录。若要求所有退出路径严格“清理不在 UI 线程”，可让 OnBeforeQuit 也启动同一后台清理并延后 App.Quit；同时补一条外部退出测试。
- **并发同时退出**：若系统退出已置 quitting=true，quitApp CAS 失败不再起清理，仅 OnQuit 关闭；若 quitApp 已胜出而外部恰在后台 CancelAll 期间触发 OnQuit，则 Manager 的 mutex/closed 标志串行化 CancelAll/Close，RemoveAll 幂等；无未加锁共享 map 访问。已挂载后浏览器 handler 最多做 status/入队/投递，后台 Close 的 connWg.Wait 有界。可接受。

### 3) R2-3：动作 2 关机确认复检与绝对路径（已修复）
- **位置/证据**：desktop.go:425-441 对话框 goroutine 在用户点“确定关机”后复检 d.quitting.Load()、Cfg 非 nil、LoadTaskCompleteAction()==2、Queue 无 Running/Waiting/Paused（pendingTaskCount(Queue.Active())==0），任一不满足记录并 return；:443-445 使用 SystemRoot/System32/shutdown.exe 绝对路径（SystemRoot 未设回退 PATH，常规 Windows 环境存在）。
- **残余低**：复检通过(:439)与 proc.Run(:450 附近)之间仍有极窄 TOCTOU，若恰在此刻新任务启动/改设置仍会执行已确认的关机；人工确认关机场景低概率，可接受。无自动化桌面对话框测试（平台交互受限）。

### 4) R2-4：pendingTaskCount 仅计 Running/Waiting/Paused（已修复）
- **位置/证据**：desktop.go:235-244 只统计 queue.TaskStatusRunning/Waiting/Paused（对应 types.go:28-33 六状态，Completed/Failed/Cancelled 排除）；hasRunningTasks(:246-251)、onQueueEvent 完成/失败分发调用(:382、:393)、动作 1 回调复检(:417)、动作 2 复检(:439)全部改用 pendingTaskCount。
- **测试**：pending_tasks_test.go TestPendingTaskCountExcludesFailedCards 覆盖 failed/completed 排除及 running/waiting/paused 计数=3；root 包实跑通过。
- **说明**：失败卡保留 Active 但不再阻止动作 1/2；最后一项失败时也会触发用户设定的完成动作（“所有任务已完成”文案对失败批略不精确，属预期口径/低文案项）。

### 5) R2-7：标题栏左右留白（已修复）
- **位置/证据**：internal/ui/shell/shell.go:220 Dynamic 返回 s.Padding(0, b.Right, 0, b.Left)，Windows 下 b.Left=0/b.Right=系统按钮宽度，macOS/Linux 左侧控制区也保留；未在真实桌面运行视觉验证，目标 Windows 10/11 静态符合 ui/titlebar.go 文档示例。

### 6) 新增测试
- 本轮实跑：internal/ui/shell/post_mount_test.go、internal/ui/pages/queuepage/coverdir_audit_test.go（App.CoverDir 优先，不是 DataDir/covers）、internal/queue/audit_path_test.go（task_id 穿越/大小写/非 ULID 拒绝，有效旧记录保留）、internal/proc/capture_context_windows_test.go（cmd/ping 30 次取消约 0.2–4s 界内返回 canceled=true）、根 pending_tasks_test.go 全部通过；全量测试通过。
- 仍未自动化：真实桌面 OnBeforeQuit 外部退出/托盘关闭/2 秒自动退出/关机确认/主题原生同步/标题栏拖动（平台交互/需可见 GUI，沿用 Round2 说明）；不影响本轮代码结论。

## 三、残余低危汇总（均非高/中）

1. **外部系统退出路径**（desktop.go:72-79、81-84；app.go:80-90；queue/manager.go:668-688）：未走 quitApp 时，Queue.Close 的同步 cancelAll/RemoveAll 在 OnQuit 主线程执行，且未显式 cancel bgCtx/Close 浏览器桥；退出末段、无死锁，低残余。正常用户退出已后台化。
2. **动作 2 复检到 shutdown 的极窄 TOCTOU**（desktop.go:439-450）：低概率；可再复核一次或接受。
3. **pendingPost 与新投递非严格 FIFO**（shell.go:166-180、181-199）：仅极端并发事件排序，showMain 幂等；低。
4. **既有已记录项/测试缺口**：全量 go test/vet 均绿；桌面生命周期、主题 hook、标题栏和部分新分支无自动化真机测试；Round 1 已接受的 L-2（Wait 未 join readLoop、暂停仅主 PID）、L-3（sniffpage 卸载取消/原子写）、L-4（未接自动安装，未来需哈希/签名/名称清洗）、L-8 及版本/构建树追溯项仍按已记录限制/文档跟踪。

## 四、未验证/限制

- 未启动 GUI、未触发真实系统关机/注销、托盘退出、浏览器扩展 activate/封面下载或主题切换；本报告对这些路径的判断来自源码、MyGo 参考实现与无头测试。
- 未运行 -race（环境不支持/任务约束 CGO_ENABLED=0）；未重新打包 Release（不改 build/dist，沿用 Round2 已核对交付物；DELIVERY/audit-fixes 16:24 已有更新）。
- 仅只读复核 16:30 快照；之后并行改动需另行确认。
