# 决策 113. 监控卡片对齐旧版、封面加载/自动封面文件与失败自动重试（D-03/D-04）

> 日期：2026-12-21　来源：用户要求完成剩余 P1/P2，并明确“直播监控页的卡片和详情及按钮请参照原版（如图所示）”。
> 关系：实现 FEATURE_PARITY_CHECKLIST D-03、D-04；旧仓 `pages/monitor_page.py`、`widgets/monitor_card.py` 仅作只读行为参考。
> 修订：卡片/封面/按钮尺寸已由决策 123 调整为“已完成”页同款自适应缩略图网格与等比缩小样式；本决策的封面加载、自动封面、失败重试与按钮行为不变。

## 卡片与详情

- 每张卡片为 `monitorpage.Page.cardView`：白色圆角 Surface、12 DIP 内边距、10 DIP 间隔，自上而下为 16:9 圆角封面（Key `monitor-cover-<id>`）→ 粗体两行标题 → “频道：…” → 状态文本 → “预计开播：YYYY-MM-DD HH:MM”/“开播时间待定” → 操作按钮行。
- 去掉旧新仓自加的头部图标/徽标/“打开链接”等；状态文本直接显示 `StatusText`（等待时含倒计时全角括号文案）或 `Status`。下载进度条/百分比/速度/ETA 与错误块只在对应状态出现，不遮挡状态与重试。
- 按钮固定顺序与旧版对齐：`观看`（始终可用，打开原链接）、`立即开始`（仅 `Waiting && !Downloading` 显示，主按钮）、`删除`（下载中显示 `取消`，移除卡片并取消其队列任务/监视）。三个按钮等宽增长（`s.Grow(1), s.MinWidth(0)`），稳定 Key 仍为 `monitor-watch-/start-/remove-<id>`。

## 封面加载

- `CardModel` 新增 `cover *ui.Signal[*ui.Bitmap]` 与 `coverState *ui.Signal[string]`（初始“封面加载中…”，失败“暂无封面”，成功为空串）。
- 卡片创建时 `startCardCover` 在后台按 `CoverThumbs(rawURL)`（默认 `sniff.GetThumbnailsList`）的 YouTube 五档顺序用 `FetchCover`（默认 10 秒超时、UA Mozilla/5.0、32MiB 上限的带取消 HTTP GET）下载；后台用 `image.DecodeConfig`（PNG/JPEG/GIF）筛选，回 UI 线程才 `ui.DecodeBitmap` 并写信号。全部失败或非 YouTube 直接显示“暂无封面”，不阻塞轮询/队列。
- 取消与迟到保护：所有封面/自动封面任务登记在 `coverJobs[cardID] ctx/cancel`；删除卡片只取消该卡任务，`StopAll`/页面清理取消全部并 `WaitGroup.Wait()`；回调经 `p.post(gen, …)` 且校验 `p.cardByID(id)==card`，已移除卡片/错误目录的结果一律丢弃。

## 完成后自动保存标题_cover.jpg

- 监控下载成功完成事件（`handleQueueEventUI`/快速路径 `finishEnqueueUI`）启动后台 `startAutoCover`，不占队列槽：输出目录优先取任务 `OutputDir`/`metadata.out_dir`、再 `OutputPath` 所在目录/监控设置/App.DownloadsDir；标题取任务标题/卡片标题；URL 取任务 metadata.url/卡片 URL；取 `CoverThumbs` 第一档写入 `<outDir>/<safe_title>_cover.jpg`。
- `safeMonitorCoverTitle` 严格照旧仓过滤器：仅保留 Unicode 字母/数字、空格及 `_-.,()[]`，其余剔除（不同于 `app.CoverFilenameBase` 的空格替换/截断规则）。
- 默认写入 `defaultDownloadMonitorCoverFile`：带 ctx + 15 秒超时、UA Mozilla/5.0、64KiB→LimitReader 32MiB 流式写入同目录临时文件 `.sookit-monitor-cover-*.part`，完成校验非空且 ctx 未取消后 `os.Rename` 原子覆盖目标；失败/取消删除临时文件且不动既有目标。
- 成功/失败只写监控页内部诊断日志（`封面已自动下载: 路径` / `封面自动下载失败: …` / `未找到可用封面`），不弹系统通知；退出/删除时取消。
- 注入点：`FetchCover`、`CoverThumbs`、`DownloadCoverFile`；所有测试改用假实现，避免真实网络。

## 失败自动重试（D-04）

- 队列任务进入 Failed（事件 `EventTaskFailed`/`EventTaskUpdated` 或入队快速终结路径）时：`claimTerminal("failed", taskID)` 去重 → 卡状态置“等待重试”、清 `Downloading/Waiting/Progress/Speed/ETA/ProgressText/Error/QueueTaskID` → 后台 `Queue.RemoveFailed(taskID)` 清理失败项并移出 `queueOwner` → 记录日志“下载失败，等待重试，N秒后重新检测: 错误” → `startCardRetry` 注册新的 `cardWorker`，先等一个当前轮询间隔（`waitInterval` 可被删除/退出取消）再 `pollCard`。
- 无重试次数上限（与旧仓一致）；再次检测到 was_live/live/需下载状态时正常 `submitDownload` 生成新任务 ID。删除卡片或 `StopAll` 会取消等待/轮询 worker；旧 worker 的迟到 defer 只在自己仍是 `workers[id]` 时删除，不能误删新重试 worker。
- 终结去重：`terminalHandled` 记录 `failed:<id>`/`completed:<id>`，防止 `finishEnqueueUI` 快速路径与随后排队的队列事件重复启动覆盖任务或重试。取消状态（`TaskStatusCancelled`）仍走 `applyQueueState` 显示“已取消”，不自动重试。

## 验证与边界

- 新增测试：`internal/ui/pages/monitorpage/cover_retry_test.go`（旧版按钮/详情、封面成功与移除取消、WEBP 占位、自动封面路径/过滤/URL/内容、移除取消自动封面、默认写入成功/404/取消清理与既有文件保留、失败后 was_live 再次提交且首失败项清理）、`route_test.go`（通知路由）、`drop_test.go`；原 page_test 更新按钮文案/滚动点击/失败重试用例。测试注入后无真实网络。
- 真实公网 YouTube 封面响应、真实下载完成后文件系统权限/并发覆盖、旧 Qt 同名文件覆盖细节仍按原仓 `open(...,"wb")` 语义由原子覆盖近似；未在真实直播链路端到端实测。
- 关联：FEATURE_PARITY_CHECKLIST D-03/D-04；DELIVERY；internal/ui/pages/monitorpage/{page,actions,worker,model,cover}.go。
