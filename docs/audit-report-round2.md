# Sookit MyGo 重构第二轮只读复核报告（Round 2）

- 审计对象：D:/project/sookit-mygo（只读复核；未改业务代码、未 commit/push、未启动可见 GUI）
- 快照时间：2026-12-20 16:24 +08:00（复核期间 Lead/worker 仍在并行编辑与跑打包：desktop.go 于 16:19:58 更新 openURL，queue/proc/queuepage 的审计回归测试于 16:22–16:23 落盘，docs/audit-fixes.md 于 16:24 落盘）
- 结论：**未发现仍可在正常使用路径稳定复现的高危**；**中危残余 2 项**（H-1 启动首帧前内联投递的窄死锁窗口；M-5 退出路径仍在主线程同步 CancelAll/Close）；其余 Round 1 项已修复或降为可接受低风险。新发现均为低危/测试覆盖/发布文档卫生项。

## 一、门禁与验证结果

| 项目 | 结果 |
|---|---|
| CGO_ENABLED=0 go build ./... | 通过（首次 16:20 测试窗口命中 desktop.go 正在保存的中间状态：url.Parse undefined / net/url unused；16:20:18 该文件修正为 neturl.Parse，随后 build、vet、test 均通过；判为并行编辑瞬时失败） |
| CGO_ENABLED=0 go vet ./... | 通过（16:21、16:24 复跑 EXIT 0） |
| CGO_ENABLED=0 go test -count=1 ./... | 通过（16:21 全部包；16:24 对新增测试所在 config/queue/proc/queuepage/toolspages 及根包再次复测通过） |
| CGO_ENABLED=0 go tool mygo vet ./... | 通过（EXIT 0） |
| 禁用标记扫描（含测试，排除 automation_e2e.go/.tmp） | grep 无匹配：无 import "C"/#cgo/ui.WebView/plugins/(automation|inspector|updater) |
| 发布产物静态核对 | build/windows-amd64 与 dist/ 已生成；Sookit.exe go version -m 的 dep 仅 purego/mygo/go-text typesetting/x-net/x-sys/x-text；-tags=mygo_nodownload,mygo_noinspector，CGO_ENABLED=0；zip 28 个文件排除 e2e、日志、.tmp、临时测试截图；zip 打包时不含 com.sookit.browser.json（当前 dist 便携目录也无清单残留）；LICENSE/README/THIRD_PARTY_NOTICES 均在 zip 内 |
| 未重跑 | 未重新执行 go tool mygo build 或 scripts/build-release.ps1（会改写 build/dist，超出本轮只读范围）；H-2 通过源码资源存在、现有构建产物、zip 内容与 Lead 记录交叉确认 |

## 二、Round 1 逐项状态

### 高危
| ID | 状态 | 证据与说明 |
|---|---|---|
| H-1 | **基本修复，残余中危 R2-1** | desktop.go:156-172 showMain 经 host.Post → shell.go:227-232 → dispatch（:172-186）→ ui.Context.Post 异步；desktop_browser.go:141-180 download_cover 立即返回并在 goroutine 下载；closeBrowserBridge(:27-35) 取消 bgCtx 后同步 browser.Close（仍等 connWg，但 handler 不再等 UI）。正常挂载后不再死锁。残余：View 首次 mount 前 uiGID==0，dispatch:176 直接内联执行，启动窗内 activate 仍可把 showMainOnUI 跑在 handler goroutine 上。 |
| H-2 | **已修复** | mygo.json:9-13 resources 仅保留 browser-extension、packaging/sookit-native-host.exe；两项均存在；Lead 实测 mygo build 成功；build/windows-amd64/Sookit.exe、NSIS 安装器、dist 与 zip 均存在。运行时 ensurePackagedBrowserManifest（desktop_browser.go:238-258）在首启生成便携清单，MANUAL_FOLLOWUPS 已说明只读目录处理。 |

