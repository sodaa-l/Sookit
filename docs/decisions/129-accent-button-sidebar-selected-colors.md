# 决策 129. 主题色切换按钮配色对齐侧栏选中态

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 后续修订：决策 130 已按用户要求改为悬停使用各自选项的主题色并加主题色边框，选中态也加同色边框；本页保留为历史。
> 日期：2026-12-21　来源：用户“改：选中态和悬浮态的颜色改为和侧栏选中态一致，未选中态改为使用该选项自身颜色的纯色底和白字”。
> 关系：修订 128；用户补充“失焦不适用这几个按钮”，因此不引入窗口失焦切换。保存、回滚、布局、Key 与点击行为不变。

## 背景

决策 128 后：选中常态 = 候选色 12% 淡底 + 65% 描边 + 深色字；悬停 = 该选项自身纯色底 + 白字；未选中常态 = `SurfaceHover` 中性底 + 深色字。用户要求改为：**选中态与悬浮态使用侧栏选中态的配色；未选中态使用该选项自身颜色的纯色底和白字**。用户随后明确“失焦不适用这几个按钮”，故只采用窗口激活时的侧栏选中配色，不随 `WindowActive` 切换失焦灰。

## 决策

`internal/ui/pages/settingspage/page.go` 的 `accentButton`：

- 共享 `hover := s.Hover(Background(s.Palette.SurfacePressed), TextColor(Palette.Text), BorderColor(s.Palette.SurfacePressed))`；`pressed` 使用同一组颜色。
- **选中分支常态**：`Background(s.Palette.SurfacePressed)`、`TextColor(Palette.Text)`、`BorderWidth(1)`、`BorderColor(s.Palette.SurfacePressed)`，再附上 `hover`/`pressed`。
- **未选中分支常态**：`Background(option)`（`option := s.Hex(color)` 即该选项自身颜色）、`TextColor(Palette.AccentText)`（薄荷绿/道奇蓝的浅色与深色主题均为白字）、`BorderWidth(1)`、`BorderColor(option)`，再附上 `hover`/`pressed`。
- 因此选中、悬停（包括悬停已选中项）与按下的背景/文字/描边都使用侧栏选中态激活配色 `SurfacePressed` + `Palette.Text`：浅色薄荷绿主题 `#DCEDE8`、道奇蓝主题 `#D2ECFF`，文字 `#14221F`；深色对应 `#1D3A35` / `#123C59` 与 `#ECF3F1`。未选中项不论当前主题色为何，都显示自己的纯色底 + 白字：薄荷绿 `#3A9B8A`、道奇蓝 `#0098ff`。按下不额外加深，避免闪回其它颜色。
- 不随窗口失焦切换：`accentButton` 不读取 `WindowActive`；不向 `kit` 新增令牌、不改 `shell`（曾试加共享失焦令牌，按用户“失焦不适用这几个按钮”已完全撤回，这两个文件最终无改动）。`Padding(8,14)`、`FontWeight(Medium)`、Key、保存失败回滚、布局均不变；深色主题由 `Palette` 自动解析。

## 验证

- `internal/ui/pages/settingspage/theme_accent_hover_test.go` 的 `TestAccentButtonSidebarSelectedColors`（替代 `TestAccentButtonSelectedHoverSwap`）用 `ui.Tester` 在浅色下采样按钮右侧内边距，并统计按钮内精确文字颜色像素，确认实际文字颜色：
  - 薄荷绿选中常态/悬停/按下/移开后底色均 = `s.Palette.SurfacePressed`（浅色薄荷绿 `#DCEDE8`），实际文字像素 = `Palette.Text`，对比度 ≥7。
  - 道奇蓝未选中常态 = 纯蓝 `#0098ff` + 白色 `AccentText`，对比度 ≥3；在薄荷绿主题下悬停/按下该未选中项 = 薄荷绿主题的 `SurfacePressed #DCEDE8` + `Palette.Text` 深色字。
  - 点击后选中道奇蓝：指针仍在按钮上及移开后底色均 = 蓝色主题的 `SurfacePressed #D2ECFF` + `Palette.Text`；未选中薄荷绿常态回到纯薄荷绿 `#3A9B8A` + 白字，悬停则 = 蓝色主题的 `SurfacePressed #D2ECFF` + `Palette.Text`。
  - 深色：选中道奇蓝常态 = `#123C59` + 浅色 `Palette.Text`，对比度 ≥7；未选中薄荷绿常态 = 纯 `#3A9B8A` + 白字；悬停该未选中项 = 蓝色主题深色 `SurfacePressed #123C59` + `Palette.Text`。
- 验证命令：`CGO_ENABLED=0 go test -count=1 -run TestAccentButtonSidebarSelectedColors ./internal/ui/pages/settingspage/ -v` 通过；随后执行 `CGO_ENABLED=0 go test -count=1 ./internal/ui/pages/settingspage/...` 与 `CGO_ENABLED=0 go build ./...`。未升版、未 push、未发布。
