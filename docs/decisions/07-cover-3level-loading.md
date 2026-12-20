<!--
迁移自旧仓 D:/VideoToolBox/docs/decisions/07-cover-3level-loading.md（2026-12-20，只读来源，原文保留）。
性质：旧版 PyQt6 行为参考；适用性、部分适用项与新仓对应实现见 ../README.md 与 ../DEVELOPMENT.md。
凡涉及 PyQt6/QFluentWidgets/QThread/Inno Setup/updater.exe 的实现描述不再直接适用于纯 Go + MyGo 新仓；冲突时以新仓 docs/decisions/74.. 与代码为准。
-->
# 决策 7. 封面三级加载策略 (FfmpegTaskCard)

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)（编号与代码注释里的「决策 7」一一对应）

cover_data (内存) → cover_cache (磁盘) → input_img / input_video (异步截帧) → fallback 图标。
