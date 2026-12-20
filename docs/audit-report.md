# Sookit MyGo 迁移代码审计报告

- 审计对象：D:/project/sookit-mygo（当前工作树，只读审计；未修改任何源码）
- 对照：docs/migration-spec.md、docs/research/old-repo-spec.md、docs/decisions.md；旧仓 D:/VideoToolBox；MyGo 运行库 D:/project/_ref/mygo
- 快照时间：2026-12-20 15:59（页面 worker 在 15:43–15:58 期间持续修改；文末列出已复核撤回的瞬时问题）
- 结论：**高 2 项、中 12 项、低 8 项**。当前 CGO_ENABLED=0 go build ./... 与 go vet ./... 通过；发布打包仍被缺失资源阻断。

## 一、高严重级别

### H-1 桌面退出路径会因浏览器 activate 请求死锁
- **位置**：desktop.go:56-64、desktop.go:118-127、desktop.go:178-190；desktop_browser.go:27-32、desktop_browser.go:40-57；internal/browser/ipc.go:204-230
- **证据**：OnBeforeQuit（主线程）和 quitApp 都同步调用 d.closeBrowserBridge() → browser.Server.Close()，而 Close 在 s.connWg.Wait() 等全部 connection goroutine 退出。connection goroutine 上的 handleBrowserRequest 对 activate 调 d.showMain()，showMain 调 d.win.Show()/IsMinimized()/Restore()/Focus()；MyGo window.go:994-1001,1088,1173 这些方法走 onMain/get，非主线程会 post 后 <-done 等主线程执行。主线程卡在 connWg.Wait()，handler 卡在等主线程，互相等待。系统会话结束直接进入 OnBeforeQuit 时同样发生。
- **影响**：带浏览器连接/进行中的 activate 请求时，退出或 Windows 会话结束挂死；d.browser = nil 也无法解除等待，可能只能强杀进程。
- **建议（小修）**：主线程绝不做等待 handler 退出的 join。Close 先在锁内把 closed=true 并关闭 listener/取消 IO，把 connWg.Wait() 移到独立 goroutine；activate 不在 handler 线程同步调 win.Show 等 onMain API，改为 win.Update/主线程非阻塞投递（或由主线程定时消费激活请求）。补一条“主线程调用 Close 时 handler 正在 activate”回归测试。

### H-2 发布打包资源缺失，go tool mygo build 无法成功
- **位置**：mygo.json:9-13；packaging/ 目录；参考 D:/project/_ref/mygo/cmd/mygo/resources.go:265-275、resources_test.go:142-154；desktop_browser.go:180-204
- **证据**：mygo.json 的 resources 列出 browser-extension、packaging/sookit-native-host.exe、packaging/com.sookit.browser.json；截至 15:59 packaging/ 只有 sookit-native-host.exe（3,654,656 字节），清单 JSON 不存在。MyGo 解析 Resources 时对每项 os.Stat，缺失直接返回 resource packaging/com.sookit.browser.json: ... no such file or directory（在 Windows build.go:399 调 copyResources 之前就已失败）。desktop.ensurePackagedBrowserManifest 只能在运行时写 exe 旁清单，无法提供构建期资源。
- **影响**：发行构建必然失败；这是发布阻断项。
- **建议**：把真实的 packaging/com.sookit.browser.json（name=com.sookit.browser、type=stdio、固定扩展 origin、path 为按便携目录落位的 host 或构建脚本占位生成方式）补入仓库并在 scripts/build-release.ps1 中生成/校验；若 MyGo 支持占位/生成资源，走官方生成流程。补一条实际执行 go tool mygo build（或至少资源解析+打包 smoke）的发布测试。

## 二、中严重级别

### M-1 LoadDownloadConfig 在锁外读取共享配置 map，存在数据竞争和致命并发写
- **位置**：internal/config/config.go:142-149、internal/config/config.go:241-259、internal/config/config.go:151-159、config.go:209-220
- **证据**：sectionLocked 直接返回 s.cache[name] 的 map 引用；LoadDownloadConfig 在 s.mu 内取 sec 后立刻解锁，随后在锁外读 sec["concurrent_fragments"] 等字段。SaveDownloadConfig → UpdateSection/setInSectionLocked 在锁内写同一个 map。设置页保存与浏览器/IPC/任务 Enqueue 读取可并发。
- **影响**：Go runtime 报 data race；并发 map read/write 可触发 fatal error 使整个应用崩溃。
- **建议**：把 DownloadConfig 的所有字段读取都放在同一把锁中，返回按值副本；不要对外返回内部 map 引用。补 -race 并发读写测试。

