# Sookit MyGo — Agent 指南

- 项目：Sookit 音视频工具箱的纯 Go + MyGo Native UI 重构版。
- 旧版参考（严格只读）：D:\VideoToolBox（PyQt6，GPL-3.0-or-later）。
- MyGo 参考源码：D:\project\_ref\mygo（标签 v1.0.0-beta.14，与 go.mod 一致）。
- 所有 mygo API 以本地参考源码和 `go tool mygo skills` 文档为准，禁止凭记忆编造。

## 硬性规则
- 不使用 ui.WebView；不引入 cgo（全程 CGO_ENABLED=0）；不写 import "C"。
- plugins/automation 仅允许出现在 `//go:build e2e` 文件里。
- 核心可达路径不要用 reflect.Type.Method / Value.Method / MethodByName。
- 外部进程、磁盘、网络 I/O 不阻塞 UI 主线程。
- 新仓库不 push 远端、不发布。
- 任何改动后：`CGO_ENABLED=0 go test ./...` 与 `CGO_ENABLED=0 go build ./...` 必须通过。

## 契约文档
- docs/migration-spec.md：迁移规格（功能、数据兼容、模块边界）。
- docs/decisions.md：架构与取舍记录。
- docs/progress.md：里程碑与验证命令。
- docs/research/：勘探报告（old-repo-spec.md、mygo-capabilities.md）。