### 中危
| ID | 状态 | 证据与说明 |
|---|---|---|
| M-1 配置锁外读 map | **已修复** | config.go LoadDownloadConfig 全程持 s.mu（defer unlock）后读字段，返回按值；audit_test.go TestLoadDownloadConfigConcurrentWithSave 8 写/8 读并发通过。 |
| M-2 JSON 尾随内容 | **已修复** | config.go 首次 Decode 后第二次 Decode 必须 io.EOF，否则置 corrupt/loadErr；audit_test.go TestRejectsTrailingJSONContent 覆盖尾随字符串、第二对象、尾随数字；fail-closed 测试通过。 |
| M-3 封面目录不一致 | **已修复** | app.go:54 App.CoverDir=paths.CoverDir()；queuepage/page.go:629-645 优先 p.a.CoverDir 再回退旧布局；新增 queuepage/coverdir_audit_test.go TestCoverPathUsesAppCoverDir 以不同 roaming/local-covers 断言并复测通过。 |
| M-4 download_cover 阻塞 Close | **已修复** | 同步 handler 只做校验/拼 URL 并在 desktop_browser.go:178 启动 goroutine 后立即返回 {ok:true,message:"封面下载已开始"}（符合旧协议与扩展 content.js 预期）；后台 job 在 :185-232，取消/完成通过通知回报。残余低：DownloadBrowserCover 不接收 ctx，后台已开始的缩略图网络仍可能在退出时在独立 goroutine 中跑完，但不阻塞退出。 |
| M-5 UI 线程取消/清理 | **部分修复，残余中危 R2-2** | queuepage/page.go:706-711 cancelTaskAsync 以 goroutine 调 Queue.Cancel，不触碰 Page UI 字段；队列锁/事件/持久化由 Manager 统一串行，事件异步回写安全，测试通过。残留：desktop.go:243-265 quitApp、OnBeforeQuit(:72-78) 仍在主线程同步 closeBrowserBridge+browser.Close（等 connWg）和 Queue.CancelAll(true)（逐任务 KillTree/RemoveAll），App.Close（app.go:80-90）在 OnQuit 主线程关闭队列；退出仍可能卡 UI。 |
| M-6 设置探测无超时 | **已修复（残余低）** | settingspage/deps.go:163 probeTimeout=20s；:180/:202/:227/:247 全改 proc.CaptureBytesTimeout；refreshToolsWorker(:269) 用 waited+select（:373 probeTimeout+5s）超时复位。残余低：CaptureBytesTimeout 超时杀进程后仍无二次上限，底层 goroutine 在极端杀不掉时可能泄漏；外层 25s 已保证页面不永久卡住。 |
| M-7 FetchYouTubeMetadata 无视 ctx/无限制 | **已修复** | sniff/info.go:514-531 CheckLiveStatus 传 ctx；:660-707 FetchYouTubeMetadataContext 使用 WithTimeout(ctx,15s)+NewRequestWithContext、检查非 2xx、LimitReader(4MiB+1) 并超限报错、读后检查 ctx.Err；旧 FetchYouTubeMetadata 仅包装 Background 兼容。 |
| M-8 GIF 分析帧不可取消 | **已修复** | proc/runner.go:271-352 CaptureBytesContext 在 ctx.Done 或 timeout 时 killTree+Process.Kill 并最多等 5 秒；gifconv/process.go:267-284 包装取消语义，readFrames（frames.go:24-33）走该路径；新增 proc/capture_context_windows_test.go 取消 cmd/ping 约秒级返回，gifconv 全 25 测试通过。 |
| M-9 自动退出定时器不可取消 | **已修复（测试缺口见 R2-6）** | desktop.go:48-50,383-416,434-462 增加 autoMu/autoGen/autoTimer；EventTaskStarted(:344-348) 取消；activeCount>0 与非动作 1 取消；2s 回调复检 action==1 且 Queue.Active 为空；quitApp 取消定时器。动作 2 的确认后缺少复检（低危 R2-3）。 |
| M-10 路径信任边界 | **基本修复，残余低** | workspace.go:64-85 要求绝对路径+完整 26 位 Crockford ULID（与旧仓 task_queue.py:22/325 ULID 命名兼容）；persist.go:91 与 :161-163 读入/写封面均经 safeTaskID（字母数字_- ≤64 单段且 Base 一致），读封面路径在 id 校验之后；audit_path_test.go 覆盖路径穿越/非 ULID/有效旧记录保留。残余低：清理仍只按 basename 结构接受任意绝对父目录（需本地篡改 active_workspaces.json 且目标目录恰好符合 ULID 命名才能触发），严格旧契约下可接受，后续可按 Sookit 已知输出/临时根白名单收紧。 |
| M-11 发布脚本/CI/文档 | **已补齐** | 16:21–16:24 已落地 README.md、docs/DELIVERY.md、docs/MANUAL_FOLLOWUPS.md、docs/audit-fixes.md、scripts/build-release.ps1、.github/workflows/ci.yml、THIRD_PARTY_NOTICES/、dist/与 zip、build-info.txt。CI 必需文件检查所列 LICENSE/README/THIRD_PARTY_NOTICES/{README.md,github.com-egoist-mygo/LICENSE}/DELIVERY/MANUAL 均已存在；本地等价命令通过；未在 GitHub runner 实际执行，且见 R2-5/R2-7 文档小问题。 |
| M-12 第三方许可声明 | **已修复** | THIRD_PARTY_NOTICES 含 MyGo MIT、purego、go-text/typesetting、x/net、x/sys、x/text、Go 标准库原文与索引；与 go version -m 实际嵌入模块一一对应；dist 便携目录与 zip 均携带 LICENSE/README/THIRD_PARTY_NOTICES；未捆绑 FFmpeg/aria2/yt-dlp/Deno 的说明已写入索引与 MANUAL。 |

