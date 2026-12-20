# 决策 84. 审计修复与发布策略更新

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 来源：新仓重构阶段原 docs/decisions.md 的 D11 摘要（2026-12-20 按 docs/decisions/NN-slug.md 规范归档）；具体证据见正文引用的规范/审计文档。

- Round1 审计的 2 高危、12 中危均已修复或落地（H-1 activate 异步化与 download_cover 后台化；M-1..M-10 并发/取消/超时/路径/持久化修复；M-11 发布脚本 CI 文档；M-12 第三方许可）；详见 docs/audit-fixes.md。
- 产物：scripts/build-release.ps1 先测后建：go test/vet/mygo vet → 构建 host exe → go tool mygo build（NSIS）→ dist 便携目录含 Sookit.exe/host/extension/图标/LICENSE/README/THIRD_PARTY_NOTICES/docs(DELIVERY,MANUAL_FOLLOWUPS,decisions)/build-info → zip；安装器副本在 dist 根。CI windows-latest 做无 CGO 测试、vet、标记检查、许可文件检查、无 installer 构建与产物上传；不发布到远端。
