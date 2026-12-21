# 新仓与旧仓功能差异清单（Feature Parity Checklist）

> 核对日期：2026-12-20
> 新仓基线：D:/project/sookit-mygo，分支 feat/mygo-native-rewrite，提交 69f7561（build.261220.10）
> 旧仓基线：D:/VideoToolBox，提交 474b574（严格只读，仅作对照）
> 性质：只读核对后的差异记录与待办清单，不代表已实现修复；外部公网链路（YouTube/X 反爬、真实 UAC、真实 NSIS 安装）未在本次核对中重新实测。
> 2026-12-21 更新（本轮）：用户要求不中途确认完成全部 P1/P2。D-03/D-04（决策 113）、D-06（114）、D-07（115）、D-08（116）、D-10/D-11（117）、D-12 与 B-01～B-07（118）已完成并核对；D-01/D-02（107/108）、D-09（109）、D-05（110→111）此前已完成。保留的格式边界与框架动作按钮限制见各条及 DELIVERY/MANUAL_FOLLOWUPS。
> 关联文档：docs/DELIVERY.md（已交付能力与已知限制）、docs/MANUAL_FOLLOWUPS.md（人工步骤）、docs/research/old-repo-spec.md（旧仓规格）、docs/decisions/（新仓实现决策）。

## 0. 状态与优先级

- **缺口**：旧仓存在的用户功能，新仓当前用户路径不可用。
- **缩水**：功能仍在，但能力、反馈或自动流程比旧仓少。
- **行为差异**：语义或交互不同，可能是有意改进，也可能是兼容缺口，需要确认。
- **增强**：新仓比旧仓多出的能力，不属于回归。
- **格式边界**：受 MyGo 解码能力或实现选择限制的已知边界。

优先级按用户影响与修复收益排序：**P0** 建议优先补齐；**P1** 对完整体验有明显影响；**P2** 低风险、交互细节或有意差异（可保留但应记录结论）。

## 1. 总览

| 编号 | 领域 | 差异摘要 | 类型 | 优先级 | 建议 |
|---|---|---|---|---|---|
| D-01 | 浏览器桥接 | 扩展直推 sniff / parse_gif / monitor 未接页面，返回未接入回执 | 缺口 | P0 | ✅ 已修复（107） |
| D-02 | 浏览器下载 | download_best 忽略页面保存目录与增强嗅探开关，X 无已知封面时不补抓迟到封面，不预检 yt-dlp | 缩水 | P0 | ✅ 已修复（108） |
| D-03 | 直播监控 | 监控卡片无旧封面；下载完成后不自动保存 标题_cover.jpg | 缩水 | P1 | ✅ 已实现（113） |
| D-04 | 直播监控 | 队列下载失败后不清理失败项、不自动按间隔重启监控 | 缩水 | P1 | ✅ 已实现（113） |
| D-05 | 自动更新 | 无启动/周期检查、更新通知、忽略版本、下载与安装入口 | 缩水 | P0 | ✅ 已实现（111：User-confirmed UAC helper + 自维护 NSIS） |
| D-06 | 组件更新 | yt-dlp/Deno 更新不再启动独立提权更新器，无自动 UAC、无更新器取消窗口 | 缩水 | P1 | ✅ 已实现（114：同 exe 提权助手 + 取消） |
| D-07 | 文件输入 | 旧版全局文件拖放填入路径未实现 | 缺口 | P1 | ✅ 已实现（115） |
| D-08 | 视频嗅探 | 嗅探进行中无法手动停止，只能等 60 秒超时或退出 | 缩水 | P1 | ✅ 已实现（116） |
| D-09 | 动图下载 | 解析成功/失败/未找到动图不再发系统通知（仅页面内提示） | 缩水 | P2 | ✅ 已修复（109） |
| D-10 | 系统通知 | 任务完成通知无“打开文件夹”动作；多数通知点击只唤出主窗或队列，不跳对应页面 | 行为差异/缩水 | P2 | ✅ 已改进（117；MyGo 无动作按钮已记录，完成点击合并切队列+打开目录） |
| D-11 | 浏览器桥接 | status 回执的 dark 恒为 false，不反映实际深色主题 | 缩水 | P2 | ✅ 已实现（117） |
| D-12 | 封面格式 | 新仓解码以 PNG/JPEG/GIF 为主，旧 Qt 可显示的 WEBP 等封面可能失败或显示占位 | 格式边界 | P2 | ✅ 已记录边界（118，保留 PNG/JPEG/GIF，显式占位/测试） |
| D-13 | 浏览器桥接 | 源码模式缺少生成 host/清单/source-launch.json 的入口，全新检出诊断为组件不完整且不提供“修复” | 缺口 | P1 | ✅ 已修复（122，源码自动准备 + `go run` 启动配置） |
| B-01 | 关闭确认 | 新仓 WAITING/PAUSED 也拦截关闭，旧仓仅 RUNNING | 行为差异 | P2 | ✅ 保留并记录（118） |
| B-02 | 完成动作 | 新仓在整个队列清空后触发，新任务会取消挂起退出；旧仓每个任务结束即触发 | 行为差异 | P2 | ✅ 保留并记录（118） |
| B-03 | 单实例 | 非静默重复启动新仓唤出已有主窗；旧仓弹“已在运行，请勿重复启动” | 行为差异 | P2 | ✅ 保留并记录（118） |
| B-04 | 托盘 | 新仓左键弹菜单；旧仓双击切换显隐、右键弹菜单 | 行为差异 | P2 | ✅ 保留框架限制记录（118） |
| B-05 | 动图参数 | 新仓自定义参数为“取消/确定”弹窗；旧仓浮层点外部即提交，非法时回退原档位并警告 | 交互差异 | P2 | ✅ 保留并记录（118） |
| B-06 | 启动 | 新仓无旧版 SplashScreen | UI 差异 | P2 | ✅ 保留并记录（118） |
| B-07 | 界面/诊断 | 去掉每页日志区、自定义标题栏、现代主题与响应式页面；属于用户明确要求或已记录决策 | 有意差异 | P2 | 保留 |
| E-01 | 字幕烧录 | 新仓新增软编码 x265 / NVIDIA NVENC 切换；旧仓固定 software x265 | 增强 | — | 保留 |
| E-02 | 工具页 | 新仓新增输出目录“浏览”按钮和输出路径不得覆盖输入文件的预检 | 增强 | — | 保留 |
| E-03 | 工具页 | 新仓新增拖放本地文件到输入框时的主题色目标高亮（失焦窗口保持真实强调色） | 增强 | — | 已实现（119） |