### M-2 配置文件解码未拒绝尾随内容，损坏文件不完全 fail-closed
- **位置**：internal/config/config.go:99-110（对照正确实现 internal/browser/layout.go:176-187）
- **证据**：json.NewDecoder(bytes.NewReader(data)).Decode(&m) 只读第一个 JSON 值，未检查后续内容是否仅为空白/EOF。如 {"general":{"browser_extension_enabled":true}} trailing 或拼接第二个 JSON，解码成功并进入有效缓存，BrowserExtensionEnabled() 会返回 enabled，而不是把损坏配置视为关闭/错误。
- **影响**：违反“损坏配置 fail-closed”的浏览器扩展安全约束，也让损坏数据被误当有效配置。
- **建议**：Decode 后检查第二次 Decode 必须返回 io.EOF；或 json.Unmarshal 到 map[string]any 并配 UseNumber 保持数字兼容。补尾随垃圾/双对象测试；保留现有“保存可重写损坏文件”的测试语义。

### M-3 队列页读取完成封面的目录与队列写入目录不一致（默认布局不显示封面）
- **位置**：internal/ui/pages/queuepage/page.go:614-634；internal/app/app.go（New 设置 DataDir 与 CoverDir）；internal/paths/paths.go:50-58；internal/queue/persist.go:118-123,161-164
- **证据**：队列封面始终写到 paths.CoverDir()（默认 %LOCALAPPDATA%\Sookit\covers，由 app.New 注入 Manager）；队列页 coverPath(id) 用 p.dataDir() 拼 <DataDir>/covers/<id>.jpg，dataDir() 优先返回 a.DataDir（默认 %APPDATA%\Sookit）。页面测试把自定义 DataDir 和 CoverDir 都指到同一测试目录，掩盖了默认差异。
- **影响**：默认 Windows 布局下已完成任务卡片永远找不到/不显示封面；刷新/重建缩略图读到空目录。
- **建议**：页面使用与 App/Queue 相同的 CoverDir（注入字段或 App.CoverDir()/paths.CoverDir()），不要用 DataDir/covers 推导；补默认 paths 布局下的路径断言测试。

### M-4 download_cover 在 IPC handler 中同步做网络/磁盘工作，Close 可能被拖数十秒
- **位置**：desktop_browser.go:138-177（同步 FetchXPosterURL 20s context、DownloadBrowserCover）；internal/app/tasks.go:173-203；internal/download/thumbnail.go:15,42；internal/browser/ipc.go:204-230
- **证据**：handler 在 connection goroutine 内同步执行 FetchXPosterURL(ctx 20s)，随后 DownloadBrowserCover 逐张 URL 调 DownloadThumbnail（http.Client{Timeout: 15s}，无响应大小上限）。Server.Close 等 connWg.Wait()，且 cancelIO 不会中断 handler 已开始的 HTTP 下载/写文件。
- **影响**：退出/关闭浏览器桥接被阻塞几十秒（多张封面 URL 最多约数×15s；X 抓取则先 20s）；违反该 handler 注释“Keep it non-blocking”的设计要求。
- **建议**：把封面抓取/下载改为可取消的后台 job（绑定 server/desktop context），handler 立即返回或等待时长严格有界；Close 不等待这类 job；给 DownloadThumbnail 加 MaxBytesReader/大小上限与总 context 时限。

### M-5 取消任务在 UI 主线程同步执行 taskkill/RemoveAll，杀进程与清理工作区会冻结界面
- **位置**：internal/ui/pages/queuepage/page.go:399-408；internal/queue/manager.go（Cancel→cancelTask：KillTree + workspace os.RemoveAll，约 :522-559）；desktop.go:185-188、internal/app/app.go:76-86
- **证据**：队列卡片“取消”按钮回调直接 p.a.Queue.Cancel(t.TaskID, true)；cancelTask 在持有/释放锁的路径同步 KillTree(p)（taskkill）和 removeWorkspace（递归删除临时目录）。quitApp/OnBeforeQuit 也在主线程调用 CancelAll(true)，App.Close 在 OnQuit 主线程完成持久化与队列关闭。
- **影响**：有活跃下载/大工作区时点击取消或退出，UI 卡顿/白屏；网络/文件系统慢时更明显。CancelAll 串行处理多个任务放大阻塞。
- **建议**：UI 只发起取消并乐观更新卡片，将 KillTree/删除/持久化移到队列后台 worker 或返回后异步完成；退出前先关闭更新并将不可避免的 join 放到非 UI 路径。