### 低危
| ID | 状态 | 说明 |
|---|---|---|
| L-1 applog Close | **已修复** | applog.go closed 字段 + Close 清空 subs；closed 后 log 仅保留 recent 内存，不再打开文件/派发订阅 goroutine。无专门回归测试（测试缺口）。 |
| L-2 proc 细节 | **部分修复** | proc_windows.go:30-42 taskkill 改 SystemRoot/System32 绝对路径（SystemRoot 为空仍回退 PATH）；CaptureBytesContext 新增 5 秒上限。仍保留 Wait 不显式 join readLoop 与 pause 仅主 PID 的已知限制，已记入 DELIVERY/audit-fixes，可接受。 |
| L-3 sniffpage 生命周期 | **接受并记录** | 未改：actions.go:81/848 等仍 Background，WriteFile 非原子；DELIVERY 已知限制记录；页面常驻、退出进程回收，非阻断。 |
| L-4 更新器降级 | **接受并记录** | 自动安装未接入 UI；MANUAL_FOLLOWUPS 明确未来接入前需内置 SHA/签名、名称清洗；工具包固定源与 zip-slip 防护保留。 |
| L-5 关闭确认仅 Running | **已修复（新低危 R2-2）** | desktop.go:234-240 hasRunningTasks 改为 len(Queue.Active())>0，确认文案 :218-221 覆盖运行/等待。副作用：Active 含 FAILED，见 R2-2。 |
| L-6 preflight 同输入路径 | **已修复** | toolspages/common.go:114-153 新增绝对路径大小写不敏感比较与 os.SameFile（覆盖硬链接/重解析点），同输入直接报错；新分支本身无单测（测试缺口）。 |
| L-7 颜色/URL 校验 | **已修复** | config.go:387-398 SaveThemeColor 严格校验 7 字符 # + 6 位 hex；desktop.go:292-310 neturl.Parse 校验 http/https（EqualFold）+非空 Host，rundll32 用 SystemRoot/System32；新分支无专门测试。 |
| L-8 goroutineID/版本差异 | **接受并记录** | shell.go:354-364 runtime.Stack 解析仍在；版本差异写入 DELIVERY/MANUAL。 |

