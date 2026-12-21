# 决策 133. 视频嗅探页标题上端与侧栏选中项齐平

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户附带截图要求「“视频嗅探”标题的上端与侧栏视频嗅探选中态的上端改为齐平」。
> 关系：仅调整嗅探页顶部内边距；不改页头结构、文字/字号/图标、间距、其他页面或 `kit.PageStyle`/`kit.PageTop` 默认安全区；不涉及后端/Key。
> 修订：页头内部结构与徽标由决策 134 统一为 `kit.PageHeader`（22 DIP 标题、44 DIP 图标块保持不变）；顶部 48 DIP / 标题墨迹 54 DIP 对齐结论沿用。

## 决策

1. `internal/ui/pages/sniffpage/page.go` 新增常量 `headerTopPadding float32 = 48`，`View()` 在 `kit.PageStyle` 之后覆盖 `s.PaddingTop(headerTopPadding)`。
2. 侧栏选中项盒顶 = 12（侧栏顶内边距）+ 24（品牌行高）+ 8（品牌底距）+ 10（MyGo Sidebar 内边距）= 54 DIP。页头行顶为 48 DIP，22 DIP 粗体标题文字盒内首行深色墨迹位于盒顶下方 6 DIP，因此标题墨迹上端 = 54 DIP，与侧栏选中态上端齐平；44 DIP 页头图标块顶为 48 DIP，仍在 46 DIP 隐藏标题栏拖动条下方 2 DIP。
3. 使用固定 48 DIP 而非 `kit.PageTop(2)`：全屏/无标题栏控件时 `WindowTopInset=0`，侧栏选中项仍从 54 DIP 开始；固定 48 使普通窗口与全屏下标题墨迹顶都保持 54 DIP。`kit.PageStyle`/`kit.PageTop` 对其他页面的行为不变。
4. 页面其余子项仍沿用 `PageStyle` 的左右 24 DIP、底部 28 DIP 与 16 DIP 间距；相对原 `PageTop(20)`（有 46 DIP 标题栏时为 66 DIP），嗅探页整体上移 18 DIP（66→48），内容区相应变高；不改按钮、Key 与行为。

## 验证

- 新增 `internal/ui/shell/sniff_header_alignment_test.go` 的 `TestSniffHeaderTitleTopMatchesSelectedSidebarRow`：1131×731 挂载真实壳层与嗅探页，分别模拟 `TitleBar{Height:46, Right:138}` 与清空 `TitleBar`（全屏）；扫描像素确认选中侧栏项盒 Y=54，主区标题首个深色墨迹行 Y=54（两者相等），且 `cleanShellTester` 无未跟踪读取/静态副作用。
- 无头 1131×731 截图目检：标题上端与侧栏选中底色上端齐平，页头图标块、URL 卡、白色内容卡与底栏无重叠或裁切；临时诊断探针与截图已删除。
- `CGO_ENABLED=0 go test -count=1 ./internal/ui/shell ./internal/ui/pages/sniffpage` 通过；`CGO_ENABLED=0 go build ./...` 通过。未升版、未 push、未发布。