### M-6 设置页工具探测无超时，可永久卡住刷新和按钮
- **位置**：internal/ui/pages/settingspage/deps.go:167-245（defaultProbeVersion 调 proc.Capture 于 :175、:194、:228；media.FFmpegVersion 于 :215）；deps.go:247-357（refreshToolsWorker 等待所有 probe 完成）
- **证据**：proc.Capture 和 media.FFmpegVersion 没有超时/context 参数；refreshToolsWorker 启动 probe goroutine 后 wg.Wait()，只有全部返回才清 Probing/toolsRefreshing。若外部 yt-dlp.exe/deno.exe/ffmpeg.exe/aria2c.exe 挂起（损坏二进制、等待输入、系统异常），后台 goroutine 永远等待，toolsRefreshing 保持 true，页面刷新/按钮不可用。
- **影响**：工具检查/更新入口永久失效，且每次重新进入/刷新可能累积无法回收的 goroutine/子进程。
- **建议**：默认探测统一走带短超时且可取消的 helper（CaptureBytesTimeout/20s 的 update probe API，并确保超时会杀进程）；刷新 worker 增加 deadline 和失败结果填充，Probing 必须最终复位。

### M-7 FetchYouTubeMetadata 忽略取消上下文且无响应大小上限
- **位置**：internal/sniff/info.go:649-707（:650 用 http.NewRequest 而非 NewRequestWithContext；:655 固定 15s；:661 io.ReadAll(resp.Body) 无限制且不检查状态码）；调用点 internal/sniff/info.go:526-529
- **证据**：CheckLiveStatus 在 yt-dlp 失败后用 FetchYouTubeMetadata(vid) 回退；该函数未接收 ctx，不能随监控卡移除/StopAll/退出取消。响应体整段读入内存，无 LimitReader，非 2xx 也继续尝试解析。
- **影响**：取消监控或退出时该 HTTP 请求仍最长等待 15s；大响应（恶意重定向/代理/巨大页面）可造成内存压力。
- **建议**：让 FetchYouTubeMetadata(ctx, id) 使用 http.NewRequestWithContext；用 io.LimitReader（例如几 MiB）并从 CheckLiveStatus 传入 ctx；检查状态码并在请求前/后检查 ctx.Err()。

### M-8 GIF 分析帧读取不响应取消，取消后 ffmpeg 最多仍跑 2 分钟
- **位置**：internal/gifconv/frames.go:24-33；internal/gifconv/process.go:265-280；取消桥接在 internal/ui/pages/gifpage/actions.go:739-773
- **证据**：readFrames 通过 captureBytesTimeout(ctx, ..., frameReadTimeout) → proc.CaptureBytesTimeout；该 helper 只固定 timeout，忽略调用中途 ctx 取消且未传 OnProcess（process.go:267 附近注释“context is checked before and after the bounded read”）。编码 runStreaming 虽有 ctx→KillTree，但分析帧阶段未注册进程，取消不会杀 ffmpeg。
- **影响**：用户取消 GIF 任务/删除卡片/退出后，分析帧 ffmpeg 仍占用 CPU/IO 最多 120s；队列的取消只能杀登记进程，覆盖不到它。
- **建议**：让分析帧读取也走可取消的 proc.Start/Context（注册 OnProcess 或 CaptureBytesTimeoutContext），取消时 KillTree 并等待短超时；为取消分析阶段补测试。

### M-9 任务完成后“2 秒自动退出”定时器不可取消，新任务/设置变更仍会退出
- **位置**：desktop.go:289-302、desktop.go:309-316；internal/ui/pages/settingspage/page.go:477-479、:625-645
- **证据**：scheduleAutoAction 对 task_complete_action==1 直接 time.AfterFunc(2*time.Second, d.postQuit)，未保存 timer/无 generation；没有在 EventTaskStarted、新任务入队、用户改设置或关闭自动退出时 Stop 它。设置页取消逻辑只处理 shutdown /a（动作 2），不覆盖该 timer。
- **影响**：上一批任务清空后 2 秒内用户新增任务（或把完成动作改成“不操作”），到期仍会触发 quitApp，取消并杀掉刚启动的下载，可能造成用户数据/进度丢失。
- **建议**：保存 *time.Timer 并用 generation/取消函数；任务开始或设置从 1 改为其它值时 Stop 并清空；退出前在 UI 线程统一处理陈旧 timer。加时钟注入测试（不真正 sleep 2s）。

