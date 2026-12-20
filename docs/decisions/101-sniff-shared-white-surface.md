# 决策 101. 嗅探页信息区与格式面板合并为同一白色表面

> 后续修订（决策 102）：`contentPanelView` 的右内边距已从外卡移到标签行和滚动内容上（外层现在 Padding(12,0,12,14)），让 ScrollView 延伸到白卡右缘并把滚动条贴边。两张卡片合并为同一白色表面的其余规则保持不变。

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-20　来源：用户截图指出「将这两个卡片的白色区域连一起」。
> 关联：决策 86 的上下顺序、底栏与 Key 继续有效；本决策只将信息区与格式/字幕面板的卡面合并，不改变内部内容与交互。

## 决策

- 在 `internal/ui/pages/sniffpage/page.go` 新增 `mediaSurfaceView()`，把原来并排竖向的两个独立卡片放进同一张外卡：
  `ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Gap(0), s.Radius(14), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Overflow(s.Clip))`。
- `View()` 顺序改为：页头、URL 卡、`mediaSurfaceView()`（内部依次 `infoCardView`、`contentPanelView`）、`bottomBarView`、确认对话框。`kit.PageStyle` 的 16 DIP 页面间距仍保留在 URL 卡与外卡之间、外卡与底栏之间；两个内层之间为 **Gap 0**，不再露出页面背景，也没有额外的横向分隔线/内层圆角/内层边框。
- `infoCardView` 移除 `Radius(14)`、`Background(Surface)`、`BorderWidth/BorderColor`，保留 Width Fill、Padding 12/14、Gap 10、NoShrink；`contentPanelView` 同样移除这三个卡面样式，保留 Grow1、Width Fill、MinHeight0、Padding 12/14、Gap 10 及其内部 ScrollView。外卡持续圆角14并裁切内容；封面占位、图片圆角16、各按钮/标签、底栏（Radius12 独立卡）保持原样。
- 视觉效果：上方封面/标题/封面操作与下方标签/默认/表格视图/空态/格式卡片背面变成一整块连续 Surface；在无 Vibrancy 时外卡 Surface 为浅色 #FFFFFF，页面背景为 #F3F3F3，但两者之间不再有 #F3F3F3 缝隙。内部控件仍使用自己的 Surface/Border/Accent 背景。

## 验证

- 扩展 `internal/ui/pages/sniffpage/sniffpage_test.go` 的 `TestSniffLayoutIsVerticalWithBottomActionBar`：加载封面与格式后，取 `cover` 与 `tabs` 矩形，在右侧空白列 x=834 从封面顶部扫描到内容面板控件顶部之前（`scanEnd := int(cover.Y+cover.H+24)-1`，即 info 下内边距 12 + content 上内边距 12 之内）。该区间覆盖原来的 16 DIP 缝隙；要求每个像素都是当前测试主题的不透明 Surface 色。页级 Tester 未安装 shell/kit 主题，因此测试主题是 MyGo 默认浅色 `#F4F4F5` (244,244,245,255)；真实应用的 kit 主题 Surface 为 #FFFFFF。
- 扫描若延长到 tabs 控件区域会命中选中的“默认视图”按钮 `#DDDDE1`，因此终点取在控件顶部之前；调试值：880×820 下 cover={X39,Y195.01,W176,H99}、tabs={X42,Y321.01,W66,H26.67}，内容控件顶约在 y=318。
- 嗅探页全量测试通过（含上下顺序、封面/标题布局、底栏操作与新的连续表面扫描）；未改变其他页面，未运行发布构建，未递增版本。