## 2. 功能缺口与缩水明细（D 系列）

### D-01 浏览器扩展直推：sniff / parse_gif / monitor 未接通（P0，缺口）

- **旧仓**：扩展的“嗅探视频”“解析动图”“加入直播监控”分别调用页面方法，切换对应页并开始操作；忙时返回“正在嗅探其他请求，请完成后再试”，缺 yt-dlp 时返回明确错误；成功后通过页面流程和通知反馈。
- **新仓**：desktop_browser.go 的 handleBrowserRequest 中，status / activate 已接，download_best / download_cover 已接；sniff / parse_gif / monitor 统一返回“此版本的浏览器直推 … 尚未接入页面，请在 Sookit 对应页面粘贴链接”。设置页仍完整管理扩展与宿主。
- **影响**：Chrome 扩展的主菜单前三个直推动作不可用，只能手动到对应页粘贴链接；扩展看似已安装但功能不完整。
- **验收标准**：
  - [x] 扩展触发 sniff：嗅探页填入 URL 并开始嗅探，忙碌时返回与旧仓一致的失败回执，缺 yt-dlp 时预检拒绝。（2026-12-21 完成）
  - [x] 扩展触发 parse_gif：切换并开始解析动图页，回执为已开始；在途解析按旧仓 supersede（取消旧代次、重新开始），不是报忙。（2026-12-21 完成）
  - [x] 解析结果/失败按 D-09 通知：已于 2026-12-21 由决策 109 完成（成功含数量摘要、失败/超时、未找到动图，点击回 gif 页）。
  - [x] 扩展触发 monitor：按视频 ID 去重，已存在返回 duplicate 回执；成功添加到监控列表并开始首次嗅探；缺 yt-dlp 返回明确错误。（2026-12-21 完成）
  - [x] 三项均受浏览器扩展开关拦截，status / activate 仍不受总闸限制；自动化/单测覆盖成功、重复、忙碌、缺依赖、总闸关闭。（2026-12-21 完成）
- **2026-12-21 实现（决策 107）**：`callOnUI` 把三个动作投到 UI goroutine 调用页面入口；仅成功后 `host.Go` 切页，不 showMain；总闸判断不变。测试见 `desktop_browser_direct_test.go`。
- **证据位置**：新仓 desktop_browser.go（handleBrowserRequest）；旧仓规格 docs/research/old-repo-spec.md §5.4；旧仓 src/sookit/pages/{youtube_page,gif_page,monitor_page}.py 的 from_browser 方法。

### D-02 浏览器 download_best 的目录、增强嗅探、迟到封面与预检（P0，缩水）

- **旧仓**：
  - 输出目录取嗅探页当前保存目录（read_path(self.out_dir)），空才默认下载目录。
  - remote 取自嗅探页“增强嗅探 (使用 ejs)”复选框。
  - 无 yt-dlp 时立即返回“Sookit 尚未安装 yt-dlp，请到设置页下载安装”，不入队。
  - X 链接且无已知封面 URL 时，后台 fetch_x_poster_url 成功后调用 update_task_cover_url 回写任务封面（活动或已完成任务都可更新并持久化）。
  - 入队格式 bestvideo*+bestaudio/best，额外参数 --ignore-config --no-playlist，标题/频道/时长/封面元数据按旧契约收集。
- **新仓**：desktop_browser.go 的 browserDownloadBest 调用 app.EnqueueYTDLP 时 OutputDir 留空（固定默认 DownloadsDir），Remote 未传（零值 false），ExtraArgs 有 --ignore-config --no-playlist，格式为 BestVideoFormat；没有 yt-dlp 预检；只从 video_metadata.CoverURL 或 YouTube 缩略图取封面，没有 X poster 后台补抓与 UpdateCoverURL 回写。
- **影响**：从浏览器发起的“最佳画质下载”保存位置可能不符合用户的嗅探页设置；增强嗅探开关失效；X 视频可能没有封面；缺 yt-dlp 时返回“已加入队列”而随后任务失败，反馈滞后。
- **验收标准**：
  - [x] 浏览器 download_best 与嗅探页共享保存目录；用户改保存目录后立即生效（空目录回退默认）。（2026-12-21 完成）
  - [x] 浏览器 download_best 使用的 remote/ejs 设置与嗅探页增强嗅探开关一致（读取同一信号，不另存配置）。（2026-12-21 完成）
  - [x] 缺 yt-dlp 时同步返回明确错误，不创建任务、不出现“已加入队列”假成功。（2026-12-21 完成）
  - [x] X 状态链接无已知封面时，后台解析 poster 成功后主动更新任务 cover_url；任务已完成时同样写回 completed_tasks 并刷新完成卡片缩略图重试；失败/取消不残留任务或 goroutine。（2026-12-21 完成；完成页迟到缩略图重试沿用既有测试）
