# 决策 97. 融合标题栏：全高侧栏品牌与悬浮玻璃拖动条（借鉴 mygo-music）

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 修订：顶部玻璃拖动条的材质与模糊范围后由决策 98、120 调整；拖动/安全区几何仍沿用本决策。
> 日期：2026-12-20　来源：用户要求“学 mygo-music 的做法吧，但我们的 logo 以及软件名不要丢”。参考只读调研 https://github.com/egoist/mygo-music commit e8b9ef8faf0a8e5deebc556013de92ddeb2b103b（其 app.go / ui_main.go 的 TitleBarHidden + TitleBar + DragWindow + ScrollEdge 组合）。

## 决策

1. **去掉全宽不透明标题行，保留原版签名**：移除 shell.titleBar 及其单独占位的 44 DIP 全宽行。侧栏改为从窗口顶部贯穿到底部；原版 logo（24 DIP、圆角 6、原版 96px 图、无障碍标签“Sookit 图标”、Key titlebar-logo）与“Sookit”字标（14 DIP Bold、Key titlebar-title）没有丢，而是常驻在侧栏顶部。不再显示“音视频工具箱”、竖分隔线或版本号（延续决策 96）。导航从品牌区下方开始。
2. **侧栏就是拖动区并避让系统按钮**：sidebar 的 Column 设置 DragWindow()，空白/品牌区域可拖动窗口并双击最大化，内部导航项和按钮仍优先接收点击。顶内边距在普通桌面为 12 DIP；品牌行高 24 DIP、底边距 8 DIP，使 12+24+8=44 DIP，导航的垂直起点与旧 44 DIP 顶栏一致。若 MyGo 报告 TitleBar.Left > 0（macOS 红黄绿交通灯等左侧控件），品牌顶部改为 kit.WindowTopInset()+4，先避开系统控件再显示品牌。品牌行左内边距 16 DIP、右 14 DIP、图文间距 8 DIP。
3. **主区域顶部使用绝对定位的玻璃拖动条**：desktop.go 的窗口参数改为 TitleBarHeight=kit.WindowTitleBarHeight（46 DIP = 40 DIP 顶条 + 6 DIP 边缘）、TrafficLightPosition=(20,20)、VibrancySidebar；仍为 TitleBarHidden，系统最小化/最大化/关闭由 MyGo 保留，不自行绘制。mainPane 是相对定位 Box，最后绘制一个 Key page-top-edge、Label“窗口顶部拖动区”的绝对定位 Box：Top=0、Left/Right=0、Height=WindowTopInset()、DragWindow()、Material(glass.ScrollEdge{Hard:true, Background=Palette.Background})。它只覆盖主内容区（x ≥ 侧栏宽度），不覆盖侧栏品牌，并压在滚动内容上方形成磨砂玻璃与发丝线。
4. **内容从窗口顶部开始滚动、由页面预留安全区**：移除页面外部的固定顶栏偏移后，kit.PageStyle 使用响应式 s.PaddingTop(kit.PageTop(20))；kit.PageTop(base) = base + kit.WindowTopInset()。WindowTopInset 读取 ui.Context.TitleBar().Get()：无控件/全屏/未模拟控件的无头测试返回 0；macOS 返回 max(TitleBar.Height,40)+6；其他平台在存在控件时返回 max(TitleBar.Height,46)（标准为 46）。监控/动图/队列页原本覆盖整块 Padding 的样式改为 PaddingTop(kit.PageTop(base)) + PaddingX/PaddingBottom（base 分别为 18/14/20）；其余页面沿用 kit.PageStyle（base 20）。AlertSlot 与 host Notice 也以 kit.PageTop(12) 留出顶部空间。因此真实窗口中页头位于 46+base 以下，而 ScrollView 从 y=0 开始，滚动时内容经过玻璃条下方；全屏无控件时顶部高度与内边距同为 0。
5. **Vibrancy 回退**：窗口使用 VibrancySidebar 后，只有 ui.Context.Vibrancy() 返回 true 时才把 root/外层/侧栏背景设为透明以露出系统材质（macOS、Windows 11 22H2+）；主内容区始终使用不透明 Palette.Background 保持文字对比。Windows 10 或不支持 material 的环境 Vibrancy=false，侧栏继续绘制原来的 Palette.Surface 实色，不出现透明黑洞。亮暗主题、强调色同步、字号下限等既有规则不变。
6. **与 mygo-music 的差异（有意简化）**：不具备该项目的滚动位置信号，因此玻璃条在存在窗口控件时始终绘制（背景 82%+硬边缘），不实现按滚动/悬停淡入淡出；也不做其页面前进/后退按钮。复用其布局、Window 参数、TitleBar 安全区、DragWindow 与 glass.ScrollEdge 的做法，但不需要引入其 React/WebView 项目结构；保持 Sookit 的 beta.14 Native UI。

## 验证

- shell TestSidebarBrandAndFloatingTitleBar（1000×700，SetTitleBar(Height:46, Right:138)）：logo 在侧栏内 X≈16、Y≈12 的顶部品牌行；字标在 logo 右侧留 8 DIP；拖动条 X≥250、宽覆盖主区域、位于窗口顶部且高 46 DIP；Alpha 页面标题 Y≥66（46 安全区 + 20 页面内边距）；仍无“音视频工具箱”/版本/分隔文本；cleanShellTester 通过。
- shell TestTitleBarDragRegionsAndTrafficLightInset：DragRegionAt(拖动条中心) 与 DragRegionAt(品牌 logo 中心) 均为 true；ClickAt 两者都会增加 WindowDrags；在拖动条双击增加 TitleBarDoubleClicks；SetTitleBar(Height:40,Left:80,Right:138) 后 logo Y≥46（macOS 左侧交通灯避让）；SetTitleBar(zero) 后 logo 回到紧凑 12 DIP 顶距且拖动条高度为 0（全屏）。
- shell TestHostPageScrollsInsideMainPane 增加 SetTitleBar(Height:46,Right:138)：滚动后页面顶部内容越过旧位置至少 80 DIP，而 page-top-edge 的 Rect 完全不变且其中心仍是 DragRegionAt=true（内容滚动在固定玻璃条下方）。
- kit TestPageTopFollowsTitleBarInset：无窗口控件时页头 Y=20；SetTitleBar(Height:46,Right:138) 后 Y=66（移动精确 46 DIP）；清空后回到 20。所有页面直接挂载测试的 TitleBar 为零，原页面几何不变。
- 最终全量 CGO_ENABLED=0 go test -count=1 ./...、go vet ./...、go tool mygo vet ./... 通过；版本三处同步递增为 build.261220.12 / 261220.12，由干净提交重新打包（实际体积/哈希见 dist/build-info.txt 与 DELIVERY §6）。
