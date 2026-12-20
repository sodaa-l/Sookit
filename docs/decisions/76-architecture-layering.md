# 决策 76. 架构分层

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 来源：新仓重构阶段原 docs/decisions.md 的 D3 摘要（2026-12-20 按 docs/decisions/NN-slug.md 规范归档）；具体证据见正文引用的规范/审计文档。

- 领域包（media/sniff/subtitle/gifconv/queue/browser/update/download）不依赖 UI；进程统一经 internal/proc（隐藏窗口、合并 stdout/stderr、CREATE_NEW_PROCESS_GROUP、taskkill /T /F 树终止、NtSuspend/NtResume 暂停）。
- internal/app 持有配置/日志/队列与桌面钩子；页面在 internal/ui/pages/*，各自拥有信号与可注入测试接口；shell 常驻隐藏页面保留状态。
- 回退：旧仓保持只读原样，用户可继续运行旧版并沿用原数据目录格式。
