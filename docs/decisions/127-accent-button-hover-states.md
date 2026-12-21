# 决策 127. 主题色切换按钮悬停/按下样式修复

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 后续修订：决策 128 已按用户要求对调选中态与悬停态样式；本决策保留为问题定位与背景。
> 日期：2026-12-21　来源：用户附截图反馈“悬浮在主题色切换按钮上的样式太丑了吧”。
> 关系：只改 `internal/ui/pages/settingspage/page.go` 的 `accentButton` 状态配色；选中/保存/回滚逻辑与布局不变。

## 背景

`accentButton` 只用 `s.Dynamic` 设置了常态的 `Background`、`TextColor`、`BorderWidth`、`BorderColor`，没有覆盖 MyGo `Button` 自带的 `Hover(SurfaceHover)` 与 `Pressed(SurfacePressed)`。选中项的常态为 `Accent` 底 + `AccentText` 白字，悬停时底色被默认状态样式覆写为浅灰绿 `SurfaceHover #EFF6F4` 而文字仍是白色，几乎不可读；实测选中薄荷绿：常态 `#3A9B8A` → 悬停 `#EFF6F4` → 按下 `#DCEDE8`。未选中项常态与悬停同为 `#EFF6F4`（悬停无可见反馈），按下才变 `#DCEDE8`。

## 决策

1. `accentButton` 预先取得候选色 `option := s.Hex(color)`。选中分支保留 `Background(Accent)`、`TextColor(AccentText)`、`BorderColor(Accent)`，并显式设置 `Hover(Background(AccentHover), BorderColor(AccentHover))`、`Pressed(Background(AccentPressed), BorderColor(AccentPressed))`——沿用主题的标准强调色状态 shade，亮/暗与薄荷绿/道奇蓝自动适配。实测浅色薄荷绿：常态 `#3A9B8A` → 悬停 `#338879` → 按下 `#2C7468`，白字保持可读。
2. 未选中分支常态保持 `SurfaceHover` 底、`Text #14221F` 字、`Border` 描边；悬停时用候选色预览：`option.Alpha(0.12)` 底 + `option.Alpha(0.65)` 描边；按下为 `option.Alpha(0.20)` 底 + `option` 描边。文字始终用 `Palette.Text`，不随候选色变浅。浅色下悬停道奇蓝实测 `#E0F2FF`、按下 `#CCEAFF`（即 `#0098ff` 12%/20% 覆在白卡上）；选中项仍以当前主题色为准。
3. 不改几何与行为：`Padding(8,14)`、`FontWeight(Medium)`、1px 描边、`theme-color-mint`/`theme-color-blue` Key、点击选择、保存失败回滚均不变；不改其它按钮，不加动画。

## 验证

- 新增 `internal/ui/pages/settingspage/theme_accent_hover_test.go` 的 `TestAccentButtonHoverStates`：浅色 Sookit 主题挂载设置页，滚动到主题颜色区，在按钮右侧内边距采样像素，断言选中薄荷绿常态=Accent、悬停=AccentHover、按下=AccentPressed、移开后回 Accent，且悬停底色与 `AccentText` 对比度 ≥3.5；未选中道奇蓝常态=SurfaceHover、悬停=(224,242,255)、按下=(204,234,255)，悬停时与 `Text` 对比度 ≥7；释放后选中蓝、指针仍在选中蓝上时底色跟随蓝色 `AccentHover` 且对比度 ≥3.5。
- 用 `ui.Tester.Image()` 目检“悬停选中薄荷绿”与“悬停未选中道奇蓝”两张整页截图：前者为深薄荷绿底白字，后者为淡蓝底 + 蓝描边 + 深色字；临时测试与 `.tmp/settings-accent-hover-*.png` 已删除。
- `CGO_ENABLED=0 go test -count=1 ./internal/ui/pages/settingspage/...`、`CGO_ENABLED=0 go build ./...` 通过；`gofmt` 与 `git diff --check` 无差异。未升版、未 push、未发布。
