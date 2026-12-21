# 决策 119. 工具页拖放目标框主题色高亮

> 日期：2026-12-21　来源：用户反馈拖放本地文件时难以确认目标框；方案对齐后实现，并按真实拖放反馈修正失焦态颜色。

## 方案

- 在「字幕烧录」「音频覆盖」「音频提取」三个工具页增加本地文件拖拽悬停提示：指针所在的**实际接收输入框**显示当前主题强调色边框、2 DIP 强调色外环和 8% 强调色底纹；离开窗口、切换目标或放下文件后立即清除。
- 三页共用 `internal/ui/pages/toolspages/common.go` 的 `dropTargetHighlight`、`recordDropOver`、`dropHighlighted`：MyGo `OnFileDragOver` 的输入级目标与页面级兜底写入同一个“当前悬停来源”信号（`video`/`subtitle`/`audio`/`page`）；动态样式只高亮将实际接收文件的输入。旧目标的迟到 leave 事件只有在它仍是当前来源时才清除，避免直接从 A 框移到 B 框时把 B 的提示误删。
- 目标映射与写入规则一致：烧录页为视频/字幕，覆盖页为视频/音频，提取页固定视频。拖到不接收文件的输出目录框或页面空白处时，`page` 来源解析到真实兜底目标——烧录/覆盖按当前焦点（字幕/音频优先，否则视频；此前的 dropFocus 规则不变），提取始终视频；输出目录框本身不高亮。不改 `handleDropFiles` 的路径清洗、填充值或任务行为。
- 视觉稳定性：保留 TextInput 原有 1 DIP 边框宽度（后续属性只改颜色与底纹）；不增加 `BorderWidth`，外环用零模糊 `BoxShadow{Spread: 2}` 画在框外，因此不改变输入框或相邻按钮/行的布局。
- 失焦颜色修正（用户实测要求）：MyGo 在窗口未激活时会把 `Palette.Accent` 解析为灰色的 `InactiveAccent`，而从资源管理器拖入时 Sookit 窗口通常正失焦。因此高亮读取 `kit.ActiveAccent()`，使用真实选中的强调色（薄荷绿 `#3A9B8A` 或道奇蓝 `#0098ff`）且不受 `SetWindowActive` / 窗口焦点切换影响；交给 MyGo 的颜色为已解析的静态色，不参与失焦灰化。`kit.ActiveAccent()` 在绑定内读取 `themeRevision`，仍跟随 `ApplyAccent` 切换；`ApplyAccent` 的持久化/回滚机制不变。
- 仅调整高亮样式/状态，不新增依赖、不引入 cgo/WebView，不改变输入框或拖拽后的业务语义，也不改其他页面。

## 测试与边界

- 新增 `internal/ui/pages/toolspages/drop_highlight_test.go`：三页分别用 `ui.Tester.DragFiles/DropFiles/DragFilesOut` 测试初始无提示、精确输入悬停、输入间直接切换、输出目录/空白兜底、焦点兜底、离开清除、放下后立即清除且写入真实目标；对每个阶段断言所有输入框的坐标/尺寸不变。
- 像素断言在输入框外侧 1–4 DIP 的窄带中检查强调色外环，与仅画在框内的焦点边框区分；亮/暗主题 × 薄荷绿/道奇蓝四组合均执行，并覆盖窗口失焦拖入、恢复焦点、再次失焦。另测 `recordDropOver` 忽略过期 leave 事件。失焦断言可拦截把 `Palette.Accent` 灰色误当成高亮的回归。
- 边界：无头 UI 回归验证原生拖放事件分发到页面后的反馈；真实资源管理器到窗口的 OLE 拖放仍按既有 `docs/MANUAL_FOLLOWUPS.md` 列为人工冒烟项。未改动版本号、未 push、未发布。