- **2026-12-21 实现（决策 108）**：`browserDownloadBest` 预检 yt-dlp，经 `BrowserDownloadSettings` 读取嗅探页 `resolveOutDir()` 与 remote 开关并传入 `DownloadRequest`；X 无已知封面走 `startLateXPoster`（bgCtx + 20s，成功后 `Queue.UpdateCoverURL` 活动/已完成任务并持久化）。测试见 `desktop_browser_direct_test.go`。
- **证据位置**：新仓 desktop_browser.go（browserDownloadBest）、internal/app/tasks.go（EnqueueYTDLP）、internal/sniff（FetchXPosterURL / BuildThumbnails）；旧仓规格 §5.4；旧仓 src/sookit/core/browser_downloads.py 与 youtube_page.download_from_browser。

### D-03 直播监控缺封面与完成后自动封面文件（P1，缩水）

- **旧仓**：监控卡片展示封面；下载任务完成后在后台用 get_thumbnails_list(url) 取首档，保存到输出目录的 safe_title_cover.jpg（safe_title 只保留字母数字与空格及 _-.,()[]，其余剔除），日志记录“封面已自动下载”。
- **新仓**：monitorpage 的卡片状态/文本/进度/错误/重试等已实现，但卡片无封面图像字段；下载提交时 metadata 带 cover_url（YouTube），完成后没有额外保存标题_cover.jpg 的逻辑；仅当后续打开已完成页时由 completed 缩略图链按 cover_url/缓存显示，不会在输出目录生成独立封面文件。
- **影响**：监控界面视觉信息减少；依赖旧版自动封面文件的下游流程找不到文件。
- **验收标准**：
   - [x] 监控卡片在嗅探/添加成功后加载并显示封面；加载失败有明确占位，不阻塞轮询与 UI。（2026-12-21 决策 113）
   - [x] 下载完成后若存在可用封面源，自动在 out_dir 生成 safe_title_cover.jpg（命名、重名与失败策略需先对照旧仓）；不占任务队列执行槽，不阻塞卡片状态更新。（2026-12-21 决策 113）
   - [x] 取消/删除卡片/退出时取消封面任务；迟到结果不写已移除卡片或错误目录；测试覆盖文件夹料与失败路径。（2026-12-21 决策 113）
- **证据位置**：新仓 internal/ui/pages/monitorpage/{page,worker,model,actions}.go；旧仓规格 §1.2 与 §4.5；旧仓 src/sookit/pages/monitor_page.py 的 CoverWorker 调用链。

### D-04 监控失败后不自动重启轮询（P1，缩水）

- **旧仓**：队列 task_failed 后清除 queue_task_id，移除 FAILED 队列任务，卡片置“等待重试”，启动新的 MonitorWorker 在下个轮询间隔后重新检测；下载失败自动重试，无次数上限。
- **新仓**：队列事件把卡片状态置为“失败”并保留错误，停止后续监控；不会自动移除失败任务或重启轮询，用户需要手动重新添加/操作。
- **影响**：夜间/无人值守监控在一次网络抖动或下载失败后停止工作，需要人工介入。
- **验收标准**：
   - [x] 下载失败后按旧仓语义进入“等待重试”，在配置的轮询间隔后重新检测；测试覆盖失败后再次 live/was_live 触发下载。（2026-12-21 决策 113）
   - [x] FAILED 记录处理与旧仓一致（从活动队列清理，避免累积）；与队列并发计数、关闭确认、状态徽标一致。（2026-12-21 决策 113）
   - [x] 用户删除卡片或改设置/退出时正确取消重试定时器，无 goroutine/子进程残留；建议保留可配置上限或明确无上限，但需与旧仓差异写入决策。（无上限保留，决策 113）
- **证据位置**：新仓 internal/ui/pages/monitorpage/worker.go（onQueueEvent / applyQueueSnapshot / submitDownload）；旧仓规格 §1.2、§4.5；旧仓 src/sookit/pages/monitor_page.py 的 _on_download_failed。

### D-05 自更新体系缩水（P0，缩水）— ✅ 已实现（2026-12-21，决策 111 部分取代 110）

- **旧仓**：2 秒首查，之后约 4 小时（±15% 抖动，失败 5m 指数退避封顶 1h）；同时查 Sookit/PATH yt-dlp/tools yt-dlp+Deno；设置/导航红点、更新提示条、忽略版本、系统通知；更新下载进度/取消/安装器（旧独立 updater.exe 提权）。
- **新仓（决策 111）**：
  - 普通权限主进程（未注册 MyGo updater 插件窗口）：设置页“检查 Sookit 更新”+自动检查 watcher（2s 首查、4h±15%、失败 5m→1h），结果驱动“发现新版本/已是最新/失败/已忽略”；提供“打开 Release 页面”“忽略此版本”，ignore_version 仅用户点击写入；自动检查发现新版本时经 app.Notify 通知（同版本每会话仅首次，点击设置页）。
  - “下载并安装更新”（用户确认）才经 ShellExecute runas 启动同 exe `--sookit-update-helper`，UAC 只用于提权 helper；helper 调用 MyGo `Updater.Check()/Update.Install()` 做签名校验、差量/全量下载、原子替换、.mygo-files 清理和首次启动回滚。状态文件回报 starting/checking/downloading/installing/done/failed/cancelled 与百分比，设置页显示进度并可写取消标记；成功后普通权限主进程 App.Relaunch()。40min helper 超时。没有自动下载/自动安装（安装必须点击确认）。
  - 自维护 NSIS（packaging/installer/installer.nsi + scripts/build-installer.ps1）：默认 Program Files\Sookit、管理员、可改目录（末级规范 Sookit）、核心必选（含 aria2c）+ FFmpeg+ffprobe / yt-dlp+Deno 可选组件、完整/精简/自定义预设、开始菜单/桌面快捷方式、HKLM 卸载登记、.mygo-files；已存在可选组件不覆盖（不降级）；旧 HKCU per-user 安装提示先卸载不自动删；卸载自定义页两个默认不勾分别删除 %APPDATA%\Sookit / %LOCALAPPDATA%\Sookit（/S 默认不删）。
  - 组件不入库：FFmpeg 8.1.1 与 aria2c 1.37.0 固定 SHA-256；aria2c 始终装入核心；yt-dlp/Deno 每次查询 GitHub latest release 并用 API SHA-256 digest 校验（下载/哈希失败中止构建）；安装到 $INSTDIR\tools 不加入 .mygo-files。
  - 发布：go tool mygo build -skip-installer（仍产 MyGo 签名更新归档/manifest，-upload 上传）；该构建不产 MyGo 安装器。CI 安装 NSIS 后跑 build-installer.ps1 并上传自有安装器+sha256；release.yml 在明确授权后才建 draft Release/上传/人工 Publish。
  - **仍未对齐/边界**：没有旧版常驻更新提示条/导航红点（设置页结果+通知替代）；没有旧独立 updater.exe 窗口，改为设置页进度+取消；无 Authenticode；真实 Program Files/UAC/旧 per-user 迁移/卸载复选框与真实 Release 更新/回滚需人工真机验证。
