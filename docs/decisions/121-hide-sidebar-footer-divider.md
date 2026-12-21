# 决策 121. 移除侧栏底部导航上方分隔线

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户反馈底部“任务队列/设置”两项视觉上比顶部导航更松，确认“把 Divider 分隔线隐藏掉就行了”。
> 关联：导航项参数与状态样式沿用决策 100；本决策只移除决策 97/98 保留的侧栏底部分隔线。

## 决策

1. `internal/ui/shell/shell.go` 的 `sidebar()` 在 `h.hasPinned()` 分支中删除 `ui.Divider()`；包裹底部导航的外层 `Column`（`NoShrink(true), Grow(0)`）与 `nav-footer` Sidebar（`Grow(0), Shrink(0), Background Transparent`）继续保留，底部两项仍贴底排列。
2. 所有导航项仍由同一个 `h.sidebarItem(p)` 生成：高度 34 DIP、内边距 0/8/0/32、16×16 强调色图标、文字样式、选中/悬停/失焦颜色与 120ms 过渡完全不变；顶部 `nav-main` 与底部 `nav-footer` 的默认 10 DIP 内边距和 2 DIP 项间距也不变。
3. 移除后底部导航与侧栏白底直接相接，不再绘制横向分隔线或暴露 `RoleSeparator` 无障碍节点；不新增替代背景、边框或间距。

## 验证

- 新增 `internal/ui/shell/shell_test.go` 的 `TestSidebarHasNoFooterDivider`：挂载含主导航、队列、设置的 shell，遍历 `Tester.AccessAll()` 断言不存在 `ui.RoleSeparator`，同时 `cleanShellTester` 无未跟踪读取/静态副作用。
- 既有 `TestHostPinnedNavigationBadgeAndLayout` 继续通过，确认底部顺序、点击切换与 Badge 行为不变。
- 最终门禁结果见 `docs/progress.md` 对应条目。
