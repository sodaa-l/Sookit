# 决策 128. 主题色切换按钮：选中态与悬停态样式对调（修订 127）

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 后续修订：决策 129 已按用户要求改为选中/悬停=侧栏选中配色、未选中=选项自身纯色底+白字；本页保留为历史。
> 日期：2026-12-21　来源：用户“把悬停态和选中态的样式调换一下吧”，并在确认选项中选择“悬停预览 ↔ 选中样式对调”。
> 关系：修订决策 127 的配色分工；保存、回滚、布局、Key 与点击行为不变。

## 背景与确认

决策 127 修复了默认 Hover 把选中按钮变成浅灰绿底白字的问题，当时的分工是：选中 = 主题强调色纯色底 + 白字；未选中悬停 = 候选色 12% 淡底 + 65% 同色描边 + 深色字。随后用户要求对调悬停态与选中态样式；经确认，含义为：**选中项改成原悬停预览样式（淡色底 + 同色描边 + 深色字）；未选中项悬停改成原选中样式（选项自身的纯色底 + 白字）**。

## 决策

`internal/ui/pages/settingspage/page.go` 的 `accentButton`：

- `option := s.Hex(color)` 仍是候选色本身。悬停/按下样式抽成两个共享 state：`hover := s.Hover(Background(option), TextColor(Palette.AccentText), BorderColor(option))`；`pressedColor := option.Mix(s.Hex("#000000"), 0.12)`，`pressed := s.Pressed(Background(pressedColor), TextColor(Palette.AccentText), BorderColor(pressedColor))`。悬停使用选项自身颜色，不随当前选中的 accent 变；按下在同色上略加深 12%。
- **选中分支常态**改为原悬停预览：`Background(option.Alpha(0.12))`、`TextColor(Palette.Text)`、`BorderWidth(1)`、`BorderColor(option.Alpha(0.65))`，再附上共享的 `hover`/`pressed`。
- **未选中分支常态**保持中性：`Background(SurfaceHover)`、`TextColor(Palette.Text)`、`BorderWidth(1)`、`BorderColor(Palette.Border)`，再附上共享的 `hover`/`pressed`。
- 状态同时成立时 Hover/Pressed 生效：选中按钮被悬停时也显示纯色高亮（按下更深），指针移开后回到选中淡色；选中/未选中切换后同样如此。点击选中、保存失败回滚、`Padding(8,14)`、`FontWeight(Medium)`、Key、布局均未改。深色主题跟随其底色与 Palette 文字自动适配。

### 浅色实测（设置页卡片上按钮右侧内边距像素）

| 状态 | 薄荷绿 | 道奇蓝 |
| --- | --- | --- |
| 选中常态 | `#E7F3F1` (231,243,241)，深色字 | `#E0F2FF` (224,242,255)，深色字 |
| 悬停（任意项） | 纯色 `#3A9B8A` + 白字 | 纯色 `#0098ff` + 白字 |
| 按下（任意项） | 加深为 `#338879` (51,136,121) | 加深为 `#0086E0` (0,134,224) |

深色实测选中道奇蓝常态 `#152C3C` (21,44,60)，悬停仍为纯色 `#0098ff`；深色下悬停未选中薄荷绿为纯色 `#3A9B8A`。

## 验证

- `internal/ui/pages/settingspage/theme_accent_hover_test.go` 的 `TestAccentButtonSelectedHoverSwap`（替代原 `TestAccentButtonHoverStates`）：浅色下采样断言选中薄荷绿常态淡底→悬停纯薄荷绿→按下 `#338879`→移开回淡底；未选中道奇蓝常态中性→悬停自身纯蓝（验证不是当前 mint accent）→按下 `#0086E0`；释放选中蓝后指针仍悬停时保持纯蓝，移开后成为 `#E0F2FF` 淡底；蓝色选中时悬停未选中薄荷绿仍为纯薄荷绿；深色中断言选中蓝常态 `#152C3C`、悬停纯蓝、悬停未选中薄荷绿纯薄荷绿。对淡底深色字断言对比度 ≥7，对纯色白字断言对比度 ≥3。
- 通过 `ui.Tester.Image()` 目检浅色“选中薄荷绿常态”、浅色“悬停道奇蓝”、深色“选中道奇蓝时悬停薄荷绿”三张整页截图；临时探针 `zz_accent_swap_probe_tmp_test.go` 与 `.tmp/swap-*.png` 已删除。
- `CGO_ENABLED=0 go test -count=1 -run TestAccentButtonSelectedHoverSwap ./internal/ui/pages/settingspage/ -v` 通过；设置页全量测试与 `CGO_ENABLED=0 go build ./...` 结果见 progress。未升版、未 push、未发布。