- **验收**：
  - [x] 启动/周期检查+退避抖动：Sookit self watch + 工具 watcher 均为 2s→4h±15%/失败 5m→1h；手动检查始终可用。
  - [x] 手动/自动消息统一更新设置页状态（aboutLatest/aboutIgnored/aboutResult/selfUpdateJob/工具 ytNotice）。
  - [x] 打开 Release 页面与忽略版本；ignore_version 仅由用户按钮写入。
  - [x] 不伪造无签名自动安装：MyGo Ed25519 公钥入 mygo.json，helper 使用构建注入的源/公钥，验签/回滚由 MyGo 核心负责；用户进入 UAC 确认。
  - [x] 通知受 app.Notify 门控，点击 ShowPage("settings")；自动检查版本去重。
  - [x] 下载/安装按钮+进度+取消（状态文件/取消标记），helper 成功后普通权限主进程重启。
  - [x] 自维护 NSIS Program Files/自定义组件/可选删 APPDATA 与 LOCALAPPDATA/安装 .mygo-files/保留既有组件。
  - [ ] 真实 UAC 提权更新、Program Files 安装卸载、旧 MyGo per-user HKCU 提示、真实 Release 验签/回滚端到端待人工/授权。
- **证据位置**：settingspage/{selfupdate.go,page.go,deps.go,selfupdate_test.go,deps_test.go}、internal/update/{selfupdate_status.go,selfupdate_helper_windows.go,selfupdate_status_test.go,selfupdate_helper_windows_test.go,watch.go}、main.go、desktop.go、packaging/installer/installer.nsi、scripts/{build-installer.ps1,fetch-installer-components.ps1,build-release.ps1}、.github/workflows/{ci,release}.yml、docs/decisions/111-*；旧仓规格 §1.8/§6.1。
- **2026-12-21 实现**：见决策 111；测试全量通过（详见 progress/DELIVERY）；未升版、未 push、未打 tag、未发布。测试覆盖 state 文件/helper 标志/手动安装流程/自动通知去重。真实系统级验证见 MANUAL_FOLLOWUPS §2。

### D-06 yt-dlp / Deno 更新不再独立提权与取消（P1，缩水）

- **旧仓**：调用 launch_ytdlp_updater 通过 ShellExecute runas 启动同目录 updater.exe --ytdlp-updater-gui；独立窗口显示进度、支持取消，结果回传；权限不足时自动 UAC 提权。
- **新仓**：设置页 toolsDownloadWorker 在当前进程内直接下载并解压/替换；目录不可写时返回 ErrNeedsElevation，仅提示“以管理员身份运行 Sookit 后重试，或手动前往 GitHub 下载”；下载过程没有取消按钮，无法中断进行中的更新。
- **影响**：安装在 Program Files 等只读目录的用户不能一键更新，需重启提权；更新耗时无法取消。
- **验收标准**：
   - [x] 明确选择：实现内置 UAC 提权重试/独立提权助手，或在界面显著说明并人工验证管理员运行流程。（决策 114：同 exe `--sookit-tools-update-helper`）
   - [x] 下载/更新提供可取消上下文与按钮；取消时清理临时文件，不破坏旧版本可执行文件。（2026-12-21 决策 114）
   - [x] 失败/取消/部分更新（yt-dlp 成功 Deno 失败）状态与错误可读；不残留子进程或半解压目录。（2026-12-21 决策 114）
- **证据位置**：新仓 internal/ui/pages/settingspage/deps.go（onYtButton、toolsDownloadWorker、finishToolsDownload）、internal/update/tools_download.go；旧仓规格 §1.8、§6.3；旧仓 src/sookit/ytdlp_utils.py 与 updater.py。

### D-07 文件拖放填入路径未实现（P1，缺口）

- **旧仓**：PageBase 全局处理含文件 URL 的拖放：优先写入页面声明的 _drop_target（如音频提取视频输入），否则写入获得焦点的 LineEdit，否则写入鼠标下的 LineEdit；支持本地文件路径填入。
- **新仓**：未检索到 OnFileDrop、WM_DROPFILES 或等价拖放处理；工具页/嗅探/动图等输入依赖手动粘贴或“浏览”。MyGo beta.14 已提供 OnFileDrop / OnFileDrop 回调能力，但页面尚未接入。
- **影响**：音频提取、字幕烧录、音频覆盖等文件选择效率下降，与旧版操作习惯不一致。
- **验收标准**：
   - [x] 工具页拖入视频/字幕/音频文件可填入对应输入框；多个文件时行为与旧仓/产品约定一致。（取首个路径，决策 115）
   - [x] 嗅探/直播/动图 URL 输入或适用文本框支持拖放文本/URL；拖入不支持的类型给出清晰提示且不崩溃。（决策 115）
   - [x] 拖放路径经过现有输入清洗与输出覆盖预检；无 UI 线程阻塞；MyGo 自动化或单测覆盖优先 _drop_target 与焦点输入框。（决策 115）
