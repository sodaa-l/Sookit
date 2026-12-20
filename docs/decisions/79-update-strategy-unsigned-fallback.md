# 决策 79. 更新策略（无签名密钥降级）

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 来源：新仓重构阶段原 docs/decisions.md 的 D6 摘要（2026-12-20 按 docs/decisions/NN-slug.md 规范归档）；具体证据见正文引用的规范/审计文档。
> **2026-12-21 状态（决策 111 部分取代 110）**：正常构建用普通权限主进程检查/提示，用户确认后 UAC 提权 helper 调 MyGo Updater 核心；不再注册 plugins/updater 窗口或 per-user 安装器。无更新配置/开发构建仍只检查/打开 Release，不伪造密钥；工具后台 watcher 见 110。

- 旧仓是 Python/Inno 更新器协议，不适用于原生版；不携带旧 updater.exe。MyGo 原生自动更新需要更新签名公钥 + 构建私钥与发布源（mygo.json updates），本仓库没有这些凭据，禁止伪造。
- 决策：设置页保留检查更新（internal/update + 配置的发布源/默认旧源检查）并提示新版本可打开 Release 页面；组件（yt-dlp/Deno）下载更新仍完整可用。待签名信息齐全后按 docs/MANUAL_FOLLOWUPS.md 接入 mygo.Use(updater.Plugin)/updater.New 原生插件并发布签名清单。
