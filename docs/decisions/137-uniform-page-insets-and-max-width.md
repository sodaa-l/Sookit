# 决策 137. 全页统一左右 24 DIP 页边距与 1000 DIP 居中内容宽度

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-22　来源：用户先问“现在每一页的卡片距左右的边距是不是不一样”，确认“全部统一为 左右 24 DIP，最大宽度920 DIP 并居中”，随后追改为“最大宽度改为 1000 DIP 吧”。
> 关系：统一所有页面根容器的水平页边距与内容宽度；页头尺寸/徽标与顶部 48 DIP 对齐沿用 134–136，不改垂直间距/业务/Key。

## 决策

1. 新增 `internal/ui/kit/page_content.go`：常量 `PageHorizontalPadding float32 = 24`、`PageMaxWidth float32 = 1000`；`PageContent(gap float32, fill bool, body func()) ui.Element` 返回全宽 `Row`（`Width(Fill)`, `Justify(Center)`, `Align(Start)`），内部 `Column` 为 `Width(Fill)`, `MaxWidth(1000)`, `Gap(gap)`。`fill=true` 时 Row `Grow(1), MinHeight(0), Align(Stretch)`，内容列由交叉轴 Stretch 填满剩余高度（非滚动页）；`false` 用于 ScrollView 内滚动内容。
2. `kit.PageStyle` / `kit.PagePadding` 的左右内边距改用 `PageHorizontalPadding`（24 DIP，原值不变）；各页页头仍以 `PaddingTop(kit.PageHeaderTopPadding)`（48 DIP）覆盖顶部默认值。
3. 八个页面正文均放入 `kit.PageContent` 并保留各自垂直间距：嗅探 16 / fill=true、监控 12 / true、动图 10 / true、任务队列 18 / true、设置 16 / false、字幕烧录/音频覆盖/音频提取 16 / false。水平页边距统一 24 DIP：嗅探与设置沿用 PageStyle；监控显式 `PaddingX(24)` 改为常量；动图 `PaddingX(20)` → 24；队列 `PaddingX(28)` → 24；工具三页沿用 PageStyle 24。删除工具页本地 `pageContent`，统一为 `kit.PageContent`。
4. 效果：主区宽度 = 窗口宽 − 200 DIP 侧栏；扣左右 24 DIP 后若超过 1000 DIP（窗口宽 > 1248）则内容列保持 1000 DIP 并水平居中，否则填满可用宽度且左右始终 24 DIP。1131 宽时内容列 883 DIP、左缘 X=224；1440 宽时居中 1000 DIP、左缘 X=320，八个页面一致。

## 测试与验证

- 新增 `internal/ui/kit/page_content_test.go` 的 `TestPageContentCentersAtSharedMaxWidth`：断言常量 24/1000；1440 宽内容块 X=220、W=1000，1000 宽 X=24、W=952，800 宽 X=24、W=752；fill=true 在 1440×300、顶距 48 时内容块 X=220、W=1000、Y=48、H=252。
- 根包 `page_header_uniform_test.go` 扩展：1131×731 下八页 `页头图标` X 均为 224 DIP（侧栏 200 + 24）；`Resize(1440,900)` 后八页 X 均为 320 DIP（居中 1000 列），继续断言 44×44 图标、标题齐平与已删除徽标不出现。
- `internal/ui/pages/queuepage/page_test.go` 的 `TestCompletedGridMatchesLegacyLook` 更新宽屏预期：1440 宽受 1000 DIP 居中列约束保持三列（最新 5/4/3 第一行，2/1 第二行，封面 X=234..1206 对称），不再铺满整窗五列；881 三列、720 两列不变。
- `CGO_ENABLED=0 go test -count=1 ./internal/ui/... .` 中监控页 `TestAutoCoverCancelledWhenCardRemoved` 并行跑包时高负载 3s 文本等待超时一次，单包/定向复测通过；最终 `CGO_ENABLED=0 go test -count=1 -p 1 ./...`、`go vet ./...`、`go tool mygo vet ./...`、`go build ./...`、`git diff --check` 全部通过。未升版、未 push、未发布。
