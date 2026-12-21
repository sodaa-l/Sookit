# 决策 124. 监控卡片放宽内边距与内容间距（修订 123）

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户反馈“卡片内组件过于紧凑了，且组件距卡片边缘太近，请优化”；随后用户要求“按钮高度改回 30 DIP”。
> 关系：修订决策 123 的卡片内距/字号/按钮高度；不改自适应网格、封面尺寸、按钮顺序/行为/Key。

## 背景

决策 123 为了把卡片与封面等比缩小，同时收紧了卡片内边距（12→8）、主间隔（10→8）、详情行距（6→4）、标题（16→15）和按钮高度（~36→30）。用户实测截图显示内容贴边、四项详情行挤在一起、按钮过矮。

## 决策

1. `cardView`：`Padding(12)`、`Gap(12)`、`Radius(12)`——四周留白恢复 12 DIP，封面/详情/按钮三个区块之间用 12 DIP 明确分组，圆角恢复 12。
2. `cardDetails`：详情行距 `Gap(6)`；标题恢复 `FontSize(16)` 加粗；频道/状态/预计开播保持 13 DIP（不低于字号下限）。
3. `cardError`：内边距恢复 `(8,10)`、间隔 `6`、圆角 `8`；`cardProgress` 不变。
4. `monitorActionButtonStyle`：最终 `Height(30)`、`Padding(4,8)`（曾放宽到 `Height(34)`、`Padding(6,8)`，随后按用户要求把高度改回 30 DIP，并把纵向内边距同步回退到 4 以完整容纳 13 DIP 标签）；其余 `Grow(1), MinWidth(0), Radius(8), FontSize(13), FontWeight(Medium)` 与操作行 `Gap(8)` 不变。三按钮仍等分宽度、顺序/可见条件/点击不变；30 DIP 高度在 881 DIP 测试宽度（最窄网格列）下让 13 DIP“立即开始”完整显示。
5. 网格与封面不变：`cardsView` 继续 `Padding(8)` + `RepeatAutoFill(Fr(1).Min(250).Max(500))` + `GapX(16)/GapY(24)`；封面 `Width(Fill)`、`AspectRatio(16/9)`、`MinHeight(140)`、圆角 8、`Fit(Contain)`。卡片水平内边距 +8 DIP 后，封面内容宽度在 881/1400/700 DIP 测试宽度下约为 235.7/230.4/284 DIP（仍在已完成页同款 230–295 范围）。

## 验证

- `internal/ui/pages/monitorpage/card_layout_test.go`：按钮高度断言为 30 DIP（曾随中间版本改 34，按用户要求回退）；新增 `title.X ≥ 45−0.5`（页内边距 24 + 网格 8 + 卡片描边 1 + 卡片内边距 12）的贴边回归断言；其余封面尺寸/比例/按钮等宽断言保留。
- 881/1400/700 DIP 三宽度测试通过；`ui.Tester.Image()` 在 1100×860、881×640 重新预览目检，贴边与拥挤已改善，窄列无文字溢出；临时脚本与图片已删除。
- 定向 `CGO_ENABLED=0 go test -count=1 ./internal/ui/pages/monitorpage/...`、`CGO_ENABLED=0 go build ./...`、`git diff --check` 通过。
