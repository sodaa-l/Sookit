# 决策 103. 格式表格视图现代化重做

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户截图批评旧表格视图“这表格视图是认真的吗”，并明确要求改进而不是照搬旧仓。
> 关联：决策 101/102 的共享白卡、列数/滚动条；保留决策 102 的默认视图滚动条贴边规则。未递增版本、未构建发布包。

## 问题

原表格表头与行共用 `ui.Row` + 固定列宽常量（colCheck36、colID80、colType76、colQuality92、colCodec88、colLang48、colExt48），总宽约 500 DIP：在宽主区右侧留下大片空白，ID 等重要信息被过早截断；只有一条 `ui.Divider` 和圆角灰表头，缺少行层次；表头在滚动区内部，滚下去会跟着消失。

## 实现（internal/ui/pages/sniffpage/page.go）

- **每个视图自己的滚动区**：`contentPanelView` 保留页签行（PaddingRight14）；默认/字幕通过新 `scrollBody(body func())` 渲染（ScrollView Grow1/MinHeight0/WidthFill、Key `sniff-scroll`、ScrollbarInsets(s.Pad(0,-3,0,0))、内部 Column WidthFill Gap8 PaddingRight14），表格通过 `tableViewBody` 渲染；三者由 `ui.Show` 按状态互斥挂载。字段/信号/切换逻辑未改。
- **表格结构**：`tableViewBody` 是 Grow1/MinHeight0/WidthFill 的 Column（Gap10）：
  1. 顶部固定“自定义格式”行（PaddingRight14，保留输入 Key `sniff-custom-spec` 与 placeholder）。
  2. `ui.Dynamic` 仅在 info != nil 且 tableFormats 非空时渲染 `tableHeader()`（固定，不在滚动区内，NoShrink）。
  3. 自己的 `ui.ScrollView().Key("sniff-table-scroll")`（Grow1/MinHeight0/WidthFill、ScrollbarInsets(s.Pad(0,-3,0,0))）只包含滚动内容：info nil 或 formats 空时显示原空态（包在 PaddingRight14 的 Column 中居中）；有数据时渲染 `ui.Column().Style(WidthFill, PaddingRight14)` 里逐行 `tableRow(f,index)`。
- **弹性列模板**：全局 `sniffTableTracks = s.Tracks(s.Fixed(42), s.Fr(2.00), s.Fr(1.15), s.Fr(1.15), s.Fr(1.30), s.Fr(0.65), s.Fr(0.60))`，7 列：选择/ID/类型/质量/编码/语言/扩展名。仅复选框固定 42 DIP，其余按比例分配所有剩余宽度；表头带和每行均为 `s.Columns(sniffTableTracks)`，同一个水平 Padding14（外层表格区域另有 PaddingRight14 给滚动条留出与正文一致的右侧空栏），所以各列精确对齐，窗口变宽变窄只改变列宽。旧固定列宽常量删除。
- **现代外观**：表头高 `tableHeaderHeight=40 * 3.0 / 4.0 = 30`（初版 40 DIP，用户随后要求“选择/ID/...”表头行高减小四分之一至 30 DIP），圆角10，背景 `Palette.Accent.Alpha(0.07)`（强调色轻淡染色，不再是一块死灰），13 DIP Semibold TextMuted 列名，`s.Align(s.Center)`。行高 `tableRowHeight=44 * 2.0 / 3.0 ≈ 29.33`（初版 44 DIP，用户随后要求每行上下空间/行高缩小三分之一，保持 13 DIP 文字与 16 DIP 复选框仍能容纳），网格单元垂直居中，`Padding(0,14)`；动态背景优先级：勾选行 `Accent.Alpha(0.12)` → 奇数行 `Palette.Background.Alpha(0.55)` 斑马纹 → 偶数行 Transparent（外卡 Surface）；无网格线噪音。原先的 `ui.Divider()` 删除。
- **排版**：每格 Box MinWidth0 + PaddingRight8，文本 SingleLine+Ellipsis("…")+Tooltip(全文)。ID 等宽字体 13、类型普通 Text、质量 Semibold、编码/扩展名 TextMuted、语言为空显示 “—”（TextMuted）。复选框仍是 `ui.Checkbox(sig, "").Label("选择 "+f.FormatID).Key("fmt-"+f.FormatID).OnChange(p.onFormatToggle)`，Key/Label/互斥选择/hook 不变；表格排序/预设选择/自定义规格逻辑不改。
- **滚动条**：默认/字幕滚动区保留决策 102 的贴白卡右缘；表格自身的行滚动区也套用同样 ScrollbarInsets -3/内容右内边距14，所以行与表头不会被滚动条覆盖，表头固定随滚动保持可见。