- **证据位置**：新仓 internal/ui/pages/（无 OnFileDrop 使用）、internal/ui/kit/components.go；MyGo content.go / ui OnFileDrop 支持；旧仓规格 §1.6 通用拖放说明；旧仓 PageBase。

### D-08 嗅探进行中不能手动停止（P1，缩水）

- **旧仓**：嗅探按钮运行中显示“停止嗅探”，点击可停止 worker、作废请求、复位按钮并清空/保留相应状态；超时 60 秒同样提示并可重试。
- **新仓**：startSniff 在 sniffing 为真时直接 return，页面按钮禁用并显示“嗅探中…”，没有用户可点击的停止按钮；只能等 60 秒 context 超时或应用退出时 Stop()。嗅探失败/成功后的迟到来由代次校验丢弃。
- **影响**：用户输错链接或网络卡住时无法立即取消或重试，只能等最长 60 秒。
- **验收标准**：
   - [x] 嗅探中按钮可切换为“停止嗅探”；点击取消当前 sniff context、终止 yt-dlp 进程树、复位 ui 状态并允许立即重新嗅探。（决策 116）
   - [x] 取消不覆盖旧结果、不误报失败通知；与封面加载/兜底取消解耦，不取消已完成的封面缓存。（决策 116）
   - [x] 自动化测试覆盖运行中取消、立即重嗅探、迟到结果丢弃；关闭/退出仍能取消。（决策 116）
- **证据位置**：新仓 internal/ui/pages/sniffpage/actions.go（startSniff/finishSniff）、page.go（sniff-button 禁用）；旧仓规格 §1.1；旧仓 src/sookit/pages/youtube_page.py do_sniff/stop_sniff。

### D-09 动图解析结果系统通知缺失（P2，缩水）— ✅ 已实现（2026-12-21，决策 109）

- **旧仓**：解析成功、解析失败、未找到动图/视频、推文只含图片等结果都有系统通知（解析成功通知含动图/视频数量）；通知点击可跳转对应页面。
- **新仓**：finishParse 只更新页面内 alert/status/日志；成功解析后的系统通知未发。现有通知主要是任务完成、失败，以及下载页的“GIF 转换完成”（另有通用队列任务完成通知）。
- **影响**：动图页后台解析结果不弹通知，与其他页面的通知体验不一致。
- **验收标准**：
  - [x] 解析成功（含数量摘要）、解析失败/超时、未找到动图均按旧仓语义发通知，并受 toast 开关与焦点门控约束。（2026-12-21 完成）
  - [x] 通知点击跳转动图页；取消旧解析不触发通知。（2026-12-21 完成）
  - [x] 测试注入 Notify 捕获标题/正文/数量；避免与通用任务完成通知重复轰炸。（2026-12-21 完成）
- **证据位置**：新仓 internal/ui/pages/gifpage/actions.go（finishParse、download 完成通知）；旧仓规格 §1.3；旧仓 gif_page.py 解析完成/失败通知调用。
- **2026-12-21 实现（决策 109）**：`finishParse` 三个结果分支调用 `notifyParseResult` → `app.Notify`（沿用 toast 开关 + 窗口焦点门控）；成功 body=推文标题/URL + `共解析到 N 个动图、M 个视频`（无视频时只写动图），未找到动图 headline `未找到动图` + `该链接没有动图或视频（推文只含图片）`，失败 headline `解析失败` + URL + 错误（200 字+省略号，超时文案 `解析超时，请稍后重试`）；点击经 `App.ShowPage("gif")`/`Hooks.ShowPage` 回动图页。测试 `internal/ui/pages/gifpage/notify_test.go` 6 项 + `desktop_notify_test.go` 2 项；被取代/Stop 的旧解析不通知，下载完成通知不重复发解析通知。

### D-10 系统通知动作与点击路由简化（P2，行为差异/缩水）

- **旧仓**：任务完成 Toast 带“打开文件夹”按钮；任务完成/失败点击跳队列页；嗅探/监控/动图结果通知跳对应页面；封面下载完成点击回视频页面；更新通知跳设置页。
- **新仓**：桌面 notify 用 mygo.NewNotification 标准通知，无自定义动作按钮；任务完成/失败点击跳队列页；封面下载完成点击打开文件夹；嗅探/监控/动图页调用 app.Notify(..., nil) 多数只唤出主窗口不切换页面；更新通知不存在（见 D-05）。
- **影响**：通知只能作为提醒，不能直接执行“打开文件夹”或跳到具体页面；这是 MyGo beta.14 原生通知能力限制 + 新仓路由未细化共同结果。
- **验收标准**：
   - [x] 核查 MyGo 通知是否支持动作按钮/点击回调扩展；不支持时在文档明确并考虑任务完成通知点击提供文件夹跳转路径。（决策 117：无按钮扩展；完成点击切队列已完成并打开输出目录）
   - [x] 页面级通知带目标页（sniff/monitor/gif/settings/queue）路由，点击后 showMain 并切到目标页。（决策 117；任务通知切队列并选进行中/已完成标签）
   - [x] 保持开关与焦点门控；通知 ID/去重不跨任务误覆盖。（既有门控/递增 ID 保留，决策 117）
- **证据位置**：新仓 desktop.go（notify、onQueueEvent）、internal/app/app.go（Hooks.Notify）、各页面 notify 调用；旧仓规格 §1.0、§1.1、§1.2、§1.3、§6.1。
- **2026-12-21 更新**：动图解析结果通知已通过决策 109 带 gif 目标页路由（新增通用 Hooks.ShowPage）；本项其余页面级通知路由/动作按钮仍待处理。

### D-11 浏览器 status.dark 恒为 false（P2，缩水）

