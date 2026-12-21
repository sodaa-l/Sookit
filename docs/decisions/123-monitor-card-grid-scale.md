# 决策 123. 监控卡片改用已完成页缩略图网格并等比缩小卡片与按钮

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户反馈“这封面也太大了吧。封面大小对齐‘已完成’页，然后将视频的卡片及其按钮等比缩小就行”。
> 关联：修订决策 113 的卡片尺寸；封面加载、自动封面、失败重试与按钮顺序/行为不变。
> 修订：卡片内边距、主间隔、详情行距、标题/按钮高度在决策 124 中放宽（内边距 8→12、主间隔 8→12、详情行距 4→6、标题 15→16、按钮高度曾放宽到 34，随后按用户要求改回 30）；自适应网格与封面尺寸不变。

## 决策

1. `internal/ui/pages/monitorpage/page.go` 的 `cardsView()` 由“半区 + Wrap 行”改为与 `queuepage.completedPane` 相同的自适应缩略图网格：`Padding(8)`、`Columns(RepeatAutoFill(Fr(1).Min(250).Max(500)))`、`GapX(16)`、`GapY(24)`、`AlignContent(Start)`，根 Key 为 `monitor-grid`。监控卡片不再使用 `Width(Percent(48.5)) / MinWidth(320) / MaxWidth(520) / Grow(1)`，而是 `Width(Fill)` 填满所在网格列；同一窗口宽度下封面最多与已完成页等大（881/1400/700 DIP 测试宽度下宽约 244/236/292 DIP，旧卡片固定接近 500）。
2. 卡片（`cardView`）随封面等比收紧：内边距 12→8、子项间隔 10→8、圆角 12→10；`cardCover` 保持 `Width(Fill)`、`AspectRatio(16:9)`、`Fit(Contain)`，新增与已完成页一致的 `MinHeight(140)`，圆角 10→8。
3. 卡片文案层（`cardDetails`）间隔 6→4、标题字号 16→15（其余字号维持 13 DIP 下限不变）；错误块内边距 (8,10)→(6,8)、间隔 6→4、圆角 8→6；进度条与状态文本逻辑不变。
4. 三个操作按钮（观看 / 立即开始 / 删除或取消）共用 `monitorActionButtonStyle`：`Grow(1), MinWidth(0), Height(30), Padding(4,8), Radius(8), FontSize(13), FontWeight(Medium)`，随卡片变窄等分宽度、高度收紧到 30 DIP；默认配色/悬停与原有 Key、顺序、可见条件、点击行为均不变。
5. 未改输入面板、页头、滚动容器与封面加载链；不加字面 `Scale` 变换（会破坏点击命中区），只用布局尺寸等比收缩。

## 验证

- 新增 `internal/ui/pages/monitorpage/card_layout_test.go` 的 `TestMonitorCardGridMatchesCompletedThumbnailSize`：加载真实解码的 16:9 封面，在 881 / 1400 / 700 DIP 窗口下断言封面宽度等于卡片内容宽度（230–295）、高度按 16:9 且不小于 140、三按钮等分宽度（仅保留普通按钮 1 DIP 描边带来的 2 DIP 差）、按钮高 30 DIP。
- 用 `ui.Tester.Image()` 在 1100×860 与 881×640 导出无头预览自检：卡片、封面、标题、三按钮均无溢出/裁切；临时预览脚本与图片不进入仓库。
- 定向测试 `CGO_ENABLED=0 go test ./internal/ui/pages/monitorpage/...` 通过，最终门禁结果见 `docs/progress.md`。
