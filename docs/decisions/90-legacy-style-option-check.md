# 决策 90. 嗅探默认视图用原仓风格的圆形对勾替代「已选」文字徽标

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-20　来源：用户要求「把默认视图的“已选”改为原仓一样的勾」。

## 旧仓依据

- 旧仓 `src/sookit/widgets/option_row.py` 的 `OptionRow`：右侧固定 18 DIP 单选圈，未选中为空心灰圈，选中为强调色实心圆 + 白色对勾；选中时标题文字也变为强调色。卡片背景用强调色低透明度、边框强调色，未选中标题为正文色。
- 新仓此前以右上角「已选」文字徽标（`kit.Badge`）表达选中，虽几何稳定，但视觉上与旧仓不一致。

## 实现

- 卡片外层由纵向 `Column` 改为横向 `Row`（`Align(Center), Gap(10)`）：左侧 `Column(Grow(1), MinWidth(0), Gap(3))` 保留标题、副标题、规格三行，右侧是专用 `optionSelectionMark`。
- `optionSelectionMark`：固定 `18×18 DIP`、`Radius(999)`、`BorderWidth(1)` 的圆形，`NoShrink(true)`，在两种状态下尺寸不变：
  - 选中：`Background(Accent)` + `BorderColor(Accent)`，内部显示 13 DIP 的 `ui.Icon(kit.Get("check"))`，颜色 `Palette.AccentText`（默认薄荷强调色下为白色）。
  - 未选中：透明背景 + `Palette.TextMuted` 空心描边，不显示勾。
- 选中卡片的标题通过 `s.Dynamic` 切换为 `Palette.Accent`，未选中为 `Palette.Text`；边框宽度恒为 1 DIP，选中只切换强调色边框与 `Accent.Alpha(0.10)` 浅底。
- 移除 `kit.Badge("已选")` 与标题行的固定 22 DIP 高度；圆形指示器标记 `Label` 为「已选」/「未选中」，供无障碍与测试读取，但界面不显示「已选」文字。
- 点击选择逻辑、Key（`opt-<id>` 等）、卡片自适应列数、标题/副标题/规格字体下限与长规格换行均不变。

## 验证

- 扩展 `TestOptionCardsKeepGeometryWhenSelectionChanges`：每一步点击后除断言 6 张卡片 X/Y/W/H 与基线完全相等外，还断言可访问树中恰有 1 个「已选」与 5 个「未选中」；原有 `countExact(tt.Texts(), "已选")` 断言继续通过（现在来自圆形指示器的无障碍标签，而非可见徽标文字）。
- 无头渲染截图人工检查（880×820，3 视频 + 3 音频 HLS 夹具，13 DIP 下限）：选中卡为强调色 1px 边框 + 浅底 + 强调色标题 + 右侧强调色实心圆白色对勾；未选中卡右侧为空心灰圈；三列铺满、无截断或越界。临时渲染测试文件已删除。
- 全量 `CGO_ENABLED=0 go test -count=1 ./...`、`go vet ./...`、`go tool mygo vet ./...` 通过；同日修订版本发布为 `build.261220.6` / `261220.6`。