- **旧仓**：status 回执中 dark 为 qfw.isDarkTheme() 的真实深浅状态，扩展据此调整菜单/按钮外观。
- **新仓**：desktop_browser.go 的 status 分支返回 dark: false 固定值；主题模式/主题颜色实时状态未映射到浏览器桥。
- **影响**：深色主题下扩展侧界面可能配色不一致（若扩展消费 dark 字段）。
- **验收标准**：
   - [x] 读取应用当前主题来源/实际解析后的深色状态，返回真实 dark；切换主题后无需重启即可得到更新值。（2026-12-21 决策 117）
   - [x] 单测覆盖 light/dark/system 解析结果；status 仍不受总闸限制。（2026-12-21 决策 117）
- **证据位置**：新仓 desktop_browser.go（handleBrowserRequest status）、desktop.go / kit 主题状态；旧仓规格 §5.4；旧仓 main_window.handle_browser_request。

### D-12 封面解码格式边界（P2，格式边界）

- **旧仓**：Qt QImage/QPixmap 除 PNG/JPEG 外可加载 WEBP 等；旧封面兜底还会按魔数识别 WEBP/AVIF/HEIF/JPEG XL/TIFF/BMP/ICO 等并报告不可解码格式。
- **新仓**：ui.DecodeBitmap 支持范围以 MyGo beta.14 为准（当前实测/文档主要为 PNG/JPEG/GIF）；完成卡片缩略图链后台用 stdlib image.DecodeConfig 初筛 PNG/JPEG/GIF； sniff 封面兜底对不可解码 WEBP 按魔数报“yt-dlp 产物无法解码（WEBP）”并显示占位；动图页远程封面同样可能显示“封面无法解码/加载失败”。
- **影响**：依赖 WebP/AVIF 等远程封面的条目在旧版能显示，新仓显示占位/失败；核心下载与转换不受影响。
- **验收标准**：
   - [x] 产品确认是否必须支持 WebP/AVIF 缩略图；若需要，在 MyGo 允许的解码路径内引入受限解码并加格式/内存上限测试。（决策 118：本轮不扩展，保留纯 Go PNG/JPEG/GIF）
   - [x] 若保留边界，在 README/DELIVERY/设置/提示中一致说明；失败不崩溃、不阻塞队列和封面下载。（2026-12-21 决策 118）
   - [x] 回归测试覆盖未知格式魔数诊断、占位显示、迟到封面重试与缓存清理。（决策 118；新增监控卡片 WEBP 占位测试，保留其余既有回归）
- **证据位置**：新仓 internal/ui/pages/sniffpage/{page,actions,cover_fallback.go}、queuepage/page.go（decodableCover/ensureThumb）、gifpage/actions.go；internal/ui/image.go；DELIVERY §7.12；旧仓规格 §1.1、§1.3；旧仓 cover_image.py / gif_page.py。

### D-13 源码模式浏览器桥接产物缺失且无法修复（P1，缺口）— ✅ 已修复（2026-12-21，决策 122）

- **旧仓**：源码开发手动运行 `scripts/register_browser_bridge.py`，由 PyInstaller 在 `build/browser-bridge/` 生成冻结 host、清单和 `source-launch.json`；启动命令为 `[sys.executable, "-m", "sookit", "--silent"]` 直接运行源码，并写 HKCU 注册项。
- **新仓（修复前）**：只有打包态 `ensurePackagedBrowserManifest` 与已完整产物的注册修复/旧 host 重建；没有脚本或生产代码生成 `build/browser-bridge/` 产物。全新源码布局清单与启动配置缺失，被诊断为组件不完整，`CanRepair=false`，界面仅有“重新检查”；HKCU 若仍指向旧 Program Files 安装则同时报冲突。
- **修复**：新增 `browser.PrepareSourceBridge`（构建 native host、写 `source-launch.json` 的 `go run . --silent` 配置与清单）、`cmd/browser-bridge` 和 `scripts/register_browser_bridge.ps1`；源码布局扩展完整且仅生成产物缺失/损坏时 `CanRepair=true`，`Repair` 自动准备后探测/按需重建再写 HKCU；扩展损坏或打包布局仍不可自动生成。
- **验收标准**：
   - [x] 源码布局缺产物时诊断可修复；点击“修复”自动生成并注册，复查正常后提示“修复成功”。（2026-12-21，决策 122）
   - [x] 启动配置使用解析后的绝对 `go.exe` 与 `run . --silent`、cwd=源码根；构建失败、Go 缺失或未产出宿主时不写清单或启动配置，任何准备失败都不探测、不写注册表。（2026-12-21，决策 122 单测）
   - [x] 扩展文件损坏与打包布局缺产物仍不提供自动修复，不探测、不写注册表。（2026-12-21，决策 122 单测）
- **证据位置**：新仓 internal/browser/{repair,diagnostics}.go、source_bridge_test.go、cmd/browser-bridge/main.go、scripts/register_browser_bridge.ps1、docs/decisions/122-source-bridge-auto-prepare.md；旧仓 scripts/register_browser_bridge.py、docs/decisions/70-browser-bridge-repair.md、73-browser-host-rebuild.md。

## 3. 行为与交互差异（B 系列，需确认或保留记录）

### B-01 关闭确认覆盖 WAITING / PAUSED（P2，行为差异）

- **旧仓**：只有 RUNNING 任务拦截关闭。
- **新仓**：pendingTaskCount 同时统计 RUNNING、WAITING、PAUSED；FAILED 不统计。关闭文案改为“取消所有进行中或等待中的任务”。
- **评估**：新仓更保守，避免等待/暂停任务被无意丢弃；符合“不丢任务/不静默丢数据”目标。
- **建议**：保留；若用户明确要求完全复刻旧仓仅 RUNNING，再按决策修改文案与测试。
- **证据**：desktop.go onClose/pendingTaskCount/hasRunningTasks；pending_tasks_test.go；旧仓规格 §1.0、§4.2。

