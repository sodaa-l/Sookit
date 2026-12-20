<!--
迁移自旧仓 D:/VideoToolBox/docs/decisions/09-process-tree-kill.md（2026-12-20，只读来源，原文保留）。
性质：旧版 PyQt6 行为参考；适用性、部分适用项与新仓对应实现见 ../README.md 与 ../DEVELOPMENT.md。
凡涉及 PyQt6/QFluentWidgets/QThread/Inno Setup/updater.exe 的实现描述不再直接适用于纯 Go + MyGo 新仓；冲突时以新仓 docs/decisions/74.. 与代码为准。
-->
# 决策 9. 进程树终止：taskkill /T /F

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)（编号与代码注释里的「决策 9」一一对应）

Sookit 下载任务用 `taskkill /PID <launcher> /T /F` 递归终止整个进程树（yt-dlp launcher → real yt-dlp → aria2c）。

- **不按进程名全局杀**，只针对本任务 PID 树，避免误伤其他任务/updater。
- `_kill_process_tree(pid)` 封装（workers.py），taskkill 失败/进程已退静默。
- **不用 Job Object**：实测孙进程不继承 Job、无法事后 Assign（err=5），故用 taskkill。
- 队列必须在 `worker.cancel()` **之前**保留 worker 引用并连接 `finished`：终止进程树期间线程可能已经退出，事后连接会漏掉信号，造成取消引用残留。取消返回后再用 `isRunning()` 兜底释放已退出的 worker，仍在运行的继续保留至 `finished`。
