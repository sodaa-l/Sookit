# 决策 98. 忠实白色侧栏、主区 Vibrancy 与 #F3F3F3 回退

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-20　来源：用户指定“1. 侧栏改为 #FFFFFF 的 background。2. 主内容区和顶部玻璃条套用 Vibrancy，回退为 #F3F3F3”。
> 关联：布局/拖动规则仍见决策 97；本决策调整表面材质与背景色，取代其中“侧栏在 Vibrancy 时透明”“主区不透明”“顶部始终用 ScrollEdge 着色玻璃”的部分。
> 修订：其中顶部条的无着色玻璃模糊自 2026-12-21 起由决策 120 限定为仅窗口控制按钮矩形；侧栏底部导航上方的分隔线自 2026-12-21 起由决策 121 移除；其余背景/回退规则不变。

## 决策

1. **侧栏不再参与 Vibrancy，浅色主题固定为 #FFFFFF**：sidebar 的 Column 改为静态 s.Background(s.Palette.Surface)，删除 true 时的空背景分支，也不再读取 c.Vibrancy()。kit 的 light Surface 为 #FFFFFF，因此浅色侧栏现在是真正不透明的白色，不再透出桌面/Mica 材质；品牌、导航、分隔线、拖动手势（决策 97）全部保留。为保持深色主题的可读性，深色外观沿用原来的 Surface #181E21（不把白底强行用于深色文字）——这是对指定浅色值的主题化处理，不改变浅色 #FFFFFF 的最终像素。
2. **窗口改用主内容材料 VibrancyUnderPage**：desktop.go 的 WindowOptions.Vibrancy 从 VibrancySidebar 改为 mygo.VibrancyUnderPage（Windows 11 22H2+ 都映射为 DWM Mica；macOS 为 Under Page Background）。TitleBarHidden、TitleBarHeight 46、TrafficLightPosition (20,20) 不变。BackgroundColor 改为 light-dark(#F3F3F3, #0F1315)，与首帧回退一致。
3. **主内容区在材质可用时透明、不可用时 #F3F3F3**：shell.mainPane 的 Box 背景由 Dynamic 依据 c.Vibrancy().Get() 切换：true → s.Transparent（让窗口系统材料透出），false → 新增包级 mainBackdropFallback = s.LightDark(s.Hex("#F3F3F3"), s.Hex("#0F1315"))。浅色回退严格为 #F3F3F3（RGB 243,243,243）；深色继续用原深色 #0F1315，避免浅底配浅字。列表页、嗅探页、队列页等内容直接位于 mainPane 上即能透出材料；卡片/输入控件仍使用不透明 Surface，保证可读性。root 与最外层 Column/Row 在 Vibrancy=true 时保持透明，以免挡住材料；侧栏自有不透明背景先盖住自己的 250 DIP。
4. **顶部玻璃条与主区同源**：page-top-edge 保持绝对定位、DragWindow、Label、动态 Height=kit.WindowTopInset 等决策 97 的几何/拖动规则；样式背景同样动态：Vibrancy=true → Transparent，false → mainBackdropFallback (#F3F3F3 浅色)。原来的 glass.ScrollEdge{Hard:true, Background:Palette.Background} 会按 #F1F5F4 画出不透明硬边并始终形成色带，已移除；改为 MaterialFunc：vib true 返回无着色、无边缘线的 glass.Blur{Radius:6}（内容滚过时仅模糊，静止时透出与主区同一份 Vibrancy、不产生横线/色带）；false 返回 nil，由元素 Background 画 #F3F3F3 回退。没有窗口控件（全屏/无头 Tester 默认）时高度仍为 0。
5. **暗色与降级**：所有 #FFFFFF/#F3F3F3 仅用于浅色外观；深色仍使用现有 Surface/Background（#181E21 / #0F1315），系统材质不可用或用户系统减少透明效果时也不会出现浅底浅字或透明黑洞。当前的玻璃条在 Vibrancy 模式下仍是常驻无着色模糊（不存在色带，但也没有 mygo-music 的滚动/悬停淡入时长）；后续如接入滚动信号可再对齐显隐节奏。

## 验证

- 新增 shell.TestSidebarWhiteMainVibrancyAndFallback（Tester 1000×700，SetDark(false)，SetTitleBar Height46/Right138，读取 Tester.Image() 的空白像素）：
  * 无 Vibrancy：侧栏 (220,420)=rgba(255,255,255,255)；主区 (900,600)=rgba(243,243,243,255)；顶部条 (900,20)=rgba(243,243,243,255)。
  * SetVibrancy(true)：侧栏仍 rgba(255,255,255,255)；主区与顶部条均为 rgba(0,0,0,0)（无头画布透明，由系统材质在背后绘制；顶部没有独立着色/横线）。
  * SetVibrancy(false)：主区与顶部条回到 rgba(243,243,243,255)。
  * SetDark(true) 后（无材质）：侧栏 rgba(24,30,33,255)（#181E21）、主区与顶部条 rgba(15,19,21,255)（#0F1315），保留深色可读性。
- 现有 shell 拖动/双击/交通灯/全屏安全区、页面滚动在顶条下方、kit PageTop 等测试继续通过；cleanShellTester 无未跟踪读取或静态副作用。
- 全量 CGO_ENABLED=0 go test -count=1 ./...、go vet ./...、go tool mygo vet ./... 通过；版本三处递增为 build.261220.13 / 261220.13，干净提交后由 scripts/build-release.ps1 重建并记录于 DELIVERY/progress。
