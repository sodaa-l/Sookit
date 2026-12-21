# 决策 135. 页头徽标恢复行末靠右（修订 134）

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-22　来源：用户要求“徽标位置采取原来的靠右”。
> 关系：修订决策 134 的徽标位置；`StatusBadge` 监控页样式、统一页头尺寸、删除“GIF”/“FFmpeg”静态徽标等全部沿用 134。

## 决策

- `kit.PageHeader` 将 `Badge` 从标题行内移到文字列之后的页头行末（与原有 `Action` 同为右侧槽位；若两者同时存在，徽标在前、操作在后，各由行 `Gap(12)` 分隔）。标题行现在只放标题，文字列保持 `Grow(1)`，由它将右侧徽标推到页头最右缘。
- 嗅探页动态状态徽标（`sniff-status`）与监控页任务计数徽标（`monitor-count`）都恢复靠右显示，样式仍为监控页的白底、1 DIP 描边、6 DIP 圆点、13 DIP Medium 弱化文字胶囊；徽标文字/圆点色调与 Key 不变。
- 队列页刷新按钮仍为行末 `Action`；无徽标的动图、字幕烧录、音频覆盖、音频提取、设置页布局不变。

## 验证

- `internal/ui/kit/page_header_test.go` 的 `TestPageHeaderSharedGeometryAndStatusBadge` 更新为断言：徽标被推到远离标题的右侧（标题右缘+50 DIP 之后）、操作按钮在徽标右侧且保持 12 DIP 间距并位于 800 DIP 页头最右区域；白底/圆点色调/动态文字像素断言继续通过。
- `CGO_ENABLED=0 go test -count=1 ./internal/ui/kit ./internal/ui/shell ./internal/ui/pages/monitorpage ./internal/ui/pages/sniffpage` 与根包 `TestAllPageHeadersUseShared44DIPTileAndAlignWithSidebar`（决策 136 补充齐平断言）通过；1131×731 无头截图目检嗅探/监控页徽标靠右且不遮挡标题，临时探针与截图已删除。
- 全量 `CGO_ENABLED=0 go test -count=1 ./...` 高负载并行时 `internal/download` 与 `internal/ui/pages/monitorpage` 各有一项历史时序超时，单包复测通过，串行 `-p 1` 全量结果见本文件与 progress 记录。
