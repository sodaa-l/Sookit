# 决策 107. 浏览器直推 sniff / parse_gif / monitor 接入真实页面

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户确认先做差异清单 P0 的 D-01（浏览器直推三动作）。
> 状态：已实现并测试；未构建发布包，版本仍 .13。

## 背景

差异清单 D-01：扩展菜单的“嗅探视频 / 解析动图 / 加入直播监控”在 `desktop_browser.go` 的 `handleBrowserRequest` 中统一返回“此版本的浏览器直推 … 尚未接入页面，请在 Sookit 对应页面粘贴链接”。旧仓 `main_window.handle_browser_request` 把它们分别交给 `youtube_page.sniff_from_browser`、`gif_page.parse_from_browser`、`monitor_page.monitor_from_browser`，成功后才 `switchTo` 对应页面（不显示、不激活窗口）。

## 实现

- `pages.go`：新增 `pageSet{sniff,gif,monitor,settings,list}` 与 `buildPageSet(a *app.App)`；`buildPages` 继续返回 `list`，`desktop.setup` 用 `d.pages = buildPageSet(d.a)` / `shell.New(d.pages.list)`，让浏览器桥可以调用同一份页面实例。
- `desktop_browser.go`：`sniff / parse_gif / monitor` 不再返回未接入；先按原请求路由校验 URL（`browser.NormalizeBrowserURL`），再经 `callOnUI` 把页面调用投到 UI goroutine（`host.Post`，同步等待结果；`d.bgCtx` 取消时返回“Sookit 正在退出，请稍后重试”）。**成功后才 `host.Go(页面)`，不调用 showMain，与旧仓不抢焦点一致。** 扩展开关检查仍在三个动作之前，`status`/`activate` 不受总闸限制。
- `sniffpage.SniffFromBrowser(rawURL string) (string, error)`：`sniffing` 时返回 `Sookit 正在嗅探其他请求，请完成后再试`；`app.ToolStatus().Source == ""` 时返回 `Sookit 尚未安装 yt-dlp，请到设置页下载安装`；成功设置 URL 输入信号并走原 `startSniff()`，消息 `Sookit 已在后台开始嗅探`。
- `gifpage`：把 `startParse` 的“忙碌就 return”与解析主体拆开为 `beginParse(raw)`；新增 `ParseFromBrowser` 校验 X 状态链接后设置 URL 并**直接 beginParse**——旧仓 `parse_from_browser` 对进行中的解析是取消旧的重新解析（代次 +1、cancel），不是报忙。成功消息 `已在 Sookit 动图页开始解析`。
- `monitorpage.MonitorFromBrowser(rawURL,title,channel) (cardID,duplicate,err)`：先用 `sniff.ExtractYouTubeID` 在当前卡片里按视频 ID 去重（重复返回已有卡片 ID、`duplicate`，且在缺依赖判断之前）；缺 yt-dlp 返回 `yt-dlp 不可用，请先在设置页配置`；成功新增卡片并立即启动原 `startCardWorker`（首次检测立刻执行），扩展元数据标题/频道作为初始值（频道预填通过新的 `addCardWithMetadata`），回执 `已添加到 Sookit 监控列表，结束后自动下载` / 重复 `此视频已在 Sookit 监控列表中`。重复响应也是 `ok:true`，与旧仓一样仍切到监控页。
- `monitorpage.addSingleCard` 保留原签名并转调 `addCardWithMetadata(gen, rawURL, title, "")`；后者返回 `*CardModel`。

## 测试

`desktop_browser_direct_test.go`（主包内，headless shell + 真实 handler + 页面注入）：
- `TestBrowserSniffFromExtensionStartsAndRejectsBusy`：成功切页/调用 SniffFunc 收到规范化 URL/按钮“嗅探中…”；忙碌回执原样、不重复调用、不切页；释放后显示完成标题。
- `TestBrowserSniffNeedsYTDLP`、`TestBrowserMonitorNeedsYTDLP`：缺依赖预检拒绝，不启动任务。
- `TestBrowserParseGIFFromExtensionSupersedesInFlightParse`：第一次 Fetch 在途时再次 parse_gif 返回 ok，第二次解析成功、第一次迟到结果被代次丢弃。
- `TestBrowserMonitorAddsAndDeduplicates`：首次添加即启动 CheckLive、回执 task_id、元数据标题/频道初始值；youtu.be 同视频返回 duplicate 且不新增卡片。
- `TestBrowserExtensionGateBlocksDirectActions`：总闸关闭时四个浏览器业务动作（含 download_best）都返回 `浏览器扩展调用已暂停`，无页面动作、无切页；status 返回 `enabled:false`、activate 仍 ok。
