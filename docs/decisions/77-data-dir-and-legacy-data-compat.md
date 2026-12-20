# 决策 77. 数据目录与旧数据兼容

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 来源：新仓重构阶段原 docs/decisions.md 的 D4 摘要（2026-12-20 按 docs/decisions/NN-slug.md 规范归档）；具体证据见正文引用的规范/审计文档。

- 默认继续 %APPDATA%/Sookit 与 %LOCALAPPDATA%/Sookit/{covers,log}，保留 VIDEOTOOLBOX_* 覆盖；config.Store 保留未知键（含 QFluentWidgets 段）与 UseNumber；损坏配置：普通读取默认值，Web 扩展开关 fail-closed；保存为原子写。
- completed_tasks.json 旧数组格式 {task_id,task_type,title,output_path,metadata}；active_workspaces.json 字符串数组；workspace ._sookit_tmp_<ULID> 隐藏属性，成功移动产物（重名 _N，失败回退 ~/Downloads），失败/取消清理，启动只清登记项。
- 不迁移、不修改真实用户目录；测试全部临时目录隔离。
