# Sookit（Go + MyGo）开发文档

> 面向开发者与 AI 编码助手的快速上手指南：架构、模块速查、编码约定、已知边界与**决策索引**。
> 本文由旧仓 PyQt6 `docs/DEVELOPMENT.md` 中仍适用的通用工程规则、行为契约、版本与发布规范迁移并适配到纯 Go + MyGo 实现（2026-12-20）；旧仓专属架构/流程不再照搬。

> 新旧仓功能差异与待办：[FEATURE_PARITY_CHECKLIST.md](FEATURE_PARITY_CHECKLIST.md)（D/B/E 编号、优先级、证据与验收标准）。

## 架构总览

```text
main.go                 入口：--silent、单实例锁、OnSecondInstance、app.New → newDesktop
desktop.go              窗口/托盘/通知/关闭确认/退出清理/自动退出与关机/主题钩子
desktop_browser.go      浏览器本机桥（status/activate/download_best/download_cover…）与宿主清单维护
pages.go                8 个页面注入 App 并装配到 shell（无占位页面）
automation_e2e.go       仅 //go:build e2e：导入 MyGo plugins/automation 供外部测试驱动
  │
  ├─ internal/app       容器：版本/路径/配置/日志/队列；任务入队、旧式封面下载、桌面 Hooks
  ├─ internal/ui        kit（主题/控件）· shell（一体化标题栏、侧栏、页面保活）· pages（8 个页面）
  ├─ 领域包            media / sniff / subtitle / gifconv / queue / browser / update / download
  ├─ 基础设施          paths / config / proc / autostart / applog
  └─ nativehost        独立 Chrome Native Messaging 宿主入口（打包为 sookit-native-host.exe）
```

依赖方向：`pages` → `app`/领域包；领域包不依赖 UI；`internal/proc` 统一管理外部进程；`internal/app` 负责把桌面回调注入页面（可注入测试函数）。旧仓 PyQt6/Fluent/QThread 模块映射：MainWindow → desktop.go + shell；PageBase/QThread Worker → 页面异步函数 + goroutine + Host.Post/ctx.Post；Functions/workers → internal 领域包；native_host.py → internal/browser/nativehost。

## 目录与模块速查

| 路径 | 职责 / 关键导出 |
|---|---|
| `main.go` / `desktop*.go` / `pages.go` | `appVersion = "build.YYMMDD.rev"`、单实例、托盘、通知、`task_complete_action`、浏览器 IPC、页面装配 |
| `internal/app` | `App{Version,Root,DataDir,CoverDir,Cfg,Log,Queue,SniffOpts,Hooks}`、`EnqueueYTDLP`、`DownloadBrowserCover`、`Close` |
| `internal/paths` | `DataDir/CoverDir/LogDir/ToolsDir/ConfigFile/CompletedTasksFile/ActiveWorkspacesFile/UpdatesDir`；`%APPDATA%/Sookit`、`%LOCALAPPDATA%/Sookit` 与 `VIDEOTOOLBOX_*` 覆盖 |
| `internal/config` | JSON 配置 `Store`：原子写、保留未知键、下载设置、关闭动作、主题/浏览器开关等；损坏配置 fail-closed 规则见决策 77 |
| `internal/proc` | `Command/Exit/Running`、`Start/Run/Capture/CaptureBytes/CaptureBytesContext`、`KillTreePID/PausePID/ResumePID`；默认隐藏窗口（`Command.ShowWindow` 供 Explorer 等 GUI 显式显示，决策 126）、合并输出、进程树 |
| `internal/applog` | 1MB×3 轮转日志 + stderr 控制台同步输出（同旧仓 StreamHandler，决策 139）；文件不可用时仅控制台；关闭后不再输出或重开文件；无订阅/内存缓存 |
| `internal/autostart` | HKCU Run 键 `Sookit` = `"<exe>" --silent` |
| `internal/media` | FFmpeg/FFprobe 探测、`BurnSubtitles`、`ReplaceAudio`、`ExtractAudio`、`ExtractFrame`、时长/大小格式化 |
| `internal/sniff` | yt-dlp 定位/参数、`Sniff`、平台元数据/频道/直播/GIF 列表、默认视图选项、格式分类、缩略图 |
| `internal/subtitle` | 轨道构建/筛选/分组、字幕与评论下载、严格清单、字幕/评论输出格式 |
| `internal/download` | `RunYTDLP`/`DownloadVideo/RunArgs`（宽容媒体验收、严格字幕清单、诊断回放）、aria2c、进度解析、缩略图下载 |
| `internal/gifconv` | 自动质量决策/自定义参数/宽度搜索/预算、`ConvertToGIF`、`FetchItems`、`DownloadAndConvert` |
| `internal/queue` | `Manager` 并发（默认3）、workspace/registry/completed 持久化、暂停/恢复/取消、进度解析、事件订阅、旧数据形状兼容 |
| `internal/browser` | 协议、URL 白名单、`Server/Client` 命名管道、Native Host、注册诊断/修复、源码态重建与桥接产物准备 |
| `internal/update` | `IsNewer/IsSemver/IsDateVersion/AssetVersion/SetupAssetName`、发布检查、安装器下载+SHA-256、yt-dlp/Deno 更新 |
| `internal/ui/kit` | 主题 token、原始图标、Card/Section/Alert/Field/Button 等 MyGo 原生控件封装 |
| `internal/ui/shell` | `Host`/`Page`、待挂载投递队列 `pendingPost`、自绘标题栏、侧栏、页面保活与 Badge |
| `internal/ui/pages/*` | `sniffpage`、`monitorpage`、`gifpage`、`toolspages`（burn/replace/extract）、`queuepage`、`settingspage`；稳定自动化 Key 与可注入依赖。gifpage 选择区为原仓平铺缩略图+右上角圆形勾；queuepage 进行中卡片为左侧信息+右侧最大 270×152、按图片比例收紧的无裁切圆角封面、无状态竖线，已完成页为原仓自适应缩略图网格+Popover 命令条，两列表共用缩略图来源链（决策 95/140/141）；嗅探页封面字节随下载任务写入 `metadata.cover_data` |
| `browser-extension/` | 旧版 Chrome MV3 扩展（原样复制，含 popup/background/native 通信） |
| `scripts/build-release.ps1` / `mygo.json` | 纯 Go 构建、MyGo NSIS、dist 便携目录/zip/安装器/哈希；见决策 82 |
| `docs/decisions/` | 每条决策一文件：01–73 迁移旧行为参考，74 起新仓决策；索引在本文末尾 |

## 硬性约束与环境

- **纯 Go、无 cgo**：全程 `CGO_ENABLED=0`；禁止 `import "C"`/`#cgo`；不引入依赖 CGO 的库（含 SQLite 驱动）；不依赖 Bun/Python 运行时。
- **无 WebView**：禁止 `ui.WebView` 与任何 WebView2 运行时依赖；UI 只用 MyGo 原生控件。
- **自动化隔离**：`plugins/automation` 仅允许出现在 `//go:build e2e` 的独立文件 `automation_e2e.go`；Release（无 e2e tag）不得链接 automation/inspector/updater/webview。禁止反射 `reflect.Type.Method`/`Value.Method`/`MethodByName` 出现在核心可达路径。
- **旧仓只读**：`D:/VideoToolBox` 仅作行为参考；禁止改旧仓或真实 `%APPDATA%/Sookit` 数据；测试/迁移/E2E 只用 `.tmp/` 隔离目录与克隆夹具。
- **远端与发布**：`origin` 为 `https://github.com/sodaa-l/Sookit.git`，功能分支已推送；仅在用户明确要求时 push。创建 GitHub Release/tag、签名上传、商店发布仍按 `docs/MANUAL_FOLLOWUPS.md` 由人工执行。
- 工具链：Go 1.27.5+；MyGo 由 `go.mod` 的 `tool` + `require` 锁定 v1.0.0-beta.14；API 以本地参考源码/`go tool mygo skills` 为准，不凭记忆编造。

```powershell
$env:CGO_ENABLED = "0"
go test ./...
go vet ./...
go tool mygo vet ./...
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/build-release.ps1   # 完整发布；-SkipTests 可跳过测试复跑
```

## 页面与异步模型（迁移自旧「页面开发模式 / 线程安全」）

