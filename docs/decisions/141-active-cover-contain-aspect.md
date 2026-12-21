# 决策 141. 进行中任务封面改为嗅探页式等比完整显示

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-22　来源：用户追问“封面能不能学嗅探页一样不裁切”。
> 关系：修订决策 140 第 2 条及其验证；沿用决策 92 的嗅探页封面几何规则，保持进行中卡片左侧信息、右侧封面与既有无裁切封面槽位。已完成页网格/命令条、缩略图来源链和生命周期不改。

## 决策

1. **无图占位仍是 270×152**：`activeCover` 在缩略图未加载或没有可用来源时继续占用 270×152 DIP 的固定槽位（灰底 #DDDDDD / #999999 + 42 DIP VIDEO/MUSIC 图标），避免异步加载时卡片布局突然伸缩。
2. **有图后按图片原始比例收紧外框**：新增 `activeCoverGeometryFor(*ui.Bitmap)`，与嗅探页 `coverGeometryFor` 同一几何口径——在 270×152 最大槽位内取图片原始宽高比的最大等比矩形，外框与图片区域完全一致，无信箱黑边、无裁切、且至少贴合槽位的一边。16:9 → 270×151.875、4:3 → 约 202.67×152、1:1 → 152×152、9:16 → 85.5×152、21:9 → 270×约 115.71 DIP。
3. **等比完整绘制，圆角只作用于真实图片**：`ui.Box` 的宽/高改为读取 `p.thumbnail(id)` 的几何函数，外层只保留 `NoShrink` 与居中；加载后不再给外层设置背景、圆角或 Overflow Clip。`ui.Image.Fit(ui.Contain)` 铺满与图片同比例的外框，`s.Radius(8)` 放在图片上（对应嗅探页“圆角只裁实际图片区域”，沿用进行中卡片原 8 DIP 圆角）。占位继续由 `taskCoverPlaceholder` 自己绘制 8 DIP 圆角灰底。
4. **布局与生命周期不变**：封面外层 `NoShrink`，信息列继续 `Grow(1), MinWidth(0)`；封面变窄时信息列自然扩展、封面右边缘仍与卡片内容右侧对齐，标题/徽标/进度/按钮不会重叠。缩略图加载、迟到 cover_url、完成后复用、`pruneThumbs` 清理逻辑与 Key/无障碍标签均不改；已完成卡片仍按原决策 95 在整列网格中用 `Fit(ui.Contain)`，不跟随进行中槽位收缩。

## 验证

- `TestActiveCoverGeometryMatchesSniffPage`：nil 占位为 270×152；16:9、4:3、1:1、9:16、630:270 超宽图均保持自身宽高比、不超过槽位、至少贴合一个槽位维度，尺寸误差 ≤0.05 DIP。
- `TestActiveCoverShowsWholePictureByAspect`：5 种比例使用带四边红色边框、蓝色中心的真实 PNG 渲染；断言 Tester 中找到的外框与图片 rect 同尺寸、同比例，中心与四边（离边 4 px）像素分别保持中心色与边缘色，证明 `Contain` 完整显示且没有任何一边被 Cover 裁掉；取消后缩略图状态已清理。
- `TestActiveCardCoverAndNoAccentBar`（由 `TestActiveCardLegacyCoverAndNoAccentBar` 更名）：16:9 断言改为 270×151.875，同时保留去竖线、信息不重叠、720 宽布局与取消清理回归。其余占位/迟到封面/完成复用测试继续通过。
- 验证命令与结果见 `docs/progress.md` 对应条目。
