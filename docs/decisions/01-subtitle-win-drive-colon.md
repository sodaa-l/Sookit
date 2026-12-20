<!--
迁移自旧仓 D:/VideoToolBox/docs/decisions/01-subtitle-win-drive-colon.md（2026-12-20，只读来源，原文保留）。
性质：旧版 PyQt6 行为参考；适用性、部分适用项与新仓对应实现见 ../README.md 与 ../DEVELOPMENT.md。
凡涉及 PyQt6/QFluentWidgets/QThread/Inno Setup/updater.exe 的实现描述不再直接适用于纯 Go + MyGo 新仓；冲突时以新仓 docs/decisions/74.. 与代码为准。
-->
# 决策 1. 字幕烧录：Windows 驱动器冒号问题

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)（编号与代码注释里的「决策 1」一一对应）

**现象**: FFmpeg subtitles 滤镜将 `E:/path/sub.ass` 中的 `E:` 误解析为选项名。

**最终方案**: `os.chdir()` 到字幕所在目录，filtergraph 只用文件名。

**代价**: 影响全局 cwd，`finally` 块保证恢复。