### M-10 旧队列持久化路径信任边界过宽：清理目录仅看 basename 前缀，封面文件名直接拼 taskID
- **位置**：internal/queue/workspace.go:64-70（isSookitWorkspacePath）、workspace.go:84-95（cleanupStaleWorkspacesLocked）；internal/queue/persist.go:118-123、:155-164（rec.taskID + ".jpg"）；workspace.go:169/179、manager.go:681
- **证据**：cleanupStaleWorkspacesLocked 读取 active_workspaces.json 后，对每个字符串仅检查 filepath.Base(Clean(path)) 是否以 ._sookit_tmp_ 开头（且长度大于前缀）就 os.RemoveAll(path)，不验证父目录/真实归属；如果注册表损坏、被脚本篡改或旧数据异常指向任意名为 ._sookit_tmp_x 的目录，会递归删除 Sookit 数据目录之外的路径。completed_tasks.json 恢复/读取任务的 rec.taskID 未做字符/路径校验，直接作为 filepath.Join(m.coverDir, rec.taskID+".jpg") 的读/写路径；含 ..\ 的篡改记录可越出 coverDir。旧仓明确信任 registry（old-repo-spec.md:276），这是兼容约定下的防御缺口，但对应用户数据丢失/越界读写风险。
- **影响**：恶意或损坏的本地持久化数据可导致任意匹配前缀目录删除、covers 目录外 .jpg 读取/写入；并非远程未认证入口，但属于本地数据安全边界。
- **建议**：清理前校验路径为绝对规范路径、basename 是合法 workspace 随机后缀格式，并限制其父目录在 Sookit 已知下载/临时根下或存在 Sookit 归属标记；封面路径先验证 taskID 为单路径段（filepath.Base(id)==id 且无分隔符/盘符）或从 CoverDir 重新基于 basename 构造。保留旧有效数据兼容，对非法项跳过并记录日志/备份注册表。

### M-11 发布工程与文档未落地，CI/E2E 与发布脚本缺失
- **位置**：docs/decisions.md:45（D6 提及 docs/MANUAL_FOLLOWUPS.md）、docs/decisions.md D9（提及 scripts/build-release.ps1、NSIS、签名 CI）；截至 15:59 docs/ 只有 decisions.md/migration-spec.md/progress.md/research，仓库根无 scripts/、.github/；automation_e2e.go:1,7；docs/progress.md
- **证据**：docs/MANUAL_FOLLOWUPS.md 不存在，scripts/build-release.ps1 和 CI 配置不存在；全仓唯一 //go:build e2e 文件是 automation_e2e.go，未找到任何 e2e 测试（*e2e*_test.go 为空）；docs/progress.md 记录 Phase 2/3/4 进行中、Phase 5 待进入。H-2 的资源问题也没有发布脚本捕获。
- **影响**：评审/发布无法按决策文档复现 Release 产物；无 CI 回归门禁；e2e 自动化能力和签名降级说明仅停留在文档正文/代码分支，交付与维护风险高。
- **建议**：交付前补齐 scripts/build-release.ps1（生成清单/可复现构建/清理 dist 中 e2e、.tmp、日志、测试截图与开发工具）+ CI（至少 CGO_ENABLED=0 go build ./...、go vet ./...、go test ./...、资源检查、可选 -tags e2e）；补齐 docs/MANUAL_FOLLOWUPS.md、发布检查单与许可证/NOTICE；把 e2e 测试与 automation_e2e.go 放入受 tag 控制的测试/脚本，确认默认 Release 不编译 automation 插件与 updater。

### M-12 许可证/第三方声明不完整（GPL 兼容性基本正确，但分发声明缺失）
- **位置**：LICENSE:1-674、mygo.json:5-7；参考 D:/project/_ref/mygo/LICENSE:1-21（MIT，Copyright (c) 2026 MyGo contributors）；仓库根无 NOTICE/THIRD_PARTY_NOTICES/CREDITS；docs/decisions.md:45 只提保留 GPL LICENSE；browser-extension/manifest.json、resources/icon.png
- **证据**：LICENSE 与旧仓 D:/VideoToolBox/LICENSE sha256 完全一致（3972dc9744f6499f0f9b2dbf76696f2ae7ad8af9b23dde66d6af86c9dfb36986），为完整 GPLv3 文本；mygo.json 的 license 为 GPL-3.0-or-later、copyright 为 GPL-3.0-or-later · Sookit contributors、publisher 为 Sookit。resources/icon.png 与旧仓 960x960.png 同哈希；browser/extension 是旧仓自身 GPL 项目代码移植，与 GPL 兼容；源码未发现未声明的第三方版权头。MyGo 运行库为 MIT：分发将其链接进二进制的 Release 时需要随附 MyGo 的 MIT 许可与版权声明（以及所使用的 Go 第三方依赖许可文本），当前仓库没有任何 NOTICE/第三方声明文件。
- **影响**：GPL 兼容性/自有代码声明通过；但发布二进制缺 MyGo MIT 与依赖声明属于合规缺口，可能违反许可证“须保留版权与许可声明”的要求。
- **建议**：在仓库/Release 的 dist 中附 THIRD_PARTY_NOTICES.txt（至少 MyGo MIT 全文；按 go list -m all 生成依赖清单并附其 LICENSE，处理 FFmpeg/aria2 等外部工具如随包分发则额外校验）并在 About/README 中说明 GPLv3 与第三方声明位置；在 CI 加许可文件存在性检查。

