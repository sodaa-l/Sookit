# 决策 120. 标题栏玻璃模糊仅覆盖窗口控制按钮矩形

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户要求 title bar 的玻璃模糊只覆盖最小化/最大化/关闭三个键的范围，并确认拆分方案。
> 关联：修订决策 97/98 中顶部条玻璃模糊的覆盖范围；拖动条几何、Vibrancy、背景回退与页面安全区均沿用。

## 决策

1. **拖动条与模糊层分离**：`internal/ui/shell/shell.go` 的 `mainPane` 中，`page-top-edge`（Key/Label「窗口顶部拖动区」）仍绝对定位在 Top=0、Left=0、Right=0，高 `kit.WindowTopInset()`，保留 `DragWindow()`。它继续负责拖动、双击最大化和页面顶部安全区；背景仍随 `c.Vibrancy()` 切换为透明 / `mainBackdropFallback`，但不再挂 `MaterialFunc` 或 `glass.Blur`，因此 Vibrancy 开启时全宽顶部拖动条本身不产生模糊带。
2. **独立的窗口按钮玻璃层**：在 `page-top-edge` 之后叠加同级 `Box`：Key `window-controls-glass`、Label「窗口按钮玻璃」、`IgnoreInput(true)`，绝对定位 Top=0、Right=0，宽取 `c.TitleBar().Get().Right`、高取 `kit.WindowTopInset()`，元素背景透明。`MaterialFunc` 仅在 `c.Vibrancy().Get()` 为 true 且 `Right > 0` 时返回无着色 `glass.Blur{Radius: 6}`，否则返回 nil。
3. **范围由 MyGo `TitleBar` 决定**：MyGo beta.14 在 Windows 下每个系统按钮占 46 DIP 宽并填满标题栏高度；三键可见时 `Right=138`、`Height=46`，玻璃层即精确落在右上角 `x=窗口宽-138, y=0, 138×46` 的矩形内，仅该矩形内滚过的内容被模糊，主区顶部其余内容保持清晰。只显示关闭键时宽收窄为 46；全屏或无控件时 `Right=0`、`Height=0`，玻璃层不绘制。原生按钮仍是 MyGo 的独立分层子窗口，位于应用内容之上，悬停/按下底色照常覆盖玻璃层。
4. **交互与回退**：玻璃层 `IgnoreInput(true)`，点击/拖动穿透到下方的全宽 `page-top-edge`，标题栏拖动与双击行为不变。Vibrancy=false 时 `page-top-edge` 仍用不透明回退色遮住整条顶部区域、`glass` 返回 nil，行为与决策 98 的回退一致。`VibrancyUnderPage` 带来的整窗系统材质仍作用于整个窗口，不能裁剪到按钮；本决策限定的是应用层 `glass.Blur`。

## 验证

- 新增 `internal/ui/shell/shell_test.go` 的 `TestTitleBarBlurCoversOnlyWindowControls`：测试页在主区绘制黑白竖条纹（含顶部条下方），`SetVibrancy(true)` + `SetTitleBar(Height:46, Right:138)` 后断言 `窗口按钮玻璃` 的矩形为 (862,0,138,46)；渲染图第 20 行未模糊区域对比度 255、模糊区域内对比度 ≤8；玻璃层中心仍是拖动区且点击会增加窗口拖动次数；Vibrancy=false 时整条顶部仍为不透明 #F3F3F3；`Right=46` 时玻璃缩为 46 DIP 并贴右，`TitleBar{}` 时宽高归零。
- 既有 `TestSidebarWhiteMainVibrancyAndFallback`、`TestSidebarBrandAndFloatingTitleBar`、`TestTitleBarDragRegionsAndTrafficLightInset`、`TestHostPageScrollsInsideMainPane` 继续通过。
- 最终门禁：`CGO_ENABLED=0 go test ./...`、`CGO_ENABLED=0 go build ./...`、`go vet ./...`、`go tool mygo vet ./...`（结果见 progress）。
