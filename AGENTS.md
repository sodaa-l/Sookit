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
- 旧仓库、真实用户数据目录严格只读；测试/迁移/E2E 仅用隔离临时目录。
- 版本号沿用旧 PyQt6 规则：`main.go` 的 `appVersion` 与 `internal/update.DefaultCurrentVersion` 为 `build.YYMMDD.rev`，`mygo.json` 的 `version` 为 `YYMMDD.rev`，三处同步并由 `version_test.go`/构建脚本校验；升版/发布详见 docs/DEVELOPMENT.md。
- 日常局部改动：仅运行受影响包的检查（如 `CGO_ENABLED=0 go test ./受影响的包/...` 与 `CGO_ENABLED=0 go build ./...`）；纯文档/注释改动无需跑测试。
- 跨包改动或重构公共接口：必须通过 `CGO_ENABLED=0 go test ./...` 与 `CGO_ENABLED=0 go build ./...`。
- 发布前：额外通过 `go vet ./...`、`go tool mygo vet ./...` 与 `scripts/build-release.ps1`。
- 每次改动都必须 commit，并且告诉我对应的分支

## 通用工程守则（迁移并适配自旧仓 AGENTS.md）

- 改动前先读 `docs/DEVELOPMENT.md`（架构、模块速查、约定、已知边界）及其「决策索引」；涉及具体决定时打开 `docs/decisions/NN-slug.md` 对应文件。
- 先读相关现有代码与文档；理解现有行为与调用链后再改，不猜测；能验证的必须先验证。
- 优先最小正确改动，避免无关重构；不过度工程化罕见边缘情况。
- 尊重已记录的架构决策与约束；若确需改变，按 `docs/decisions/` 规范新建/更新编号决策（不复用、不改号，并登记到 DEVELOPMENT 决策索引），不静默违背。
- 第三方工具/库行为影响实现时先核实（本地源码、官方文档或真实命令），不凭印象。
- 始终考虑失败、取消、超时、关闭/退出路径，不只覆盖正常路径；后台子进程/goroutine 在退出后不得残留。
- 非平凡改动前先说明方案、范围与风险；若用户明确要求无人值守/直接执行，按其最新指令推进并在文档留痕。
- 改动后验证结果并更新相关文档/进度；历史迁移约定见 docs/DEVELOPMENT.md 与 docs/decisions/README.md。

## 契约与参考文档

- docs/DEVELOPMENT.md：Go + MyGo 架构、模块速查、编码/子进程/数据/版本/发布约定与**决策索引**。
- docs/decisions/：每条决策一个 `NN-slug.md`（01–73 为迁移的旧版行为参考；74 起为新仓决策；README 含旧 73 条适用性矩阵与未迁移原因）。
- docs/migration-spec.md：迁移规格（功能、数据兼容、模块边界）。
- docs/progress.md：里程碑与验证命令；docs/DELIVERY.md / docs/MANUAL_FOLLOWUPS.md：交付与人工后续。
- docs/FEATURE_PARITY_CHECKLIST.md：新仓与旧仓功能差异清单（编号、优先级、验收标准；待处理的功能缺口/行为差异/增强记录）。
- docs/research/：勘探报告（old-repo-spec.md、mygo-capabilities.md、mygo-ui-cheatsheet.md、mygo-maintenance.md、mygo-automation.md）。
- 旧仓 docs 仅迁移适用部分，原文与旧实现细节不是新仓契约；冲突时以新仓 AGENTS/DEVELOPMENT/决策/代码为准。