## 三、低严重级别

### L-1 applog.Close 后再次写日志会重新打开文件，与“Close 后仅内存”注释不符；每条日志每订阅者启一个 goroutine
- **位置**：internal/applog/applog.go:50-65、:85-110、:104、:156-164
- **证据**：Close()（:157-164）只关闭并置 file=nil，但 log 在 l.file == nil 时调用 openLocked()（:50-65/:106）会重新创建/打开日志文件；注释“Logging after Close is memory-only”不成立。:104 对每个订阅者每条日志 go fn(e)，日志量大时产生大量短命 goroutine 且订阅回调乱序。
- **影响**：退出阶段其他 goroutine 的日志可能重新打开日志文件/延迟文件关闭；高频日志带来调度压力。
- **建议**：增加 closed bool，Close() 后 log 不再 openLocked；订阅分发改为每个订阅者一个有界队列/单个 dispatcher goroutine，或至少在 Close 后丢弃异步回调。

### L-2 进程封装细节：Wait 不 join 读取循环、taskkill 依赖 PATH、部分超时后无二次上限、暂停仅单 PID
- **位置**：internal/proc/runner.go:74、:81-110、:106、:133-155、:198-246；internal/proc/proc_windows.go:34
- **证据**：Wait（:106）在 cmd.Wait() 后立刻 reader.Close()，不等待 go r.readLoop(onLine)（:74）结束，可能丢失最后几行输出或与 readLoop 尾部竞争；killTree 用 exec.Command("taskkill", ...)（:34）从 PATH 找可执行文件，taskkill 失败只回退 Process.Kill；CaptureBytesTimeout 超时 kill 后 <-done 无第二超时；NtSuspendProcess 仅挂起一个 PID，不递归子进程（旧版同有限制）。
- **影响**：子进程尾部诊断输出偶发缺失/错误信息不完整；PATH 被篡改时杀树可能失败；极端情况下被杀进程不退出会卡住 capture；暂停下载时子进程仍运行。
- **建议**：Wait 用短超时 join readLoop（收集完整尾行后再关 pipe）；taskkill 使用 %SystemRoot%\System32\taskkill.exe 绝对路径并保留 Job Object/进程树兜底；超时等待加二次有界 timeout 并报错；文档明确暂停仅主 PID 或后续递归暂停。

### L-3 sniffpage 后台嗅探/保存封面不随页面清理取消，写文件非原子
- **位置**：internal/ui/pages/sniffpage/actions.go:70-87、:725-785、:823-868（:81 WithTimeout(context.Background(), ...)，:848 fetchThumb(context.Background(), ...)，:853 os.WriteFile(path, data, 0644)）；page.go 无 OnCleanup 取消绑定
- **证据**：startSniff 只用 p.cancel 在下次开始嗅探时取消前一个；页面销毁/退出没有取消回调。封面加载与保存封面用 context.Background() 起后台网络/写文件，文件直接 os.WriteFile（非临时文件+rename），中途取消/失败可能留下半文件；保存的 URL 来自元数据而未限制 scheme（旧行为）。
- **影响**：页面卸载/切换后仍在进行最长 60s 嗅探或 15s 抓图；退出时后台操作不能及时停；残留半封面。正常应用页面常驻时影响有限。
- **建议**：在页面 View/生命周期注册 ui.OnCleanup 取消 sniffCancel、cover cancel 并等待/中断写文件；封面写入改为同目录临时文件+Sync+Rename；保存前校验 URL 为 http/https 且限制大小。

