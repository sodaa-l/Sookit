# 决策 138. 下载设置拆分默认下载位置、yt-dlp、aria2c 三张卡片

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-22　来源：用户要求“下载设置的卡片拆分，把默认下载，yt-dlp 和 aria2c 相关拆成这三张”。
> 关系：仅拆分决策 131 的下载设置卡片外观分组，保留其全部配置、交互、回滚与 Key。

## 决策

- `internal/ui/pages/settingspage/page.go` 的 `viewDownload` 由单张 `kit.Card` 改为三张独立卡片：
  1. 默认下载位置卡（`download-default-card`）：默认下载位置选择、系统下载目录提示、自定义目录显示与“选择文件夹…”。
  2. yt-dlp 卡（`download-ytdlp-card`）：yt-dlp 并发分片数设置。
  3. aria2c 卡（`download-aria2c-card`）：使用 aria2c 加速开关、行分隔线、aria2c 连接数、未检测到 aria2c 时的说明。
- “下载设置”小节标题保留在三张卡片上方；卡片之间沿用页面 `PageContent` 的 16 DIP 间距。全部控件、文案、禁用条件、Key、配置保存/回滚与异步逻辑不变。

## 验证

- `CGO_ENABLED=0 go test -count=1 ./internal/ui/pages/settingspage` 通过（含默认下载位置、aria2c 状态、依赖更新、浏览器扩展与连续表面测试）。
- `CGO_ENABLED=0 go build ./...` 通过。未升版、未 push、未发布。
