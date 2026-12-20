# 决策 82. 构建与分发

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 来源：新仓重构阶段原 docs/decisions.md 的 D9 摘要（2026-12-20 按 docs/decisions/NN-slug.md 规范归档）；具体证据见正文引用的规范/审计文档。
> **2026-12-21 补充（决策 110）**：新增 .github/workflows/release.yml，在用户明确授权后由 tag build.* 或 workflow_dispatch 云端构建：go tool mygo build -upload（需 Secret MYGO_UPDATER_PRIVATE_KEY）上传签名更新到 draft Release，并补传规范名安装器 + sha256；本地脚本/规范名/版本规则仍适用。日常 ci.yml 改为含 NSIS 安装器 artifact 的未签名构建。

- 保留原始 GPL-3.0-or-later 许可证（复制旧仓 LICENSE）；mygo.json 标 license/publisher/copyright。
- Release 由脚本 scripts/build-release.ps1 产出：先构建 sookit-native-host.exe → go tool mygo build（无 e2e/无 WebView）→ dist 便携目录（Sookit.exe、宿主、扩展、清单初始化、README/许可）。NSIS 安装器仅在 mygo 可用时产出，不作为唯一交付。
- 无代码签名证书：本地未签名构建，CI 预留环境变量与人工步骤，见 docs/MANUAL_FOLLOWUPS.md。
