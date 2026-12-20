# 决策 109. 动图解析结果系统通知

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户指定做差异清单 D-09（P2，缩水）。
> 状态：已实现并测试；未构建发布包，版本仍 .13。

## 背景

差异清单 D-09：旧仓 `gif_page.py` 在解析成功、未找到动图/视频、解析失败时调用 `notify_result_notice`；新仓 `finishParse` 只更新页面 alert/status/日志，没有系统通知，且 `app.Hooks` 没有按目标页切换的路由。

## 旧仓语义（gif_page.py 773–818、notifier.py 282–303）

- 成功：headline `解析成功`，subject = 推文标题或解析 URL（`_last_title or _parsing_url`）；detail 有视频时为 `共解析到 {n} 个动图、{m} 个视频`，否则 `共解析到 {n} 个动图`。
- 0 条：headline `未找到动图`，detail `该链接没有动图或视频（推文只含图片）`。
- 失败：headline `解析失败`，subject = 解析 URL，detail = 错误摘要（截断 200 字）。
- 点击正文路由到目标页 `TOAST_TARGET_GIF`；门控为 `toast_notification` 开关 + 主窗口不在焦点（可见且聚焦时不弹）。

## 实现

- `internal/ui/pages/gifpage/actions.go`：`finishParse` 在原有的 `p.stopped.Load() || p.gen.Load() != gen` 守卫之后三个分支各调用一次 `notifyParseResult`：
  - err 分支先沿用现有超时映射（`context.DeadlineExceeded` → `解析超时，请稍后重试`）并 `truncateRunes(msg, 200)`；
  - 0 条分支 subject 为 `parseResultSubject(p.lastTitle, clean)`，detail 为 `该链接没有动图或视频（推文只含图片）`；
  - 成功分支在 `startCovers` 前发通知，统计 `countItems(res.Items)`：有视频用 `共解析到 N 个动图、M 个视频`，否则 `共解析到 N 个动图`。
- `notifyParseResult(headline, subject, detail)` 用 `app.Notify` 发送（body 为 subject + "\n" + detail；MyGo 通知只有 title/body，等价于旧仓三段结构），click 回调为 `p.app.ShowPage("gif")`。使用 `app.Notify` 因此自动沿用 desktop.notify 的 toast 开关与焦点门控；`truncateRunes` 超限时保留 200 字并追加省略号（新仓统一约定）。
- 路由：`internal/app/app.go Hooks` 新增 `ShowPage func(pageID string)` 与 `(*App).ShowPage(id)`（无路由时回退 ShowWindow 兼容旧注入）；`desktop.run` 注册 `ShowPage: d.showPage`；`desktop.showPage(id)` 调 `host.Go(id)` + `showMain()`（可从通知回调的任意 goroutine 安全调用，和旧仓点击后显示主窗并切目标页一致）。
- 门控提取：`desktop.go` 新增纯函数 `toastGateOpen(toastEnabled, focused, visible bool) bool`（`toastEnabled && !(focused && visible)`），`desktop.notify` 使用它（行为不变：cfg=nil 视为开启）。
- 不触碰下载流程的 `GIF 转换完成`（`finishTask`）和通用队列任务完成通知；解析通知只在 `finishParse` 三个结果分支调用，不会额外叠加任务完成通知。取消/被新解析取代的旧结果在守卫处提前返回，不通知。

## 测试

`internal/ui/pages/gifpage/notify_test.go`（注入 `app.Hooks.Notify` 捕获 title/body/click，`Hooks.ShowPage` 捕获路由）：
- `TestParseSuccessNotificationCountsAndRoutesToGif`：fixture（2 动图+1 视频）→ title `解析成功`、body `测试推文\n共解析到 2 个动图、1 个视频`；click 调 ShowPage("gif")；无多余通知。
- `TestParseSuccessNotificationWithoutVideos`：仅动图 → `纯动图\n共解析到 1 个动图`。
- `TestParseNoItemsNotification`：带标题与空标题两种（后者 subject 回退 URL）→ `未找到动图` + `该链接没有动图或视频（推文只含图片）`。
- `TestParseFailureNotificationVariants`：普通错误、`context.DeadlineExceeded`（文案 `解析超时，请稍后重试`）、超长错误（200 字+省略号）。
- `TestSupersededParseDoesNotNotifyOldResult`：浏览器直推取代在途解析，只有新解析的成功通知，旧解析取消后无通知。
- `TestStopCancelsParseWithoutNotification`：页面 Stop 取消在途解析后无通知。
- `desktop_notify_test.go`：`TestToastGateOpen` 覆盖开关/焦点/可见性真值表；`TestAppShowPageUsesRouterOrFallsBackToWindow` 覆盖 ShowPage 路由与回退。

## 关联

- 完成 D-01 验收中“解析结果/失败按 D-09 通知”的待办；D-01 其余项已在决策 107 完成。
- D-10 的其余页面级通知路由（嗅探/监控/settings/queue 等）仍未做；本次只加了动图解析结果通知的 target 路由与通用 ShowPage hook。
