# 决策 117. 通知点击路由与浏览器 status.dark 真实主题（D-10/D-11）

> 日期：2026-12-21　来源：完成剩余 P2 清单；旧仓 notifier/main_window 只读参考。

## D-10 通知点击与动作能力

- 核查 MyGo v1.0.0-beta.14 `mygo.NotificationOptions`：仅 ID/Title/Subtitle/Body/Silent/Level/Group/Image/Sender，无自定义动作按钮/ToastButton 扩展；因此旧版“打开文件夹”独立按钮无法 1:1 复原，已记录为框架边界。通知本身仍受 `general.toast_notification` 开关与“仅主窗口不在前台”焦点门控约束，通知 ID 继续每次递增生成，不跨任务复用覆盖。
- 页面级通知补点击路由（`app.Notify(..., func(){ app.ShowPage(page) })`，点击由 desktop.notify 统一 showMain 后切页）：
  - 监控页频道嗅探完成/无结果/失败 → `monitor`；
  - 嗅探页嗅探成功/失败 → `sniff`；
  - 动图页 GIF 转换完成 → `gif`（解析成功/失败/未找到仍由决策 109 路由 gif）；
  - 浏览器封面下载完成/失败 → `sniff`（旧仓 notify_result_notice 默认 youtube 目标，取代之前仅打开文件夹/无动作）；
  - 组件更新/工具新版本/Sookit 新版本继续 → `settings`。
- 桌面队列事件（`desktop.onQueueEvent`）：`queuepage.Page.SelectTab(completed bool)` 新增（线程安全，投递 UI 线程切标签）；“下载已开始”“任务失败”点击切到队列进行中标签；“任务完成”点击切到队列已完成标签，并按旧仓 `_resolve_open_dir` 顺序（metadata.out_dir → OutputDir → 输出文件目录 → OutputPath/所在目录，且目录必须存在）同时打开输出文件夹，以单次点击合并旧版“正文点击 + 打开文件夹按钮”的两个能力。无输出目录时只切页不打开。打开文件夹继续经既有异步 explorer 进程路径。
- 测试：新增 root `desktop_d10_d11_test.go` 验证完成/失败通知点击把真实 shell 从 monitor 切到 queue、浏览器封面失败通知点击路由 sniff、`resolveTaskOpenDir` 各回退；`gifpage/route_test.go` 与 monitor/sniff `route_test.go` 验证各页面 Notify 的点击目标；`queuepage/tab_test.go` 验证 SelectTab。原通知解析测试与门控测试保留。

## D-11 浏览器 status.dark

- `desktop_browser.go` 的 status 不再固定 `dark:false`：`browserDarkMode()` 每次请求都查询，不缓存。`themeDark` 测试钩子优先；否则经 `callOnUI` 在窗口 UI 上下文读 `ui.Current().Theme().Dark`（已合并保存/应用内主题源与跟随系统结果）；无 UI 上下文时按 `savedThemeSource(cfg)` + `resolveThemeDark` 回退：
  - `dark` → true；`light` → false；`system`/空/未知 → 取系统深色状态；`currentUIDark` 对无窗口 panic 做保护。
- 切换主题无需重启：每次 status 都读取当前窗口解析值；status 仍不受扩展总闸限制（沿用原逻辑）。
- 测试：root `TestResolveThemeDarkParsesLightDarkSystem`（light/dark/system/空/未知 × 系统深浅）；`TestBrowserStatusDarkFollowsResolvedThemeWithoutRestart`（同一桌面实例连续请求，眼随解析结果 false→true→false）；`TestCurrentUIDarkTracksSetTheme`（同一 Tester 窗口内 `SetTheme(ui.LightTheme()/DarkTheme())` 后读取立即变化）。未在真实 Chrome 扩展侧复测菜单配色。
