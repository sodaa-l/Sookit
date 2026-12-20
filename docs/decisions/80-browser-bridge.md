# 决策 80. 浏览器桥接

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 来源：新仓重构阶段原 docs/decisions.md 的 D7 摘要（2026-12-20 按 docs/decisions/NN-slug.md 规范归档）；具体证据见正文引用的规范/审计文档。

- internal/browser 复刻协议/本机命名管道 Sookit.Browser.<sha16>.<session>/Native Messaging host/诊断/修复；host 为独立 sookit-native-host.exe（3.65 MB stripped），源码态 rebuild 走 go build ./internal/browser/nativehost。
- 扩展目录从旧仓复制（108 KB，不改内容）；打包时随 resources 放 exe 同目录。
- 本地 IPC 已接入 status/activate/download_best/download_cover。sniff/parse_gif/monitor 的页面直推未接页面，诚实回执“尚未接入，请在页面粘贴链接”，不伪造成功。download_best 仍走队列 + workspace + 通知；download_cover 顺序回退并写 {sanitized}_cover.ext。回退路径：用户在对应页面手动嗅探/解析/监控。
- **2026-12-21 更新**：本条“未接页面”的限制已由决策 107 取代（sniff/parse_gif/monitor 经 callOnUI 接入真实页面，仅成功后切页不激活窗口）；download_best 的嗅探页目录/增强嗅探开关、缺 yt-dlp 预检与迟到 X 封面由决策 108 补齐。