### L-4 更新下载/安装器校验降级与边界清理（当前未接通自动安装，属供应链/健壮性风险）
- **位置**：internal/update/download.go（DownloadFile expected 校验）、internal/update/installer.go:91（expected 可空/失败降级、opts.Name 未清洗、os.Remove(dest) 忽略错误）、internal/update/tools_download.go（yt-dlp/Deno 固定 GitHub latest URL，无内置哈希/签名）、internal/update/tools.go:141；接线 internal/ui/pages/settingspage/deps.go 只调用 CheckSelfUpdate/CheckToolsUpdate，未调用 DownloadInstaller
- **证据**：FetchExpectedSHA256 尽力获取 <name>.sha256，失败时 expected 仍空继续下载且不校验（旧系统协议无签名密钥；docs/decisions.md D6 已说明无签名自动更新禁用、仅手动打开 Release，但工具组件更新仍可用）；DownloadDeno 的 zip 内路径校验（拒绝绝对路径/../盘符/反斜杠）与仅提取 deno.exe 到固定目录经临时文件 rename 的实现通过。安装器路径当前只在包内测试/未由 UI 调用。
- **影响**：若未来接入安装器或攻击者控制 GitHub/TLS/更新源，缺少签名/内置哈希的下载无法独立验证；安装器 Name 若将来可由外部控制可能路径穿越；删除旧安装器发生在验证新文件前。
- **建议**：发布前补内置 SHA-256/签名清单并在获取失败时 fail-closed（至少对安装器）；Name 以 filepath.Base 清洗并校验无分隔符；校验成功后再替换旧安装器；新增 MANUAL_FOLLOWUPS 记录工具无哈希风险与后续签名计划。

### L-5 关闭主窗口只在 Running 任务存在时确认，Waiting 队列任务会被直接丢弃
- **位置**：desktop.go:131-162、desktop.go:164-173
- **证据**：hasRunningTasks 只遍历 Queue.Active() 且仅当 Status == queue.StatusRunning 返回 true；若队列中只有 Waiting（排队中）任务，onClose 直接 d.quitApp()，不弹“正在进行的任务将被停止”确认，也不提示排队任务会被取消。
- **影响**：用户关闭窗口可能静默丢失排队任务；与关闭确认的预期/决策措辞可能不一致。
- **建议**：把 Waiting/Running 都纳入需要确认的活跃统计（或区分文案），补单测。

### L-6 工具页输出预检不拒绝输出路径等于输入路径，ffmpeg -y 可能覆盖源文件
- **位置**：internal/ui/pages/toolspages/common.go:117-153（preflightOutput）；internal/media/functions.go 中 BurnSubtitles/ReplaceAudio/ExtractAudio 的 ffmpeg 参数均含 -y（如 :138）
- **证据**：preflightOutput 只检查输入存在、非目录，输出非目录、输出父目录存在；没有比较输入与输出是否为同一路径（大小写不敏感/规范化/同一文件 hardlink/reparse point）。resolveOutput 在用户显式填写已有文件时允许与输入相同。ffmpeg -y 对同名输出会直接打开/截断源媒体文件。
- **影响**：用户误填相同路径时可能损坏原视频/音频。
- **建议**：预检增加 sameFilePath(output, input)（绝对路径 Clean、Windows EqualFold，并可用 os.SameFile 检查已存在文件），拒绝输出与任一输入相同；输出改为先写临时文件验证成功后再原子替换更稳妥。

### L-7 输入/主题校验的小缺口
- **位置**：internal/ui/pages/settingspage/page.go:647-673；internal/config/config.go（SaveThemeColor）；desktop.go:226-237（openURL）
- **证据**：SaveThemeColor 只做 # 前缀与长度等格式检查，不校验 7 位是否均为十六进制（UI 只从固定色板选，注入测试/未来入口除外）；openURL 用区分大小写的 strings.HasPrefix(u, "http://")/https://，合法大写 scheme 被拒，且 rundll32.exe url.dll,FileProtocolHandler 经 PATH 调起/不做更严格 URL 解析（当前 Browser 规范化只产出 https 固定主机，UI 链接来自常量）。
- **影响**：功能边缘/维护性低风险；当前常规调用不会导致远程利用。
- **建议**：颜色值用严格 regex/解析校验；URL 用 url.Parse 校验 scheme/host 并用 strings.EqualFold，固定系统 %SystemRoot%\System32\rundll32.exe 绝对路径或 ShellExecute API。

### L-8 主线程识别依赖 runtime.Stack 文本解析；版本号字符串与注释不完全一致
- **位置**：internal/ui/shell/shell.go:317-327（goroutineID 解析 runtime.Stack 输出 goroutine 编号）；main.go:15（appVersion = "0.1.0-mygo"）与 mygo.json:4（version: "0.1.0"）及注释 mygo.json keeps ... in step
- **证据**：Host.dispatch 通过解析 runtime.Stack 的 goroutine N 文本判断是否 UI goroutine；当前 Go1.27.5 可用且没有反射，但该输出格式不是稳定 API（未来 Go 版本可能改变，届时退化到投递路径）。main.go 应用显示/自更新比较使用 0.1.0-mygo，打包元数据为 0.1.0，self-update 与发布版本标签的关系需留意。
- **影响**：未来工具链升级可能引入难以察觉的主线程调度退化；版本/标签不一致可能导致自更新提示或发布排查混淆（当前无自动更新签名，影响有限）。
- **建议**：shell 层尽量通过 MyGo 官方 ui.Context/主线程投递保证线程亲和，保留 goroutine ID 仅作兜底并加启动自检；统一 appVersion 与 mygo.json 的版本文本/发布标签策略并在 CI 校验。