- **耗时操作绝不阻塞 UI 主线程**：外部进程、磁盘、网络都在 goroutine；先 `c := ui.Current()` 再 `c.Post(...)`，或 `Host.Post(fn)`（唯一受支持的后台→UI 入口）。挂载前来自后台的 `Host.Post` 只进入 `pendingPost`，由首次 `bind` 统一 `Context.Post` 派发，绝不在后台调用者内联执行。
- **页面不直接持有/展示每页日志**（决策 81）：日志只在内部或队列/诊断处；页面反馈使用 Alert/状态 Badge/进度条等原生控件。
- **跨页面任务由队列统一调度**：页面不要把长任务塞进按钮回调；通过 `app.EnqueueYTDLP` 或 `queue.Manager.AddTask(TaskSpec{... Executor})` 入队，队列负责并发上限、暂停/恢复/取消、workspace、进程树终止、进度事件、持久化与清理。不要把后台 goroutine 的生命周期交给页面控件。
- **可测试性**：页面依赖通过字段注入（`SniffFunc`、`FetchFunc`、`ConvertFunc`、`CheckSelfUpdate`、`Now` 等），使用 `ui.NewTester(view, w, h)` 做无头交互断言；按钮/输入框使用稳定且唯一的 `.Key("...")`（自动化测试与真实用户都依赖）。
- **陈旧异步结果防护**：嗅探/封面/解析等异步回调必须校验请求代际或归属 ID，旧结果不得覆盖当前面板（旧决策 7/18/35/40、新实现代次校验）。
- **主题与融合标题栏**：启动时 `kit.ApplyAccent(LoadThemeColor())`、`mygo.Theme.SetSource(savedThemeSource(cfg))`；设置页通过 `App.Hooks.SetThemeSource` 在主线程切换主题。窗口 `TitleBarHidden`、`TitleBarHeight=kit.WindowTitleBarHeight`(46)、`TrafficLightPosition=(20,20)`、`VibrancyUnderPage`，系统按钮仍由 MyGo 保留。侧栏为全高 `sidebarWidth`=200 DIP Column（`DragWindow`），背景始终不透明 `Palette.Surface`（浅色 #FFFFFF、深色 #181E21），顶部保留原版 logo + Sookit 字标（决策 96/97）；`c.TitleBar().Left>0` 时品牌区下移避开交通灯。`mainPane` 背景随 `c.Vibrancy()` 切换：true 为 Transparent（透出窗口的 Mica/系统材质），false 为 `mainBackdropFallback`（浅色 #F3F3F3、深色 #0F1315）；root/最外层在 true 时透明，侧栏用自身不透明白底覆盖自己的 200 DIP。主区最后叠加绝对定位 `page-top-edge` 拖动条（高度 `kit.WindowTopInset()`，Label“窗口顶部拖动区”）；其背景与主区同源，Vibrancy true 透明、false 画 #F3F3F3 回退，不再承载材质。另叠同级 `window-controls-glass`（Label“窗口按钮玻璃”、`IgnoreInput(true)`、右上角绝对定位、宽 `TitleBar.Right`、高 `kit.WindowTopInset()`），仅 Vibrancy 且 `Right>0` 时用 `MaterialFunc` 返回无着色 `glass.Blur{Radius:6}`（仅覆盖原生窗口按钮矩形，无全宽色带/发丝线，无控件时归零）。（决策 120）页面用 `kit.PageTop(base)` 或 `kit.PageStyle` 响应式预留安全区，使内容从窗口顶部开始、滚动时经过顶部条下方（决策 133：嗅探页单独覆盖顶部内边距为固定 48 DIP，使标题上端与侧栏选中项齐平；其余内外边距仍用 `PageStyle`）。不要恢复全宽不透明 titleBar；不要用固定像素覆盖系统按钮区域。侧栏导航项固定 34 DIP 高，选中背景 SurfacePressed（失焦窗口转为中性灰 #DDDDE1/#3C3C41）、文字保持 Text、图标始终 Accent；未选中项悬停渐变为 SurfaceHover，颜色过渡 120ms；道奇蓝下 SurfacePressed 使用浅蓝 #D2ECFF / 深蓝 #123C59。详见决策 97（布局）、98（表面材质/颜色）与 100（侧栏宽度与导航项状态样式）。
- **统一页头（决策 134，徽标位置修订于 135，顶部对齐修订于 136）**：所有页面页头统一调用 `kit.PageHeader`（图标块 44×44 R12 + 24 图标、间距 12、标题 22 Bold、副标题 13 Muted），徽标统一用 `kit.StatusBadge`（监控页白底描边小圆点样式）并放在页头行末靠右；所有页面根容器统一 `s.PaddingTop(kit.PageHeaderTopPadding)`（固定 48 DIP，标题墨迹顶 54 DIP 与侧栏导航顶部齐平，全屏亦然）；所有页面左右页边距统一 `kit.PageHorizontalPadding=24`，正文用 `kit.PageContent` 限制最大宽度 `kit.PageMaxWidth=1000` 并水平居中（fill=true 供非滚动页撑满剩余高度，false 供 ScrollView）；动图页不再显示“GIF”、烧录/覆盖/提取不再显示“FFmpeg”徽标；嗅探动态状态与监控计数徽标靠右，队列刷新按钮保留右侧；不得在各页重新自建不同尺寸的页头或不同的顶部起点。
- **字号下限 13 DIP**（决策 88）：全站所有界面文字（顶栏/侧栏/页头/卡片/表头/提示/徽标/底栏）显式 `FontSize` 不得低于 13 DIP；主题基准保持 14 DIP。`internal/ui/kit/font_floor_test.go` 的 `TestFontFloor13DIP` 守护该规则。长格式规格在 13 DIP 下允许最多两行换行并保留 Tooltip。
- **路径与输入清洗**（旧决策 32）：路径输入框需 `.strip()` 清洗首尾引号并规范化，再进行 `preflight`（拒绝输出与任一输入同绝对路径、大小写不敏感/`os.SameFile` 同文件）；URL 输入框禁止用路径规范化（含 `://`）。

## 外部进程与取消检查点（迁移自旧「子进程参数约定 / 下载取消检查点」）

- **统一经 `internal/proc` 启动外部进程**，页面/领域函数不得各自 `os/exec` 裸起子进程（测试注入的 Runner 除外）。Windows 使用 `CREATE_NO_WINDOW` + 隐藏窗口 + 合并 stdout/stderr 逐行；打开文件夹等 GUI shell 是唯一例外，必须设置 `proc.Command.ShowWindow`（决策 126），否则 Explorer 会创建不可见窗口。取消/超时用 `taskkill /PID ... /T /F`（`SystemRoot\System32\taskkill.exe` 绝对路径）杀整棵进程树。
- 暂停/恢复使用 `NtSuspendProcess`/`NtResumeProcess` 控制 `proc.Running` 登记的整棵 Windows 进程树（决策 142，修订决策 5 的“仅主 PID”边界）：先冻结根进程，再用 Toolhelp32 递归枚举并冻结全部后代、重复快照至无新子进程；保留进程句柄、逆序恢复、失败回滚，并在 `Wait` 后释放。真实 PATH 的 scoop shim / PyInstaller yt-dlp 会形成多层进程，仅暂停主 PID 会让内层下载器继续进度。`queue.Manager.setPaused` 在挂起/恢复失败时回滚状态并发出 `暂停失败`/`继续失败` 任务日志；取消/退出时只清理登记的 workspace/进程树。
- 外部 CLI 参数必须放在可执行路径之后，禁止把参数误拼到 `Path`；日志/文本按 UTF-8 处理（yt-dlp 带 `--encoding utf-8`），避免中文路径/GBK 乱码。
- yt-dlp/ffmpeg 任务日志默认镜像到启动终端的 stderr（决策 143）：`proc.Command.Tee=os.Stderr` 接在下载 `RunArgs`、媒体 `RunFFmpeg`/烧录/替换/提取、GIF `runStreaming`、字幕 `procRunner.Run`；`proc.Start` 读取协程把合并 stdout/stderr 逐行同时写入 `Tee` 和原 `onLine`，行内 `\r` 拆为独立进度行，写入失败忽略、不改变任务日志/进度解析/退出判定。元数据、版本探测、`RunFFmpegCaptured`、`gifconv.captureText` 等不设置 Tee，避免 `-J` JSON/二进制刷屏；无控制台的 GUI 发布版无可见输出。
- **yt-dlp 宽容退出 vs 严格字幕清单**（旧决策 6/61）：媒体模式允许非零退出码但输出文件存在且非空时成功；字幕/评论下载走严格模式：要求零退出码且逐项校验期望清单，不能沿用媒体兜底。`--no-check-formats`、内置优先来源、诊断回放 `-v` 尾部见旧决策 36/42/34。
- **可取消流程的阶段检查点**：更新/下载/探测等长流程在入口、本地版本查询后、远端最新版查询后、启动下载/子进程前检查 `ctx.Done()`；取消后不得再启动新的 aria2c/ffmpeg/子进程；HTTP 请求用带超时的 context（版本/探测通常 20s，yt-dlp 嗅探按调用方设置），aria2c 输出用逐行/reader 读取避免取消被阻塞。
- 所有子进程超时/取消后必须清理进程树并等待退出（最多短等待），不要让 goroutine/子进程在关窗、取消、退出后残留（审计 H-1/R2-2 的教训）。

## 数据兼容、任务与错误处理（迁移自旧「metadata / 配置」约定）

