# 决策 78. 通知与桌面生命周期

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 来源：新仓重构阶段原 docs/decisions.md 的 D5 摘要（2026-12-20 按 docs/decisions/NN-slug.md 规范归档）；具体证据见正文引用的规范/审计文档。

- 主窗 1131×731 / 最小 966×644 / StateKey main；单实例 RequestSingleInstanceLock + OnSecondInstance（--silent 二次启动保持静默）。
- close_action=0 隐藏到托盘；=1 直接退出，有 RUNNING 任务先系统对话框确认。退出：取消全部队列任务（杀进程树/清 workspace）→ App.Quit → OnQuit 关闭队列与日志；托盘常驻，菜单“显示主窗口/退出”。
- 通知仅在开关开启（默认 true）且主窗不在前台时显示；MyGo Windows 通知为系统气泡（无按钮），点击跳队列页/回调。
- task_complete_action：0 无；1 等队列 Active 清空后 2 秒退出；2 等清空后系统对话框确认再 shutdown /s /t 20，非“所有任务完成即触发”可能略异于旧版按页触发，但避免多任务时误解、更安全。
- 托盘行为差异：MyGo 托盘有菜单时左键弹菜单（旧版双击切换显隐）；保留“显示主窗口”入口，记入已知差异。
