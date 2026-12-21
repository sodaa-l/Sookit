# 决策 130. 主题色切换按钮悬停对应各自主题色并加主题色边框（修订 129）

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户“悬停态要对应各自的主题色，且加上边框”，紧接“选中态也加上对应主题色边框”。
> 关系：修订 129。保留其“选中=侧栏选中配色、未选中=自身纯色底白字、失焦不适用”的分工，补正悬停配色与边框。

## 背景

决策 129 中悬停与选中都使用**当前激活 accent** 的 `Palette.SurfacePressed`，且描边与底色相同。结果是薄荷绿选中时悬停道奇蓝仍得到薄荷绿调的 `#DCEDE8`，无法对应道奇蓝自身主题色，也看不到边框。用户要求：悬停态要对应各自的主题色并加上边框；选中态也加上对应主题色边框。

## 决策

1. `internal/ui/kit/theme.go`：把原先内联的薄荷绿按下底色提取为常量 `mintSurfacePressedLight = "#DCEDE8"`、`mintSurfacePressedDark = "#1D3A35"`，`themed` 改用常量。新增 `AccentSurfacePressed(accent string) s.Color`：传入 `AccentDodgeBlue` 返回 `LightDark(#D2ECFF, #123C59)`，其它返回薄荷绿 `LightDark(#DCEDE8, #1D3A35)`（与 `themed` 的非道奇蓝分支一致）。它让按钮预览某个选项自身的主题色，而不依赖当前激活 accent。
2. `internal/ui/pages/settingspage/page.go` 的 `accentButton`：
   - `option := s.Hex(color)`；`optionSelected := kit.AccentSurfacePressed(color)`。
   - 共享 `hover := s.Hover(Background(optionSelected), TextColor(Palette.Text), BorderColor(option))`；`pressed` 使用同样配置（按下不闪回其它颜色）。
   - 选中分支常态：`Background(s.Palette.SurfacePressed)`、`TextColor(Palette.Text)`、`BorderWidth(1)`、`BorderColor(option)`，再加 `hover`/`pressed`。
   - 未选中常态：`Background(option)`、`TextColor(Palette.AccentText)`（白字）、`BorderWidth(1)`、`BorderColor(option)`，再加 `hover`/`pressed`。
3. 结果：选中与悬停的填充色改为**该选项自身 accent 的 SurfacePressed**（浅色薄荷绿 `#DCEDE8`、道奇蓝 `#D2ECFF`；深色 `#1D3A35` / `#123C59`），文字 `Palette.Text`（浅色 `#14221F`、深色 `#ECF3F1`），并始终带 1px 主题色边框（薄荷绿 `#3A9B8A`、道奇蓝 `#0098ff`）。选中状态也带边框；未选中常态仍是自身纯色底 + 白字。薄荷绿选中时悬停道奇蓝 = 淡蓝 `#D2ECFF` + 蓝边框 `#0098ff` + 深字；道奇蓝选中时悬停薄荷绿 = 淡薄荷 `#DCEDE8` + 薄荷绿边框 `#3A9B8A` + 深字。
4. 不处理失焦；不改几何 Padding/FontWeight、Key、点击选择、保存失败回滚。

## 验证

- `internal/ui/pages/settingspage/theme_accent_hover_test.go` 的 `TestAccentButtonHoverOwnAccentAndBorder`（由 `TestAccentButtonSidebarSelectedColors` 重写改名）：浅色与深色采样按钮内部底色、顶部边框行（按钮 Y 带小数，实际边框落在 `ceil(Y)` 行）以及按钮内精确文字颜色像素，验证：
  - `kit.AccentSurfacePressed` 对薄荷绿/道奇蓝在浅色、深色返回的 pair 分别为 `#DCEDE8/#1D3A35`、`#D2ECFF/#123C59`，并与激活主题的 SurfacePressed 对齐。
  - 选中薄荷绿常态/悬停/按下/移开：底色 `#DCEDE8`、边框薄荷绿 `#3A9B8A`、实际深色文字像素 `Palette.Text`，对比度 ≥7。
  - 未选中道奇蓝常态：底色和边框均 `#0098ff`、实际白色文字 `AccentText`，对比度 ≥3；在薄荷绿选中时悬停/按下：底色 `#D2ECFF`（道奇蓝自身，而非 `#DCEDE8`）、边框 `#0098ff`、深色 `Palette.Text`，对比度 ≥7。
  - 点击选中道奇蓝：悬停与移开后常态均 `#D2ECFF` + 蓝边框 + 深字；未选中薄荷绿常态纯 `#3A9B8A` + 白字；在道奇蓝选中时悬停薄荷绿：底色 `#DCEDE8`、边框薄荷绿 `#3A9B8A`、深色字（而非 `#D2ECFF`）。
  - 深色：选中道奇蓝常态 `#123C59` + 蓝边框 + 浅色 `Palette.Text`（对比度 ≥7）；未选中薄荷绿纯 `#3A9B8A` + 白字；悬停未选中薄荷绿 = `#1D3A35` + 薄荷绿边框 + 浅色字（对比度 ≥7）。
- 通过 `ui.Tester.Image()` 目检三张整页截图：选中薄荷绿（浅底+薄荷绿边框）、选中薄荷绿悬停（相同）、薄荷绿选中时悬停道奇蓝（淡蓝底+蓝边框+深字）；临时探针 `zz_hover_border_probe_tmp_test.go` 与 `.tmp/hover-border-*.png` 已删除。
- 验证命令：`CGO_ENABLED=0 go test -count=1 -run TestAccentButtonHoverOwnAccentAndBorder ./internal/ui/pages/settingspage/ -v` 通过；由于改动公共 `kit`，按 AGENTS 执行全量：首次 `CGO_ENABLED=0 go test -count=1 ./...` 时 `internal/download` 的 `TestContextCancellationKillsProcessTree`、`internal/gifconv` 的 `TestCancelKillsYTDLPProcess`、`internal/proc` 的 `TestCaptureBytesContextCancelsProcessTree`、`internal/queue` 的 `TestCancelKillsRealProcessTreeAndCleansWorkspace` 四个不相关的进程取消用例超时；单独重跑这四包全部通过；随后 `CGO_ENABLED=0 go test -count=1 -p 1 ./...` 全量串行通过，`CGO_ENABLED=0 go build ./...` 通过。未升版、未 push、未发布。