- **配置与用户数据**：JSON 原子写、读写锁；读取时保留未知键（包括旧 `QFluentWidgets` 段与数字 `UseNumber`）；普通配置损坏回退默认值，但**浏览器扩展开关损坏必须 fail-closed**（返回错误，不误开闸）。完成记录 `completed_tasks.json` 保持旧数组形状 `{task_id,task_type,title,output_path,metadata}`，`active_workspaces.json` 为路径数组。迁移测试不触碰真实数据目录。
- **任务元数据**：`TaskSpec`/`TaskSnapshot` 的正式字段有 `TaskID/TaskType/Title/Status/OutputPath/OutputDir/Workspace/OutputFiles/Metadata/CoverURL/Channel/Duration`；`Metadata` 为新任务保留扩展字典（如 `out_dir/url/format_spec/cover_url/channel/duration/browser_action/cover_data/input_img/input_video`）。嗅探页封面加载成功后把同一轮原始图片字节放入 `cover_data`；进行中卡片与已完成记录的缩略图共用 `queuepage.ensureThumb`，按旧仓顺序加载（covers 缓存 → cover_data → input_img → input_video 抽帧回写缓存 → cover_url 下载；迟到封面可重试），解码/回写 UI 只在 UI 线程 `c.Post`；任务取消/记录移除后 `pruneThumbs` 清理内存缩略图与加载状态（决策 140）。桌面 `app.Hooks.OpenFile` 以默认程序打开完成文件，`OpenFolder` 用于定位或文件夹任务。读取旧完成记录时兼容旧键（如 `filename/out/cover_data/input_video` 等，以 `internal/queue` 兼容实现和 `internal/ui/pages/queuepage` 为准）。不要从 worker goroutine 直接改队列/页面状态，统一经队列事件或 UI 投递。
- **更新版本比较**见下节；**自更新策略**见决策 111（普通权限主进程检查/提示，用户确认后 UAC 提权 helper 调用 MyGo Updater 核心验签/替换/回滚，不静默安装）；决策 79 仅保留无更新配置/开发构建的检查提示与不伪造密钥原则。
- **UAC/提权**：`internal/update` 遇到不可写返回 `ErrNeedsElevation` 等明确错误，不静默跳过失败；人工后续见 MANUAL_FOLLOWUPS。
- **错误与提示**：失败必须回传可理解的用户错误（含退出码/诊断尾部，但别截断到无信息）；提示文案用中文；页面级失败只通知所属任务/页面，不向无关页面广播（旧 InfoBar 按发起页过滤原则；MyGo 通知/Alert 在 `desktop.go`/`kit` 实现）。
- **通知**：默认开启 `general.toast_notification`，仅窗口不在前台时通过 MyGo Notification 显示；点击通知显示主窗口并按需要路由（队列/失败任务/封面完成目录/动图解析结果→gif 页，决策 109）。

## 关闭、退出与浏览器桥（详实现见决策 77–80、84）

- `close_action=0` 隐藏窗口；`=1` 直接退出，Running/Waiting/Paused 任务存在时先确认；FAILED 卡片不作为“进行中”计入。
- `quitApp` 在 UI 线程只置 quitting、取消自动退出定时器并写日志，后台 goroutine 依次关闭浏览器桥、`Queue.CancelAll(true)`、`mygo.App.Quit()`；`OnQuit` 负责 `App.Close()`（队列/日志收尾）。不要重新在主线程同步执行杀进程树/删除 workspace。
- `task_complete_action`：0 无动作；1 在队列无待处理任务后 2 秒退出（启动/新任务可取消）；2 确认对话框返回后重新检查设置与待处理任务，再以绝对路径 `shutdown.exe /s /t 20` 执行。
- 浏览器桥：命名管道仅当前用户+SYSTEM；总闸 fail-closed；协议/URL 白名单/超时按旧契约（决策 80）。已接 `status/activate/download_best/download_cover/sniff/parse_gif/monitor`（决策 107/108）；`sniff/parse_gif/monitor` 经 `callOnUI` 在 UI goroutine 调用页面入口，成功后才 `host.Go(对应页)`（不 showMain）；`download_best` 预检 yt-dlp、读嗅探页保存目录+增强嗅探开关、X 无已知封面后台补写 cover_url。打包态首次启动由 exe 同目录宿主生成 `com.sookit.browser.json`（机器绝对路径不能进包）。源码布局由 `browser.PrepareSourceBridge` 生成 `build/browser-bridge/` 下的 host、`source-launch.json`（`go run . --silent`）与清单；扩展完整而生成产物缺失/损坏时设置页“修复”会自动准备后再注册 HKCU（决策 122），也可运行 `go run ./cmd/browser-bridge` 或 `scripts/register_browser_bridge.ps1`。

## 测试与质量门禁

- 纯 Go 单测/集成：`CGO_ENABLED=0 go test -count=1 ./...`、`go vet ./...`、`go tool mygo vet ./...` 全绿；真实 FFmpeg/ffprobe 与本地 HTTP 夹具覆盖核心链路，临时目录隔离。
- E2E：`go build -tags e2e -o .tmp/sookit-e2e.exe .`；以 `--silent` 隐藏启动，经 `MYGO_AUTOMATION=<socket>` + `mygo-automation` 驱动并截图关切（亮/暗/CJK/截断/越界/交互）。`-tags e2e` 只用于测试构建，Release 必须无该 tag/插件。
- 审计驱动：外部独立审计 + 审计修复映射（`docs/audit-fixes.md`）；修复后跑定向测试与全量测试。
- 旧回归点与行为规格索引见 `docs/research/old-repo-spec.md`；已实现功能对照/限制见 `docs/DELIVERY.md`。

## 版本号规范（旧 PyQt6 规则，决策 85）

格式 `YYMMDD.N`：日期 + 当天递增序号（当天首个版本 N=1），例如 `261220.13`。**三处同步**：

| 位置 | 形式 | 当前值 |
|---|---|---|
| `main.go` `appVersion`（窗口标题/设置页/托盘） | 带 `build.` 前缀：`build.YYMMDD.N` | `build.261220.13` |
| `mygo.json` `version`（MyGo 打包/安装器元数据） | 不带前缀：`YYMMDD.N` | `261220.13` |
| `internal/update/version.go` `DefaultCurrentVersion`（空 Current 的更新检查缺省） | 带 `build.` 前缀 | `build.261220.13` |

- 根包 `version_test.go` 强制校验三处同步、日期合法性、语义化/日期解析及更新资产名；`scripts/build-release.ps1` 构建前再次校验。升版时三处一起改并运行测试，禁止只改一处。
- **Release tag**：必须带前缀 `build.YYMMDD.N`（与 `APP_VERSION` 一致）；纯数字 `YYMMDD.N` 会被旧比较规则视为语义化。
- **安装包/资产命名**：规范资产名 `Sookit-Setup-YYMMDD.N.exe`，配套 `Sookit-Setup-YYMMDD.N.exe.sha256`（旧更新协议）；`internal/update.AssetVersion` 会剥离 `v`/`build.`，`SetupAssetName` 生成上述资产名。MyGo 原始安装器名 `sookit-setup-YYMMDD.N-amd64.exe` 由构建脚本复制为 `dist/Sookit-Setup-YYMMDD.N.exe`，build-info 按规范名记录 SHA-256。便携目录/zip 使用 `Sookit-YYMMDD.N-windows-amd64`。
- **比较语义**（`internal/update.IsNewer`，与旧 `app_update.is_newer` 一致）：远程也是 `build.YYMMDD[.rev]` 时先比 YYMMDD 再比 rev（缺省 rev=0）；远程为纯数字语义化版本（如 `1.0.0`）时优先于日期版（支持平滑迁移），双方皆语义化时逐段数值比较；解析失败一律按无更新。忽略版本记录在 `config.json` 的 `update.ignore_version`。

## 打包与发布（迁移自旧「打包与发布」，适配 MyGo NSIS）

- 新仓由 `scripts/build-release.ps1` 执行：校验版本 → `go test/go vet/mygo vet`（可 `-SkipTests`）→ 编译 `packaging/sookit-native-host.exe`（`-s -w`，CGO_ENABLED=0）→ 清 `build/windows-amd64` → `go tool mygo build -skip-installer`（仍生成 MyGo 更新归档/清单，不产 MyGo NSIS）→ 除非 `-SkipInstaller`，运行 `scripts/build-installer.ps1` 生成自维护 NSIS `dist/Sookit-Setup-<version>.exe` + `.sha256`（组件下载/哈希：FFmpeg、aria2c 固定哈希，yt-dlp/Deno latest digest；干净 stage、安装器测试）→ 形成 `dist/Sookit-<版本>-windows-amd64/` 便携目录（…、build-info.txt）→ `Compress-Archive` 生成 zip。
- **线上发布（决策 110/111，2026-12-21）**：`.github/workflows/release.yml` 由 push tag `build.*` 或手动 workflow_dispatch 触发：ubuntu job 校验/创建 tag 并创建 draft Release（notes 取 `CHANGELOG.md` 的 `## <version>`）；windows-latest job 先安装 NSIS，编译 host → `go tool mygo build -skip-installer -upload`（GH_TOKEN + `MYGO_UPDATER_PRIVATE_KEY`）上传 MyGo 更新归档/`update-windows-amd64.json`/增量包（不再有 MyGo 安装器）→ 运行 `scripts/build-installer.ps1 -Version $version -OutputDir dist` 生成自维护 `Sookit-Setup-<version>.exe` + `.sha256` → gh release upload 到草稿 → 人工 Publish。CI 日常 `go tool mygo build -skip-installer` + 自有安装器并上传 artifact，不自动发布；发版必须用户明确允许。
- 发布产物绝不包含 `com.sookit.browser.json`（首次启动按机器路径生成）、`.tmp/`、`build/`、e2e 自动化、测试夹具或真实用户数据。
- 许可与合规：GPL-3.0-or-later、第三方声明 `THIRD_PARTY_NOTICES/` 随包；不得删改旧扩展与原始图标来源声明。无 Authenticode 代码签名时保持未签名构建并在文档标注；CI 日常只做构建/校验/artifact，不自动 push/发布。Release workflow 存在但发布触发与 Publish 都需用户明确允许。详见决策 82、84、110 与 `docs/MANUAL_FOLLOWUPS.md`。

## 已知边界与上游 beta（发布前复核）

