# 决策 108. 浏览器 download_best 复用嗅探页设置并补写迟到 X 封面

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户确认先做差异清单 P0 的 D-02（浏览器 download_best 缩水）。
> 状态：已实现并测试；未构建发布包，版本仍 .13。

## 背景

差异清单 D-02：新仓 `browserDownloadBest` 未使用嗅探页当前保存目录和“增强嗅探 (使用 ejs)”开关；缺 yt-dlp 不预检；X 状态无已知封面时没有后台 poster 补抓与任务回写。旧仓 `youtube_page.download_from_browser` 的对应行为见差异清单 D-02 与 `D:/VideoToolBox/src/sookit/pages/youtube_page.py` 638–697 行。

## 实现

- `sniffpage.BrowserDownloadSettings() (outDir string, remote bool)`：`resolveOutDir()`（输入框非空优先，否则 `app.DownloadsDir()` / `paths.DownloadsDir()`，与嗅探页下载同源）+ `remote` 开关信号。必须在 UI goroutine 调用；`desktop.browserDownloadBest` 经 `callOnUI` 读取。
- `desktop_browser.go browserDownloadBest`：`app.ToolStatus().Source == ""` 时同步返回 `Sookit 尚未安装 yt-dlp，请到设置页下载安装`，不入队；把 `OutputDir`、`Remote` 传给 `app.EnqueueYTDLP`（原有 `FormatSpec=bestvideo*+bestaudio/best`、`--ignore-config --no-playlist`、`browser_action=download_best`、标题/封面/频道/时长与元数据保持）；YouTube 无封面时仍用 `sniff.BuildThumbnails` 首档。桌面新增仅测试用钩子 `enqueueYTDLP` / `fetchXPoster`（生产为 nil，分别用 `a.EnqueueYTDLP` / `sniff.FetchXPosterURL`）。
- 迟到 X 封面：`vid == "" && cover == ""` 才启动（等同旧仓 `not video_id and not metadata.get('cover_url')`）；任务已先入队，`startLateXPoster` 在后台用 `d.bgCtx` + 20s `context.WithTimeout` 调 `lookupXPoster` → 默认 `sniff.FetchXPosterURL(ctx, url, &a.SniffOpts)`；ctx 已取消或 poster 为空则直接返回；成功后 `a.Queue.UpdateCoverURL(taskID, poster)`（已有能力：活动/已完成任务均写 metadata.cover_url，已完成立即持久化并发出 `EventTaskUpdated`；完成页现有测试已覆盖迟到 cover_url 会重新加载缩略图）。退出时 `closeBrowserBridge` 的 `bgCancel` 使查询取消；不新增/不删除任务，迟到或失败结果不写。
- 新增 `Queue.UpdateCoverURL` 不在本次改动（沿用既有实现）；脚本/扩展端无需改动。

## 测试

`desktop_browser_direct_test.go`：
- `TestBrowserDownloadBestUsesSniffPageSettings`：UI 输入保存目录 + 点击增强嗅探后，入队请求的 `OutputDir`/`Remote`/`FormatSpec`/标题/频道/时长/ExtraArgs/CoverURL 正确。
- `TestBrowserDownloadBestFallsBackToDefaultDir`：嗅探目录留空时传 `a.DownloadsDir()`，Remote 默认 false。
- `TestBrowserDownloadBestPrechecksYTDLP`：缺 yt-dlp 时 error 文案正确且 enqueue 钩子未被调用。
- `TestBrowserDownloadBestWritesLateXPosterToCompletedTask`：无封面 X 链接触发后台查询，已完成任务经 `UpdateCoverURL` 写入并持久化到 `completed_tasks.json`（完成页迟到封面重试已有测试 `internal/ui/pages/queuepage` 覆盖）。
- `TestBrowserDownloadBestLateXPosterFailureLeavesTaskWithoutCover`：poster 为空不写封面、任务保留。
- `TestBrowserDownloadBestLateXPosterStopsOnQuit`：`bgCancel` 后查询收到取消并返回，不写封面。
