# 决策 93. 默认视图部分末行保持统一列宽（720P/480P 与首行同宽）

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-20　来源：用户截图反馈「我想让720P 和 480P 的卡片与 2160P 一样宽」。截图显示 5 个视频画质按 3+2 排列时，第二行两张卡被平分整行，明显宽于第一行三张卡。

## 决策

1. **同一组选项共用固定列轨道**：`optionRow` 增加 `Cols` 字段记录该组轨道数；`optionColumns(n)` 不变（≤3 用 n 列、4 用 2×2、≥5 每行 3 列）。`buildOptionRows` 为每一行都写入 `Cols: cols`，末行只放实际存在的卡片。
2. **每行渲染为一行固定轨道的 CSS Grid**：`optionRowView` 由原来的 Flex `ui.Row`（`Grow(1)/Basis(0)` 会平分可用空间）改为 `ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(slots, s.Fr(1))), s.Gap(8))`，只放入真实卡片。部分末行的空列自然保留为空白轨道，不会被压缩或拉伸；例如 5 个视频 = 首行 2160P/1440P/1080P，次行 720P/480P 分别对齐第 1/2 列，第 3 列留空。
3. **卡片宽度不再由本行卡片数决定**：所有行的轨道数相同、间距相同，因此 720P/480P 与 2160P 卡片宽度完全一致；选中态仍只改变边框/背景/圆形勾，不改变卡片几何；下载顺序、选择索引、数据与底栏摘要不变。
4. **替代关系**：取代决策 87 中「末行均分铺满剩余宽度」的排版规则；≤3 项整行铺满、4 项 2×2 仍保持原行为。之前为末行放不可见占位 Box 的方案被放弃（MyGo Flex 下占位盒导致次行轨道宽度偏差；Grid 是固定轨道的正确抽象）。

## 验证

- `TestBuildOptionRowsAdaptiveColumns` 增加每行 `Cols` 断言：n=1→1、2→2、3→3、4→2（2 行）、5→3（3+2）、6→3（3+3）、7→3（3+3+1）。
- 新增 `TestDefaultViewPartialLastRowKeepsColumnWidth`（880×820，5 个视频选项 2160P/1440P/1080P/720P/480P，与截图场景一致）：首行三卡 X 递增；次行 720P/480P 同 Y 并排；五张卡宽均 262.0 DIP；720P.X=2160P.X、480P.X=1440P.X；480P 右缘不进入第 3 列轨道；点击 720P 选中后 720P/2160P 矩形与基线完全一致，选中索引为 video/3。
- 原有 `TestDefaultViewThreeColumnsFillRow`、`TestOptionCardsKeepGeometryWhenSelectionChanges` 等嗅探页全量测试通过；全量 `CGO_ENABLED=0 go test -count=1 ./...`、`go vet ./...`、`go tool mygo vet ./...` 通过；同日修订版本递增为 `build.261220.9` / `261220.9`，Release 重新打包。
