# 决策 134. 全站页头统一为共享 PageHeader 与监控页样式徽标

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户要求“每一页这一块的图标大小文字大小都不统一，能不能统一成这样”，确认方案时补充“徽标用监控页的样式，同时动图页右上角的 GIF、几个 FFmpeg 相关页面右上角的 FFmpeg 删掉”。
> 关系：统一决策 86/133 等页面页头的内部尺寸与徽标表现；嗅探页顶部 48 DIP 与侧栏选中项对齐（决策 133）沿用不变。仅页头外观，不改各页顶部起点、卡片间距、业务逻辑与既有 Key。
> 修订：徽标位置由决策 135 恢复为页头行末靠右；各页顶部起点（原保留各自 base）由决策 136 统一为 `kit.PageHeaderTopPadding=48` 与侧栏顶部齐平；各页左右页边距与内容最大宽度由决策 137 统一为 24 DIP + 1000 DIP 居中；徽标样式、统一尺寸与删除静态徽标均沿用本决策。

## 决策

1. **共享页头组件**：新增 `internal/ui/kit/page_header.go` 的 `PageHeaderOptions{Icon, Title, Description, TitleKey, Badge, Action}` 与 `PageHeader(...)`。统一规格：图标块 44×44 DIP、圆角 12、`Accent.Alpha(0.14)` 浅底、内部图标 24×24 DIP 强调色；图标块与文字列间距 12 DIP；文字列间距 2 DIP；标题 22 DIP Bold 单行；副标题 13 DIP `TextMuted` 单行。`Badge` 放在标题行内、标题右侧 8 DIP 间距处；`Action` 放在行末（队列页“刷新”）。
2. **徽标样式采用监控页**：新增 `StatusBadge(text, tone, key...)`——`Palette.Surface` 底、1 DIP `Palette.Border` 描边、圆角 999、`Padding(5,11)`、内置 6×6 DIP 圆点（默认 Accent；传入 tone 时 `toneColor(tone)`，状态色随信号变化）、文字 13 DIP Medium `TextMuted`，间距 6 DIP。
3. **页面映射**：
   - 嗅探页：沿用动态状态文字 `statusText()` 与 `statusTone()`（待命/嗅探中/已嗅探/失败），改为监控页样式徽标并置于标题右侧；Key `sniff-status` 保留在徽标根节点。
   - 直播监控页：保留“N 个监控任务”动态计数与 Key `monitor-count`，由共享 `StatusBadge` 渲染并移到标题右侧；圆点默认 Accent。
   - 动图页：删除右上角独立“GIF”徽标，标题行仅保留标题。
   - 字幕烧录 / 音频覆盖 / 音频提取：删除右上角独立“FFmpeg”徽标及 `burn-badge`/`replace-badge`/`extract-badge`，标题行仅保留标题。
   - 任务队列：无徽标，保留右侧“刷新”按钮（`queue-refresh`）作为 `Action`。
   - 设置页：无徽标无操作，保留标题 Key `settings-title`（通过 `TitleKey`）。
4. **移除各页私有尺寸**：删除各页自建页头行（原 42/44/46 图标块、22/24 图标、21/22/26 标题、11–14 圆角、12/14 行间距、2/3 纵向间距、监控/队列的 `Accent.Alpha(0.12)` 与工具页 `Padding(2,0)`、设置页 `Padding(0,0,6)`）。各页现有页面级顶部/左右/底部内边距与其它区块间距不变（嗅探固定 48 DIP、监控 base18、动图 base14、工具/队列/设置沿用 `PageStyle`/20 DIP）。

## 测试与验证

- 新增 `internal/ui/kit/page_header_test.go` 的 `TestPageHeaderSharedGeometryAndStatusBadge`：断言页头图标块 44×44 DIP、标题与图标间距 12 DIP、副标题与标题左对齐并在其下、徽标位于标题右侧 8 DIP、Action 位于徽标之后；像素断言浅色主题下徽标内部为 `Surface` 白底而非强调色淡底、圆点随 tone 从 Accent 切到 Success，文字信号改为“嗅探中”后动态更新。
- 新增根包 `page_header_uniform_test.go` 的 `TestAllPageHeadersUseShared44DIPTileAndAlignWithSidebar`（对齐断言由决策 136 追加）：用隔离临时 App 装配八个真实页面并在 1131×731 真实壳层逐页切换，断言每页均存在共享页头（`页头图标` 44×44 DIP），且动图/字幕烧录/音频覆盖/音频提取页不再渲染独立 `GIF`/`FFmpeg` 徽标文本。
- 更新既有测试：工具三页初始渲染断言不再期待 `FFmpeg`（缺失依赖提示出现时仍允许提示包含 FFmpeg，无提示时断言无独立 `FFmpeg` 文本）；动图初始渲染断言不存在精确 `GIF` 文本节点；设置页连续表面测试采样点改到卡片左内边距以避开因页头高度变化导致的滚动亚像素偏移（卡片结构与业务未变）。
- 修复后 `CGO_ENABLED=0 go test -count=1 ./internal/ui/kit ./internal/ui/shell ./internal/ui/pages/...` 暴露的两处测试假设已修正；最终 `CGO_ENABLED=0 go test -count=1 ./...`、`CGO_ENABLED=0 go vet ./...`、`CGO_ENABLED=0 go tool mygo vet ./...`、`CGO_ENABLED=0 go build ./...` 全部通过。
- 逐页无头截图目检八个页面：图标块 44 DIP、24 图标、22 粗体标题、13 副标题一致；嗅探/监控徽标为白底描边小圆点胶囊位于标题右侧，动图与三个 FFmpeg 页无独立徽标，队列刷新按钮与设置标题正常，无裁切或重叠；临时诊断探针与截图已删除。未升版、未 push、未发布。
