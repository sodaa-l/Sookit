<!--
迁移自旧仓 D:/VideoToolBox/docs/decisions/06-ytdlp-exit-code-tolerance.md（2026-12-20，只读来源，原文保留）。
性质：旧版 PyQt6 行为参考；适用性、部分适用项与新仓对应实现见 ../README.md 与 ../DEVELOPMENT.md。
凡涉及 PyQt6/QFluentWidgets/QThread/Inno Setup/updater.exe 的实现描述不再直接适用于纯 Go + MyGo 新仓；冲突时以新仓 docs/decisions/74.. 与代码为准。
-->
# 决策 6. yt-dlp 异常退出码宽容处理

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)（编号与代码注释里的「决策 6」一一对应）

退出码非零时，若输出文件存在且 >0 则视为成功。

2026-10-24 补充：此规则用于默认音视频下载。字幕专用 `run_ytdlp(..., subtitle_manifest=...)` 模式严格要求零退出码，再按结构化清单校验全部所选字幕；不能因为某个文件非空就将部分失败视为成功，详见[决策 61](61-sniff-subtitle-download.md)。