## 三、仍未解决的中危与新增发现

### R2-1【中，H-1 残余】View 首次 mount 前 Host.Post 仍内联执行，启动瞬间可重演退出死锁
- **位置**：internal/ui/shell/shell.go:165-186（bind 才设 uiGID/ctx；dispatch:176 对 gid==0 直接 fn()）、:224-232 Host.Post；desktop.go:93-148（setup 中 d.startBrowserBridge() 在 NewWindow 之后、setup 返回之前）、:156-162 showMain；desktop.go:72-78 OnBeforeQuit、desktop.go:27-35 closeBrowserBridge；desktop_browser.go:43-60 handleBrowserRequest activate；参考 D:/project/_ref/mygo/ui/window.go:171-180 AttachContent 末尾 conn.Post(h.mount)，h.view 只在之后的主循环回调执行。
- **证据链**：setup 在主线程调用 NewWindow → MyGo AttachContent 仅把 mount 投递到主循环（NewWindow 返回时 View 尚未运行，h.uiGID==0）→ setup 继续 startBrowserBridge，监听已启动 → 若此刻（首个 mount 运行前）浏览器 connection 到达 activate 并进入 handleBrowserRequest，d.showMain() 发现 host 非 nil 调 host.Post(d.showMainOnUI)，dispatch 读到 gid==0，**在当前 handler goroutine 直接执行** showMainOnUI（违反其“marshal 到 UI 线程”的假设）→ win.Show() 命中 onMain，handler 等主线程。若主线程此时因系统会话结束等进入 OnBeforeQuit→closeBrowserBridge→Server.Close→connWg.Wait，则主线程等 handler、handler 等主线程，仍构成 H-1 同型死锁。正常使用下用户点击/tray 在 mount 之后，因此是窄启动时序窗口，不是常规退出路径。
- **影响**：低概率但真实的应用启动期/系统关机期挂死；也说明 Host.Post 的“UI goroutine”约定在未挂载状态不成立。
- **小修建议**：让 Host.Post 在 gid==0 时绝不内联，把 fn 排入待主线程队列（dispatch 可保留 Go 的 UI 直调）；或在 Host 绑定/首帧 mounted 回调前不启动浏览器桥；showMain 改用不依赖 uiGID 的明确主线程队列。补一条“未 mount 的 Host 从其他 goroutine 调 Post 不在调用者执行、不阻塞”的测试。

### R2-2【中，M-5 残余】退出路径仍在 UI 主线程同步取消全部任务并轮询 join 连接
- **位置**：desktop.go:72-78（OnBeforeQuit）、:243-265（quitApp：closeBrowserBridge→Queue.CancelAll(true)→App.Quit）、:27-35 closeBrowserBridge；internal/queue/manager.go:563-565 CancelAll、cancelTask 内 KillTree/RemoveAll；internal/app/app.go:80-90 Close/Queue.Close 于 OnQuit。
- **证据**：queuepage 的取消按钮已异步（cancelTaskAsync），但 quitApp/OnBeforeQuit 仍直接同步调用 Queue.CancelAll(true)（Manager 对每个任务 taskkill 进程树 + os.RemoveAll workspace）和 browser.Close（connWg.Wait）；这两条都运行在 UI 线程。OnBeforeQuit 直接系统退出路径与托盘退出同。
- **影响**：有多个活跃任务/大工作区或安全软件拖慢 taskkill/删除时，退出时窗口无响应数秒至更久；虽不再因 handler 等 UI 死锁，但界面冻结风险仍在。
- **小修建议**：退出由后台 goroutine 执行 CancelAll/清理，UI 线程只置状态并异步等待完成后再 App.Quit；或至少在 OnBeforeQuit 不阻塞 UI 的 CancelAll 同步等待全部清理；补退出耗时/不卡 UI 的测试。

