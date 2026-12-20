# 决策 75. 纯 Go / CGO_ENABLED=0 / 无 WebView

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 来源：新仓重构阶段原 docs/decisions.md 的 D2 摘要（2026-12-20 按 docs/decisions/NN-slug.md 规范归档）；具体证据见正文引用的规范/审计文档。

- 全部自研包只依赖标准库与 MyGo（纯 Go、Win32 经由 x/sys 等）。禁止 import "C"、ui.WebView、plugins/updater/WebView2 路径；不引入 SQLite（旧项目配置为 JSON 文件，继续 JSON 读写）。
- 自动化仅 automation_e2e.go（//go:build e2e）导入 plugins/automation；Release go tool mygo build 不链接它。
