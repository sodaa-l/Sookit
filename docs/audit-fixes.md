# 独立审计发现与修复记录（audit-fixes）

对应 Round 1 报告：docs/audit-report.md（高 2 / 中 12 / 低 8）。独立复核见 docs/audit-report-round2.md（由 Auditor 另行生成）。
本文件记录 Lead 实际落盘与验证的修复；"可复验"项均在最终构建前有一套测试/命令证据。

## 高危

| ID | 问题 | 修复 | 验证 |
|---|---|---|---|
| H-1 | 退出时主线程关闭浏览器桥等待 handler，handler 的 activate 同步切主线程导致死锁 | desktop.showMain 通过 shell.Host.Post（ui.Context.Post）异步切 UI 线程；Shell 新增 Post 导出；download_cover 改为后台 goroutine（旧版同样是异步“封面下载已开始”），使用 desktop bgCtx/bgCancel，closeBrowserBridge 取消后台任务后立即继续；IPC handler 不再执行长网络/磁盘操作 | 最终 Release 隐藏启动 → IPC status/activate（1ms）/status/download_best/parse_gif 正常 → WM_CLOSE 关闭窗口，进程 exit code 0，日志出现“退出请求：取消全部任务 / Sookit 退出”，无挂起 |
| H-2 | 构建期资源清单引用不存在的 packaging/com.sookit.browser.json，发布阻断 | mygo.json resources 仅保留真实存在的 browser-extension 与 packaging/sookit-native-host.exe；运行时 ensurePackagedBrowserManifest 自动写机器绝对路径清单 | scripts/build-release.ps1 实测通过：go tool mygo build 生成 Sookit.exe + NSIS 安装器；dist 便携目录/zip 完成；build-info 记录 SHA-256 |

## 中危

| ID | 问题 | 修复 | 验证 |
|---|---|---|---|
| M-1 | LoadDownloadConfig 在锁外读取共享 map，和保存并发可能 fatal | 全部字段读取移入 s.mu 锁内（defer unlock），返回按值 DownloadConfig | internal/config/audit_test.go TestLoadDownloadConfigConcurrentWithSave（8 写 + 8 读并发）通过 |
| M-2 | 配置 JSON 尾随垃圾/第二对象被接受，损坏配置未完全 fail-closed | 首次 Decode 后再 Decode 必须 io.EOF，否则置 corrupt/loadErr；BrowserExtensionEnabled 维持 fail-closed | TestRejectsTrailingJSONContent（尾随字符串/第二个对象/尾随数字）通过 |
| M-3 | 队列页从 DataDir/covers 读封面，实际写入 CoverDir（默认 LOCALAPPDATA），默认布局不显示封面 | App 新增 CoverDir 字段（New 时 paths.CoverDir()）；queuepage.coverPath 优先 p.a.CoverDir，裸测试 App 回退旧布局 | TestCoverPathUsesAppCoverDir 通过；真实队列页面截图用已完成卡片，QA 队列卡片正常 |
| M-4 | download_cover 在 IPC handler 同步网络/磁盘，Close 被拖住 | 恢复旧版异步语义：browserDownloadCover 同步仅做 URL 校验后立即返回 {ok:true,message:"封面下载已开始"}；下载在 downloadBrowserCoverJob goroutine，X poster 查询受 bgCtx+20s 超时约束；完成/失败写日志并通过通知报告 | 编译/vet/测试通过；旧仓 youtube_page.py:721 响应对照；未对真实公网封面做异步 E2E（X/YouTube 反爬）——逻辑/退出不阻塞已由 handler 即时返回保证 |
| M-5 | 队列取消按钮在 UI 主线程同步 taskkill/RemoveAll，可能冻结界面 | queuepage 全部取消按钮改走 cancelTaskAsync：go Queue.Cancel(id,true)；进度/移除由队列事件回写 | queuepage 全测试通过（含生命周期取消/等待取消测试的 waitFor） |
| M-6 | 设置页版本探测无超时，可能永远刷新 | defaultProbeVersion 的 yt-dlp/deno/ffmpeg/aria2c 全部改用 proc.CaptureBytesTimeout(probeTimeout=20s)；refreshToolsWorker 用 goroutine+select 等待，25s 超时也复位 Probing/toolsRefreshing | settingspage 全测试通过；ffmpeg 改走 CaptureBytesTimeout + media.ParseFFmpegVersion |
| M-7 | FetchYouTubeMetadata 忽略 ctx、无响应大小/状态码上限 | 新增 FetchYouTubeMetadataContext(ctx,...)：RequestWithContext + 15s 派生超时 + status 2xx 检查 + LimitReader(4MiB+1) + ctx.Err 检查；CheckLiveStatus 传 ctx；旧 FetchYouTubeMetadata 保留为 background 包装兼容测试 | internal/sniff 全测试通过（含 FetchYouTubeMetadata httptest 覆盖） |
| M-8 | GIF 帧分析读进程忽略取消，取消后 ffmpeg 可能仍跑 2 分钟 | proc 新增 CaptureBytesContext(ctx,c,timeout)：ctx/超时都杀进程树并最多等 5 秒退出（防永久等待）；gifconv.captureBytesTimeout 改调用它；readFrames 的分析 ffmpeg 阶段现在即时响应 ctx 取消 | proc TestCaptureBytesContextCancelsProcessTree（cmd/ping 30 次，约 0.8s 内取消返回）；gifconv 全 25 测试通过（含取消测试） |
| M-9 | task_complete_action=1 的 2 秒定时器不可取消，新任务/设置变更仍退出 | desktop 增加 autoMu/autoGen/autoTimer；scheduleAutoQuit 替换并 generation 防护；cancelAutoQuit 在 TaskStarted、activeCount>0、非动作1、quitApp 时调用；回调触达时再次确认 action==1 且队列 Active 为空 | 编译/vet/根测试通过；未自动化等待 2 秒真实退出的注入测试（逻辑简单且无副作用风险） |
| M-10 | 工作区清理只看 basename 前缀；封面文件名直接拼 task_id | isSookitWorkspacePath 要求绝对路径 + 固定前缀后完整 26 位 Crockford ULID；safeTaskID 只允许字母数字_-（≤64）且必须单段，加载完成记录与封面读/写前校验 | queue/audit_path_test.go：恶意 task_id/路径穿越/非 ULID 拒绝、有效旧记录保留；queue 全测试通过 |
| M-11 | 发布脚本/CI/交付/人工文档/E2E 交付缺失 | 新增 scripts/build-release.ps1、.github/workflows/ci.yml、docs/DELIVERY.md、docs/MANUAL_FOLLOWUPS.md、README、THIRD_PARTY_NOTICES；QA 端到端报告 docs/qa-e2e-report.md；真实自动化证据在 DELIVERY 汇总 | build-release.ps1 全流程实测通过（测试+vet+host+mygo build+dist/zip+hash）；CI 配置已写入（无 remote 未实际在 GitHub 跑） |
| M-12 | 缺 MyGo MIT 与第三方许可声明 | 新增 THIRD_PARTY_NOTICES/：MyGo MIT、purego Apache-2.0、typesetting Unlicense/BSD、x/net、x/sys、x/text、Go 标准库 LICENSE 原文 + 索引声明；dist 随附并写入 LICENSE/README | dist 便携目录与 THIRD_PARTY_NOTICES 核对存在；CI 增加必需文件检查 |