### R2-3【低】动作 2 关机确认返回后未复检任务/设置
- **位置**：desktop.go:405-426（case 2 启动 goroutine 弹 Dialog.Message；:416 res.Button==0 后 :420 直接 proc.Run shutdown.exe /s /t 20）。
- **证据**：与动作 1 回调（:394-403 复检 action==1 且 Active 空）不同，动作 2 在等待用户点击期间若有新任务开始（或设置为非 2），用户之后在过期对话框点“确定关机”，仍会执行系统关机，终止新任务/无关工作。旧行为也弹确认框，但定时器修复只覆盖了动作 1；建议 Dialog 返回后同样复检 LoadTaskCompleteAction()==2 且 Queue.Active() 为空，否则记录取消。另外进程以 PATH 中的 shutdown.exe 调用，建议 SystemRoot/System32 绝对路径（低）。

### R2-4【低】hasRunningTasks=len(Active()) 将 FAILED 也视为需确认的“进行中”
- **位置**：desktop.go:234-240；internal/queue/manager.go:192-196、:449-451（失败任务刻意保留在 Active 等手动移除）、:431-452 finishTask 失败分支。
- **证据/影响**：用户删除所有运行/等待任务但留下 1 张失败卡时点击关闭，仍弹出“会取消所有进行中或等待中的任务”确认；实际没有可取消任务，属于文案/交互误导。建议按 Status Running/Waiting 过滤（或其他需要取消的状态），失败卡不触发。

### R2-5【低】发布文档与脚本细项
- **位置**：docs/DELIVERY.md:54 称“关闭浏览器桥（不等待慢 handler）”，但 desktop_browser.go:27-35 仍同步 d.browser.Close()（internal/browser/ipc.go Close 等待 connWg.Wait）；只是 handler 现均短小/异步。docs/DELIVERY.md:62 仍写“CGO_ENABLED=0 go test ./... 待最终复跑”，而 16:21/16:24 已通过；建议改为实测结果。
- **位置/证据**：dist/Sookit-0.1.0-windows-amd64/Sookit.exe go version -m 显示 mod sookit v0.0.0-...+dirty、build vcs.modified=true；当前公产物构建自未提交/脏工作树。发行说明宣称“最终”前建议从干净 commit（或至少记录源树状态）重构建并刷新 build-info SHA-256，避免交付物不可追溯。另 build-release.ps1 的 mygo build 输出/zip 本身未包含测试截图或 .tmp（zip 已核对），此项通过。

### R2-6【低】新修复的测试覆盖缺口（非功能缺陷，但回归风险）
- desktop.go 的 showMain/Host.Post 异步路径、bgCtx 取消后台封面、autoQuit 定时器 2s/取消、动作 2 复检、hasRunningTasks 均无自动化测试（根 main_test.go 仍仅 CoverFilenameBase/NextAvailablePath/BrowserTitle/BuildPagesWiring；docs/audit-fixes.md:25 自述 M-9 未自动化）；新标题栏/ThemeSource hook/标题栏拖动与 Padding 也无测试（仅手动截图；设置页测试因无 hook 跳过真实 mygo.Theme.SetSource 路径）。
- SaveThemeColor 非法 hex、openURL 校验、toolspages.preflightOutput 新同路径/硬链接分支、applog Close 后仅内存行为、sniff FetchYouTubeMetadataContext 大小上限/取消均无专门断言；新增 queue coverdir、queue audit_path、proc CaptureBytesContext 测试已存在并通过。

### R2-7【低/跨平台】自绘标题栏左侧未使用 c.TitleBar().Left
- **位置**：internal/ui/shell/shell.go:193-221，Padding 固定左 14、仅右侧动态 b.Right；MyGo ui/titlebar.go:19-34 说明 macOS 左侧交通灯占 Left 区间、示例为 Padding(0, b.Right, 0, b.Left)。目标平台 Windows 10/11 左侧无系统按钮，当前不触发；若未来支持 macOS，自绘 logo/标题会与关闭/最小化交通灯重叠。建议左侧用 b.Left（Windows 上为 0）或在文档明确仅 Windows。

