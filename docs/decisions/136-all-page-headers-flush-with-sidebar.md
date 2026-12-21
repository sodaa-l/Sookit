# 决策 136. 所有页面页头与侧栏导航顶部齐平（修订 133/134）

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-22　来源：用户在真实运行的 Sookit 中追问“要与侧栏齐平啊”。
> 关系：把决策 133 的嗅探页 48 DIP 顶部对齐推广到全部八页；页头内部规格/徽标样式沿用 134，徽标靠右沿用 135。
> 修订：各页左右内边距与内容最大宽度由决策 137 统一为 `PageHorizontalPadding=24` + `kit.PageContent` 最大 1000 DIP 居中；顶部 48 DIP 与页头规则沿用本决策。

## 背景

- 决策 134 统一了页头内部尺寸，但保留了各页原有顶部起点：嗅探固定 48 DIP，监控 `PageTop(18)`、动图 `PageTop(14)`、工具/队列/设置 `PageTop(20)`；在普通 46 DIP 标题栏窗口下，后五类页面的标题墨迹分别比嗅探低 16/12/18 DIP。
- 通过 computer use 逐页查看用户打开的 Sookit：仅嗅探页标题与侧栏导航顶部齐平，监控、动图、字幕烧录、音频覆盖、音频提取、任务队列、设置页均偏低。

## 决策

1. `internal/ui/kit/page_header.go` 导出固定常量 `PageHeaderTopPadding float32 = 48`：页头行顶 48 DIP + 22 DIP 粗体标题首行墨迹 6 DIP = 54 DIP，等于侧栏导航顶部首行（视频嗅探）盒顶（12 顶内边距 + 24 品牌行 + 8 底距 + 10 MyGo Sidebar 内边距 = 54 DIP）。固定值不使用 `PageTop(base)`，所以全屏/无标题栏控件时仍与侧栏顶部齐平。
2. 八个页面根容器统一使用 `s.PaddingTop(kit.PageHeaderTopPadding)`：嗅探页删除本地 `headerTopPadding` 改用共享常量；监控页 `PageTop(18)`→共享常量；动图页 `PageTop(14)`→共享常量；字幕烧录/音频覆盖/音频提取在 `kit.PageStyle` 后覆盖 `PaddingTop(shared)`；队列页 `pageStyle` 的 `PageTop(20)`→共享常量；设置页 `ScrollView` 在 `kit.PageStyle` 后覆盖 `PaddingTop(shared)`。
3. 仅改页面顶部内边距；页面左右/底部内边距、各区块间距、页头内部 44×44 图标块/22 标题/13 副标题/徽标样式与靠右位置、业务逻辑与 Key 均不变。

## 验证

- 根包 `page_header_uniform_test.go` 测试重命名为 `TestAllPageHeadersUseShared44DIPTileAndAlignWithSidebar`：1131×731 真实壳层（46 DIP 标题栏）逐页切换八个真实页面，断言共享 `页头图标` 44×44、已删除徽标不再出现，且主区标题首个深色墨迹行 Y 与侧栏顶部导航行（54 DIP）相等；修复前仅嗅探页通过，修复后八页全部通过。
- 无头渲染八页截图：八页图标块顶部均为 Y=50.336 DIP、标题墨迹顶均为 54 DIP；目检监控/动图/字幕烧录/设置页页头整体上移后无裁切、无重叠、徽标仍靠右；临时探针与截图已删除。
- `CGO_ENABLED=0 go test -count=1 ./internal/ui/... .` 全部通过；最终全量 `CGO_ENABLED=0 go test -count=1 -p 1 ./...`、`go vet ./...`、`go tool mygo vet ./...`、`go build ./...` 全部通过。未升版、未 push、未发布。