- 无签名：安装器/可执行文件未签名；SmartScreen/企业策略可能需要人工放行。
- 自更新（决策 111，部分取代 110）：不注册 `plugins/updater` 原生窗口；普通权限主进程用 `internal/update.CheckSelfUpdate` 做手动/自动检查（2s 首查，4h±15%，失败 5m→1h）与通知/忽略；用户点“下载并安装更新”才 `ShellExecute runas` 启动同一 exe 的 `--sookit-update-helper`，提权 helper 调用 MyGo `Updater.Check()`/`Update.Install()` 完成验签、差量/全量、原子替换、`.mygo-files` 清理和回滚，进度/取消经 `%APPDATA%\Sookit\updates\self-update-{status.json,cancel}` 文件，成功后由普通权限主进程 `App.Relaunch()`。`mygo.json updates` 保留供 `go tool mygo build -skip-installer` 注入。工具 watcher 仍 2s→4h±15%/失败 5m→1h。默认安装器改为自维护 NSIS：Program Files、管理员、自定义组件页（FFmpeg/ffprobe、yt-dlp/Deno、完整/精简/自定义）、HKLM 卸载项、卸载可选删 %APPDATA%/%LOCALAPPDATA%（默认不删）；组件 FFmpeg 8.1.1 与 aria2c 1.37.0 固定哈希，yt-dlp/Deno 用 GitHub latest release + 摘要校验；aria2c 随核心程序始终安装（决策 144），已存在的 FFmpeg/yt-dlp 可选组件不覆盖。真实 Release/UAC/Program Files 端到端待人工验证，首次发版需用户允许。
- 浏览器直推：`status/activate/download_best/download_cover/sniff/parse_gif/monitor` 已接（决策 80/107/108）；直推动作尚无 Chrome 扩展端真机全链路复测（单测覆盖回执与页面状态）；动图解析结果通知已由决策 109 补齐（成功含数量摘要/失败超时/未找到，点击回 gif）。
- 平台限制：MyGo v1.0.0-beta.14 Windows 原生标题按钮为独立子窗口（截图/自动化可能只捕获客户区）；`Host.dispatch` 以 `ui.Context.Post` 为主，goroutine 判定为兜底，不依赖特定 Go Dump 格式作核心契约。
- 尚未真机验证：NVENC 硬编码路径、公网 YouTube/X 反爬、NSIS 实际安装/卸载、UAC 提权、真实系统关机与多显示器托盘通知（列为人工/后续验证）。
- P1/P2 补齐（2026-12-21，决策 113–118）：监控卡片封面/自动封面文件/失败自动重试、组件更新提权助手与取消、文件/链接拖放、嗅探手动停止、通知点击路由、status.dark 真实主题、封面格式边界与 B 系列保留记录均已实现与测试；仍需真机验证真实 UAC 组件更新（Program Files）、Explorer 拖放、通知中心与真实 Chrome 公网链路。
- 工具页拖放提示（2026-12-21，决策 119）：字幕烧录/音频覆盖/音频提取的输入框与页面级拖放兜底共享同一悬停状态，只给实际接收文件的输入框显示主题色边框、2 DIP 外环和淡底纹；滚出/放下/切换即清除，几何不变。使用 `kit.ActiveAccent()` 绕过失焦 `InactiveAccent` 灰化，Explorer 拖入时亮/暗 × 薄荷绿/道奇蓝均保持真实强调色；真实 Explorer 拖放仍待人工冒烟。
- 低风险审计残余：外部系统直接退出路径主线程 `Queue.Close` 同步清理；动作 2 复检至关机极窄 TOCTOU；`pendingPost` 非严格 FIFO——记录于 `docs/audit-fixes.md`。

## 决策索引

设计决策按编号拆分到 `docs/decisions/NN-slug.md`。编号即代码/文档引用中的 NN，**不复用、不改号**：旧仓行为决策沿用 01–73（仅迁移适用的 51 条原文）；新仓决策从 74 起。下表「结论」为改代码前必读的硬约束摘要；完整根因/取舍点开文件。旧仓 73 条的适用性/未迁移原因见 [`docs/decisions/README.md`](decisions/README.md)。