## 四、额外改动 A/B/C 审查结论

- **A 标题栏/主题**：WindowOptions TitleBarHidden+TitleBarHeight 44 与 MyGo 文档一致（window.go:32-37、:138-144；Windows 按钮由系统覆盖在内容上并保留）；BackgroundColor light-dark(#F1F5F4,#0F1315) 与 kit.Theme 默认 Palette.Background（theme.go:65/75）一致；DragWindow 符合 ui/titlebar.go:88-105 用法；titleBar 通过 c.TitleBar() 的 Dynamic 读取 b.Right 并在 Row 右侧留白（Windows 按钮占右，正确）。savedThemeSource 映射 light/dark/system 与 MyGo 常量一致；settingspage/page.go:408-432 在 applyThemeMode 中经 app.Hooks.SetThemeSource 调 mygo.Theme.SetSource，desktop.go:65-67 接线在主线程（UI Effect/Watcher）执行；无 headless hook 时跳过。**未在真实桌面验证**视觉/原生按钮/调色切换；发现 R2-7 跨平台左侧 padding 小问题。
- **B 关闭确认**：hasRunningTasks 覆盖 Waiting 修复了 L-5，但见 R2-4 FAILED 副作用。
- **C applog**：closed bool 与 Close 清空 subs 正确，log() 在 closed 时仅 append recent 不打开文件/不启动 goroutine，修复 L-1；Close 后 Subscribe 仍可添加但不会再收到旧日志，影响低；无回归测试。

## 五、交付物核对（16:24 快照）

- 已落地：README.md、docs/DELIVERY.md、docs/MANUAL_FOLLOWUPS.md、docs/audit-fixes.md、scripts/build-release.ps1、.github/workflows/ci.yml、THIRD_PARTY_NOTICES/（README + 7 个许可原文目录）、dist/build-info.txt、dist/Sookit-0.1.0-windows-amd64/、dist/Sookit-0.1.0-windows-amd64.zip、dist/sookit-setup-0.1.0-amd64.exe。
- zip 核对：28 个条目，全部位于 Sookit-0.1.0-windows-amd64/ 下；包含 LICENSE、README、THIRD_PARTY_NOTICES、docs/{DELIVERY,MANUAL_FOLLOWUPS,decisions}、browser-extension、Sookit.exe、host、图标、build-info；不含 .tmp、日志、e2e、测试截图、com.sookit.browser.json（清单由首启生成；便携目录当前也无残留）。build/windows-amd64 无清单，符合构建脚本清理/复制设计。
- THIRD_PARTY_NOTICES 与 go version -m 实际嵌入模块核对一致（Sookit.exe：purego v0.11.1、mygo v1.0.0-beta.14、go-text/typesetting v0.3.5、x/net v0.59.0、x/sys v0.50.0、x/text v0.43.0 + Go std；host 仅 x/sys）。M-12 通过。
- docs/DELIVERY.md 中 QA/E2E 数字、真实 yt-dlp/ffmpeg 编码实验、逐页截图自检等属于 Lead/QA 的运行记录，本轮只读静态审计未独立复现；未验证 GitHub Actions 实际运行；未实际测试 NSIS 安装/卸载、真实系统关机、UAC 提权或托盘/通知真实交互。

## 六、未能验证/限制

- 未启动可见 GUI、未真实触发 WM_ENDSESSION/托盘退出/封面下载/主题切换；R2-1 是由 MyGo attachContent 与 Host.dispatch 代码路径静态推断的启动窗口死锁，未在实机时序复现。
- 未运行 -race（环境无可用 cgo/gcc，且任务要求 CGO_ENABLED=0）；并发安全结论来自锁语义审查与并发单测。
- 复核期间文件持续被并行编辑：16:20 的 desktop.go 瞬时编译错误已修复；新增测试 16:22–16:23 已复测；本报告结论针对 16:24 快照，之后若有改动需再核对。
