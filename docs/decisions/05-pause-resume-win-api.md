<!--
迁移自旧仓 D:/VideoToolBox/docs/decisions/05-pause-resume-win-api.md（2026-12-20，只读来源，原文保留）。
性质：旧版 PyQt6 行为参考；适用性、部分适用项与新仓对应实现见 ../README.md 与 ../DEVELOPMENT.md。
凡涉及 PyQt6/QFluentWidgets/QThread/Inno Setup/updater.exe 的实现描述不再直接适用于纯 Go + MyGo 新仓；冲突时以新仓 docs/decisions/74.. 与代码为准。
-->
# 决策 5. 暂停/恢复使用 Windows 原生 API

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)（编号与代码注释里的「决策 5」一一对应）

`NtSuspendProcess` / `NtResumeProcess` (ntdll.dll) 挂起/恢复子进程（Python 无 posix signal）。