| 编号 | 标题 | 结论（硬约束摘要） | 文件 |
|---|---|---|---|
| 74 | 版本与框架锁定 | MyGo v1.0.0-beta.14 由 go.mod tool/require 精确锁定，native 模板，无 Bun/前端运行时 | [74-version-and-framework-lock.md](decisions/74-version-and-framework-lock.md) |
| 75 | 纯 Go / CGO_ENABLED=0 / 无 WebView | 禁 `import "C"`/cgo、`ui.WebView`、WebView2/updater 旧链路；自动化仅 `//go:build e2e`；核心路径禁反射 Method 查找 | [75-pure-go-no-cgo-no-webview.md](decisions/75-pure-go-no-cgo-no-webview.md) |
| 76 | 架构分层 | 领域包不依赖 UI；进程统一经 `internal/proc`；页面通过注入依赖与稳定 Key 可无头测试；shell 页面保活 | [76-architecture-layering.md](decisions/76-architecture-layering.md) |
| 77 | 数据目录与旧数据兼容 | 沿用 APPDATA/LOCALAPPDATA 路径与 `VIDEOTOOLBOX_*` 覆盖；保留未知配置键；原子写；completed_tasks/active_workspaces/workspace 旧形状兼容；真实数据不动 | [77-data-dir-and-legacy-data-compat.md](decisions/77-data-dir-and-legacy-data-compat.md) |
| 78 | 通知与桌面生命周期 | 窗口 1131×731/最小 966×644；单实例（--silent 二次启动保持静默）；close_action/任务确认/托盘；task_complete_action 1/2 仅在队列无待处理任务后触发并复检；通知仅在开关开且主窗不在前台 | [78-desktop-lifecycle-and-notifications.md](decisions/78-desktop-lifecycle-and-notifications.md) |
| 79 | 更新策略（无签名密钥降级） | 不携带旧 updater.exe；无签名密钥时自更新只检查并打开发布页，不静默安装；yt-dlp/Deno 更新仍完整可用；原生签名 updater 需人工密钥后接入 | [79-update-strategy-unsigned-fallback.md](decisions/79-update-strategy-unsigned-fallback.md) |
| 80 | 浏览器桥接 | 命名管道仅当前用户+SYSTEM、协议/URL 白名单/总闸 fail-closed；独立 `sookit-native-host.exe`；已接 status/activate/download_best/download_cover；sniff/parse_gif/monitor 于决策 107 接入、download_best 细节于决策 108 补齐 | [80-browser-bridge.md](decisions/80-browser-bridge.md) |
| 81 | 页面日志移除与视觉升级 | 页面不放日志；使用 MyGo 原生控件+kit 统一视觉、原始 Sookit 图标、亮暗主题；每页截图自检现代感 | [81-page-log-removal-and-visual-refresh.md](decisions/81-page-log-removal-and-visual-refresh.md) |
| 82 | 构建与分发 | GPL-3.0-or-later 与第三方声明随包；脚本先 host 后 `go tool mygo build` 产出 dist 便携目录/zip/NSIS 规范安装器；未签名开发构建；CI 只校验/artifact 不发布 | [82-build-and-distribution.md](decisions/82-build-and-distribution.md) |
| 83 | 一体化原生标题栏与主题同步 | TitleBarHidden(44) 保留系统按钮；自绘顶栏融合侧栏/内容、支持拖动/最大化与动态 padding；主题与强调色启动恢复、设置页经 Hooks 主线程同步 | [83-integrated-titlebar-and-theme-sync.md](decisions/83-integrated-titlebar-and-theme-sync.md) |
| 84 | 审计修复与发布策略更新 | Round 1–3 审计高/中危清零：退出/投递/取消/超时/路径/持久化修复与回归测试；发布从干净 commit 重建；残余低危记录 | [84-audit-fixes-and-release-policy.md](decisions/84-audit-fixes-and-release-policy.md) |
| 85 | 版本号对齐旧规则与旧文档迁移治理 | 版本 `build.YYMMDD.rev` / 打包 `YYMMDD.rev` 三处同步并有测试/脚本校验；tag `build.*`、安装器规范名 `Sookit-Setup-YYMMDD.rev.exe`；决策按 `docs/decisions/NN-slug.md` 管理，旧适用决策原文迁入、未迁移项逐条说明 | [85-version-rule-and-legacy-doc-migration.md](decisions/85-version-rule-and-legacy-doc-migration.md) |
| 86 | 视频嗅探页上下布局与底部固定操作栏 | 页头→URL 卡→整宽视频信息卡→整宽可滚动格式面板→固定底栏（保存目录/浏览/打开目录/已选摘要/立即下载）；无后端变更，Key 保持不变（下载按钮文案改「立即下载」）；信息区与格式面板的白色表面由决策 101 合并为一张外卡 | [86-sniff-page-vertical-layout.md](decisions/86-sniff-page-vertical-layout.md) |
| 87 | 嗅探默认视图自适应多列卡片 | 按选项数选列（≤3 用 n 列、4 用 2×2、≥5 每行 3 列；末行均分规则已由决策 93 改为保留同宽列轨道）；`optionRow.Cells`；卡片白底/选中强调描边浅底、单行省略+Tooltip；新增自适应列与三列几何测试 | [87-sniff-default-view-adaptive-grid.md](decisions/87-sniff-default-view-adaptive-grid.md) |
| 91 | 默认视图精简与封面区域放大 | 默认卡片去掉 hls 原始规格行，只留标题/副标题/圆形勾；底栏摘要改为 `已选: 视频 1280p` / `已选: 音频 64kbps`；封面盒 176×104→211.2×124.8（+20%）且 `Fit(Contain)` 不再裁切填充；表格输出/元数据不变 | [91-cleaner-default-view-and-cover.md](decisions/91-cleaner-default-view-and-cover.md) |
| 92 | 封面响应式、按图圆角与旧仓版最终兜底 | 封面随窗口宽度等比伸缩（1131 宽时 211.2×124.8，下限 176 宽、无上限）；有图后外框按原图比例收缩到实际图片区域且无边框/背景，圆角 16 只由 `ui.Image` 裁剪实际图片；常规加载全部失败后走旧仓三级兜底：`fallback_<sha1前16位>.*`（排除 `.img`）缓存 → 落盘 `.img` 下载解码 → yt-dlp `--write-thumbnail`；同一最佳 URL 会话内只试一次，取消/退出杀进程树，失败按魔数报格式 | [92-cover-responsive-legacy-fallback.md](decisions/92-cover-responsive-legacy-fallback.md) |
| 93 | 默认视图部分末行保持统一列宽 | `optionRow.Cols` 记录组轨道数；每行用 `Columns(Repeat(cols, Fr(1)))` 的单行 Grid，部分末行只放真实卡片、剩余轨道留空：5 档画质（如 2160P/1440P/1080P/720P/480P）中 720P/480P 与 2160P 卡片同宽并对齐第 1/2 列，选中不改变几何；替代决策 87 的末行均分规则 | [93-default-view-last-row-same-column-width.md](decisions/93-default-view-last-row-same-column-width.md) |
| 90 | 默认视图原仓风格圆形对勾 | 移除「已选」文字徽标；卡片右侧 18 DIP 固定圆（未选中空心描边，选中强调色实心+白色勾），选中标题强调色；无障碍标签已选/未选中供测试，几何仍稳定 | [90-legacy-style-option-check.md](decisions/90-legacy-style-option-check.md) |
| 89 | 嗅探默认视图卡片点击几何稳定 | 选中不再改边框宽度（固定 1px，只换强调色/浅底/徽标），标题行固定 22 DIP；回归测试逐项断言点击同排/跨组/重复点击后 6 张卡片 X/Y/W/H 与基线完全一致 | [89-stabilize-option-card-geometry.md](decisions/89-stabilize-option-card-geometry.md) |
| 88 | 全站最小字号下限 13 DIP | 57 处 11/12 DIP 显式字号提高到 13 DIP，原 13+ 保留层级；主题基准固定 14 DIP；默认视图长规格最多两行换行+Tooltip；`TestFontFloor13DIP` 扫描源码与主题；逐页截图验证 | [88-minimum-font-size-13dip.md](decisions/88-minimum-font-size-13dip.md) |
| 94 | 动图页选择区回归原仓 | 去掉独立卡片底色/描边/「✓ 已选」/meta 与计数徽标；240 DIP 固定宽平铺网格，228×135 圆角 8 封面 + 15 DIP 标题，选中仅显示右上角 22×22 主题色圆形对勾且标题变强调色；悬停半透明遮罩；操作行 96 DIP 全选 + 180 DIP 带图标主按钮；选择/全选作用域/计数/入队逻辑不变 | [94-gif-page-legacy-selection-ui.md](decisions/94-gif-page-legacy-selection-ui.md) |
| 96 | 顶栏精简为原版 logo + Sookit 并增加左侧留白 | 顶栏移除“音视频工具箱”、分隔线与版本号及 Host.Version；仅保留 24 DIP 原版 logo 与 14 DIP 粗体 Sookit；左内边距 b.Left + 16 DIP（右仍 b.Right），44 DIP 拖动/双击最大化、主题同步不变；shell 新增几何/文本测试 | [96-simplify-titlebar-brand-and-inset.md](decisions/96-simplify-titlebar-brand-and-inset.md) |
| 97 | 融合标题栏（借鉴 mygo-music）：全高侧栏品牌 + 悬浮玻璃拖动条 | 移除全宽 titleBar；250 DIP 全高侧栏 `DragWindow`，原版 24 DIP logo + 14 DIP 粗体 Sookit 常驻顶部（左 16 DIP、底距 8 DIP，12+24+8=44 保持旧导航起点）；macOS `TitleBar.Left>0` 时品牌下移。Window TitleBarHeight 46 + TrafficLightPosition(20,20)+VibrancySidebar（仅材质可用时透明，其余实色回退）。mainPane `page-top-edge` 绝对定位、`glass.ScrollEdge{Hard:true}`、`DragWindow`，高度 `kit.WindowTopInset()`；页面 `kit.PageStyle`/`kit.PageTop(base)` 响应式顶部安全区，内容从顶部滚动经过玻璃条下方；全屏/无控件为零。替代决策 83/96 的全宽顶栏布局，保留原版 logo/软件名；其中侧栏透明、主区不透明与 ScrollEdge 表面规则由决策 98 取代 | [97-blended-titlebar-sidebar-brand-glass-edge.md](decisions/97-blended-titlebar-sidebar-brand-glass-edge.md) |
| 95 | 已完成页原仓缩略图网格、命令条与缩略图来源链 | 已完成列表改为 RepeatAutoFill(250–500) 自适应网格；卡片仅封面(16:9、MinHeight140、Contain、圆角8)+两行粗体标题+频道/时长单行 meta；封面点击 Popover 命令条（打开文件/文件夹/删除文件）；删除支持默认仅删记录与勾选同时删本地文件（批任务无确认），新增 Hooks.OpenFile；缩略图按 covers 缓存→cover_data→input_img→input_video 抽帧并回写缓存→cover_url 下载，迟到封面重试；嗅探成功封面写入 metadata.cover_data；与旧记录兼容 | [95-completed-page-legacy-thumbnail-grid.md](decisions/95-completed-page-legacy-thumbnail-grid.md) |
| 98 | 白色不透明侧栏、主区 UnderPage Vibrancy 与 #F3F3F3 回退 | 侧栏始终不透明 Surface（浅色 #FFFFFF；深色保留 #181E21 保可读）；Window VibrancyUnderPage（Windows 仍 Mica），主区与 page-top-edge 随 c.Vibrancy() 切换：true 透明、false 浅色 #F3F3F3（深色 #0F1315）；顶部不再用 ScrollEdge 固定底色/硬边，改为无着色 `glass.Blur{Radius:6}`，回退 nil 画 #F3F3F3；测试用 Tester.Image 像素断言 | [98-opaque-white-sidebar-vibrancy-main.md](decisions/98-opaque-white-sidebar-vibrancy-main.md) |
| 100 | 侧栏宽度 200 DIP、导航项状态样式与失焦灰化 | 侧栏 `sidebarWidth=200`；`ui.SidebarItem` 保留树语义/键盘/选择，固定 34 DIP 高；选中背景统一 `SurfacePressed`（焦点变化不再用 Accent 底/AccentText）；已选中项悬停不变色，未选中项悬停渐变为 SurfaceHover（120ms 颜色过渡）；文字固定 Text，图标恒为 Accent（内置图标改由 16×16 绝对定位覆盖绘制）；失焦时选中背景改中性灰 #DDDDE1/#3C3C41；道奇蓝的 SurfacePressed 浅 #D2ECFF、深 #123C59，薄荷绿不变 | [100-sidebar-200-and-item-states.md](decisions/100-sidebar-200-and-item-states.md) |
| 101 | 嗅探页信息区与格式面板合并为同一白色表面 | `View` 在 URL 区与底栏之间用 `mediaSurfaceView` 单外卡（Grow1、Gap0、Radius14、Surface、1px Border、Overflow Clip）包住 `infoCardView` 与 `contentPanelView`；两个内层移除各自的 Background/Border/Radius，保留 padding、内容 gap 与 Grow/NoShrink（右内边距后由决策 102 移到内部行/滚动内容以贴滚动条）；中间不加分隔线；底栏不变；测试扫描旧缝隙区间必须连续为表面色 | [101-sniff-shared-white-surface.md](decisions/101-sniff-shared-white-surface.md) |
| 102 | 默认视图视频/音频共享最大列数，滚动条贴白卡右缘 | `sharedOptionColumns(videoCount,audioCount)=max(optionColumns(video),optionColumns(audio))`，两组都用该列数渲染同一组列轨道（如视频4+音频3→共享3列，视频排3+1）；`contentPanelView` 改为右内边距0，标签行/滚动内容各自 PaddingRight14，ScrollView 右缘到共享白卡内缘，`ScrollbarInsets(s.Pad(0,-3,0,0))` 抵消 MyGo 默认拇指内缩3 DIP，6 DIP 拇指紧邻外卡1px边框；无新增Key/无后端变化 | [102-shared-option-columns-and-flush-scrollbar.md](decisions/102-shared-option-columns-and-flush-scrollbar.md) |
| 103 | 格式表格视图现代化重做 | 不再把所有视图放进同一个滚动区：默认/字幕用共享 `scrollBody`，表格有固定自定义格式行、固定表头带与自己的行滚动区（`sniff-table-scroll`）；表头与行共用 `sniffTableTracks=s.Tracks(Fixed(42), Fr(2.00), Fr(1.15), Fr(1.15), Fr(1.30), Fr(0.65), Fr(0.60))` 铺满可用宽度；表头高初40、后要求减小四分之一为40×3/4=30强调色淡染圆角10，行高44×2/3≈29.33（后续要求缩小三分之一）斑马行+选中淡染，数据文案单行省略+Tooltip、空语言显示—；Key/交互/自定义格式/空态保持；新增 table_ui_test.go 几何/像素测试 | [103-modern-format-table.md](decisions/103-modern-format-table.md) |
| 104 | 表格中组合流与单独音视频流互斥 | `onFormatToggle` 选中 `TypeVideoAudio` 时取消所有已选 `TypeVideoOnly`/`TypeAudioOnly`；选中任一单流时取消所有已选组合流；纯视频流+纯音频流仍可成对选择、同类型互斥保留；`TypeOther` 不受影响；未改预设/排序/`tableSel` 格式；测试覆盖双向切换、复选框与摘要 | [104-table-combined-vs-standalone-selection.md](decisions/104-table-combined-vs-standalone-selection.md) |
| 105 | 清理嗅探页冗余文案 | 未嗅探时默认/表格视图主区不再显示第二个“等待嗅探”空态（保留信息卡标题、探测后的“暂无可用下载格式”空态与字幕提示）；底栏无信息时 `mediaSummary()` 返回空串（保留弹性占位使按钮仍靠右），删除 `outDirHint()` 与底栏第二行提示（`sniff-outdir-hint`、默认保存路径等）；表格底栏摘要只留 `已选: id + id`，删除 `· 预测合并扩展名: …` 后缀与无用的 `predictedExt`，下载/合并判断不变；测试断言这些文案不出现且选择/浏览/非标准确认行为不变 | [105-remove-redundant-sniff-copy.md](decisions/105-remove-redundant-sniff-copy.md) |
| 106 | 默认 Downloads 改用 Windows KnownFolder | 实测本机 KnownFolder Downloads=D:\Downloads（重定向），旧 `%USERPROFILE%\Downloads` 落到 C 盘残留目录。新增 `paths.DownloadsDir()`（`//go:build windows` 调 `golang.org/x/sys/windows.KnownFolderPath(FOLDERID_Downloads, 0)`，失败才回退 home/Downloads；非 Windows 用 fallback）；App.DownloadsDir、queue.defaultDownloadsDir、sniff resolveOutDir/gif defaultOutDir 的 app=nil 回退统一使用；无环境变量/用户覆盖优先级变化；x/sys 变为直接依赖；新增三处 Windows 测试 | [106-default-downloads-windows-known-folder.md](decisions/106-default-downloads-windows-known-folder.md) |
| 107 | 浏览器直推三动作接入真实页面 | 扩展 sniff/parse_gif/monitor 经 callOnUI 调页面：嗅探忙/缺 yt-dlp 拒绝；动图在途则代次重启；监控按视频 ID 去重（重复 ok+duplicate）并预填元数据后立即首查；仅成功后切页，不显示/激活窗口；总闸仍拦截业务动作 | [107-browser-direct-page-actions.md](decisions/107-browser-direct-page-actions.md) |
| 108 | 浏览器 download_best 对齐嗅探页与迟到封面 | download_best 预检 yt-dlp（缺则拒绝不入队）；读取嗅探页保存目录（空回退默认）与增强嗅探开关传 OutputDir/Remote；X 无已知封面后台 FetchXPosterURL（bgCtx+20s）成功后 Queue.UpdateCoverURL 活动/已完成任务并持久化，取消/空结果不写 | [108-browser-download-best-parity.md](decisions/108-browser-download-best-parity.md) |
| 109 | 动图解析结果系统通知 | `finishParse` 成功（含动图/视频数量摘要）、失败/超时（错误 200 字+省略号）、未找到动图（推文只含图片）经 `app.Notify` 通知，沿用 toast 开关+焦点门控；点击经新增 `Hooks.ShowPage`/`App.ShowPage` 回 gif 页；被取代或 Stop 的旧解析不通知；下载任务通知不变 | [109-gif-parse-result-notifications.md](decisions/109-gif-parse-result-notifications.md) |
| 110 | D-05 MyGo 原生更新与工具后台检查 | 正常构建 `mygo.Use(updater.New(...))`（Enabled 时）；mygo.json updates.publicKey+github+tagPrefix build.；设置页原生开关/检查/可用版本，托盘检查更新；降级保留手动 Release+忽略版本；工具 watcher 2s→4h±15%/失败 5m→1h，通知去重+门控+点击设置；release.yml 由 tag 触发草稿发布并上传签名更新与规范安装器 | [110-d05-native-updater-and-tool-watch.md](decisions/110-d05-native-updater-and-tool-watch.md) |
| 111 | Program Files 自维护 NSIS 与提权更新 helper | 删除 `plugins/updater` 注册/原生设置界面与托盘检查；普通权限 `internal/update.CheckSelfUpdate` 手动/自动检查+忽略；点击后 runas 同 exe `--sookit-update-helper`，`mygo.Updater.Check/Update.Install` 完成签名校验/替换/回滚，状态文件回报进度/取消，成功后普通主进程 `App.Relaunch()`；自维护 NSIS（Program Files 默认、自定义组件/预设页、FFmpeg 固定/yt-dlp+Deno latest+SHA、`.mygo-files`、HKLM 卸载、可选删两数据目录、默认不删）；release 不再构建 MyGo 安装器；真实 UAC/Program Files 待人工 | [111-self-maintained-nsis-and-elevated-update-helper.md](decisions/111-self-maintained-nsis-and-elevated-update-helper.md) |
| 112 | 字幕烧录内联 -vf 滤镜（FFmpeg 9 兼容） | FFmpeg 9.1 移除 `-filter_script:v`；`BurnSubtitles` 改用 `-vf subtitles=<basename>`，仍将子进程 cwd 设为字幕目录避免盘符冒号，不再创建临时 .ff；媒体单测/集成测试更新 | [112-inline-subtitle-filter-ffmpeg9.md](decisions/112-inline-subtitle-filter-ffmpeg9.md) |
| 113 | 监控卡片对齐旧版、封面与自动封面文件、失败自动重试（D-03/D-04） | 卡片结构改为 16:9 封面→标题→频道→状态→预计开播→观看/立即开始/删除（下载中取消）；后台按五档缩略图加载封面，失败占位“暂无封面”；完成后后台写 `<safe_title>_cover.jpg`（Unicode 字母数字+空格 `_-.,()[]` 过滤、临时文件原子覆盖、取消清理、不占队列）；FAILED 清理为“等待重试”、一个轮询间隔后重启，无上限；终结事件按 taskID 去重 | [113-monitor-legacy-card-cover-and-failed-retry.md](decisions/113-monitor-legacy-card-cover-and-failed-retry.md) |
| 114 | 组件（yt-dlp/Deno）提权更新助手与取消（D-06） | 固定参数 `--sookit-tools-update-helper` 同 exe runas；只从安装位置推导 `paths.YTDLPDir()`；`tools-update-status.json`/`tools-update-cancel` 独立于自更新；逐组件状态与部分失败可读；受限目录预检/ErrNeedsElevation 自动转提权，可写目录仍进程内；取消 context/标记并清理 .part/临时文件、不启 Deno | [114-tools-update-elevated-helper-and-cancel.md](decisions/114-tools-update-elevated-helper-and-cancel.md) |
| 115 | 本地文件/URL 文本拖放填入输入框（D-07） | kit/drop.go 清洗路径与解析 Text/URIList；页面根 OnFileDrop/OnDataDrop + 输入级目标；提取页 `_drop_target` 优先视频，烧录/覆盖按焦点选字段否则主视频，多文件取首；URL 页接收链接文本并警告拒绝本地文件/无效文本；仍走现有输出预检 | [115-global-drag-drop-inputs.md](decisions/115-global-drag-drop-inputs.md) |
| 116 | 嗅探手动停止（D-08） | 嗅探中主按钮切换“停止嗅探”；点击增加代次作废、取消 context（杀 yt-dlp 进程树）、取消封面兜底、复位状态并提示且不发失败通知；迟到结果丢弃，可立即重嗅探；已完成封面缓存不清 | [116-sniff-manual-stop.md](decisions/116-sniff-manual-stop.md) |
| 117 | 通知点击路由与浏览器 status.dark（D-10/D-11） | MyGo beta.14 通知无动作按钮已记录；监控/嗅探/动图/浏览器封面通知点击 ShowPage 对应页；队列通知点击选进行中/已完成标签，任务完成单次点击同时切页并打开已存在输出目录；status.dark 每次读取当前窗口解析主题（无窗口回退 ThemeSource+系统），无需重启 | [117-notification-click-routing-and-browser-dark.md](decisions/117-notification-click-routing-and-browser-dark.md) |
| 118 | 封面格式边界与 B 系列行为差异确认（D-12/B-01～B-07） | 维持纯 Go PNG/JPEG/GIF 解码边界，WEBP 等显示占位并记入文档；监控卡新增 WEBP 占位回归；B-01～B-07 确认保留新仓行为/框架限制并记录 | [118-cover-format-boundary-and-behavior-diffs.md](decisions/118-cover-format-boundary-and-behavior-diffs.md) |
| 119 | 工具页拖放目标框主题色高亮 | `OnFileDragOver` + 共用悬停来源信号，只高亮实际接收输入；输出目录/空白按页面兜底映射到焦点输入或视频，切换/离开/放下清除；固定 1 DIP 边框 + 2 DIP 强调色外环/淡底纹不变几何；`kit.ActiveAccent()` 保持失焦时真实主题色并跟随主题色切换 | [119-tool-drop-target-highlight.md](decisions/119-tool-drop-target-highlight.md) |
| 120 | 标题栏玻璃模糊仅覆盖窗口控制按钮矩形 | `page-top-edge` 保留全宽透明拖动/回退，不再承载模糊；同级 `window-controls-glass`（`IgnoreInput(true)`、右上角绝对定位、宽 `TitleBar.Right`、高 `kit.WindowTopInset()`）仅在 Vibrancy 且 `Right>0` 时返回无着色 `glass.Blur{Radius:6}`，三键=138×46 DIP，全屏归零；修订决策 97/98 的模糊范围，整窗 Mica 不受影响 | [120-titlebar-blur-over-window-controls-only.md](decisions/120-titlebar-blur-over-window-controls-only.md) |
| 121 | 移除侧栏底部导航上方分隔线 | `sidebar()` 的 `hasPinned()` 分支删除 `ui.Divider()`；底部 `nav-footer` 仍由外层 `Column` 固定贴底，全部导航项参数/状态/间距不变，不新增替代线或背景；无障碍树无 `RoleSeparator`；修订决策 97/98 保留的分隔线部分 | [121-hide-sidebar-footer-divider.md](decisions/121-hide-sidebar-footer-divider.md) |
| 122 | 源码模式浏览器桥接产物自动准备（方案 B 源码直启动） | `browser.PrepareSourceBridge` 构建 native host、写 `source-launch.json`（`[go.exe 绝对路径, run, ., --silent]`、cwd=源码根）和固定 origin 清单；扩展完整且仅生成产物缺失/损坏的源码布局 `CanRepair=true`，`Repair` 先准备再探测/重建并只写 HKCU；扩展损坏或打包布局仍不可自动准备；新增 `cmd/browser-bridge` 与 `scripts/register_browser_bridge.ps1` | [122-source-bridge-auto-prepare.md](decisions/122-source-bridge-auto-prepare.md) |
| 123 | 监控卡片改用已完成页缩略图网格并等比缩小 | `cardsView` 改为 `Padding(8)` + `RepeatAutoFill(Fr(1).Min(250).Max(500))` + `GapX(16)/GapY(24)`，卡片 `Width(Fill)`（移除 48.5%/Min320/Max520）；卡片内边距 12→8、间隔 10→8、圆角 12→10，封面增 `MinHeight(140)` 圆角 10→8；标题 16→15，详情间隔 6→4，错误块收紧；三按钮共用 `Height(30), Padding(4,8), Radius(8), FontSize(13), Medium`；行为/Key/顺序不变；新增 `card_layout_test.go` 三宽度几何回归 | [123-monitor-card-grid-scale.md](decisions/123-monitor-card-grid-scale.md) |
| 124 | 监控卡片放宽内边距与内容间距（修订 123） | `cardView` Padding 8→12、Gap 8→12、Radius 10→12；`cardDetails` Gap 4→6、标题 15→16；`cardError` 恢复 `(8,10)/6/8`；按钮 `Height(30)`（曾放宽 34，按用户要求改回）、`Padding(4,8)`，仍等分宽；网格/封面 16:9·MinHeight140·圆角8 不变；测试按钮高 30 + 新增 `title.X≥44.5` 贴边回归，三宽度通过 | [124-monitor-card-breathing-room.md](decisions/124-monitor-card-breathing-room.md) |
| 125 | 已完成卡片命令条浅色底色改为纯白 `#FFFFFF`（修订 95） | `completedMenu` 面板样式改用包级 `completedMenuBackground = s.LightDark(s.Hex("#FFFFFF"), s.Palette.Background)`：浅色 `Palette.Background` `#F1F5F4`→`#FFFFFF`，深色保持 `#0F1315`；圆角 10、1px Border、Padding(4)/Gap(2)、悬停/危险色与按钮/Key 不变；新增明暗主题像素回归测试 | [125-completed-menu-white-background.md](decisions/125-completed-menu-white-background.md) |
| 126 | 修复打开文件夹：Explorer 使用可见窗口启动 | `internal/proc.Command` 新增 `ShowWindow`：默认仍 `HideWindow + CREATE_NO_WINDOW`，为 true 仅保留 `CREATE_NEW_PROCESS_GROUP`；`Start/CaptureBytes/CaptureBytesTimeout/CaptureBytesContext` 传递该字段、非 Windows 忽略；`desktop.openFolder` 经 `openFolderCommand(p)` 用 `explorer.exe <目录>` 或 `/select,<文件>` 启动并设 `ShowWindow:true`，失败日志覆盖 `Err != nil || Code > 1`；新增 proc 属性测试、Explorer 命令测试与真实可见窗口复现 | [126-open-folder-visible-explorer.md](decisions/126-open-folder-visible-explorer.md) |
| 127 | 主题色切换按钮悬停/按下样式修复 | `settingspage.accentButton`：选中项显式 Hover=`AccentHover`/Pressed=`AccentPressed`（含描边）替代默认会把白字盖在 `SurfaceHover` 上的按钮状态；未选中项悬停/按下用候选色 `option.Alpha(0.12/0.20)` 淡底 + `0.65/1.0` 描边、文字保持 `Palette.Text`；几何、Key、选择和回滚不变；新增 `TestAccentButtonHoverStates` 像素与对比度回归 | [127-accent-button-hover-states.md](decisions/127-accent-button-hover-states.md) |
| 128 | 主题色切换按钮选中态与悬停态样式对调（修订 127） | `accentButton` 共享 Hover=`option` 纯色底+`AccentText`白字+同色描边、Pressed=候选色混黑 12%；选中常态改为淡色预览 `option.Alpha(0.12)` 底+`Alpha(0.65)` 描边+`Palette.Text`；未选中常态保持 `SurfaceHover`；悬停/按下优先于选中，移开回选中淡色；几何、Key、保存/回滚不变；`TestAccentButtonSelectedHoverSwap` 覆盖明暗像素与对比度 | [128-accent-button-selected-hover-swap.md](decisions/128-accent-button-selected-hover-swap.md) |
| 129 | 主题色切换按钮配色对齐侧栏选中态（修订 128） | `accentButton`：选中、悬停、按下统一用激活态侧栏选中配色 `s.Palette.SurfacePressed` 底 + `Palette.Text` 字 + 同色描边（浅色薄荷绿 `#DCEDE8`、道奇蓝 `#D2ECFF`）；未选中常态用选项自身纯色底 `option` + `AccentText` 白字（薄荷绿 `#3A9B8A`、道奇蓝 `#0098ff`）+ 同色描边；按用户要求不处理窗口失焦；几何、Key、保存/回滚不变；`TestAccentButtonSidebarSelectedColors` 覆盖明暗像素、实际文字颜色与对比度 | [129-accent-button-sidebar-selected-colors.md](decisions/129-accent-button-sidebar-selected-colors.md) |
| 130 | 主题色按钮悬停对应各自主题色并加边框，选中态加边框（修订 129） | `kit.AccentSurfacePressed(accent)` 返回该 accent 自身的 `LightDark` SurfacePressed pair（薄荷绿 `#DCEDE8/#1D3A35`、道奇蓝 `#D2ECFF/#123C59`），`themed` 复用 mint 常量；`accentButton` 选中常态/悬停/按下 `BorderColor(option)` 1px 主题色边框，`hover`/`pressed` 背景=`optionSelected` + `Palette.Text` + 边框 `option`，未选中常态仍纯 `option` + 白字；失焦不适用不变；`TestAccentButtonHoverOwnAccentAndBorder` 覆盖明暗底色/边框/实际文字像素 | [130-accent-button-hover-own-accent-border.md](decisions/130-accent-button-hover-own-accent-border.md) |
| 131 | 设置页默认下载位置切换（系统“下载”/自定义文件夹） | `download.default_dir_mode`（`system`/`custom`）+ `custom_default_dir`；切回系统保留自定义路径，自定义目录校验绝对路径/创建/可写探针，`Store.Update` 写失败恢复缓存；`App.DefaultDownloadDir()` 统一供任务入队、浏览器封面、嗅探/动图/监控默认值与队列动态回退，页面显式目录优先；设置页下拉首次选择自定义自动开文件夹对话框、取消/失败回滚，新测试覆盖配置/交互/各入口且不访问公网 | [131-default-download-location-switch.md](decisions/131-default-download-location-switch.md) |
| 132 | 浏览器扩展设置三张卡片合并为一张 | `settingspage.viewBrowser` 用单张 `kit.Card`（Key `browser-settings-card`）包裹扩展开关、Chrome 扩展安装引导、本机组件诊断三组内容，内部 `rowDivider()` 分隔；保留子标题、所有按钮/文本/Key 与诊断修复行为；新增连续表面像素回归与截图目检 | [132-browser-settings-single-card.md](decisions/132-browser-settings-single-card.md) |
| 133 | 视频嗅探页标题上端与侧栏选中项齐平 | `sniffpage.View()` 在 `kit.PageStyle` 后覆盖 `s.PaddingTop(48)`（`headerTopPadding`）：页头行顶 48 DIP + 标题首行墨迹 6 DIP = 54 DIP，等于侧栏选中项盒顶 12+24+8+10=54 DIP；固定 48 兼容普通窗口（46 DIP 标题栏）与全屏，图标块顶 48 仍在拖动条下方 2 DIP；其余页 `PageStyle`/`PageTop` 不变；新增真实壳层像素对齐回归 | [133-sniff-header-title-align-sidebar.md](decisions/133-sniff-header-title-align-sidebar.md) |
| 134 | 全站页头统一为共享 PageHeader，徽标用监控页样式 | 新增 `kit.PageHeader`：44×44 R12 图标块 + 24 图标、12 间距、22 Bold 标题、2 间距、13 Muted 单行副标题，可选徽标槽与行末 Action（徽标位置由决策 135 修订为行末靠右）；`kit.StatusBadge` 用监控页白底/1px 描边/6 圆点/13 Medium Muted 文字，tone 驱动圆点色。八页全部接入；嗅探动态状态徽标（`sniff-status`）与监控计数（`monitor-count`）使用该样式；删除动图“GIF”与烧录/覆盖/提取“FFmpeg”徽标；队列刷新按钮仍在右侧、`settings-title` 保留；各页顶部起点/业务/Key 不变；新增 kit 像素/几何测试与八页真实壳层集成测试 | [134-unified-page-header-and-badges.md](decisions/134-unified-page-header-and-badges.md) |
| 135 | 页头徽标恢复行末靠右（修订 134） | `kit.PageHeader` 的 `Badge` 从标题行内移到文字列之后的行末右侧槽位（与 `Action` 同区，若并存则徽标在前、操作在后，行 Gap12）；嗅探动态状态（`sniff-status`）与监控任务计数（`monitor-count`）恢复靠右，仍为监控页 `StatusBadge` 样式；标题行只留标题；队列刷新按钮与无徽标页面不变；更新 kit 位置/像素回归并目检嗅探/监控页 | [135-page-header-badge-right.md](decisions/135-page-header-badge-right.md) |
| 136 | 所有页面页头与侧栏导航顶部齐平（修订 133/134） | 新增 `kit.PageHeaderTopPadding=48`，八页根容器统一 `s.PaddingTop(kit.PageHeaderTopPadding)`（嗅探本地常量删除；监控原 18/动图原 14/工具原 20/队列原 20/设置原 20 全部替换）；页头行顶 48 + 22 DIP 标题墨迹 6 = 54 DIP，等于侧栏导航顶部行盒顶 12+24+8+10=54；固定值兼容全屏，其他内边距/间距/徽标/业务/Key 不变；根包八页真实壳层测试逐页断言标题墨迹顶=侧栏导航顶 | [136-all-page-headers-flush-with-sidebar.md](decisions/136-all-page-headers-flush-with-sidebar.md) |
| 137 | 全页统一左右 24 DIP 页边距与 1000 DIP 居中内容宽度 | 新增 `kit.PageHorizontalPadding=24`、`kit.PageMaxWidth=1000`、`PageContent(gap, fill, body)`（全宽 Row 居中 + 最大 1000 Column；fill 供非滚动页撑满高度）；`PageStyle`/`PagePadding` 改用常量；八页正文统一接入（嗅探16/监控12/动图10/队列18/设置16+滚动/工具三页16+滚动）；动图 PaddingX20→24、队列28→24、监控/工具/设置保持24；删除工具本地 pageContent；1131 宽八页内容左缘 X=224，1440 宽居中 1000 列 X=320；更新 queue 宽屏网格测试与 kit 居中测试 | [137-uniform-page-insets-and-max-width.md](decisions/137-uniform-page-insets-and-max-width.md) |
| 138 | 下载设置拆分为默认下载位置、yt-dlp、aria2c 三张卡片 | `settingspage.viewDownload` 单卡改为三张 `kit.Card`（`download-default-card`/`download-ytdlp-card`/`download-aria2c-card`）：默认下载位置及目录显示、yt-dlp 并发分片数、aria2c 开关+连接数+缺失提示；小节标题与16 DIP卡间距保留，全部 Key/交互/回滚不变 | [138-split-download-settings-cards.md](decisions/138-split-download-settings-cards.md) |
| 139 | 日志同步输出到 stderr 控制台并清理日志面板残留 | `applog.New` 每条 `HH:MM:SS [级别] 消息` 同步写 `os.Stderr` 后再写 1MB×3 轮转文件（同旧仓 StreamHandler；控制台/文件失败互不影响，`Close` 后全部静默，`Nop` 全丢弃）；删除仅服务已移除 UI 日志面板的 `Entry`/`Subscribe`/订阅 goroutine/`Recent` 500 行缓存与 `kit.LogView` 及测试；GUI exe 从终端启动不自动附着控制台，与旧仓 `console=False` 一致 | [139-console-log-and-remove-log-panel-remnants.md](decisions/139-console-log-and-remove-log-panel-remnants.md) |
| 140 | 任务队列进行中卡片移除状态竖线并增加右侧封面 | 删除 4 DIP 左侧状态竖线，信息列 Row Gap14→18、Align Center；右侧新增最大 270×152、8 DIP 圆角封面（封面显示方式已由决策 141 修订为等比完整显示，不裁切），无图沿用灰底 VIDEO/MUSIC 占位；`View` 快照 Effect 为 Active+Completed 共用 `ensureThumb` 来源链，迟到 cover_url 可重试；`pruneThumbs` 在取消/移除后清状态、URL 与位图，迟到回写不再发布；已完成网格/命令条、队列行为与 Key 不变；新增布局/去竖线像素/占位/迟到封面/清理回归 | [140-active-queue-card-cover.md](decisions/140-active-queue-card-cover.md) |
| 141 | 进行中任务封面改为嗅探页式等比完整显示 | `activeCoverGeometryFor` 在 270×152 最大槽位内按图片原始比例取最大等比矩形，外框随图收紧（占位仍 270×152，16:9→270×151.875、4:3→约202.67×152、方形152×152、9:16→85.5×152、21:9→约270×115.71）；`Fit(ui.Contain)` 铺满同比例外框、8 DIP 圆角只作用图片，外层去掉背景/圆角/Clip；信息列自然扩展，已完成页/来源链/清理不变；5 种比例四边像素与几何回归 | [141-active-cover-contain-aspect.md](decisions/141-active-cover-contain-aspect.md) |
| 142 | 修复任务队列暂停：挂起/恢复 Windows 整棵进程树 | 根因是 PATH yt-dlp 经 scoop shim→真正 yt-dlp→PyInstaller 子进程三层，旧 Pause 只挂起 shim 主 PID，内层下载器仍输出进度；`proc.Running` 新增 `pauseMu/pauseState`，Pause 先冻根→Toolhelp32 递归枚举全部后代并逐个挂起→重复至稳定，保留句柄防 PID 复用，失败逆序回滚；Resume 逆序先子后根，Wait 尽早置 done并释放句柄，重复调用幂等；`Manager.setPaused` 失败回滚 Paused↔Running 并记录 `暂停失败`/`继续失败` 日志；真实 yt-dlp 探针三层树暂停无进度、恢复继续；新增 cmd→ping、遍历、真实 Manager 树与失败回滚测试 | [142-queue-pause-process-tree.md](decisions/142-queue-pause-process-tree.md) |
| 143 | yt-dlp 与 ffmpeg 任务日志默认镜像到控制台 | `proc.Command.Tee io.Writer`：读取协程把合并 stdout/stderr 行同时写 `Tee` 与原 `onLine`，`\r` 进度拆行、全局锁防交错、写失败忽略；`download.RunArgs`、`media.RunFFmpeg`/Burn/Replace/Extract、`gifconv.runStreaming`、`subtitle.procRunner.Run` 默认 `Tee: os.Stderr`；`RunFFmpegCaptured`、探测、`-J` JSON、`gifconv.captureText` 不镜像；任务日志/进度解析/退出码不变；`TestTeeMirrorsMergedOutput`、`TestTeeSplitsCarriageReturnProgress` 与真实 yt-dlp/ffmpeg 探针通过 | [143-console-task-logs.md](decisions/143-console-task-logs.md) |
| 144 | 安装包核心恢复内置 aria2c | 旧仓发行流程固定下载 aria2c 1.37.0 并随 tools 一并安装；新仓抓取脚本补固定 URL/SHA-256（67d015…9b288）、解压只取 aria2c.exe 到 payload，build-installer 强制 Require-File，NSIS 核心段始终写入 tools\aria2c 并随核心程序更新，完整/精简/自定义/静默均包含；组件页与升级说明更新；README、第三方声明/许可原文、交付文档同步；真实抓取校验与 NSIS 3.13 编译、安装器内容及解出二进制可运行验证 | [144-bundle-aria2c-in-installer.md](decisions/144-bundle-aria2c-in-installer.md) |
| 旧 01–73 | 旧版行为决策（迁移参考） | 详见适用性矩阵；行为参考不等于当前实现已逐项对齐，具体以代码/交付说明为准 | [README.md](decisions/README.md) |

## 迁移说明

- 旧仓 `AGENTS.md` 的通用工程守则（先读文档/现有代码、理解调用链、最小正确改动、尊重已记录决策、验证第三方行为、考虑失败/取消/关闭路径、避免过度设计、非平凡改动先说明方案与风险、改后验证）已并入新仓 `AGENTS.md`。
- 旧仓 `docs/DEVELOPMENT.md` 的行为/子进程/取消/metadata/版本/发布等适用规则已适配进本文；旧仓 Python/Qt 专属章节未迁移。迁移来源：`D:/VideoToolBox/AGENTS.md`、`D:/VideoToolBox/docs/DEVELOPMENT.md`、`D:/VideoToolBox/docs/decisions/`（只读，2026-12-20）。
- 新仓文档以本文件、`docs/decisions/`、`docs/migration-spec.md`、`docs/DELIVERY.md`、`docs/MANUAL_FOLLOWUPS.md` 为准；历史审计报告中的旧 D 编号映射为 Dn → 决策 73+n。
