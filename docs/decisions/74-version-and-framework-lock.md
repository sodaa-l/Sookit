# 决策 74. 版本与框架锁定

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 来源：新仓重构阶段原 docs/decisions.md 的 D1 摘要（2026-12-20 按 docs/decisions/NN-slug.md 规范归档）；具体证据见正文引用的规范/审计文档。

- 使用 MyGo v1.0.0-beta.14（go.mod tool/require 精确版本），native 模板，不含 Bun/前端运行时。
- 理由：本地源码/文档实测 API 与 beta.14 行为一致；避免浮动版本破坏构建。
- 回退：锁定 go.mod/go.sum 与 go tool mygo 版本。