## 测试（新增 internal/ui/pages/sniffpage/table_ui_test.go）

- helper `mountRedesignedTable(t,width,height)`：newTestEnv，sampleInfo→p.info.Set、p.buildTable(info)、p.viewMode.Set(ViewTable)，Tester 内先 kit.InstallTheme(ui.Current()) 再 p.View()，Frame×2。使用真实 kit 主题（Surface #FFFFFF/Border #DCE7E3/强调色 #3A9B8A）。
- `TestTableHeaderAndRowsShareResponsiveColumns` 在 930×820 与最窄主区 766×820 两个子测试：7 个表头能找到、宽度≥12、相邻列 X 递增无重叠；`扩展名` 文本右缘 ≥ width-68（930 实测约869，即 width-61；766 也通过）证明表格铺到右侧而非旧固定列尾；137/视频流/1080p/avc1/mp4 的 X 与 W 分别与对应表头列（ID/类型/质量/编码/扩展名）在 0.6 DIP 内一致；`选择 137` 复选框 X 与`选择`表头 X 在 0.6 DIP 内一致。
- `TestTableStickyHeaderZebraAndFill`（930×820）：在 ID 表头的空白区取样像素 ≠ 纯白（强调色淡染表头正确）；在 ID 栏右侧空白处取样：格式 index1（奇数斑马行）颜色 ≠ index2（偶数普通行纯白），确认 zebra。滚动测试：对“140”行中心 MoveTo→Advance300ms→Wheel(0,60)→Advance300ms→Frame；表头 ID 的 Y 变化≤0.1（固定），140 行 Y 顶部上移（确实滚动）且仍位于固定表头下方；表格行不会盖住表头。
- 表头高度收窄后的断言：`TestTableStickyHeaderZebraAndFill` 在 ID 表头右缘空白列沿垂直方向扫描染色带，要求上下连续非白像素高度为 `tableHeaderHeight`=30 DIP（误差≤1 DIP，避开圆角与字形），并保留表头底色非白、选中/斑马行与固定表头滚动测试。
- 行高收窄后的测试更新：`TestTableHeaderAndRowsShareResponsiveColumns` 在 930/766 下额外遍历全部表格行，断言相邻行文本 Y 间距等于 `tableRowHeight`（29.333 DIP，误差≤0.2）；`TestTableStickyHeaderZebraAndFill` 因示例 6 行在 29.33 行高下不再溢出，向 sampleInfo 追加 18 条音频格式并重建表格，取排序后 index4 的可见行做 MoveTo→Advance→Wheel(0,60)→Advance；表头 Y 仍不变、该行 Y 上移且保持在表头下方。
- `CGO_ENABLED=0 go test ./internal/ui/pages/sniffpage -count=1` 全通过（既有表格交互/预设选择/自定义格式/空态/默认布局/滚动条测试均未改语义）；全量 `CGO_ENABLED=0 go test -count=1 ./...` 与 vet 结果见 progress/提交记录。
- 设计自检：临时 Tester 快照（.tmp/table-redesign-probe.png，未入库）在 930×820 下显示全宽 7 列、圆角染色表头、44 行高、浅色斑马行、选中行淡强调色、右下留白均匀；之后用上面的断言测试替代临时探针并删除探针文件。