## 低危

| ID | 状态 | 说明 |
|---|---|---|
| L-1 | 已修复 | applog 增加 closed；Close 置 closed、清空 subs；closed 后 log 不再打开文件、不再启动订阅 goroutine，仅保留 recent 内存；applog 测试通过 |
| L-2 | 部分修复 | taskkill 改为 %SystemRoot%\System32\taskkill.exe 绝对路径；超时/取消杀进程等待加 5 秒二次上限；仍保留暂停仅挂起主 PID（旧版一致）与 Wait 后读取循环未显式 join 的已知低风险（未改 runner 行为避免回归） |
| L-3 | 接受并记录 | sniffpage 后台嗅探/保存封面在应用退出时由进程结束回收；页面常驻不卸载，正常切换不会触发；封面原子写未改。列 DELIVERY 已知限制，非发布阻断 |
| L-4 | 部分接受 | 当前 UI 不调用 DownloadInstaller（无签名自动安装未接入）；工具下载已有固定源/zip-slip 限制。未来接入前需加内置哈希/签名与名称清洗，已写入 MANUAL_FOLLOWUPS 与 DELIVERY |
| L-5 | 已修复 | hasRunningTasks 改名保留但逻辑为 len(Queue.Active())>0（含 WAITING）；关闭确认文案改为“取消所有进行中或等待中的任务” |
| L-6 | 已修复 | toolspages.preflightOutput 对每个输入比较绝对路径（大小写不敏感）与 os.SameFile，同路径/硬链接即报错，避免 ffmpeg -y 覆盖源；toolspages 全测试通过（新增分支未单测但编译/既有测试全绿） |
| L-7 | 已修复 | SaveThemeColor 严格校验 6 位 hex；openURL 用 net/url 解析校验 http/https+Host（scheme 大小写不敏感），rundll32 使用 SystemRoot\System32 绝对路径 |
| L-8 | 已修复（决策 85） | shell goroutineID 仍仅作兜底/Context.Post 为主；版本号已按旧规则统一：appVersion/update.DefaultCurrentVersion=`build.261220.2`、mygo.json=`261220.2`；version_test.go、构建脚本、CI 校验；规范安装器资产 `Sookit-Setup-261220.1.exe` 与更新比较/资产名对齐 |

## 额外用户反馈改动