## 四、已核实通过项

- **硬约束（通过）**：全仓 *.go 无 ui.WebView/webview 引用；无 import "C"、#cgo、CGO 源文件；CGO_ENABLED=0 go list -deps ./... 无 runtime/cgo。//go:build e2e 仅 automation_e2e.go:1，其中唯一 plugins 引用是 automation_e2e.go:7 的 github.com/egoist/mygo/plugins/automation；无 plugins/inspector/plugins/updater；常规构建不链接 automation/inspector/updater。reflect 仅测试 DeepEqual 与 internal/queue/metadata.go:27-74 cloneReflect 复制 map/slice，没有 Type.Method/MethodByName/反射调用。go.mod 声明 go 1.27.5、tool mygo v1.0.0-beta.14。
- **构建/静态门禁（最终快照通过）**：CGO_ENABLED=0 go build ./... EXIT 0（15:58）；CGO_ENABLED=0 go vet ./... EXIT 0（15:58）。此前 15:51–15:57 的一次 go vet 失败来自正在编辑的临时 monitorpage/preview_test.go:71（sync.Mutex 拷贝），随后该临时文件已被 worker 删除，15:58 vet 恢复；不计为最终缺陷。
- **测试（最终快照通过）**：15:57 go test -count=1 全部包通过：根 sookit、applog、autostart、browser、config、download、gifconv、media、paths、proc、queue、sniff、subtitle、ui/kit、pages/gifpage、pages/queuepage、pages/settingspage、pages/sniffpage、pages/toolspages、ui/shell、update；monitorpage 初跑 -run '^$' 仅编译通过，15:58 在 temp preview 测试移除后用正式 page_test.go 复测通过（约1.3s）；internal/app、nativehost 无测试文件。注意：15:45 首次 go test ./... 的失败（sniffpage zz_probe_test.go 重定义、gifpage 未用导入、settingspage 当时未完成）在最终快照已消失，属并行 worker 瞬时状态。所有测试包已有由 worker 在 15:58 新增的 gifconv/gifpage 等测试，最终复测通过。
- **浏览器协议/安全（通过）**：internal/browser/ipc_windows.go:39-58 IPC pipe DACL 仅当前用户 SID+SYSTEM 且拒绝远程客户端；发送/接收帧长度、16KiB 上限、严格 UTF-8/单 JSON 无尾随（protocol.go:493、DecodeMessage/EncodeMessage）；ValidateRequest(:428) 使用 action allow-list，NormalizeBrowserURL 限制 https YouTube/X 域名、拒绝 userinfo/非 443 端口、video ID 11位、X status 路径；ValidateVideoMetadata 仅接受清洗后的标题/频道/时长及固定 pbs.twimg.com HTTPS cover URL；未知元数据键被丢弃。browser/host.go host 只接受固定扩展 origin 或唯一 --bridge-capabilities；host/nativehost 只读注册表检查、写注册表仅 HKCU（registry_windows.go:69、repair.go:37、autostart_windows.go:23）；autostart 仅 HKCU\...\Run；diagnostics.go 扩展文件路径做 symlink 解析后在扩展目录内校验，host manifest 校验 allowed_origins 固定 origin。浏览器 4 个本地动作中 sniff/parse_gif/monitor 诚实返回尚未接入（desktop_browser.go:71-74），未伪报成功。
- **数据兼容/迁移行为（通过/按旧契约）**：internal/config/config.go 保留未知顶层键和嵌套段（TestPreserveUnknownKeysAndLegacyShape）；损坏配置的普通读取回退默认并置 corrupt，BrowserExtensionEnabled 在损坏/IO错误/非 bool 时 fail-closed；Save* 可重写损坏配置是现有测试明确固化的旧兼容行为（config_test.go:93-110），不属于偏离；completed_tasks.json 顶层数组加载、逐项失败跳过、整体损坏备份 .bak 后清空；active_workspaces.json 损坏视为空且最终写回 []；cover_data 写入/读回逻辑与旧规格一致（路径信任加固见 M-10）；LoadThemeColor 支持 #ffRRGGBB 旧格式读取。
- **路径/压缩/命令安全（通过）**：字幕下载 containedFile（internal/subtitle/download.go:515-540）解析 symlink 后限制在 exclusive workspace 内，清单仅允许一条 JSON 且语言/扩展名严格匹配；文件名经 sanitizeStem 白名单字母数字+下划线/连字符并追加 sha256 前缀，不直接信任外部路径；Deno zip 解压拒绝绝对路径/../盘符/反斜杠，仅提取 deno.exe 临时文件 rename；internal/proc 使用参数数组 exec.Command 不经过 shell；更新器 DownloadFile 在提供 expected sha256 时严格比对并在不匹配时删除 .part，下载采用临时文件/原子 rename。RunYTDLP 对非0退出仅在全部清单产物存在且非空时容忍，符合旧行为。
- **GIF/字幕/下载核心接入（通过到此粒度）**：gifconv 现有编码/试编码/颜色与宽度循环、临时目录清理、取消桥接均有测试，最终 go test ./internal/gifconv 通过（新增 convert_test.go/download_test.go 均过）；但 M-8 的帧分析阶段取消缺口仍在。字幕各格式导出走内部解析/本地 ffmpeg（在此范围已核对关键路径）。
- **许可证复制（通过）**：LICENSE 与旧仓同哈希的 GPLv3 全文；mygo.json 的 license/copyright/publisher 字段存在且 SPDX 表达式 GPL-3.0-or-later 正确；图标/扩展移植来源为旧仓自身资产/代码，与 GPL 兼容；browser-extension manifest 为 MV3、fixed native messaging key 与预期 origin 一致（声明缺口见 M-12）。