### B-02 task_complete_action 触发时机与取消规则（P2，行为差异）

- **旧仓**：每个任务完成（含监控 worker）后触发；动作 1 为 2 秒后退出；动作 2 弹关机确认后 shutdown /s /t 20；新任务是否能取消旧定时器未作为硬契约。
- **新仓**：只有整个队列无 pending 任务（RUNNING/WAITING/PAUSED 均 0）后才触发；新任务开始、任务活跃或 quitting 会取消挂起退出；动作 2 仅在队列清空后询问一次“关机确认”，确认后再次复检。
- **评估**：避免多任务批次中第一个任务完成就关机或退出；属有意的安全改进。
- **建议**：保留并同步到 DELIVERY/决策；若产品需要“按单个任务完成触发”，需重新设计并考虑批量队列语义。
- **证据**：desktop.go scheduleAutoAction/scheduleAutoQuit/cancelAutoQuit、onQueueEvent；旧仓规格 §1.0、§4.5；决策 78。

### B-03 第二实例行为（P2，行为差异）

- **旧仓**：非 --silent 再次启动弹“Sookit 已在运行，请勿重复启动。”然后退出。
- **新仓**：OnSecondInstance：--silent 二次启动保持静默；非静默调用 current.showMain() 唤出已有主窗，不弹错误框。
- **评估**：更符合现代桌面应用唤起已运行实例的体验。
- **建议**：保留并记录；如需完全兼容旧提示，可改为仅提示框。
- **证据**：main.go OnSecondInstance；旧仓规格 §1.0。

### B-04 托盘交互（P2，行为差异）

- **旧仓**：QSystemTrayIcon 左键/双击切换显隐，右键菜单“显示主窗口/退出”。
- **新仓**：MyGo beta.14 托盘带菜单时左键直接弹菜单，菜单提供“显示主窗口/退出”；无旧式双击切换。
- **评估**：框架能力限制，菜单入口仍完整。
- **建议**：保留并维持 MANUAL/DELIVERY 记录；升级 MyGo 时复核托盘事件。
- **证据**：desktop.go NewTray/菜单；旧仓规格 §1.0；DELIVERY §7.3。

### B-05 动图自定义参数确认方式（P2，交互差异）

- **旧仓**：浮层宽度/帧率/色数/dither 修改后点击外部关闭；参数有效则提交，无效时若尚未提交则回退原档位并弹警告 InfoBar。
- **新仓**：自定义参数为弹窗，底部“取消/确定”；无效时停在弹窗内显示错误，修正后才能确定；取消关闭弹窗不改变已提交档位。
- **评估**：决定更显式、可发现性更好；与旧仓“点外部即生效”的操作习惯不同。
- **建议**：保留当前交互，必要时在弹窗说明；若要兼容旧操作可增加点击外部等同确定。
- **证据**：internal/ui/pages/gifpage/{page,actions}.go customDialogView/applyCustom/cancelCustom；旧仓规格 §1.3；旧仓 gif_page.py 自定义参数浮层。

### B-06 启动无 SplashScreen（P2，UI 差异）

- **旧仓**：非静默启动显示 SplashScreen（图标 128px），主窗显示后 500ms 关闭；--silent 不显示。
- **新仓**：主窗按 --silent 隐藏启动，无独立启动画面；“尽快出现主界面”简洁路径。
- **评估**：纯视觉体验差异，不影响功能；若需要品牌启动画面可在 MyGo Window/启动流程中另做。
- **建议**：记录即可，除非产品明确要求启动画面。
- **证据**：main.go/desktop.go setup；旧仓规格 §1.0。

### B-07 有意 UI/诊断变化（P2，保留）

- **旧仓**：每页日志面板、QSS/Fluent 风格、嗅探左右栏布局、两列默认视图、固定样式动图/已完成卡。
- **新仓**：按用户要求去掉每页日志区（日志仍写 applog 与内部诊断）；原图标、融合标题栏/亮暗主题；嗅探上下布局与自适应多列默认视图；动图选择区与已完成页按旧仓重做（决策 94/95）；工具页等采用 MyGo 原生控件。
- **评估**：均为明确产品/用户迭代结果，不属于功能回归；日志面板移除会降低页面内实时可见诊断，但错误仍通过 Alert/日志文件呈现。
- **建议**：保留；在用户手册/交付说明注明日志文件位置。
- **证据**：docs/decisions/81、83、86、87、90-95；DELIVERY §4。

## 4. 新仓增强（E 系列，保留）

### E-01 字幕烧录新增 NVENC 编码选项

- **旧仓**：字幕烧录页固定 software（libx265）编码。
- **新仓**：烧录页新增软编码（libx265）/ NVIDIA NVENC 硬编码分段切换；NVENC 复用 media 层 h264_nvenc 路径。无 NVIDIA GPU 或驱动不匹配时需回退软件编码。
- **验收/回归**：已有单测覆盖两个编码选项的 ffmpeg 参数；NVENC 真机转码仍列为环境限制。
- **证据**：internal/ui/pages/toolspages/burn.go、internal/media/functions.go；DELIVERY 验证限制。

### E-02 工具页输出预检与目录浏览

- **旧仓**：输出路径手动输入；旧版默认命名规则 base_sub.mkv / base_newaudio.mkv / base.m4a。
- **新仓**：在保持默认命名与目录规则的基础上，工具页增加输出目录“浏览…”按钮；保存前 preflightOutput 校验输入存在且输出路径不得与任一输入相同/同文件（os.SameFile），防止覆盖输入素材。
- **验收/回归**：已有测试覆盖默认输出名、目录/扩展名判断、浏览和同文件拒绝；若迁移到新架构需保持。
- **证据**：internal/ui/pages/toolspages/{common,burn,replace,extract}.go 及测试。

