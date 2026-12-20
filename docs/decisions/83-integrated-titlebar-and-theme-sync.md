# 决策 83. 一体化原生标题栏与主题同步（用户反馈 16:03）

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 来源：新仓重构阶段原 docs/decisions.md 的 D10 摘要（2026-12-20 按 docs/decisions/NN-slug.md 规范归档）；具体证据见正文引用的规范/审计文档。

- 用户：“title bar 请跟界面 UI 融为一体”。
- 决策：采用 MyGo TitleBarHidden（TitleBarHeight 44，BackgroundColor=light-dark(#F1F5F4,#0F1315)）保留系统最小化/最大化/关闭原生按钮（Overlay 子窗口），shell 自绘顶栏：原始 Sookit 图标 24px + Sookit + 音视频工具箱 · 版本，放在 Surface 色带并带 1px 底部分隔线；整条 Row DragWindow 支持拖动/双击最大化；通过 c.TitleBar() 动态右 padding 为系统按钮预留空间。移除侧栏顶部重复品牌区，使顶栏与侧栏/内容无缝融合。
- 主题：启动时 kit.ApplyAccent(LoadThemeColor) 恢复强调色，mygo.Theme.SetSource(saved ThemeMode) 控制原生按钮/菜单/对话框外观；设置页切换模式通过 app.Hooks.SetThemeSource 钩子同步（无头测试无 hook 自动跳过，避免 mygo.Theme onMain 在测试中阻塞）。亮/暗两套与道奇蓝主题已截图检查。
- 回退：若需系统默认标题栏，删除 WindowOptions.TitleBarStyle/Height/BackgroundColor 并在 shell.View 不调用 titleBar；页面布局无需改动。
