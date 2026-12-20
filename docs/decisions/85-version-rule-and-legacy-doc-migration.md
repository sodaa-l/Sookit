# 决策 85. 版本号对齐旧规则与旧文档迁移治理

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-20　来源：用户要求「版本号按旧规则对齐；旧仓库 AGENTS.md 和 docs/ 适用的部分迁到新仓；新仓也继续沿用 docs/decisions/ 的规范」。

## 背景

- 重构初版把版本写成 `0.1.0` / `0.1.0-mygo`，没有沿用旧 PyQt6 的日期版本规则，导致用户可见版本、mygo.json 打包版本与更新默认版本不一致（旧审计 L-8）。
- 旧仓 73 条决策与开发文档包含大量仍有效的行为契约（队列、workspace、进程树、yt-dlp 宽容、字幕清单、GIF 参数、更新安全、浏览器桥接等），但混有大量 PyQt6/Fluent/QThread/Inno 专属实现，不能整目录照搬，也不能丢弃行为知识。
- 新仓原把 ADR 摘要集中在单个 `docs/decisions.md`，未遵循旧仓 `docs/decisions/NN-slug.md` + 索引的规范。

## 决策

1. **版本规则恢复旧 PyQt6 规则**：开发/展示/发布 tag 使用 `build.YYMMDD.rev`；打包元数据使用 `YYMMDD.rev`；当天首个版本 rev=1；同规则的三处落点为 `main.go` 的 `appVersion`（带 build.）、`mygo.json` 的 `version`（不带 build.）、`internal/update/version.go` 的 `DefaultCurrentVersion`（带 build.）。本次首个对齐版本为 `build.261220.1` / 打包 `261220.1`。
2. **版本比较保持旧语义**：`internal/update.IsNewer` 已实现日期版（先 YYMMDD 后 rev）、语义化远程版优先（平滑升级）与解析失败保守无更新；忽略版本继续使用 `update.ignore_version`。
3. **发布产物遵循旧更新资产契约**：Release tag 用 `build.YYMMDD.rev`；发布安装器规范名 `Sookit-Setup-YYMMDD.rev.exe`（不带 build.、无架构后缀，匹配 `internal/update` 的 `SetupAssetName`）；MyGo 原始输出 `sookit-setup-YYMMDD.rev-amd64.exe` 保留在 build/，由 `scripts/build-release.ps1` 复制为 dist 规范名并写入 build-info 的 SHA-256。发布工作流仍不上传远端，仍为未签名开发构建；D6 的更新降级策略不变（决策 79）。
4. **防漂移校验**：根包 `version_test.go` 校验日期格式、YYYYMMDD 合法日期、main/mygo.json/update 三处同步、语义化/日期解析与安装器资产名；`scripts/build-release.ps1` 在构建前再次校验三处同步；CI 通过 `go test ./...` 自动执行该测试。升版时需同时更新三处（并核对 pack 版本文件名）。
5. **沿用 docs/decisions/ 规范**：原 `docs/decisions.md` 拆分为 `docs/decisions/74-*.md` 至 `84-*.md`（旧 D1–D11 → 74–84），新决策从 85 起；旧适用决策按原编号与原文迁移至 `docs/decisions/01-*.md` 等；未迁移旧编号不复用、不改号。索引与硬约束摘要统一登记在 `docs/DEVELOPMENT.md#决策索引`。
6. **迁移边界**：旧仓 AGENTS.md 通用工程守则并入新仓 AGENTS.md；旧仓 DEVELOPMENT.md 的适用行为/编码/版本/打包规则适配为新仓 `docs/DEVELOPMENT.md`；旧决策仅迁移仍适用的 51 条原文，其余 22 条（PyQt/Fluent 像素布局、旧控件、updater.exe、Inno CI 等）在 `docs/decisions/README.md` 矩阵中逐条标注未迁移原因与新对应。旧仓保持只读。

## 回退/影响

- 若未来版本 schema 需要迁移（例如改用语义化版本），沿用 `internal/update.IsNewer` 的语义化远程版优先规则，并同步修改版本测试、构建脚本与文档；不得只改一处造成版本误报。
- 旧仓原文中的实现细节仅作历史依据；与 docs/DEVELOPMENT.md 硬约束或新决策冲突时以新仓为准。
- 未签名构建不会自动安装更新；MyGo 原生签名更新器接入仍需人工密钥/公钥与签名清单（见 docs/MANUAL_FOLLOWUPS.md）。