## 五、并行修改/撤回的瞬时发现（不计入上方缺陷数）

- settingspage.defaultLayout：15:52 版本根据 exeDir != root 判断 Frozen，打包布局会被误判为源码布局；15:58 worker 已改为 deriveLayout（识别 go.mod/internal/browser/.git 源码标记及 exe 旁 tools/browser-extension），新增 browser_test.go:479+ TestDeriveLayoutPackagedVersusSource 并复测通过，故从缺陷清单撤回。
- monitorpage/preview_test.go：15:55 观察到的临时预览测试（写 .shots/*.png、_ = enqMu 拷贝 Mutex 导致 vet 失败）在 15:58 已被 worker 删除并替换为正式 page_test.go；后续复测 vet/测试通过，属瞬时开发残留。
- 测试期间构建瞬时失败：15:57:45 单次 go build ./... 在 worker 写文件窗口返回非0且未捕获到错误文本；15:58:06 立即复跑 go build ./... 与 go vet ./... 均 EXIT 0，判定为并行编辑瞬时失败，不列为代码缺陷。
- 15:51 前已有的 gifconv 无测试文件现已新增并通过；sniffpage/zz_probe_test.go 重定义、gifpage/page_test.go 未用导入、settingspage 编译未完成均仅存在于 15:45–15:50 的并行编辑窗口。

## 六、未能验证/限制事项

- **未实际执行 go tool mygo build 生成发布目录**：会写入 build/.mygo 等超出“仅可写 audit-report.md”的审计约束；H-2 由 MyGo 工具源码和资源缺失静态证实，建议负责发布者在资源补齐后实际执行并检查 dist/ 不含 e2e、日志、.tmp、测试截图。
- **未在所有页面刚完成的最终时刻逐行重读**：页面文件仍由 workers 在 15:43–15:58 修改；对 monitorpage 只做了 worker 摘要、StopAll/ctx 关键路径阅读及 15:58 正式测试复测，未逐个断言 helpers.go 所有边界；replace.go、部分 monitorpage/helpers.go 未完整逐行审计。建议最终合并后再跑一次全量 go test -race ./internal/...（race 需要 cgo/race runtime，当前审计未运行）。
- **未运行真实 GUI/系统会话/浏览器扩展端到端验证**：H-1 死锁由 MyGo 的 onMain 源码与 Sookit 的 connWg.Wait 调用图静态证实，未在桌面实测复现；Windows-only API（注册表/任务栏/系统关机）仅在当前 Windows 环境通过单元测试/编译，未验证真实 HKCU/HKLM 注册表写入、UAC 提权、NSIS 安装、开机自启、托盘关闭、系统会话结束和真实 ffmpeg/yt-dlp 下载取消。
- **未核验所有第三方依赖许可证全文**：只核对了 MyGo 的 MIT LICENSE、项目自身 GPLv3 与旧仓同哈希、扩展/图标来源；未逐包盘点 go.sum 所有传递依赖的许可证文本（M-12 要求补 NOTICE/生成清单）。未验证网络更新源（GitHub latest、X/YouTube 页面）真实响应/无认证情况下的表现。
- **未重测真实外部工具**：go test ./... 使用的 fake/stub 进程测试通过，但真实 yt-dlp/deno/ffmpeg/aria2c 路径下的挂起、取消、编码与下载行为未在本次审计中实测。