### E-03 工具页拖放目标框主题色高亮（增强）

- **旧仓**：没有拖放输入高亮。
- **新仓**：字幕烧录/音频覆盖/音频提取页把本地文件拖到可接收的输入框时，实际会接收文件的框显示主题强调色边框、2 DIP 强调色外环和淡底纹；输出目录/空白处按页面兜底规则高亮实际目标，松开或离开即清除。窗口失焦（例如从 Explorer 拖入）仍使用真实主题色，不变灰；亮/暗主题与薄荷绿/道奇蓝均适用。
- **验收/回归**：`TestToolDropHighlightTracksActualTarget` 覆盖三页目标切换、兜底、失败恢复、放下清高亮和几何不变；`TestToolDropHighlightFollowsThemeAndAccent` 覆盖亮/暗 × 两套主题色与图形失焦/聚焦切换；新增决策 119。
- **证据**：internal/ui/pages/toolspages/{common,burn,replace,extract,drop_highlight_test}.go；internal/ui/kit/theme.go（ActiveAccent）。

## 5. 已对齐范围（对照确认，不需列入缺口）

以下功能经代码/测试/文档核对与旧仓核心语义一致，本清单不展开逐项：

- 视频嗅探：yt-dlp 调用、60 秒超时、格式归并、默认视图/表格视图选择、编码/语言/质量档位、默认勾选与互斥、非标准组合确认、扩展名预测、下载入队参数与 metadata。
- 封面：嗅探页常规封面/响应式布局/旧仓版兜底链（缓存、落盘、yt-dlp 缩略图、魔数诊断）、封面下载命名与重名处理；已完成页缩略图链（缓存→cover_data→input_img→input_video 抽帧回写→cover_url，迟到重试）；嗅探任务封面字节写入 metadata.cover_data。
- 字幕：轨道/自动字幕/评论发现、筛选/全选、SRT/TXT/VTT 输出、严格清单下载、失败取消与进度。
- 下载与队列：并发上限、队列状态与事件、进度解析（yt-dlp/HLS/aria2c/ffmpeg）、暂停/恢复/取消、workspace 隐藏目录、完成移出重名 _N、失败清理、completed_tasks.json/active_workspaces.json/config.json 旧数据兼容、aria2c/并发分片配置。
- 三个 FFmpeg 工具：字幕烧录（含新增 NVENC 选项）、音频覆盖 direct/transcode、音频提取流拷贝、参数顺序、输出命名、任务入队、进度与取消杀树、错误处理。
- 动图：X URL 清洗、解析/默认勾选/全选作用域、GIF 质量五档与自动参数内核、预算/宽度/色数策略、自定义参数校验与确认、转换任务不建 workspace、GIF 转换结果回调与任务完成记录。
- 监控：YouTube 视频/频道/@handle 添加、频道批量添加、首次嗅探/元数据兜底、30/60 秒轮询、is_upcoming 倒计时与立即开始、was_live/live 自动入队格式、防重复提交、移除取消、设置热更新、连续 3 次失败终止（除 D-03/D-04 明列缺口外）。
- 桌面基础：单实例、--silent、系统通知开关/焦点门控与任务失败摘要、关闭行为（隐藏/退出/任务确认，差异见 B-01）、任务完成动作（差异见 B-02）、开机自启 HKCU Run、主题模式/主题颜色持久化、依赖更新手动检查与 yt-dlp/Deno 下载（差异见 D-05/D-06）。
- 浏览器桥接：协议帧长度/JSON 校验/16KiB 限制/单消息/5 秒超时、URL 白名单、Native Messaging host、扩展目录原样保留、命名管道当前用户+SYSTEM DACL、扩展开关 fail-closed、status/activate/download_best/download_cover 基础行为、诊断/修复/安装引导、源码态与打包态 host 清单（D-01/D-02 已于 2026-12-21 完成，仍待 D-11）。
- 许可与资产：GPL-3.0-or-later、原 Sookit 图标、扩展目录、第三方声明、纯 Go 无 cgo 无 WebView、Release 无 e2e/automation/updater 泄漏（版本/打包见 DELIVERY）。

## 6. 建议处理顺序

1. **第一批（P0）**：D-01 浏览器直推三动作 → D-02 浏览器 download_best 细节 → D-05 更新检查/提醒与忽略入口。**D-01、D-02、D-09、D-05 已于 2026-12-21 实现（决策 107/108/109/111）；真实系统/发版验证见 MANUAL_FOLLOWUPS。**
2. **第二批（P1，2026-12-21 全部完成）**：D-04 监控失败自动重试、D-03 监控卡片/封面与自动封面文件（决策 113）→ D-08 嗅探手动停止（116）→ D-07 文件拖放（115）→ D-06 组件更新提权/取消（114）。
3. **第三批（P2 与决策记录，2026-12-21 全部完成）**：D-10 通知点击路由（117）、D-11 status.dark（117）、D-12 格式边界（118）；B-01~B-07 已于决策 117/118 中确认保留并记录。D-09 动图解析通知由决策 109 完成。
5. **待人工真机验证**：真实 UAC 的 Sookit 自更新与 yt-dlp/Deno 组件更新（含 Program Files 安装、GitHub 真实下载/替换、取消清理）、真实 Release 验签/回滚、真实 Chrome 扩展与公网直播/封面链路、Windows 通知中心点击、Explorer/OLE 文件拖放与真实旧 Inno 迁移，见 `docs/MANUAL_FOLLOWUPS.md`。
4. 每批修复完成后：更新本清单对应状态与验收勾选；运行 CGO_ENABLED=0 go test ./...、go vet ./...、CGO_ENABLED=0 go tool mygo vet ./...；如有版本/发布变化，按 scripts/build-release.ps1 重新构建并从干净提交验证。外部公网/真实 UAC/安装器项记录为人工后续，不阻塞本地测试。