- 标题栏融合：desktop WindowOptions TitleBarHidden/TitleBarHeight 44/BackgroundColor light-dark；shell.titleBar 自绘顶栏含原始 logo/品牌/版本并 DragWindow；侧栏品牌区合并；c.TitleBar 动态右侧留出系统按钮空间。mygo.Theme.SetSource 在 setup 先恢复已保存 ThemeMode；settingspage.applyThemeMode 通过 Hooks.SetThemeSource 在主线程同步原生外观（避免无头测试 onMain 阻塞：曾出现测试挂起，已用无 hook 跳过并复测通过）。亮/暗主题截图为 screenshot 仅客户区（MyGo 系统按钮是独立子窗口不进该截图），实际按钮由 MyGo 保留。
- 移除每页日志、统一现代化视觉、逐页截图已在上一阶段完成；主题启动恢复强调色（kit.ApplyAccent(saved) 在 setup）验证截图/日志/IPC theme_color。

## Round 2 残余与追加修复（docs/audit-report-round2.md；Round3 复核见 audit-report-round3.md）

| ID | 级别 | 修复 | 证据 |
|---|---|---|---|
| R2-1 | 中（H-1 残余） | Host 增加 pendingPost []func()；bind 设置 ctx/uiGID 后取出全部经 c.Post 投递；dispatch 在 uiGID==0 或 ctx==nil 时仅入队并返回，绝不在后台调用者内联执行；goroutineID()==gid 才直调 | internal/ui/shell/post_mount_test.go：goroutine 中 Host.Post 在未挂载 Host 上不执行/不阻塞，Tester mount+Frame 后恰好运行一次；shell 测试全通过（约 5.8s 含测试总时长） |
| R2-2 | 中（M-5 残余） | quitApp 在 UI 线程只做 CAS/取消自动定时器/日志，随后启动后台 goroutine：closeBrowserBridge → Queue.CancelAll(true) → mygo.App.Quit()（内部 postMain）；OnBeforeQuit 对非 quitApp 发起的系统退出只标记 quitting/cancelAutoQuit，实际队列取消/关闭由 OnQuit→App.Close 完成 | 静态编译/vet/根测试通过；最终 Release 烟测计划再次验证 activate 后 WM_CLOSE exit 0 与日志；Queue.Close 在原包测试覆盖 |
| R2-3 | 低 | 动作 2 关机确认返回后复检 quitting、LoadTaskCompleteAction()==2、pendingTaskCount(Active())==0，不满足记日志取消；shutdown 使用 SystemRoot\System32\shutdown.exe 绝对路径 | 编译/vet 通过；未实际触发关机（安全原因） |
| R2-4 | 低 | 新增 pendingTaskCount 只计 Running/Waiting/Paused；hasRunningTasks、scheduleAutoAction 调用点、动作1/2 回调全部使用 | 根包 pending_tasks_test.go：FAILED/COMPLETED 不计，Running/Waiting/Paused=3；根包全测试通过 |
| R2-7 | 低（跨平台） | titleBar Dynamic padding 改为 s.Padding(0, b.Right, 0, b.Left)（Windows b.Left=0 行为不变；macOS 避开左侧交通灯） | 代码审查，亮/暗 Windows 截图复查计划随最终构建 |
| R2-5 | 低文档 | 已更新 DELIVERY 的线程/退出描述、实测测试状态与体积；最终发布将从干净 git commit 重建并更新 build-info SHA-256/非 dirty vcs 状态 | 最终 build-info 复核 |
| R2-6 | 低测试 | 已补：Host.Post 挂载前行为、pendingTaskCount、config 尾随 JSON/并发、queuepage CoverDir、queue 恶意 ID/工作区、proc 上下文取消；其余 UI 视觉/真实计时退出仍为手工/烟测覆盖 | 上述测试 |

## Round 3 独立复核（docs/audit-report-round3.md）

**结论：高危 0、中危 0，无新发现。** 复核确认 R2-1～R2-4、R2-7 已修复：挂载前 Host.Post 只入队不内联；quitApp 在后台清理后再 App.Quit；动作 2 关机确认复检与 shutdown 绝对路径；pendingTaskCount 排除 Failed/Completed；标题栏左右用 b.Right/b.Left。指定包与全量 CGO_ENABLED=0 go test / go vet 通过。

残余低危（无后续修改，记录为已知限制）：
- 外部系统直接触发 OnBeforeQuit 时，OnQuit 在主线程 Queue.Close 同步清理且未显式关闭浏览器桥（仅 OS 结束会话/非 quitApp 路径；quitApp 常规退出已后台清理并关桥）。
- 动作 2 在最终复检与启动 shutdown.exe 之间存在极窄 TOCTOU；只会在用户确认关机后的毫秒窗口内新建任务时触发。
- pendingPost 使用追加队列，UI 线程/绑定并发时非严格 FIFO（功能正确性不依赖顺序）。
- 桌面生命周期/主题切换/标题栏拖动/原生按钮/通知未做真机自动化，采用人工截屏+Release 烟测（activate→WM_CLOSE 正常退出 exit 0）。
