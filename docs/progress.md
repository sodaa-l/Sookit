# Sookit MyGo 重构进度（docs/progress.md）

> 最终更新：2026-12-21 03:47 (Asia/Singapore)（初始交付后追加见文末；最新为决策 111：路线 B 自维护 NSIS + 提权更新 helper）。

## 阶段状态

| 阶段 | 状态 | 摘要 |
|---|---|---|
| Phase 0 环境与基线 | 已完成 | Go 1.27.5 windows/amd64、MyGo v1.0.0-beta.14 native 模板（go tool 锁定，无 Bun）；旧仓 D:/VideoToolBox 严格只读、基线 commit 474b574；mygo-automation 在 Windows AF_UNIX 实测可用；图标/托盘/扩展/GPL 许可均沿用原仓 |
| Phase 1 规格冻结 | 已完成 | old-repo-spec.md、migration-spec.md、mygo-ui-cheatsheet.md、mygo-capabilities.md、progress.md；决策已按 docs/decisions/NN-slug.md 规范拆分（74–85 新仓决策，01–73 适用的旧行为决策原文迁移） |
| Phase 2 纯 Go 核心 | 已完成 | CGO_ENABLED=0 go test ./... 全部包通过（最终构建脚本内记录）；无 ui.WebView、无 cgo、无注入自动化/updater |
| Phase 3 UI Shell 与 8 页 | 已完成 | kit/shell + sniff/monitor/gif/toolspages(烧录/覆盖/提取)/queue/settings 全部真实接入；逐页截图自检+用户反馈迭代：原版图标、MyGo 原生控件现代化视觉、无每页日志、一体化自定义标题栏 |
| Phase 4 E2E 与视觉 | 已完成（含诚实未覆盖项） | Lead 真实本地直链嗅探/下载、字幕烧录、隐藏自动化、主题/标题栏/Release 烟测；独立 QA 8/0 通过（docs/qa-e2e-report.md）；QA/Lead 截屏与深色/主题色验证 |
| Phase 5 审计与 Release | 已完成 | 独立 Auditor Round1 2 高/12 中/8 低；Round2 确认原问题已修并发现 2 残余中危 R2-1/R2-2 与低危 R2-3/4/5/6/7；R2-1（挂载前 Host.Post 改 pendingPost 队列，bind 后 Context.Post）与 R2-2（quitApp 清理后台 goroutine、只置状态在 UI 线程）及 R2-3/4/7 已修复并加测试；Round3 聚焦复核；build-release.ps1 产出 dist/便携目录/zip/NSIS；CI、LICENSE、THIRD_PARTY_NOTICES、DELIVERY、MANUAL_FOLLOWUPS 完成 |

## 已完成模块（全部 CGO_ENABLED=0 测试通过）

- internal/paths, config, proc, autostart, applog, app：路径/配置兼容/原子写/进程树/中止/提交日志；配置尾随 JSON fail-closed、下载配置锁内读取、proc CaptureBytesContext 取消、日志 Close 后只读内存。
- internal/media（burn/replace/extract/frame；真实 ffmpeg 测试）、sniff（90.2% 覆盖，YouTube 元数据回退 ctx+上限）、subtitle（86.9%）、gifconv（25 项测试约 26s，真实 0.8s 素材及 QA 真实 4s 素材转换；分析帧支持 ctx 取消杀进程）、queue（真实 PowerShell 进程树/暂停/取消；严格工作区 ULID/taskID 校验）、browser（51 项测试，94 旧向量差分，命名管道仅当前用户+SYSTEM DACL，Native host/诊断/修复）、update（44 测试，下载校验/zip-slip）、download（参数序列/进度/产物/取消）。
- internal/ui/kit + shell：自定义调色板/字体/圆角/微阴影；一体化 TitleBarHidden 自绘 44px 顶栏 + 原生按钮占位 + DragWindow；Host.Post；亮暗主题原生外观同步。
- internal/ui/pages：sniffpage 16 测试；toolspages 三页；queuepage 测试（含新增 coverDir 回归）；settingspage 27 测试（含探测超时/刷新恢复）；monitorpage 17 测试；gifpage 17 测试。
- 根包：main/desktop/desktop_browser/pages + main_test.go；Release 探针验证单实例、自动 manifest、IPC、关闭无死锁。
- 文档：README、DELIVERY、MANUAL_FOLLOWUPS、DEVELOPMENT、audit-report、audit-fixes、audit-report-round2/3、qa-e2e-report、docs/decisions/（51 条迁移旧决策 01–73 + 12 条新决策 74–85 + README 适用性矩阵，共 64 个文件）、research/*。

## 团队

- Lead：架构/契约/共享包、app/desktop/main/pages/主题与标题栏、审计修复、QA 独立任务、发布脚本/CI/许可证/交付文档、最终构建与烟测。
- 子智能体：scout-old（旧仓规格）、scout-mygo/scout-mygo2（MyGo 能力/速查）、core-media/sniff/subtitle/browser/queue/update/download/gif（领域包）、ui-shell、sniffpage/toolspage/queuepage/settingspage/monitorpage/gifpage（页面）、auditor（独立两轮只读审计）、qa-e2e（独立隐藏窗口真实 E2E）。

## 交付后追加（2026-12-20，按用户反馈，见决策 85）

- 版本号对齐旧 PyQt6 规则：`build.261220.1`（应用/窗口/tag/更新默认）与 `261220.1`（mygo.json 打包版本）；根包 `version_test.go` 校验三处同步/日期合法性/资产名；构建脚本与 CI 增加校验；构建脚本将 MyGo 原始 NSIS 输出规范命名为 `dist/Sookit-Setup-261220.7.exe` 并据此写 build-info。
- 文档迁移：旧 AGENTS.md 通用工程守则并入新仓 AGENTS.md；新建 docs/DEVELOPMENT.md（Go/MyGo 架构、模块、旧行为约定、版本/发布规范、决策索引）；旧 decisions/ 逐条判断后迁移 51 条原文到 docs/decisions/01–73，其余 22 条在 docs/decisions/README.md 逐条说明未迁移原因与新对应；原单文件 docs/decisions.md 拆分为 docs/decisions/74–85，新仓继续沿用 docs/decisions/NN-slug.md 规范。

## 交付后追加（2026-12-20 17:30，按用户反馈，决策 86）

- 视频嗅探页由左右分栏改为上下结构：整宽视频信息卡（封面+标题/元信息/封面操作）→ 整宽可滚动音视频/字幕面板 → 底部固定操作栏（保存目录/浏览…/打开目录/已选摘要/立即下载）；下载按钮文案改为「立即下载」（Key 不变）。sniffpage 测试新增垂直布局与打开目录断言，经本地素材 + mygo-automation 实测截图检查后提交；同日修订版本递增为 `build.261220.2` / `261220.2`。

## 交付后追加（2026-12-20 17:36，决策 87）

- 嗅探页默认视图改为自适应多列卡片：≤3 个选项各占一列铺满整行（3 个不再 2+1 留白）、4 个 2×2、≥5 每行 3 个且末行均分铺满；卡片白底/选中强调描边浅底、标题/副标题/规格单行省略带 Tooltip、内边距与间距收紧。新增自适应列单测与 3+3 三列几何断言，临时无头渲染截图自检；全量测试/vet 通过，同日修订版本发布为 `build.261220.3` / `261220.3`。

## 交付后追加（2026-12-20 17:56，决策 88）

- 全站最小字号下限调整为 13 DIP：57 处原 11/12 DIP 显式字号提高到 13 DIP，原有 13/14+ 字号层级保留；主题基准字号固定 14 DIP；新增 `TestFontFloor13DIP` 扫描非测试 UI 源码与亮/暗主题并断言不低于 13 DIP。嗅探默认视图长 HLS 规格改为最多两行换行+Tooltip，3 列卡片保持同排。全部 UI 测试通过；曾按全站 14 DIP 中间态逐页截图检查 8 页无溢出，最终 13 DIP 默认视图用无头渲染确认。同日修订版本递增为 `build.261220.4` / `261220.4`。

## 交付后追加（2026-12-20 18:04，决策 89）

- 修复嗅探默认视图点击卡片时长宽变化：根因是选中态把边框宽度从 1 改为 2 DIP，选中卡外框增宽 2 DIP 并挤压相邻卡片（均分/拉伸行随之位移），选中徽标出现也可能改变标题行高。修复为边框恒定 1 DIP（Dynamic 只切换强调色边框/浅底/徽标），标题行固定 22 DIP。新增 `TestOptionCardsKeepGeometryWhenSelectionChanges` 对 3 视频+3 音频卡片依次点击（同排/已选自身/跨组/返回），断言 6 张卡片 X/Y/W/H 与基线完全一致；临时探针确认修复前 263.333 vs 261.333，修复后全部稳定。全量测试/vet 通过；同日修订版本递增为 `build.261220.5` / `261220.5`。

## 交付后追加（2026-12-20 18:10，决策 90）

- 默认视图选中态改为原仓 OptionRow 风格：移除「已选」文字徽标，卡片右侧放固定 18 DIP 圆形指示器——未选中为空心描边，选中为强调色实心圆 + 白色对勾（`kit.Get("check")`，13 DIP），选中标题变强调色；卡片外层改为横向 Row，圆形固定尺寸不改变几何。圆形无障碍标签「已选」/「未选中」供测试读取；扩展几何回归测试每步断言 1 个已选 + 5 个未选中；无头渲染截图检查选中/未选中外观与三列布局。全量测试/vet 通过，同日修订版本递增为 `build.261220.6` / `261220.6`。

## 交付后追加（2026-12-20 18:17，决策 91）

- 默认视图继续精简：卡片移除第三行 `hls-xxxx…` 原始规格，只保留标题/副标题/右侧圆形勾；底栏摘要只显示选中类型+分辨率/码率（`已选: 视频 1280p` / `已选: 音频 64kbps`），表格视图摘要与下载 metadata 不变。封面区域等比放大 20%：176×104 → 211.2×124.8 DIP，图片由 `Fit(Cover)` 改为 `Fit(Contain)`，完整显示不裁切填充。更新布局/几何回归断言（封面尺寸与比例、无 `hls-`/`格式 ` 文本、各点击步骤摘要），无头渲染（16:9 测试封面 + HLS 夹具）截图自检通过。全量测试/vet 通过；同日修订版本递增为 `build.261220.7` / `261220.7`。

## 交付后追加（2026-12-20 18:43，决策 92）

- 封面四项改造（用户要求「尺寸随窗口伸缩；无封面才带边框；圆角只裁实际图片区域；兜底采用回原仓版」，并确认「得到封面后封面区域与图片区域一致」）：
  - `coverGeometryFor` 随 `ui.Context.Size()` 窗口宽度等比伸缩：1131 宽时占位 211.2×124.8，966→180.4×106.6，1440→268.9×158.9，下限 176、无上限。
  - 取得位图后按图片原始宽高比在响应式槽位内最大等比重排外框；1131 宽 16:9 图外框=实际图片 211.2×118.8；窗口缩放时外框/图片同步变化；外框无边框/背景/裁剪，16 DIP 圆角只由 `ui.Image.Radius(16)` 绘制在实际图片上；占位态保留 1 DIP Border 与 16 圆角。
  - 旧仓三级最终兜底：`cover_fallback.go` 缓存 `fallback_<sha1前16>`（排除 .img）→ 默认 `download.DownloadThumbnail` 落盘 `.img` 解码 → yt-dlp `--write-thumbnail` 参数/超时/重试/输出模板与旧仓一致，魔数识别不可解码产物格式并保持「无法加载封面」占位；同一最佳 URL 页面会话只尝试一次；新嗅探/App.Close 通过 context 取消并杀 yt-dlp 树；`App.AddCleanup` 挂钩 `Page.Stop`。
  - 新增 `cover_fallback_test.go`、`cover_ui_test.go`、`internal/app/cleanup_test.go`：几何/像素断言（占位边框像素、载入后四角裁剪与顶边图片色、外框=图片 rect、Resize 1131→1440→966）、缓存键/收益链/默认 HTTP 落盘/参数逐项比较/格式魔数/取消/应用关闭，全部通过；同时更新 `TestSniffLayoutIsVerticalWithBottomActionBar` 的封面断言为 16:9 176×99（880 DIP 挂载）。
- 全量 `CGO_ENABLED=0 go test -count=1 ./...` 复跑全绿（此前一次在并发重负载下 `internal/proc` 进程取消超时断言偶发失败，单独复测 0.88s 及全量复跑均通过；非本次代码回归），`go vet ./...`、`go tool mygo vet ./...` 无输出；版本递增为 `build.261220.8` / `261220.8`。

## 交付后追加（2026-12-20 18:48，决策 93）

- 用户截图反馈「我想让720P 和 480P 的卡片与 2160P 一样宽」：默认视图此前 ≥5 项按 3+2 排列，末行两张卡用 Flex Grow 均分整行导致明显宽于首行三卡。现已改为每组所有行共用固定列轨道：`optionRow.Cols` 记录轨道数，`optionRowView` 用单行 CSS Grid（`Columns(Repeat(cols, Fr(1)))`, Gap 8）只放真实卡片，空轨道自然留白。5 档画质实测全部卡宽 262.0 DIP，720P/480P 分别对齐首行第 1/2 列，480P 不进入第 3 列，选中 720P 后卡片矩形保持完全一致。
- 新增 `TestDefaultViewPartialLastRowKeepsColumnWidth`，扩展 `TestBuildOptionRowsAdaptiveColumns` 的 `Cols` 断言；嗅探页全量测试通过；决策 87 的末行均分规则由决策 93 取代（其余 ≤3 整行、4 项 2×2 不变）。版本同步递增为 `build.261220.9` / `261220.9`，Release 重新打包。


## 交付后追加（2026-12-20 19:20，决策 94/95）

- 用户提供旧仓两张截图，要求「动图页的动图选择以及“已完成”页的UI请模仿原仓重做」。
- 动图页选择区（决策 94）：去掉卡片底板/描边/「✓ 已选」/meta 与操作行额外计数徽标，改为旧仓 240 DIP 固定宽平铺网格；228×135 圆角 8 封面、15 DIP 标题，选中只显示封面右上角 22×22 主题色圆形对勾与标题强调色，悬停半透明遮罩；操作行左侧计数文案，右侧 96 DIP 全选与 180 DIP 带下载图标主按钮。选择语义（动图默认勾选、视频默认不选、全选作用域、纯视频回退）不变。新增 TestGifSelectionMatchesLegacyCardLook 断言按钮/封面/徽标几何、三列间距、换行及切换选中矩形不变；更新解析测试去除旧文字徽标断言。
- 已完成页（决策 95）：由纵向大列表卡改为原仓 CompletedThumbnailCard 风格无边框自适应网格（RepeatAutoFill 250–500，max 5 列），每张只保留 16:9 封面（MinHeight 140、Contain、圆角 8）、16 DIP 粗体两行标题、13 DIP 频道/时长单行 meta（严格四空格拼接）；无图时亮/暗灰底 VIDEO/MUSIC 图标，封面悬停叠旧仓半透明层；点击封面弹 MyGo Popover 命令条：打开文件（新增 App.Hooks.OpenFile → rundll32 默认程序）、打开文件夹、删除文件。删除：普通任务弹旧仓确认框「确定要删除吗？」，复选「同时删除本地文件」默认不勾选，取消无副作用；勾选确定后删除输出文件并清理记录/封面缓存，不勾选仅移除记录；批任务/目录记录无确认且只删记录与缓存，不动目录。
- 缩略图真实来源链：queuepage.ensureThumb 后台顺序尝试 covers/<task_id>.jpg 缓存 → metadata.cover_data → input_img → input_video 经 media.ExtractVideoFrame 抽帧并回写 covers 缓存（仅此来源写回）→ CoverURL HTTP 下载（UA Mozilla/5.0、10s、32MiB 上限）；迟到 cover_url 对新 URL 重试；所有来源失败才显示占位。解码与发布仍在 UI 线程 c.Post，View cleanup 取消后台 context，删除记录清 thumb 状态并阻止迟到回写。嗅探页常规/兜底成功保存 coverData，入队写入 metadata.cover_data；动图原有 cover_data 保留，工具页既有 input_video 可直接抽帧。
- 新增/更新队列测试：TestCompletedGridMatchesLegacyLook（720/881/1440 宽 2/3/5 列、封面比例/最小高/元信息）、TestCompletedDeleteCanDeleteDiskFileAndCoverCache、TestCompletedDeleteBatchCleansRecordOnly、TestCompletedThumbnailSourcesAndLateCover（四来源与迟到封面、仅抽帧写缓存）、更新旧完成/删除/缩略图/加载测试；嗅探 TestDownloadEnqueuesYTDLPTask 断言封面字节传递。三页面包与最终全量 CGO_ENABLED=0 go test -count=1 ./...（24 包）、go vet ./...、go tool mygo vet ./... 全通过。
- 版本三处同步递增为 build.261220.10 / 261220.10；DEVELOPMENT（模块、数据契约、决策索引 94/95）、README、DELIVERY、MANUAL_FOLLOWUPS、progress 已同步；同日由 scripts/build-release.ps1 -SkipTests 从干净提交重建 .10 Release：Sookit.exe 17,427,968B、sookit-native-host.exe 3,655,680B、未签名 Sookit-Setup-261220.10.exe ≈6.82 MiB、便携 zip ≈8.92 MiB，vcs.modified=false、CGO_ENABLED=0，精确哈希/SHA 见 dist/build-info.txt。

## 交付后追加（2026-12-20 21:13，决策 96）

- 用户反馈「title bar 去掉“音视频工具箱”和版本号，同时 logo 不要贴着左侧，要留点空间」。
- 顶栏（internal/ui/shell/shell.go）：只保留原版 Sookit logo（24 DIP、圆角 6、无障碍标签“Sookit 图标”、Key titlebar-logo）与“Sookit”字标（14 DIP 粗体、Key titlebar-title）；移除竖分隔线、“音视频工具箱”和版本号文本；移除已失效的 shell.Host.Version 字段与 desktop.setup 赋值（版本仍用于窗口标题/设置页“关于”/更新检查）。
- 留白：新增 titleBarLeadingInset = 16 DIP；Row 左内边距从 b.Left 改为 b.Left + 16，右侧仍为 b.Right；44 DIP 最小高度、Surface 背景、底部 1px Border、DragWindow 拖动/双击最大化、亮暗主题同步均保持不变。
- 验证：internal/ui/shell/shell_test.go 新增 TestTitleBarShowsBrandOnlyWithLeadingInset（1000×700）：logo X ≥ 16 DIP、位于 44 DIP 顶栏内、Sookit 字标在 logo 右侧留间距，遍历可见文本确认无“音视频工具箱”、build. 版本或“·”，无未跟踪读取/静态副作用；shell 全量测试、最终全量 CGO_ENABLED=0 go test -count=1 ./...（24 包）、go vet ./...、go tool mygo vet ./... 全部通过。
- 版本三处同步递增为 build.261220.11 / 261220.11；新增决策 96，更新 DEVELOPMENT 索引/版本表、DELIVERY、README、MANUAL_FOLLOWUPS、progress；同日由 scripts/build-release.ps1 -SkipTests 从干净提交重建 .11 Release：Sookit.exe 17,426,944B、sookit-native-host.exe 3,655,680B、未签名 Sookit-Setup-261220.11.exe ≈6.82 MiB、便携目录 ≈20.93 MiB、便携 zip ≈8.92 MiB（9,351,926B），vcs.modified=false、CGO_ENABLED=0，精确哈希/SHA 见 dist/build-info.txt。

## 交付后追加（2026-12-20 22:14，决策 97）

- 用户要求「学 mygo-music 的做法，但 logo 以及软件名不要丢」。只读核对 https://github.com/egoist/mygo-music （commit e8b9ef8faf0a8e5deebc556013de92ddeb2b103b）后，按相同思路重做标题栏：不再自绘全宽不透明 titleBar，侧栏全高贯穿窗口顶部，主内容区域仅保留可拖动悬浮玻璃条。
- internal/ui/shell/shell.go：移除 titleBar()/titleBarLeadingInset；sidebar() 的 Column 设置 DragWindow()，普通桌面顶部 12 DIP；新增 sidebarBrand()，原版 24 DIP logo（圆角 6、Label Sookit 图标、Key titlebar-logo）和 14 DIP 粗体 Sookit（Key titlebar-title）常驻侧栏顶部，左 16/右 14、行高 24、底边距 8（12+24+8=44，导航起点与旧布局一致）。TitleBar.Left>0 时侧栏顶距改为 kit.WindowTopInset()+4，先避开系统交通灯。
- desktop.go：TitleBarHidden + kit.WindowTitleBarHeight(46) + TrafficLightPosition(20,20) + VibrancySidebar；TitleBarHeight 原 44→46。c.Vibrancy() 仅在系统材质可用时让 root/外层/侧栏透明，主内容区保持不透明背景；Win10/不支持材质时侧栏回退实色 Surface。
- mainPane：Box 内先放告警/Notice/页面流式内容（从窗口顶部开始），最后叠放 Key page-top-edge、Label「窗口顶部拖动区」的绝对定位 DragWindow Box，高度跟随 kit.WindowTopInset()，Material 使用 beta.14 已有 glass.ScrollEdge{Hard:true, Background:Palette.Background}；菜单按钮仍由 MyGo 系统层覆盖。
- internal/ui/kit/theme.go：新增 WindowTitleBarHeight=46、WindowTopInset()、PageTop(base)；PageStyle 改为响应式 PaddingTop(PageTop(20))。WindowTopInset 读取 ui.Context.TitleBar().Get()：全屏/无控件/直接页面测试=0，macOS=max(Height,40)+6，其他有控件时 max(Height,46)。监控页/动图页/队列页的整块 Padding 覆盖改为 PaddingTop(kit.PageTop(各自原顶距))+PaddingX/PaddingBottom；其余页继续用 PageStyle；宿主提示也加 PageTop(12)。因此 46 DIP 安全区+原顶部留白，滚动内容经过玻璃条下方。mygo-music 有滚动/悬停淡入淡出，本仓暂无统一滚动信号，采用存在控件时常显的玻璃边缘并记录差异。
- 新增测试：shell TestSidebarBrandAndFloatingTitleBar（真实模拟 TitleBar 46/Right138：logo X≈16/Y≈12 在 250 DIP 侧栏；字标间距；拖动条 x≥250、y=0/h=46；页头 Y≥66）。TestTitleBarDragRegionsAndTrafficLightInset（品牌/拖动条 DragRegionAt=true、ClickAt 增加 WindowDrags、双击增加 TitleBarDoubleClicks、Left=80 后 logo Y≥46、零控件回 12 且拖动条高 0）。TestHostPageScrollsInsideMainPane 增加标题栏模拟并断言滚动后顶部上移 >80 而拖动条 Rect 不变且仍可拖动。kit TestPageTopFollowsTitleBarInset 断言页头 Y 20→66→20。全量 CGO_ENABLED=0 go test -count=1 ./...（24 包）、go vet ./...、go tool mygo vet ./... 全部通过。
- 版本三处同步递增为 build.261220.12 / 261220.12；新增 docs/decisions/97-blended-titlebar-sidebar-brand-glass-edge.md；更新 DEVELOPMENT 标题栏架构/索引、README、DELIVERY、MANUAL_FOLLOWUPS、progress；docs/MANUAL/DELIVERY 的“无 remote/未 push”过时说明同步为 origin 已配置且功能分支已推送、未创建 GitHub Release。

## 交付后追加（2026-12-20 22:50，决策 98）

- 用户要求“1. 侧栏改为 #FFFFFF 的 background。2. 主内容区和顶部玻璃条套用 Vibrancy，回退为 #F3F3F3”。此前已分析：Vibrancy 是窗口级材质，Windows beta.14 的 Sidebar/UnderPage 都映射 Mica；Tint/强度在 Windows 无效；主区透明才可透出同一份材质，顶部条若用旧 ScrollEdge+#F1F5F4 仍会形成独立色带。
- internal/ui/shell/shell.go：sidebar Column 删除“Vibrancy 时透明”分支，改为静态 Background(Palette.Surface)（浅色 #FFFFFF；深色保留 #181E21 保可读）；sidebar 不再读 c.Vibrancy()。mainPane Box 背景 Dynamic：c.Vibrancy().Get() 为 true → Transparent，否则 mainBackdropFallback（s.LightDark(#F3F3F3,#0F1315)）；root/最外层仍只在 vib 时透明，侧栏用自己的不透明 Surface 覆盖 250 DIP。page-top-edge 保留绝对定位、DragWindow、动态 Height=kit.WindowTopInset、Label；背景同规则 true 透明/false #F3F3F3，移除 glass.ScrollEdge{Hard:true,Background:Palette.Background}，改 MaterialFunc：true 返回无着色 glass.Blur{Radius:6}，false 返回 nil 画回退色 #F3F3F3（静止时无横线/色带，滚动时只模糊）。desktop.go Vibrancy 改 mygo.VibrancyUnderPage（Windows 仍 Mica）、BackgroundColor 改 light-dark(#F3F3F3,#0F1315)。
- 验证：新增 shell TestSidebarWhiteMainVibrancyAndFallback（Tester 1000×700，模拟 TitleBar 46/Right138）读取 Tester.Image() 空白像素断言：无材质时侧栏 (220,420)=rgba(255,255,255,255)、主区 (900,600) 与顶部条 (900,20)=rgba(243,243,243,255)；SetVibrancy(true) 侧栏仍 (255,255,255,255)，主区与顶部条均为 rgba(0,0,0,0)；SetVibrancy(false) 回退 #F3F3F3；SetDark(true) 深色无材质侧栏 rgba(24,30,33,255)、主区/顶部条 rgba(15,19,21,255)。既有 shell 拖动/滚动/安全区与 kit 测试通过。
- 版本三处同步递增为 build.261220.13 / 261220.13；新增 docs/decisions/98-opaque-white-sidebar-vibrancy-main.md，更新 DEVELOPMENT（主题/标题栏架构、决策索引 97 标注被 98 调整表面规则、新增 98）、DELIVERY（架构段、验证表）、README、progress。全量 CGO_ENABLED=0 go test -count=1 ./...（24 包）、go vet ./...、go tool mygo vet ./... 全通过。Clean commit cd7aaab 由 scripts/build-release.ps1 -SkipTests 重建 .13：Sookit.exe 17,586,688B、host 3,655,680B、未签名 Sookit-Setup-261220.13.exe ≈6.85 MiB、便携目录 ≈21.1 MiB、zip ≈8.97 MiB（9,410,245B，105 条目，无 e2e/生成 manifest）；vcs.modified=false、vcs.revision=cd7aaabec8b17aab10ed3354f5f9d32391740710；精确 SHA-256 见 dist/build-info.txt。

## 交付后追加（2026-12-20 23:42，决策 100）

- 侧栏宽度最终按用户指定为 **200 DIP**（`sidebarWidth float32 = 200`，此前曾减 1/3 到约 166.67 后改 200；样式修正见决策 100）。按用户小改要求，这些宽度改动的中间轮次未运行测试或构建；最终按钮样式改造后已补跑测试。
- 导航按钮（internal/ui/shell/shell.go sidebarItem）：保留内置 `ui.SidebarItem` 的树语义/键盘/Current 选择，传 nil 图标并用自绘 16×16 绝对定位图标（Left8/Top9，颜色恒 `Palette.Accent`，选中/焦点不再变白）；固定高度 34 DIP，Padding(0,8,0,32)，`TextColor(Palette.Text)` 固定普通色。追加 Style 覆盖内置 chosen（有焦点时为 Accent 底/AccentText）：选中背景统一 `SurfacePressed`，不再区分焦点；失焦时选中背景改用中性灰 `inactiveSidebarPressed`（浅 #DDDDE1 / 深 #3C3C41，MyGo 中性 pressed 灰）；窗口失焦时图标由 MyGo 的 InactiveAccent 自动变灰，文字保持普通色。
- 悬停：清空内置 Hover 层（`s.Hover()`），用每项 `hovered` signal + `OnHover` 驱动背景绑定：选中项始终 SurfacePressed（悬停不变色），未选中项悬停渐变到 SurfaceHover；包级 `sidebarHoverTransition = ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120*time.Millisecond}, Colors: true})` 实现 120ms 颜色过渡。
- 主题（internal/ui/kit/theme.go）：`SurfacePressed` 随强调色取色；Dodge Blue 下浅色改为 #D2ECFF（210,236,255）、深色改为 #123C59（18,60,89），薄荷绿保持 #DCEDE8/#1D3A35；新增 `dodgeBlueSurfacePressedLight/Dark` 常量与 TestSurfacePressedFollowsAccentHue。
- 测试：新增 internal/ui/shell/sidebar_style_test.go 的 TestSidebarItemLookAndHoverTransition（1000×700 Tester 像素断言）：34 DIP 高；Alpha 选中且点击聚焦后 SurfacePressed 精确 rgba(220,237,232,255)，文字暗色像素/薄荷图标像素仍在；选中行悬停 200ms 不变色；Beta 未选中悬停 16ms 与 56ms 为中间色、150ms 后到 SurfaceHover rgba(239,246,244,255)；SetWindowActive(false) 选中背景变 rgba(221,221,225,255)，重新激活恢复；ApplyAccent(DodgeBlue) 后选中背景 rgba(210,236,255,255)、图标 #0098ff 像素仍在，失焦同样变中性灰。
- 全量 `CGO_ENABLED=0 go test -count=1 ./...`（24 个包）、`CGO_ENABLED=0 go vet ./...`、`go tool mygo vet ./...` 通过。未构建发布包，dist 仍为之前的 .13；源码版本未递增（仍 .13）。新增 docs/decisions/100-sidebar-200-and-item-states.md，更新 DEVELOPMENT 的侧栏架构/索引；DELIVERY 保留 .13 历史实测不改。

## 交付后追加（2026-12-20 23:53，决策 101）

- 用户截图中嗅探页上方封面信息卡和下方格式/字幕面板之间隔着页面背景，要求“将这两个卡片的白色区域连一起”。
- sniffpage：新增 `mediaSurfaceView()` 外卡（Grow1、WidthFill、MinHeight0、Gap0、Radius14、Background Surface、1px Border、Overflow Clip），把 `infoCardView` 与 `contentPanelView` 包在同一白色圆角表面内；两内层移除各自的 Background/Border/Radius，保留 Padding 12/14、Gap 10、Grow/NoShrink；中间无分隔线；URL 卡/底栏与页面间距 16 不变，底栏仍独立圆角12。页面 Key、控件、顺序、滚动、封面与空态内容均未改。
- 验证：扩展 TestSniffLayoutIsVerticalWithBottomActionBar，用 Tester.Image 扫描 x=834 从封面顶到内容控件顶之前（scanEnd=cover.Y+cover.H+24-1），要求连续为当前测试主题 Surface（默认 MyGo 浅色 #F4F4F5, rgba244,244,245,255；真实 kit 主题为 #FFFFFF），覆盖原 16 DIP 缝隙区间；嗅探页全量测试通过。未构建发布包，版本保持 .13。新增 docs/decisions/101-sniff-shared-white-surface.md，DEVELOPMENT 索引 86 标注表面合并并新增 101。

## 交付后追加（2026-12-21 00:13，决策 102）

- 用户要求视频/音频两组共用较大规则列数、滚动条贴白色区域边缘。sniffpage helpers：`sharedOptionColumns(videoCount,audioCount)=max(optionColumns(video),optionColumns(audio))`；`buildOptionRows(kind,opts,cols)` 显式接收共享列数；`actions.go buildOptions` 计算一次后同时用于 videoRows/audioRows。视频4+音频3 → 共享3列，视频3+1，音频3；视频4+音频2 →2列；末行槽位/历史单组规则保留。
- 滚动条：`contentPanelView` 外层 Padding 改 `(12,0,12,14)`，标签行和默认/表格/字幕三个滚动内容列各 `PaddingRight(14)`，ScrollView 加 `.Key("sniff-scroll")` 并延伸到白卡内右缘，再 `.ScrollbarInsets(s.Pad(0,-3,0,0))` 抵消 MyGo 默认3 DIP拇指内缩；白卡 Overflow Clip 保留。实测 thumb x=846..851→x=849..854，紧邻外卡 border x=855（默认测试主题）：内容卡片右缘距 border 14 DIP 不变。
- 测试：新增 TestSharedOptionColumnsTakeLargerRuleAcrossGroups、TestSharedColumnsAlignVideoAndAudioCards、TestContentScrollbarFlushWithSharedWhiteCardEdge（880×820/1000，24选项溢出、hover+Wheel、像素扫描）；更新既有测试 buildOptionRows 调用。未构建发布包，版本保持 .13；新增 docs/decisions/102-shared-option-columns-and-flush-scrollbar.md，DEVELOPMENT 索引更新。

## 交付后追加（2026-12-21 00:22，决策 103）

- 用户截图指出表格视图效果差，并澄清要改进而非照搬旧仓。重做 sniffpage 格式表格（page.go）：不再把三类内容塞在同一滚动区；默认/字幕走共享 scrollBody，表格自身为 Grow1 Column：固定自定义格式行 → 动态固定表头（info+格式存在时）→ 自己的行 ScrollView（Key sniff-table-scroll，沿用 -3 inset 贴边），空态/无格式提示保留在滚动区。
- 表头与行改为同一弹性网格 `sniffTableTracks = s.Tracks(Fixed(42), Fr(2.00), Fr(1.15), Fr(1.15), Fr(1.30), Fr(0.65), Fr(0.60))`（选择/ID/类型/质量/编码/语言/扩展名），铺满可用宽度，替代旧固定 36/80/76/92/88/48/48 常量；表头高初40，用户再要求‘选择/ID/...’表头行高减小四分之一，改为 `tableHeaderHeight = 40 * 3.0 / 4.0`=30 DIP；圆角10、Accent.Alpha(.07) 轻染；行高初44，用户随即要求“表格每行的上下宽度缩小三分之一”改为 `tableRowHeight = 44 * 2.0 / 3.0`≈29.33、斑马行 Background.Alpha(.55)、选中行 Accent.Alpha(.12)；数据文本单行省略+Tooltip，质量 Semibold、ID 等宽、编码/扩展名/空语言(—)弱化。复选框 Key/Label、选中回调、自定义格式 Key、表格数据/排序/预设/动作均不变。
- 新增 table_ui_test.go（helper 安装 kit 主题、sampleInfo/buildTable/ViewTable）：响应式列测试在930与766宽下验证列不重叠、扩展名列右缘铺到近右边（930约869，width-61）、行与表头 X/W 在0.6 DIP内一致、复选框X对齐；外观/滚动测试验证表头底色非白、奇偶行底色不同（偶行纯白）、滚轮后表头Y不变而行上移且不盖表头。临时探针截图人工检查过布局（.tmp/table-redesign-probe.png），探针文件已删除。
- 行高收窄后：table_ui_test 增加相邻行 Y 间距=29.333±0.2 断言；固定表头测试先追加 18 条音频格式重建表格以重新产生溢出（6条在29.33行高下不溢出），再对排序后 index4 的行滚轮60 DIP，确认表头 Y 不变、行上移且不盖表头；测试通过。
- 表头高度后续调整：tableHeaderHeight 40→40*3/4=30 DIP；table_ui_test 的 TestTableStickyHeaderZebraAndFill 增加 ID 表头右缘空白列像素扫描，断言表头染色带实际垂直高度 30 DIP（±1），表头底色/斑马行/固定表头滚动测试继续通过。
- 新决策 docs/decisions/103-modern-format-table.md 并更新 DEVELOPMENT 索引；未构建发布包，版本仍 .13。

## 交付后追加（2026-12-21 00:31，决策 104）

- 用户要求表格中“视频+音频”组合流不能与单独的音频流或视频流同时选。更新 internal/ui/pages/sniffpage/actions.go onFormatToggle：选中 TypeVideoAudio 时取消所有已选 TypeVideoAudio/TypeVideoOnly/TypeAudioOnly；选中 TypeVideoOnly 或 TypeAudioOnly 时取消同类型其它项以及所有 TypeVideoAudio；单独视频流+单独音频流仍可同时选，TypeOther 不受影响；取消勾选只清自身；syncTableSel/predictedExt/下载逻辑/预设 buildTable 未改。
- 更新 TestTableViewSelectionAndViewPreference：初始 [18] 组合→点 137→[137]（18取消）→点248→[248]→点140→[140,248] 允许单流对→点251→[251,248]→点18→[18]（251/248取消）→再点18取消为空→点137+140→[140,137]→点18→[18]；期间断言 Checked 与 summary 文本同步。嗅探页测试通过。新增 docs/decisions/104-table-combined-vs-standalone-selection.md，DEVELOPMENT 索引更新；未构建发布包，版本仍 .13。

## 交付后追加（2026-12-21 00:42，决策 105）

- 用户圈图要求删除：①未嗅探时主区重复空态（图标+“等待嗅探”+“粘贴视频链接并点击「嗅探」，这里会列出可选画质”）；②底栏“尚未嗅探”；③底栏“默认保存到 <path>”。随后要求底栏合并格式文案也去掉。
- 实现：sniffpage defaultViewBody/tableViewBody 在 info==nil 时直接 return（信息卡标题/引导、无格式空态、字幕提示保留）；actions.go mediaSummary info nil 返回 ""（保留 Grow 占位）；删除 outDirHint() 与底栏第二行 Text Key sniff-outdir-hint；mediaSummary 表格只返回“已选: id + id”，删掉“· 预测合并扩展名: …”后缀及无用的 predictedExt helper；needsMergeWarning/specForSelection/MergedExt/确认弹窗/真实 yt-dlp spec 未改。底栏变单行。
- 测试：TestInitialEmptyState 改断言等待空态文案不出现、countExact("等待嗅探")==1（信息卡）、无尚未嗅探/默认保存到等；TestBrowseOutputDirViaInjectedPicker 选择目录后确认四种提示不出现；TestTableViewSelectionAndViewPreference 摘要期望“已选: 18”并断言无“预测合并扩展名/合并扩展名”；TestNonStandardPairRequiresConfirmation 摘要“已选: 140 + 247”无后缀且仍弹非标准确认。新增 docs/decisions/105-remove-redundant-sniff-copy.md，DEVELOPMENT 索引更新，104 测试描述加后续说明；未构建发布包，版本仍 .13。

## 交付后追加（2026-12-21 00:51，决策 106）

- 用户提醒本机 Downloads 不在 C 盘。实测 Shell KnownFolder Downloads=D:\Downloads（注册表 User Shell Folders/Shell Folders 同步），C:\Users\ZIJIAN\Downloads 仍存在但只是残留目录；旧 DownloadsDir 用 os.UserHomeDir()+Downloads 会静默保存到错误位置，确认为 bug。
- 新增 internal/paths/downloads_windows.go：DownloadsDir() 调 golang.org/x/sys/windows.KnownFolderPath(windows.FOLDERID_Downloads,0)，清路径返回；仅 API 出错才回退 fallbackDownloadsDir()（downloads.go）；downloads_other.go 非 Windows fallback。go.mod x/sys v0.50.0 变为直接依赖（纯 Go，无 cgo）。
- 统一调用：App.DownloadsDir()→paths.DownloadsDir()；queue.defaultDownloadsDir()→paths.DownloadsDir()；sniff resolveOutDir app==nil 回退→paths.DownloadsDir()；gif defaultOutDir app==nil 回退→paths.DownloadsDir()。保存目录输入/app override/任务 out_dir/queue 测试临时 DownloadsDir 优先级均不变。本机默认定位到 D:\Downloads。
- 新增测试 paths/downloads_windows_test.go（与 Windows KnownFolderPath 独立对比、重定向时排除 legacy）、app/downloads_windows_test.go、queue/downloads_windows_test.go；定向 paths/app/queue 测试通过。全量 CGO_ENABLED=0 go test -count=1 ./... 首轮在重负载下 internal/download TestContextCancellationKillsProcessTree（11.36s>10s）与 internal/proc TestCaptureBytesContextCancelsProcessTree（9.3s）超时，均非路径相关；单独复测两项分别 1.85s/1.33s 通过，随后全量复跑 24 包全部 ok；CGO_ENABLED=0 go vet ./...、go tool mygo vet ./... 通过。新增 docs/decisions/106-default-downloads-windows-known-folder.md，DEVELOPMENT 索引更新；未构建发布包（源码重启生效，旧 dist 不含修复）。

## 最终交付

- 便携目录：dist/Sookit-261220.13-windows-amd64/；zip：dist/Sookit-261220.13-windows-amd64.zip；未签名规范安装器：dist/Sookit-Setup-261220.13.exe（MyGo 原始输出在 build/windows-amd64/sookit-setup-261220.13-amd64.exe）；元数据：dist/build-info.txt。
- 分支 feat/mygo-native-rewrite；origin 已配置、功能分支已推送；未创建 GitHub Release、未对外发布。旧仓未改，真实用户数据未触碰（全部测试使用 .tmp 隔离目录）。

## 已知限制/人工后续

见 docs/DELIVERY.md 第 7 节与 docs/MANUAL_FOLLOWUPS.md：无签名更新降级（仅检查/打开 Release）、Chrome 商店/代码签名/更新密钥、公网 YouTube/X 反爬限制、托盘/通知/自动关机差异、NVENC 未实测、无 -race 环境、NSIS 安装器未在系统实际安装等。（2026-12-21 D-01/D-02 已修复，浏览器直推三动作未接入不再是当前限制；真实 Chrome 扩展端直推仍未复测，D-09 动图解析通知已于同日由决策 109 补齐。）

## 交付后追加（2026-12-21，决策 107/108）

- 用户确认先做差异清单 P0 的 D-01、D-02；D-05 自动更新暂未做。开工前 git 工作区干净（HEAD cbcf162，领先 origin 17 个提交；另有历史 stash backup: font-14 experiment before 13 DIP floor 未改）。
- **D-01（决策 107）**：`pages.go` 新增 `pageSet`/`buildPageSet` 并保存到 `desktop.pages`；`desktop_browser.go` 接 `sniff/parse_gif/monitor`，经 `callOnUI`（host.Post + 等待，bgCtx 取消时返回退出中）在 UI goroutine 调页面入口，成功后 `host.Go(页面)`，不 showMain。`sniffpage.SniffFromBrowser`：忙碌/缺 yt-dlp 按旧仓文案拒绝，成功填 URL+startSniff。`gifpage` 拆分 `startParse`→`beginParse`，`ParseFromBrowser` 校验 X 状态链接并代次取消重启（旧仓 supersede 语义，不报忙）。`monitorpage.MonitorFromBrowser`：按 ExtractYouTubeID 去重（重复 ok+duplicate+已有 task_id，先于依赖检查）、缺依赖精确报错、成功 addCardWithMetadata（标题/频道预填）并立即 startCardWorker 首查。
- **D-02（决策 108）**：`sniffpage.BrowserDownloadSettings` 返回 `resolveOutDir()`（空回退默认 Downloads）与 remote 开关；`browserDownloadBest` 缺 yt-dlp 先拒绝（不入队）、把 OutputDir/Remote 传入 `DownloadRequest`（其余 FormatSpec/ExtraArgs/metadata 不变）；X 无已知封面时 `startLateXPoster` 用 bgCtx+20s 后台 `sniff.FetchXPosterURL`，成功后 `Queue.UpdateCoverURL`（活动/已完成均写、已完成持久化并 EventTaskUpdated→完成页既有迟到缩略图重试）；取消/空结果不写。`desktop` 增加仅测试钩子 `enqueueYTDLP`/`fetchXPoster`。
- 新增 `desktop_browser_direct_test.go` 12 项测试：sniff 成功/忙碌/缺依赖、monitor 成功+去重+缺依赖、parse_gif 重启、总闸关闭（四个业务动作+status/activate）、download_best 目录/remote/参数、默认目录回退、yt-dlp 预检、迟到 X 封面写已完成并落盘、空结果保留任务、退出取消不写。
- 文档：新增 docs/decisions/107-browser-direct-page-actions.md、108-browser-download-best-parity.md；更新 DEVELOPMENT 决策索引/浏览器桥描述/已知边界、FEATURE_PARITY_CHECKLIST 状态与验收勾选、DELIVERY、MANUAL_FOLLOWUPS、decisions/README 与 80 的更新说明。D-01 的 parse_gif 结果通知仍按 D-09（P2）待办；D-09 未做。
- 验证：`CGO_ENABLED=0 go test -count=1 ./...` 24 个包全部 ok；`CGO_ENABLED=0 go vet ./...`、`CGO_ENABLED=0 go tool mygo vet ./...` 通过；`CGO_ENABLED=0 go build ./...` 通过。未升版（版本仍 .13）、未重建 dist、未 push。

## 交付后追加（2026-12-21，决策 109）

- 用户指定做 D-09 动图解析结果系统通知。开始前工作区干净（HEAD c5b71cb，已含 D-01/D-02）。
- `internal/ui/pages/gifpage/actions.go`：`finishParse` 在代次/停止守卫后三路调用 `notifyParseResult` → `app.Notify`（沿用 toast 开关 + 焦点门控）：成功 headline `解析成功`，body = 推文标题或 URL + `共解析到 N 个动图、M 个视频`（无视频时 `共解析到 N 个动图`）；0 条 headline `未找到动图` + `该链接没有动图或视频（推文只含图片）`；失败 headline `解析失败` + URL + 错误摘要（`truncateRunes(msg,200)`，超时文案 `解析超时，请稍后重试`）。点击回调 `p.app.ShowPage("gif")`。旧解析被取代/Stop 时 `gen` 或 `stopped` 守卫提前返回，不发通知；下载完成通知未动。
- 路由：`app.Hooks` 新增 `ShowPage func(pageID string)` 与 `(*App).ShowPage(id)`（无路由时回退 ShowWindow）；`desktop.run` 注册 `ShowPage: d.showPage`，`d.showPage` = host.Go(id) + showMain()；`desktop.go` 提取 `toastGateOpen(toastEnabled, focused, visible)` 并供 `d.notify` 使用（行为不变；cfg=nil 视为开启）。
- 测试：新增 `internal/ui/pages/gifpage/notify_test.go` 6 项（成功含 2动图+1视频计数与点击路由、纯动图摘要、未找到（含空标题回退 URL）、失败/超时/超长截断、取代旧解析不通知、Stop 取消不通知）；新增 `desktop_notify_test.go` 2 项（gate 真值表、App.ShowPage 路由/回退）。首轮截断期望少算了 `truncateRunes` 追加的 `…`，改断言后 `go test ./internal/ui/pages/gifpage .` 通过。
- 文档：新增 docs/decisions/109-gif-parse-result-notifications.md；更新 DEVELOPMENT 决策索引/通知描述/已知边界、FEATURE_PARITY_CHECKLIST (D-09 ✅、D-01 关联验收勾选、D-10 部分更新)、DELIVERY 通知行与限制、progress。未升版（仍 .13）、未重建 dist、未 push。

## 交付后追加（2026-12-21，决策 110）

- 用户确认按 MyGo Music 路线做 D-05（m00613：“发版即推 release，但需要我明确允许后才发版”）。开工时工作区干净、HEAD d66d00c（D-09）领先 origin 19；版本保持 261220.13；本轮未 push/打 tag/触发 workflow/发布，唯一一次发布仍须用户明确允许。
- 密钥：已用 `CGO_ENABLED=0 go tool mygo keygen -o <仓库外密钥目录>` 生成 Sookit 专用更新密钥对；`mygo.json updates` 写入 publicKey 与实际 `github`、`tagPrefix:"build."`。私钥只在仓库外，绝不入仓库；用户待把私钥内容保存为 GitHub Secret `MYGO_UPDATER_PRIVATE_KEY`。
- Sookit 本体：`internal/app/selfupdate.go` 新增 `SelfUpdater` 接口与 `App.SelfUpdate`；根包 `updater_plugin.go` 的 `installNativeUpdater()` 在 `mygo.Updater.Enabled()` 时 `mygo.Use(updater.New(updater.Options{Language:"zh-Hans"}))`（纯原生无 WebView）。设置页 viewAbout 原生模式：新版本/上次检查、自动检查/自动下载并安装开关（`ui.Watch`→插件 setter，插件 OnChange 回刷）、检查按钮；托盘加“检查更新…”。原生不可用保留手动检查+打开 Release+忽略版本；新增 `SaveIgnoredUpdateVersion` 按钮（仅点击写 config）与 aboutLatest/aboutIgnored 状态。
- 工具 watcher：新 `internal/update/watch.go` `WatchPolicy/ToolWatchPolicy` 2s 首查、成功 4h±15% 抖动、失败 5m 起倍增封顶 1h；settingspage/`tools_watch.go` `startAutoToolsWatch`（`AutoUpdateChecks` 仅 desktop.setup 开，tests 关）→ `toolsWatchLoop` 每轮按生效源调 `CheckToolsUpdate`/`CheckPathUpdate`，c.Post 回 UI。自动结果写 ytNotice（不覆盖忙/手动提示），新版本通知去重并遵守 toast 门控，点击设置页；下载成功新增“组件更新完成”通知。`refreshToolsWorker` 在 AutoUpdateChecks 时跳过挂载时的重复网络校验。
- 发布：新增 CHANGELOG.md（`## 261220.13`）与 `.github/workflows/release.yml`（build.* tag/workflow_dispatch → CHANGELOG draft Release → host 构建 + `go tool mygo build -upload` + 规范 `Sookit-Setup-<version>.exe`/`.sha256` 上传，人工 Publish）；ci.yml 改 `go tool mygo build` 带 NSIS 安装器 artifact，移除对 plugins/updater 的禁止匹配。
- 测试：新增 `internal/update/watch_test.go` 3 项、settingspage `selfupdate_test.go` 2 项、`tools_watch_test.go` 3 项（tools 源循环/通知/去重/取消，PATH 源通知/去重，更新完成通知点击）。全量 `CGO_ENABLED=0 go test -count=1 ./...` 首次运行 internal/proc TestCaptureBytesContextCancelsProcessTree 与 internal/queue TestCancelKillsRealProcessTreeAndCleansWorkspace 各出现一次旧进程取消超时；单独复跑分别 1.15s/1.76s 通过，随后全量重跑 24 包全部 ok。`CGO_ENABLED=0 go vet ./...`、`go tool mygo vet ./...`、`CGO_ENABLED=0 go build ./...` 通过，gofmt 无差异、git diff --check 通过。`CGO_ENABLED=0 go tool mygo build` 无私钥时成功产出 NSIS 并提示跳过签名更新包（build tags 含 mygo_updates；本地 build/ 未跟踪）。
- 文档：新增 decisions/110；更新 DEVELOPMENT 索引/发布流程/更新边界、FEATURE_PARITY_CHECKLIST D-05 全部 [x]、DELIVERY、MANUAL_FOLLOWUPS、decisions 79/82、README、本文件。未升版、未重建 dist、未 push；真实 Release 更新/回滚端到端待 Secret + 用户授权发版后验证。

## 2026-12-21 路线 B：自维护 NSIS + 只让更新器提权（决策 111，部分取代 110）

- 用户选择“只让更新器提权”，要求 NSIS 支持可安装 Program Files、自定义组件选择页、卸载可选删 %APPDATA%\Sookit 与 %LOCALAPPDATA%\Sookit；m01015 “开始”。HEAD 为 ab2e187，分支 feat/mygo-native-rewrite；未升版、未 push/打 tag/发布。
- 更新：移除根包 updater_plugin.go、internal/app/selfupdate.go 与 App.SelfUpdate；main.go 在单实例锁前处理 --sookit-update-helper，调用 update.RunSelfUpdateHelper(strings.TrimPrefix(appVersion,"build."))。新增 internal/update/selfupdate_status.go（固定状态文件 %APPDATA%\Sookit\updates\self-update-status.json、取消标记 self-update-cancel、phase/percent/message/version）与 selfupdate_helper_windows.go（windows.ShellExecute runas 同 exe、mygo.Updater.Enabled/Check、Update.Install(ctx, progress) 签名校验/下载/替换/回滚、HKLM DisplayVersion 补刷新）。
- 设置页：selfupdate.go 重写为手动检查（2s/4h±15%/5m→1h watcher via WatchPolicy）、状态结果/通知去重；“下载并安装更新”触发 helper，160ms 轮询状态文件、40min 超时、状态文件显示进度、可写取消标记，done 后普通权限主进程 App.Relaunch()；“打开 Release 页面”“忽略此版本”保留；删除原生插件设置；AutoSelfUpdateChecks 由 desktop.setup 开、测试可覆写 hooks（StartSelfUpdateHelper/ReadSelfUpdateStatus/RequestSelfUpdateCancel/RelaunchApp）。删 aboutSelfLastCheck 临时字段，旧 onCheckSelfUpdate 委托 startManualSelfUpdateCheck，selfUpdateNotice 文案更新。
- 安装器：新增 packaging/installer/installer.nsi（Unicode MUI2+nsDialogs，简体中文）默认 $PROGRAMFILES64\Sookit/管理员，可改目录末级规范 Sookit；自定义组件页 完整/精简/自定义 + FFmpeg+ffprobe、yt-dlp+Deno、开始菜单/桌面快捷方式；已存在可选组件不覆盖（不降级）；写 HKLM Uninstall\com.sookit.desktop、Uninstall.exe、.mygo-files、File /r 干净 stage；旧 HKCU per-user 安装提示先卸载不自动删；卸载 custom page 两个默认不勾的复选框删 %APPDATA%\Sookit / %LOCALAPPDATA%\Sookit，/S 默认保留；安装/卸载前 taskkill /F /IM Sookit.exe（先确认，静默直接继续）；不自动启动已安装程序。
- 构建：新增 scripts/fetch-installer-components.ps1（FFmpeg 8.1.1 固定 URL+SHA-256 6f58ce...；yt-dlp/Deno 每次 GitHub releases/latest API 取最新资产并用 API digest 校验；实际下载验证 latest yt-dlp 2026.12.12、Deno v2.9.9，FFmpeg/ffprobe 96MB 级；payload/cache 在 build 下，不入库）；scripts/build-installer.ps1（检查 stage、准备干净 build/installer-stage、支持 -SkipFetch、查找 makensis、输出绝对 dist/Sookit-Setup-<version>.exe+SHA256）；scripts/build-release.ps1 改 go tool mygo build -skip-installer + 调用 build-installer（参数 -SkipComponentFetch，默认获取组件），不再复制 MyGo raw NSIS。build-installer.ps1 + 占位 payload 已用 NSIS 3.13 编译成功（无警告）。
- 工作流：ci.yml go tool mygo build -skip-installer → choco install nsis → scripts/build-installer.ps1 -OutputDir dist → artifact 上传 dist/Sookit-Setup-*.exe 与 .sha256（不再上传 MyGo setup）；release.yml 安装 NSIS → go tool mygo build -skip-installer -upload（MyGo 签名更新）→ build-installer.ps1 → upload 规范安装器+SHA → 人工 Publish。仍需用户明确授权才可 push/tag/触发/发布；Secret MYGO_UPDATER_PRIVATE_KEY 已存在（不打印）。
- 测试：新增 internal/update/selfupdate_status_test.go（状态往返/取消/清理）与 selfupdate_helper_windows_test.go；settingspage/selfupdate_test.go 重写（手动检查→helper 启动→42% 下载/取消→重试→安装→Relaunch、忽略版本、自动检查通知/去重/取消 watcher），deps_test TestAboutSelfUpdateFlow 断言更新。运行 CGO_ENABLED=0 go test -count=1 ./... 24 包全 ok；go vet ./...、go tool mygo vet ./... 全通过（03:45 记录）。
- 文档：新增 decisions/111-self-maintained-nsis-and-elevated-update-helper.md，110 顶部注明部分取代；更新 DEVELOPMENT 打包/发布/自更新边界/决策索引、FEATURE_PARITY_CHECKLIST D-05、DELIVERY、MANUAL_FOLLOWUPS §2/§4/§6、README、本文件、CHANGELOG（待在本条后确认）。
- 已实际重编：go tool mygo build -skip-installer 生成新 Sookit.exe；build-installer.ps1 用真实组件（FFmpeg 8.1.1、yt-dlp 2026.12.12、Deno v2.9.9）编译出最终包含旧 Inno 迁移逻辑的 dist/Sookit-Setup-261220.13.exe（约 108.6MB，SHA-256 a350c93a...；构建脚本正常退出并写 .sha256）。用临时数据目录直接运行 --sookit-update-helper 确认 helper 入口可到达 mygo.Updater.Check（旧 GitHub 发布最高 build.* 没有 MyGo 清单，返回 404 写 failed 状态；未安装/改系统）。
- 尚待：在真实 Windows VM 验证 UAC/Program Files/安装卸载/旧 per-user 提示/真实 Release 更新回滚；go test 全量最终重跑、git diff --check、本地 commit。未 push/未打 tag/未发布；版本仍 261220.13。

## 2026-12-21 旧 PyQt6 / Inno Setup 就地迁移补充（决策 111 追加）

- 用户确认补旧 Inno 迁移并明确要求“用户之前装的 tools 需保留”。installer.nsi 增加 SetRegView 64（安装与卸载 .onInit）；DetectInnoInstall 读 HKLM/HKCU 旧 Inno 卸载键 {F3A8B7C2-5E4D-4A2B-9C1E-8B7D6A5F4E3D}_is1 的 InstallLocation / Inno Setup: App Path；发现旧安装后沿用旧目录并 ACCEPT（非静默确认才能继续；/S 直接迁移；目录页 PRE Abort 跳过且 /D 不再改向）。
- MigrateFromOldInno：若旧 $INSTDIR\tools 存在，先 Rename 到同卷 $INSTDIR.migrating-tools（失败就停止不删文件）；删除旧快捷方式；RMDir /r $INSTDIR 清除旧 PyQt6 文件与旧 unins000.*；重建目录后把 tools 原样移回；恢复失败保留暂存并提示；删除 HKLM/HKCU 旧 Inno 卸载键；不执行旧卸载器、不动 %APPDATA%\Sookit 与 %LOCALAPPDATA%\Sookit。可选组件节继续对已存在 ffmpeg/yt-dlp 跳过覆盖（用户之前的 tools/后续更新保留）。

## 2026-12-21 CI 失败排查与测试环境修复


## 2026-12-21 P1/P2 清单补齐（决策 113–118）

- 用户授权不中途确认一次完成剩余 P1/P2，并明确监控页卡片/详情/按钮参照旧版截图、yt-dlp/Deno 更新参照 Sookit 自更新提权机制。
- D-03/D-04（113）：监控卡片改 16:9 封面→标题→频道→状态→预计开播→观看/立即开始/删除（下载中取消），后台五档封面加载与占位；完成后后台写 `<safe_title>_cover.jpg`（旧版 Unicode 过滤、原子覆盖、取消清理、不占队列）；队列 FAILED 清理、等待重试并按轮询间隔自动重启（无次数上限），终结事件与入队快速路径按 taskID 去重；新增 cover_retry_test。
- D-06（114）：同 exe `--sookit-tools-update-helper` UAC 助手 + `tools-update-status.json`/`tools-update-cancel`；受限目录预检/ErrNeedsElevation 自动转提权，可写目录进程内；逐组件状态/部分失败/取消可读，取消清理临时文件且不启后续组件；设置页取消按钮与状态进度；新增 tools_helper_test/deps_helper_test。
- D-07（115）：kit/drop.go + 页面根 OnFileDrop/OnDataDrop + 输入目标/焦点；工具页填路径（提取页优先视频），URL 页填链接文本并提示拒绝本地文件/无效负载；新增各页 drop 测试。
- D-08（116）：嗅探按钮运行中切换“停止嗅探”，代次作废+取消 context/进程树+取消封面兜底+复位提示不报失败；迟到结果丢弃可立即重嗅探；新增/更新 sniff 测试。
- D-10/D-11（117）：监控/嗅探/动图/浏览器封面通知点击 ShowPage 对应页，队列通知切进行中/已完成标签，完成点击同时打开存在输出目录；status.dark 每次读取当前解析主题并可无重启切换；新增 route/desktop_d10_d11 测试。
- D-12/B（118）：保留 PNG/JPEG/GIF 封面格式边界（监控 WEBP 占位回归），B-01～B-07 保留记录；文档更新 README/DEVELOPMENT 索引/DELIVERY/MANUAL_FOLLOWUPS/CHANGELOG/清单。
- 验证：全量测试首轮除既有 `internal/proc` 取消用例在负载下偶发 6.9s 超时（单独 -count=2 通过）外全部通过；最终 gofmt/vet/mygo vet/build/重跑门禁见交付记录。未升版、未 push、未发布；真实 Program Files UAC 组件更新/Explorer 拖放/通知中心待人工验证。

## 2026-12-21 工具页拖放目标主题色高亮（决策 119）

- 用户反馈工具页拖入本地文件时难确认目标框；方案对齐并确认后实现：`internal/ui/pages/toolspages/{common,burn,replace,extract}.go` 用 MyGo `OnFileDragOver` 驱动单一悬停来源信号，只给实际接收输入框加主题色边框/外环/淡底纹；输入间切换交接、页面兜底、离开放下清除均与既有写入规则一致且几何不变。
- 实测追加：用户指出 Sookit 未聚焦（Explorer 拖入）时高亮不能变灰。新增 `kit.ActiveAccent()` 返回当前真实主题强调色（绑定内读 `themeRevision`，不读失焦 `Palette.Accent`），三页高亮改为使用它；亮/暗 × 薄荷绿/道奇蓝在 `SetWindowActive(false/true)` 下均保持真实主题色。
- 新增 `drop_highlight_test.go`：三页真实输入/页面兜底目标追踪、切换、离开与放下清除、路径写入、几何稳定；主题色矩阵 + 窗口失焦像素外环断言；过期 leave 防护单测。
- 验证：定向测试通过；修改最终版 `CGO_ENABLED=0 go test -p 1 -count=1 ./...` 全包通过，`CGO_ENABLED=0 go test ./...` 通过；`go vet ./...`、`go tool mygo vet ./...`、`CGO_ENABLED=0 go build ./...`、`gofmt`、`git diff --check` 通过。默认并行早期在未改动的 `download/proc/queue/monitorpage` 偶发进程/3 秒计时超时，各包隔离多轮复跑通过（`proc ×3`、`monitorpage ×5`、`download ×3`、`queue ×3`），最终串行全量通过。未升版、未 push、未发布；真实 Explorer OLE 拖放仍待人工冒烟。

## 2026-12-21 标题栏玻璃模糊限定到窗口控制按钮（决策 120）

- 用户询问 title bar 的玻璃模糊能否只覆盖最小化/最大化/关闭三个键的范围；核对 MyGo beta.14 后确认应用层 `glass.Blur` 可限定到按钮矩形、`VibrancyUnderPage` 整窗材质不可裁剪，提出拆分方案并获确认后实施。
- `internal/ui/shell/shell.go`：`page-top-edge` 保留全宽拖动/回退但移除 `MaterialFunc`；新增同级 `window-controls-glass`（Label「窗口按钮玻璃」、`IgnoreInput(true)`、右上角绝对定位、宽 `TitleBar.Right`、高 `kit.WindowTopInset()`、背景透明），仅 Vibrancy 且 `Right>0` 时返回无着色 `glass.Blur{Radius:6}`；三键矩形为 138×46 DIP，少按钮时收窄、全屏宽高归零。
- 新增 `TestTitleBarBlurCoversOnlyWindowControls`：条纹页 + `Tester.Image` 像素断言（未模糊区对比度 255、按钮区 ≤8）、玻璃矩形 (862,0,138,46)、`IgnoreInput` 穿透拖动、`Right=46` 时宽 46 贴右、全屏零尺寸、无 Vibrancy 时整条顶部仍为不透明 #F3F3F3 回退。
- 新增 `docs/decisions/120-titlebar-blur-over-window-controls-only.md`，决策 97/98 标注修订关系；同步 DEVELOPMENT 正文与索引、DELIVERY。未升版、未 push、未发布。
- 验证：定向 shell 测试通过；gofmt 无差异、`git diff --check` 通过；`CGO_ENABLED=0 go test -count=1 ./...` 全包通过；`CGO_ENABLED=0 go build ./...`、`go vet ./...`、`go tool mygo vet ./...` 全部通过。无头 Tester 不绘制 MyGo 原生按钮，真实桌面视觉冒烟未做。

## 2026-12-21 移除侧栏底部导航上方分隔线（决策 121）

- 用户反馈底部“任务队列/设置”视觉上比顶部导航更松；核对截图与代码确认上下按钮参数、胶囊高度和间距一致（决策 100：项高 34 DIP、Sidebar 内边距 10、项间距 2），接着用户明确要求“把 Divider 分隔线隐藏掉就行了”。
- `internal/ui/shell/shell.go` 的 `sidebar()` 删除 `hasPinned()` 分支里的 `ui.Divider()`；外层固定列、`nav-footer` 的贴底样式及所有导航项参数/状态完全不变，没有新增替代线或背景。
- 新增 `TestSidebarHasNoFooterDivider`：通过 `Tester.AccessAll()` 断言无障碍树中不再有 `ui.RoleSeparator`；既有 `TestHostPinnedNavigationBadgeAndLayout` 等定向 shell 测试继续通过。
- 新增 `docs/decisions/121-hide-sidebar-footer-divider.md`，同步决策 98 修订备注、DEVELOPMENT 索引与 DELIVERY。未升版、未提交或发布。
- 验证范围：定向 shell 测试、gofmt 与 `git diff --check` 通过。全量测试启动后在既有 `internal/browser` 的 `TestBuiltNativeHostBinaryCapabilities` 遇到 Windows `0xc0000142` 构建错误，随后用户明确“全量测试不用跑了”，因此按指示停止，不重跑；全量 build/vet 本次未继续执行，不宣称全量门禁通过。
- 补充（用户要求提交、AGENTS.md 更新提交门禁后）：以 `CGO_ENABLED=0 go test -p 1 -count=1 ./...` 重跑全量测试，全部包通过；`CGO_ENABLED=0 go build ./...` 与 `git diff --check` 通过；此前 `0xc0000142` 未复现。

## 2026-12-21 源码模式浏览器桥接产物自动准备（决策 122）

- 用户反馈源码运行时设置页“本机组件需要处理”、诊断缺少 `build/browser-bridge/com.sookit.browser.json` 与 `source-launch.json`、HKCU 指向 Program Files 且没有“修复”按钮；排查确认新仓缺少旧仓 `register_browser_bridge.py` 等价的源码桥接生成入口。
- 新增 `browser.PrepareSourceBridge`：源码布局用 Go 构建 `build/browser-bridge/sookit-native-host/sookit-native-host.exe`，写 `source-launch.json`（`[绝对 go.exe, run, ., --silent]`、cwd=源码根）和固定 origin 的 host 清单；只写 `build/browser-bridge`，不写注册表。
- `Diagnose`/`Repair` 对扩展完整且仅生成产物缺失或损坏的源码布局给出可修复：修复先准备产物，再探测/按需重建宿主，最后写 HKCU；扩展损坏或打包布局仍不可自动生成、不探测不写注册表。
- 新增 `cmd/browser-bridge`（`--build-only`）与 `scripts/register_browser_bridge.ps1`（`-BuildOnly`），并补充 `docs/decisions/122-source-bridge-auto-prepare.md`、DEVELOPMENT/差异清单/MANUAL_FOLLOWUPS。
- 实测：`go run ./cmd/browser-bridge --build-only` 与脚本 `-BuildOnly` 生成产物成功；完整修复前 HKCU/HKLM 均指向 `D:\Program Files\Sookit\com.sookit.browser.json`，运行完整修复后 HKCU 改为 `D:\project\sookit-mygo\build\browser-bridge\com.sookit.browser.json`、HKLM 未变；真实 `Diagnose` 返回 `ok=true can_repair=false registered=true issues=[]`。
- 验证：`CGO_ENABLED=0 go test ./... -count=1` 全包通过，`CGO_ENABLED=0 go build ./...`、`git diff --check` 通过。真实 Chrome 扩展冷启动（`go run . --silent`）未端到端验证；未升版、未 push、未发布。

## 2026-12-21 监控卡片改用已完成页缩略图网格并等比缩小（决策 123）

- 用户反馈直播监控封面太大，要求封面大小对齐「已完成」页，卡片与按钮等比缩小。核对：监控卡片原为 48.5% 宽（Min320/Max520）的 Wrap 行，封面近 500 宽；已完成页为 250–500 DIP 自适应列网格，881 DIP 窗口下封面约 250×140。
- `internal/ui/pages/monitorpage/page.go`：`cardsView` 改用 `ui.Box` + `Padding(8)` + `Columns(RepeatAutoFill(Fr(1).Min(250).Max(500)))` + `GapX(16)/GapY(24)`（Key `monitor-grid`）；`cardView` 改 `Width(Fill)`、内边距 12→8、间隔 10→8、圆角 12→10；`cardCover` 增 `MinHeight(140)`、圆角 10→8；`cardDetails` 间隔 6→4、标题 16→15；`cardError` 内边距/间隔/圆角收紧；三按钮共用 `monitorActionButtonStyle`（`Grow(1), MinWidth(0), Height(30), Padding(4,8), Radius(8), FontSize(13), FontWeight(Medium)`）。Key、按钮顺序/可见条件/点击行为、封面加载/重试/自动封面均未改。
- 新增 `internal/ui/pages/monitorpage/card_layout_test.go` `TestMonitorCardGridMatchesCompletedThumbnailSize`：加载真实解码封面，在 881/1400/700 DIP 三宽度断言封面宽=卡片内容宽（约 244/236/292，处于已完成页同款 230–295 范围）、高按 16:9 且 ≥140、三按钮等分宽（容差 2 DIP 描边差）、高 30 DIP。临时 `ui.Tester.Image()` 无头预览（1100×860、881×640）已目检，脚本与图片已删除。
- 文档：新增 `docs/decisions/123-monitor-card-grid-scale.md`，同步 DEVELOPMENT 索引、决策 113 修订备注、DELIVERY 顶部增量。未改版本号。
- 验证：`CGO_ENABLED=0 go test -count=1 ./internal/ui/pages/monitorpage/...` 通过；`CGO_ENABLED=0 go build ./...` 通过；`gofmt` 无差异，`git diff --check` 通过。未跑全量 `go test ./...`（单文件 UI 局部改动，按 AGENTS 约定只跑受影响包测试）；未 push/发布。

## 2026-12-21 监控卡片间距优化（决策 124，修订 123）

- 用户提供新截图反馈“卡片内组件过于紧凑了，且组件距卡片边缘太近，请优化”。核对：决策 123 把卡片内边距 12→8、主间隔 10→8、详情行距 6→4、标题 16→15、按钮高约 36→30 后，内容贴边且四行详情挤在一起。
- `internal/ui/pages/monitorpage/page.go`：`cardView` Padding 8→12 / Gap 8→12 / Radius 10→12；`cardDetails` Gap 4→6、标题 15→16；`cardError` 内边距/间隔/圆角恢复 (8,10)/6/8；`monitorActionButtonStyle` Height 30→34、Padding (4,8)→(6,8)（仍 `Grow(1), MinWidth(0), Radius(8), FontSize(13), Medium`，操作行 Gap 8 不变）。网格 `Padding(8)` + `RepeatAutoFill(Fr(1).Min(250).Max(500))` + GapX16/GapY24 与封面 Fill/16:9/MinHeight140/圆角8/Contain 均保持决策 123 值；卡片水平内边距 +8 后封面宽相应减 8（881/1400/700 测试宽度约 235.7/230.4/284，仍处已完成页 230–295 范围）。
- `internal/ui/pages/monitorpage/card_layout_test.go`：按钮高度断言改 34 DIP；新增 `title.X ≥ 44.5` 断言（页边距 24 + 网格 8 + 描边 1 + 卡片内边距 12）防贴边回归；原封面比例/最小高与按钮等宽断言保留。
- 用 `ui.Tester.Image()` 重新导出 1100×860、881×640 预览并目检：四周留白与详情行距明显改善，881 窄列下“立即开始”仍完整显示；临时 `tmp_visual2_test.go` 与 `.tmp/monitor-layout-v2-*.png` 已删除。
- 文档：新增 `docs/decisions/124-monitor-card-breathing-room.md`，决策 123 加修订备注，同步 DEVELOPMENT 索引与 DELIVERY 顶部增量。未改版本号。
- 验证：`CGO_ENABLED=0 go test -count=1 ./internal/ui/pages/monitorpage/...` 通过；`CGO_ENABLED=0 go build ./...` 通过；`gofmt` 无差异，`git diff --check` 通过。未跑全量 `go test ./...`（单文件 UI 局部改动，按 AGENTS 约定只跑受影响包测试）；未 push/发布。

## 2026-12-21 监控按钮高度回退为 30 DIP（修订决策 124）

- 用户要求“按钮高度改回 30 DIP”。`internal/ui/pages/monitorpage/page.go` 的 `monitorActionButtonStyle`：`Height(34)`→`Height(30)`、`Padding(6,8)`→`Padding(4,8)`；`Grow(1)/MinWidth(0)/Radius(8)/FontSize(13)/FontWeight(Medium)` 与操作行 `Gap(8)` 不变。
- 卡片内边距 12、主间隔 12、详情行距 6、标题 16、错误块 (8,10)/6/8、自适应网格与封面 16:9/MinHeight140/圆角 8 全部保持决策 124/123 值，未受本次回退影响。
- `internal/ui/pages/monitorpage/card_layout_test.go` 的按钮高度断言改回 30 DIP；其余封面宽度/比例与按钮等宽断言、`title.X ≥ 44.5` 贴边断言保留。
- 同步更新 `docs/decisions/124-monitor-card-breathing-room.md`（最终值）、决策 123 修订备注、DEVELOPMENT 索引与 DELIVERY 顶部说明。
- 验证：`CGO_ENABLED=0 go test -count=1 ./internal/ui/pages/monitorpage/...` 通过；`CGO_ENABLED=0 go build ./...` 通过；`gofmt` 无差异，`git diff --check` 通过。未升版、未 push/发布。

## 2026-12-21 完成卡片命令条浅色底色改为纯白（决策 125，修订 95）

- 用户要求“底色改为#FFFFFF”。`internal/ui/pages/queuepage/page.go` 新增包级 `completedMenuBackground = s.LightDark(s.Hex("#FFFFFF"), s.Palette.Background)`，`completedMenu` 面板样式加入 `s.Background(completedMenuBackground)`：浅色 `#F1F5F4`→`#FFFFFF`，深色保持 `#0F1315`；悬停/危险色、描边、圆角 10、Padding/Gap、按钮与 Key 不变。
- 新增 `internal/ui/pages/queuepage/menu_style_test.go` 的 `TestCompletedMenuBackgroundColor`：在明/暗 Sookit 主题下点击已完成卡片封面打开命令条，采样面板内边距像素断言 `#FFFFFF` / `#0F1315`；修改前浅色断言失败（旧底色 `#F1F5F4`），修改后通过。
- 文档：新增 `docs/decisions/125-completed-menu-white-background.md`，决策 95 加修订备注，同步 DEVELOPMENT 索引与 DELIVERY 顶部增量。未改版本号。
- 验证：`CGO_ENABLED=0 go test -count=1 ./internal/ui/pages/queuepage/...` 通过；`CGO_ENABLED=0 go build ./...` 通过；`gofmt` 无差异，`git diff --check` 通过。未跑全量 `go test ./...`（单个页面局部改动，按 AGENTS 约定只跑受影响包测试）；未 push/发布。

## 2026-12-21 修复完成卡片「打开文件夹」不生效（决策 126）

- 用户反馈菜单的“打开文件夹”不生效。排查：完成记录路径均存在、业务回调测试通过，日志无失败；`desktop.openFolder` 经 `internal/proc` 启动 `explorer.exe` 时继承 `HideWindow:true + CREATE_NO_WINDOW|CREATE_NEW_PROCESS_GROUP`，Shell COM 枚举显示新建窗口 `Visible=False`（用户环境已有多个隐藏的 Downloads/PikPakDownloads 窗口），去掉隐藏参数后同一调用新增 `Visible=True` 窗口。
- `internal/proc/runner.go`/`proc_windows.go`/`proc_other.go`/`doc.go`：`Command` 新增 `ShowWindow bool`；`platformProcAttr(bool)` 在 true 时仅 `CREATE_NEW_PROCESS_GROUP`，默认隐藏属性不变；四处启动统一传 `c.ShowWindow`，`killTree` 仍隐藏。
- `desktop.go`：抽出 `openFolderCommand(p)`（目录→`explorer.exe <dir>`，文件→`/select,<file>`，设 `ShowWindow:true`）；`openFolder` 用该命令，失败日志条件改为 `ex.Err != nil || ex.Code > 1` 并记录 Err。
- 新增 `internal/proc/proc_windows_test.go` 的 `TestShowWindowProcAttributes` 与 `desktop_openfolder_test.go` 的 `TestOpenFolderCommandShowsExplorerWindow`；临时实验程序通过真实 `proc.Run(... ShowWindow:true)` 打开实验目录，COM 确认 `Visible=True`，测试后窗口已关闭、临时目录已删除（`.tmp/openfolder-experiment` 与 `%TEMP%/sookit-open-folder-experiment`）。未关闭用户既有的隐藏 Explorer 窗口。
- 文档：新增 `docs/decisions/126-open-folder-visible-explorer.md`，决策 95 加修复备注，同步 DEVELOPMENT 索引与 DELIVERY 顶部增量。未改版本号。
- 验证：`CGO_ENABLED=0 go test -count=1 . ./internal/proc/... ./internal/ui/pages/queuepage/...` 通过；`CGO_ENABLED=0 go build ./...`、`go vet ./internal/proc/... .` 通过；`gofmt` 无差异，`git diff --check` 通过。未跑全量 `go test ./...`（修改集中在桌面/进程包，按 AGENTS 约定跑受影响包）；未 push/发布。

## 2026-12-21 主题色切换按钮悬停/按下样式修复（决策 127）

- 用户附截图反馈“悬浮在主题色切换按钮上的样式太丑了吧”。截图选中薄荷绿按钮在悬停时底为浅灰绿而文字仍白。临时像素采样确认：`settingspage/page.go` 的 `accentButton` 只写了 Dynamic 常态样式，MyGo Button 默认 `Hover(SurfaceHover)`/`Pressed(SurfacePressed)` 覆写底色；选中薄荷绿实测常态 `#3A9B8A`→悬停 `#EFF6F4`→按下 `#DCEDE8`；未选中蓝常态与悬停同为 `#EFF6F4`。
- `internal/ui/pages/settingspage/page.go` 的 `accentButton`：预取 `option := s.Hex(color)`；选中分支增加 `Hover(Background(AccentHover), BorderColor(AccentHover))`、`Pressed(Background(AccentPressed), BorderColor(AccentPressed))`，保留 Accent/AccentText 与描边；未选中分支增加 Hover `Background(option.Alpha(0.12)), BorderColor(option.Alpha(0.65))`、Pressed `Background(option.Alpha(0.20)), BorderColor(option)`；几何、Key、点击/保存/回滚不变。
- 新增 `internal/ui/pages/settingspage/theme_accent_hover_test.go` 的 `TestAccentButtonHoverStates`：浅色主题下像素采样验证选中薄荷绿常态/悬停/按下/移开与 Accent、AccentHover、AccentPressed 一致，未选中道奇蓝悬停 `(224,242,255)`、按下 `(204,234,255)`，并断言文字对比度（选中悬停 ≥3.5、未选中悬停 ≥7）；点击选中蓝色后，指针仍悬停时底色跟随蓝色 AccentHover。
- 用 `ui.Tester.Image()` 目检悬停选中薄荷绿（深绿底白字）与悬停未选中道奇蓝（淡蓝底+蓝边+深字）两张整页截图；临时 `zz_accent_*_tmp_test.go` 与 `.tmp/settings-accent-hover-*.png` 已删除。
- 文档：新增 `docs/decisions/127-accent-button-hover-states.md`，同步 DEVELOPMENT 索引与 DELIVERY 顶部增量。未改版本号。
- 验证：`CGO_ENABLED=0 go test -count=1 ./internal/ui/pages/settingspage/...` 通过；`CGO_ENABLED=0 go build ./...` 通过；`gofmt` 与 `git diff --check` 无差异。未跑全量 `go test ./...`（仅设置页单个样式函数改动，按 AGENTS 约定跑受影响包）；未 push/发布。

## 2026-12-21 主题色切换按钮选中态与悬停态对调（决策 128，修订 127）

- 用户要求“把悬停态和选中态的样式调换一下吧”；确认选择“悬停预览 ↔ 选中样式对调”：选中项改为原悬停预览（淡色底+同色描边+深色字），未选中项的悬停改为原选中样式（选项自身纯色底+白字）。
- `internal/ui/pages/settingspage/page.go` 的 `accentButton`：抽共享 `hover := s.Hover(Background(option), TextColor(Palette.AccentText), BorderColor(option))` 与 `pressed := s.Pressed(Background(option.Mix(#000000, 0.12)), TextColor(Palette.AccentText), BorderColor(pressedColor))`；选中分支常态 = `Background(option.Alpha(0.12)), TextColor(Palette.Text), BorderWidth(1), BorderColor(option.Alpha(0.65))` + hover/pressed；未选中常态保持 `SurfaceHover` + `Palette.Text` + `Palette.Border` + 同一 hover/pressed。悬停/按下优先于选中，移开回选中淡色；悬停使用候选色自身而非当前 accent。几何、Key、选择/保存/回滚逻辑不变。
- 浅色实测：选中薄荷绿常态 `#E7F3F1` (231,243,241) → 悬停 `#3A9B8A` → 按下 `#338879` → 移开回 `#E7F3F1`；未选中道奇蓝常态 `#EFF6F4` → 悬停 `#0098ff` → 按下 `#0086E0`；点击选中蓝后指针仍悬停保持纯蓝，移开后为 `#E0F2FF`；蓝色选中时悬停薄荷绿仍为纯薄荷绿。深色：选中蓝常态 `#152C3C` (21,44,60)，悬停纯蓝；悬停未选中薄荷绿为纯薄荷绿。
- `internal/ui/pages/settingspage/theme_accent_hover_test.go` 回归测试改名为 `TestAccentButtonSelectedHoverSwap` 并重写断言，覆盖明暗主题下上述状态、文字对比度（淡底深字 ≥7、纯色白字 ≥3）及点击后从悬停回落到选中淡色。目检浅色选中、浅色悬停、深色悬停三张整页截图；临时探针 `zz_accent_swap_probe_tmp_test.go` 与 `.tmp/swap-*.png` 已删除。
- 文档：新增 `docs/decisions/128-accent-button-selected-hover-swap.md`，127 标注后续修订，同步 DEVELOPMENT 索引、DELIVERY 顶部与 progress。未改版本号。
- 验证：`CGO_ENABLED=0 go test -count=1 -run TestAccentButtonSelectedHoverSwap ./internal/ui/pages/settingspage/ -v` 通过；随后执行设置页全量测试与 `CGO_ENABLED=0 go build ./...`。未 push/发布。

## 2026-12-21 主题色切换按钮配色对齐侧栏选中态（决策 129，修订 128）

- 用户要求“选中态和悬浮态的颜色改为和侧栏选中态一致，未选中态改为使用该选项自身颜色的纯色底和白字”，随后补充“失焦不适用这几个按钮”。
- `internal/ui/pages/settingspage/page.go` 的 `accentButton`：共享 `hover`/`pressed` 都设为 `Background(s.Palette.SurfacePressed)`, `TextColor(Palette.Text)`, `BorderColor(s.Palette.SurfacePressed)`；选中常态同样使用 `SurfacePressed` 底 + `Palette.Text` 字 + `SurfacePressed` 描边；未选中常态 = `Background(option)` + `TextColor(Palette.AccentText)` 白字 + `BorderColor(option)`；按下不额外加深。未选中项在旧主题色选中时悬停也改用当前激活的 `SurfacePressed`（如薄荷绿主题下悬停道奇蓝为 `#DCEDE8`），以与侧栏选中态一致；点击切换为道奇蓝后 `SurfacePressed` 自动变 `#D2ECFF`。
- 曾尝试共享 `kit.InactiveSidebarPressed` 并让按钮读取 `WindowActive`，用户回复“失焦不适用这几个按钮”后已撤回全部失焦改动；`internal/ui/kit/theme.go` 与 `internal/ui/shell/shell.go` 最终相对提交 aa30130 无差异。
- 浅色实测：薄荷绿选中常态/悬停/按下 `#DCEDE8` + `#14221F` 深字；未选中道奇蓝常态纯蓝 `#0098ff` + 白字；薄荷绿主题下悬停/按下未选中蓝 = `#DCEDE8` + `#14221F`；点击后选中蓝常态/悬停 = `#D2ECFF` + `#14221F`；蓝选中时未选中薄荷绿常态纯薄荷绿 `#3A9B8A` + 白字、悬停 = `#D2ECFF` + `#14221F`。深色实测选中蓝 `#123C59` + `#ECF3F1`，未选中薄荷绿纯 `#3A9B8A` + 白字，悬停未选中薄荷绿 = `#123C59` + `#ECF3F1`。
- `internal/ui/pages/settingspage/theme_accent_hover_test.go` 重写为 `TestAccentButtonSidebarSelectedColors`，像素断言底色外还统计按钮内精确文字颜色像素（确认真实渲染的 `Palette.Text` 深色字 / `AccentText` 白字），并断言对比度：侧栏选中配色深字 ≥7，纯色底白字 ≥3。
- 文档：新增 `docs/decisions/129-accent-button-sidebar-selected-colors.md`，128 标注后续修订，同步 DEVELOPMENT 索引、DELIVERY 顶部与 progress。未改版本号。
- 验证：`CGO_ENABLED=0 go test -count=1 -run TestAccentButtonSidebarSelectedColors ./internal/ui/pages/settingspage/ -v` 通过；随后执行 `CGO_ENABLED=0 go test -count=1 ./internal/ui/pages/settingspage/...` 与 `CGO_ENABLED=0 go build ./...`。未 push/发布。

## 2026-12-21 主题色按钮悬停对应各自主题色并加边框（决策 130，修订 129）

- 用户要求“悬停态要对应各自的主题色，且加上边框”，随后补充“选中态也加上对应主题色边框”。
- `internal/ui/kit/theme.go`：内联 `#DCEDE8`/`#1D3A35` 提取为 `mintSurfacePressedLight/Dark`，`themed` 改用常量；新增 `AccentSurfacePressed(accent string) s.Color`（`AccentDodgeBlue` → `LightDark(#D2ECFF, #123C59)`，其他 → 薄荷绿 pair），供按钮按候选色取自身 SurfacePressed。
- `internal/ui/pages/settingspage/page.go` 的 `accentButton`：`option := s.Hex(color)`、`optionSelected := kit.AccentSurfacePressed(color)`；`hover` 与 `pressed` 均 `Background(optionSelected)`, `TextColor(Palette.Text)`, `BorderColor(option)`；选中分支常态 `Background(s.Palette.SurfacePressed)`, `TextColor(Palette.Text)`, `BorderWidth(1)`, `BorderColor(option)` + hover/pressed；未选中分支常态 `Background(option)`, `TextColor(Palette.AccentText)` 白字, `BorderWidth(1)`, `BorderColor(option)` + hover/pressed。背景、文字、边框在选中与悬停时均带主题色 1px 边框；不处理失焦；几何/Key/保存回滚不变。
- 实测（浅色）：选中薄荷绿常态/悬停/按下 底 `#DCEDE8`、边框 `#3A9B8A`、文字 `#14221F`；未选中道奇蓝常态 底/边框 `#0098ff`、白字；薄荷绿选中时悬停/按下道奇蓝 底 `#D2ECFF`（蓝自身，不再 `#DCEDE8`）、边框 `#0098ff`、深字；点击选中蓝后悬停/常态 底 `#D2ECFF`、边框 `#0098ff`、深字；未选中薄荷绿常态 `#3A9B8A` 白字，道奇蓝选中时悬停 底 `#DCEDE8`（薄荷自身，不再 `#D2ECFF`）、边框 `#3A9B8A`、深字。深色：选中蓝常态 `#123C59` + 蓝边框 + `#ECF3F1`；未选中薄荷绿纯 `#3A9B8A` + 白字；悬停未选中薄荷绿 `#1D3A35` + 薄荷绿边框 + `#ECF3F1`。
- 回归测试 `internal/ui/pages/settingspage/theme_accent_hover_test.go` 重写改名 `TestAccentButtonHoverOwnAccentAndBorder`：采样按钮内部底色、顶部边框行（`ceil(Y)`）以及按钮内精确文字颜色像素，覆盖 `AccentSurfacePressed` 四个明暗 token、选中/悬停/按下/移开、各自的悬停底色、主题色边框与对比度（深底/浅底文字分别 ≥7、未选中白字 ≥3）。目检浅色选中薄荷绿、同状态悬停、悬停道奇蓝三张整页截图；临时探针 `zz_hover_border_probe_tmp_test.go` 与 `.tmp/hover-border-*.png` 已删除。
- 验证：定向 `TestAccentButtonHoverOwnAccentAndBorder` 通过。因跨包改 `kit`，运行 `CGO_ENABLED=0 go test -count=1 ./...` 首次全量并发时 4 个不相关进程取消用例超时（`internal/download.TestContextCancellationKillsProcessTree`、`internal/gifconv.TestCancelKillsYTDLPProcess`、`internal/proc.TestCaptureBytesContextCancelsProcessTree`、`internal/queue.TestCancelKillsRealProcessTreeAndCleansWorkspace`）；单独重跑 `./internal/download ./internal/gifconv ./internal/proc ./internal/queue` 全部通过；随后 `CGO_ENABLED=0 go test -count=1 -p 1 ./...` 全量串行通过，`CGO_ENABLED=0 go build ./...` 通过，`git diff --check`/`gofmt` 无差异。未 push/发布。
- 文档：新增 `docs/decisions/130-accent-button-hover-own-accent-border.md`，129 标注后续修订，同步 DEVELOPMENT 索引、DELIVERY 顶部与 progress。未改版本号。

## 2026-12-21 设置页默认下载位置切换（决策 131）

- 用户要求设置页可选择默认“下载”文件夹或自定义默认下载路径，确认方案后实施。`internal/config/download_location.go` 新增 `download.default_dir_mode`（`system`/`custom`）与 `custom_default_dir`：旧配置/非法值回退系统模式，切换系统时保留清洗后的自定义路径；自定义目录校验绝对路径、不存在则创建并做临时写入探测；`Store.Update` 增加保存失败时恢复缓存快照，避免界面回滚但内存仍残留失败值。
- `internal/app/app.go` 保留 `DownloadsDir()` 为系统 KnownFolder，新增 `DefaultDownloadDir()` 应用配置；`tasks.go` 的任务入队、浏览器封面及嗅探/动图/监控默认目录调用统一改用该解析器。队列 `Options.DownloadsDirFunc` 在 workspace 最终移动失败回退时动态解析当前默认目录；已排队/运行任务的目标不变，页面显式保存目录仍优先。
- `internal/ui/pages/settingspage/page.go` 下载设置顶部新增“默认下载位置”下拉（`download-default-location`）与路径显示/“选择文件夹…”（`download-custom-pick`）；首次选自定义自动打开文件夹选择器，取消/错误/非法目录/配置写失败恢复原模式并提示，后台检查目录并 `Context.Post` 回 UI，操作期间禁用控件，成功后立即生效。
- 新增/扩展 `internal/config/download_location_test.go`、`internal/app/download_location_test.go`、设置页、嗅探、动图、监控及 `internal/queue/workspace_test.go` 回归：覆盖配置兼容/校验/缓存回滚、首次选择/修改/系统-自定义切换复用、取消与错误回滚、各入口与队列动态回退；测试使用临时目录、注入钩子或本机 `httptest`，不做公网真实下载。
- 验证：首次并行 `CGO_ENABLED=0 go test -count=1 ./...` 只有 `internal/proc.TestCaptureBytesContextCancelsProcessTree` 高负载超时（11.94s，历史时序抖动）；单包复测 5.595s 通过，随后 `CGO_ENABLED=0 go test -count=1 -p 1 ./...` 全量通过；`CGO_ENABLED=0 go build ./...`、`go vet ./...`、`go tool mygo vet ./...` 通过；`gofmt` 与 `git diff --check` 无差异。未升版、未 push、未发布。
- 视觉：`ui.Tester` 881×640 无头渲染检查系统/自定义两种布局，下拉、路径、按钮与下载设置卡片无重叠或溢出；临时探针和截图已删除。
- 文档：新增 `docs/decisions/131-default-download-location-switch.md`，106 加后续关系说明，同步 DEVELOPMENT 决策索引、DELIVERY 顶部增量与本文件。
- 用户追加：设置页“下载设置”移至“常规”正下方（区块顺序：常规 → 下载设置 → 浏览器扩展 → 依赖更新 → 个性化 → 关于），新增顺序回归测试。

## 2026-12-21 浏览器扩展设置三张卡片合并（决策 132）

- 用户附图要求把“允许浏览器扩展调用 Sookit”“Chrome 扩展”“本机组件”三张卡片合并。`internal/ui/pages/settingspage/browser.go` 的 `viewBrowser` 改为单个 `kit.Card`（Key `browser-settings-card`），内部依次包含开关行、`rowDivider()`、`Chrome 扩展` 标题/说明/安装引导、`rowDivider()`、`本机组件` 标题/状态/诊断操作/问题详情；保留原 `kit.CardTitleStyle` 子标题和全部开关、引导、诊断修复行为与 Key。
- `browser_test.go` 新增 `TestBrowserSettingsCardsShareOneContinuousSurface`：无头渲染并与卡片内边距表面像素比较，防止“Chrome 扩展”“本机组件”重新变成独立卡片；881×640 目检三组内容在同一张卡片内且无重叠/溢出，临时探针与 `.tmp` 截图已删除。
- 验证：`CGO_ENABLED=0 go test -count=1 -run 'TestBrowser|TestRenderAllSections|TestSettingsSectionOrder' ./internal/ui/pages/settingspage` 通过；随后运行设置页全量测试、`CGO_ENABLED=0 go build ./...` 与 `go tool mygo vet ./internal/ui/pages/settingspage`。未升版、未 push、未发布。
- 文档：新增 `docs/decisions/132-browser-settings-single-card.md`，同步 DEVELOPMENT 索引、DELIVERY 顶部与本文件。

## 2026-12-21 动图与直播监控默认下载目录空文案统一（决策 131 追加）

- 用户要求两个页面保存路径为空时的文案统一为“默认下载目录”。`internal/ui/pages/gifpage/page.go` 的输出目录输入框占位由“默认: 下载”改为“默认下载目录”；`internal/ui/pages/monitorpage/page.go` 的保存目录输入框占位由“默认: /下载”改为“默认下载目录”。仅改空值占位文案，不改变显式目录优先、默认目录解析、任务元数据和既有任务目标。
- 两页 `download_location_test.go` 新增占位文案断言：输入值保持为空，`AccessInfo.Placeholder == "默认下载目录"`。验证 `CGO_ENABLED=0 go test -count=1 ./internal/ui/pages/gifpage ./internal/ui/pages/monitorpage` 通过；随后运行 `CGO_ENABLED=0 go build ./...`、`go vet` 上述两包与 `go tool mygo vet` 上述两包。未升版、未 push、未发布。
- 文档：`docs/decisions/131-default-download-location-switch.md` 追加空路径提示条目与占位测试说明；本文件同步追加，并整理上一提交误置的 131 索引行到对应小节。

## 2026-12-21 视频嗅探页标题上端与侧栏选中项齐平（决策 133）

- 用户附图要求“视频嗅探”标题的上端与侧栏选中态上端齐平。`internal/ui/pages/sniffpage/page.go` 新增 `headerTopPadding float32 = 48`，`View()` 在 `kit.PageStyle` 之后覆盖 `s.PaddingTop(headerTopPadding)`；侧栏选中项盒顶 12+24+8+10=54 DIP，页头行顶 48 DIP + 22 DIP 粗体标题首行深色墨迹 6 DIP = 54 DIP。固定 48 不使用 `PageTop(2)`：全屏无标题栏时仍保持墨迹顶 54，且图标块顶 48 仍在 46 DIP 拖动条下方 2 DIP；其余子项沿用 PageStyle 的左右 24/底 28/间距 16，内容整体较原 `PageTop(20)` 上移 18 DIP。
- 新增 `internal/ui/shell/sniff_header_alignment_test.go` 的 `TestSniffHeaderTitleTopMatchesSelectedSidebarRow`：1131×731 真实壳层分别在 `TitleBar{Height:46, Right:138}` 与清空 TitleBar 两种状态扫描像素，断言选中侧栏项盒 Y=54、标题首个深色墨迹行 Y=54 且 `cleanShellTester` 通过；无头截图目检对齐且无重叠，临时探针与截图已删除。
- 验证：`CGO_ENABLED=0 go test -count=1 ./internal/ui/shell ./internal/ui/pages/sniffpage` 与 `CGO_ENABLED=0 go build ./...` 通过，`gofmt`/`git diff --check` 无差异。文档同步决策 133、DEVELOPMENT 索引/架构摘要、DELIVERY 顶部与本文件；未升版、未 push、未发布。

## 2026-12-21 全站页头统一与监控样式徽标（决策 134）

- 用户要求各页页头图标/文字大小统一为嗅探页样式，随后补充：徽标改用监控页样式，删除动图页右上角“GIF”与三个 FFmpeg 页右上角“FFmpeg”。新增 `internal/ui/kit/page_header.go`：`PageHeader` 统一 44×44 R12 图标块 + 24 图标、12 行间距、22 Bold 标题、2 列间距、13 Muted 单行副标题，可选标题右侧 8 间距徽标与行末 Action；`StatusBadge` 为监控页白底/1px 描边/6 圆点/13 Medium Muted 文字胶囊，支持动态文字与 tone 圆点色。
- 八页接入：嗅探动态状态（`sniff-status`）与监控任务计数（`monitor-count`）用监控样式徽标并内联标题右侧；动图页删除“GIF”；字幕烧录/音频覆盖/音频提取删除“FFmpeg”及旧 badge Key；队列刷新按钮保留右侧；设置保留 `settings-title`；各页私有尺寸/行内边距删除，页面级顶部起点与业务/Key 不变。
- 新增 `internal/ui/kit/page_header_test.go`（44 图标块、间距、徽标位置/白底像素、tone 切换与文字动态更新）与根包 `page_header_uniform_test.go`（八个真实页面在 1131×731 壳层均用共享页头、动图与工具页无独立徽标文本）；工具三页/动图测试更新；设置页连续表面测试采样移到卡片左内边距以避开页头 6 DIP 变化引起的滚动亚像素偏移。
- 八页 1131×731 截图目检通过，临时探针与截图已删除；`CGO_ENABLED=0 go test -count=1 ./...`、`CGO_ENABLED=0 go vet ./...`、`CGO_ENABLED=0 go tool mygo vet ./...`、`CGO_ENABLED=0 go build ./...` 全部通过。文档同步决策 134（133 标注修订）、DEVELOPMENT 索引/架构摘要、DELIVERY 顶部与本文件；未升版、未 push、未发布。

## 2026-12-22 页头徽标恢复行末靠右（决策 135，修订 134）

- 用户要求“徽标位置采取原来的靠右”。`internal/ui/kit/page_header.go` 将 `Badge` 从标题行内移到文字列之后的行末右侧槽位（`Action` 仍在行末；若两者并存则徽标在前、操作在后，均按行 Gap12 分隔）。`StatusBadge` 监控页样式不变。
- 嗅探状态徽标（`sniff-status`）与监控任务计数（`monitor-count`）恢复页头最右侧显示；动图/工具页已删除的静态徽标、队列刷新按钮、设置标题 Key 与各页尺寸/顶部起点不变。
- `internal/ui/kit/page_header_test.go` 断言徽标远离标题并推到右侧、操作在徽标之后 12 DIP；`TestAllPageHeadersUseShared44DIPTileAndAlignWithSidebar`（136 扩展）、shell 嗅探标题对齐、monitorpage/sniffpage 测试通过；1131×731 嗅探/监控页截图确认徽标靠右不遮挡；临时探针与截图已删除。
- 全量并行测试时 `internal/download.TestContextCancellationKillsProcessTree`（11.87s 取消超时）与 `internal/ui/pages/monitorpage.TestQueueFailureRetriesAndCleansFailedTask`（3s 重试等待超时）各出现一次历史高负载时序抖动，两包单独复测通过；串行全量 `go test -count=1 -p 1 ./...` 通过。未升版、未 push、未发布。

## 2026-12-22 所有页面页头与侧栏导航顶部齐平（决策 136，修订 133/134）

- 用户打开真实 Sookit 要求用 computer use 逐页检查；检查发现尽管 134/135 已统一尺寸与徽标靠右，但仅嗅探页标题与侧栏导航顶部齐平，监控/动图/工具/队列/设置页因分别保留 `PageTop(18/14/20/20/20)` 顶部起点而偏低 16/12/18 DIP，用户指出“要与侧栏齐平啊”。
- `internal/ui/kit/page_header.go` 导出固定 `PageHeaderTopPadding float32 = 48`；嗅探删除本地 `headerTopPadding`，监控/动图/工具三页/队列/设置全部改为 `s.PaddingTop(kit.PageHeaderTopPadding)`（保留各自其他内边距与间距）。页头行顶 48 + 22 DIP 标题首行墨迹 6 = 54 DIP，等于侧栏导航顶部行盒顶 12+24+8+10=54；固定值使全屏无控件时仍齐平。
- 根包测试改名 `TestAllPageHeadersUseShared44DIPTileAndAlignWithSidebar`：在 1131×731 真实壳层逐页切换八页，断言 `页头图标` 44×44、删除徽标不出现、主区标题首个深色墨迹行 Y=侧栏顶部导航行 Y=54；修复前监控等页失败，修复后八页全部通过。无头八页截图显示八页图标块顶均 Y=50.336、标题顶 54，目检无裁切/重叠；临时探针与截图已删除。
- 验证：`CGO_ENABLED=0 go test -count=1 ./internal/ui/... .` 全绿；最终 `CGO_ENABLED=0 go test -count=1 -p 1 ./...`、`CGO_ENABLED=0 go vet ./...`、`CGO_ENABLED=0 go tool mygo vet ./...`、`CGO_ENABLED=0 go build ./...`、`git diff --check` 全部通过。未升版、未 push、未发布。

## 2026-12-22 全页统一左右 24 DIP 页边距与 1000 DIP 居中内容（决策 137）

- 用户询问各页卡片左右边距是否不同，核对后确认公共 `PageStyle` 为 24、动图 20、队列 28、工具页 24 但仅有本地 920 居中；用户确认“全部统一为 左右 24 DIP，最大宽度920 DIP 并居中”，随后改为“最大宽度改为 1000 DIP 吧”，最终以 1000 DIP 定稿。
- 新增 `internal/ui/kit/page_content.go`：`PageHorizontalPadding=24`、`PageMaxWidth=1000`、`PageContent(gap, fill, body)`；`kit.PageStyle`/`PagePadding` 改用常量。八页正文统一放入 `PageContent`：嗅探16/监控12/动图10/队列18/设置16 均居中最大1000，前四页 `fill=true` 撑满剩余高度，设置与工具三页 `fill=false` 供 ScrollView；动图 PaddingX20→24、队列28→24，监控/工具/设置保持24；工具本地 `pageContent` 删除并改用共享 `kit.PageContent(16,false,...)`。
- 新增 `internal/ui/kit/page_content_test.go`（1440/1000/800 宽 X=220/W1000、X=24/W952、X=24/W752；fill 内容 Y48/H252）。根包八页测试增加 1131 宽 `页头图标` X=224 与 `Resize(1440,900)` 后 X=320 断言。更新 `queuepage.TestCompletedGridMatchesLegacyLook`：1440 宽受 1000 DIP 居中列约束保持三列（封面 X=234..1206 对称），881 三列/720 两列不变。
- 首轮全 `./internal/ui/... .` 时监控 `TestAutoCoverCancelledWhenCardRemoved` 在并行包负载下 3s 等待超时一次，单包与定向测试通过；其余 UI/根包测试通过。最终 `CGO_ENABLED=0 go test -count=1 -p 1 ./...`、`CGO_ENABLED=0 go vet ./...`、`CGO_ENABLED=0 go tool mygo vet ./...`、`CGO_ENABLED=0 go build ./...`、`git diff --check` 全部通过。未升版、未 push、未发布。

## 2026-12-22 下载设置拆分为三张卡片（决策 138）

- 用户要求把“下载设置”单卡拆成默认下载、yt-dlp、aria2c 三张。`settingspage.viewDownload` 改为三张 `kit.Card`：`download-default-card`（默认下载位置选择 + 系统目录/自定义目录块）、`download-ytdlp-card`（yt-dlp 并发分片数）、`download-aria2c-card`（加速开关 + 分隔线 + 连接数 + 缺失 aria2c 提示）。小节标题与 16 DIP 卡间距沿用；全部 Key、控件交互、禁用/保存/回滚逻辑不变。
- 验证：`CGO_ENABLED=0 go test -count=1 ./internal/ui/pages/settingspage` 与 `CGO_ENABLED=0 go build ./...` 通过。未升版、未 push、未发布。

## 2026-12-22 日志输出到 stderr 控制台并清理日志面板残留（决策 139）

- 用户要求“日志应该像原仓一样打印到控制台上”，随后补充界面已无日志面板，去掉相关冗余代码。对照旧仓 `src/sookit/__main__.py` 的 `logging.StreamHandler()`（默认 stderr）+ `RotatingFileHandler(1MB×3)`。
- `internal/applog/applog.go`：`New` → `newLogger(path, os.Stderr)`；每条日志按 `HH:MM:SS [级别] 消息` 在锁内同步写 stderr 后再写文件；控制台错误/无控制台忽略，文件打开失败仅控制台；`Close` 后全部静默；`Nop` 全丢弃。删除 `Entry`、`Subscribe`、`subs/nextID`、异步订阅 goroutine、`Recent` 与最近 500 行缓存。文件 1MB×3 轮转与行格式不变。
- `internal/ui/kit/components.go` / `kit_test.go`：删除无人调用的 `LogView` 及静态/信号测试、`slices` 导入；工具页使用的 `MonoStyle` 保留；页面既有的“不渲染日志面板”断言保留。
- 测试：`TestWritesToConsoleAndFile`（控制台与文件逐行一致、多行拆分）、`TestConsoleOnlyWhenFileUnavailable`、`TestClosedLoggerIsSilent`、`TestNopIsSilent`、`TestRotatesAtOneMegabyte`；另用临时 `.tmp/logsmoke` 真实运行 `applog.New` 确认 stderr 打印两行且文件一致（临时目录已删除）。
- 边界：源码运行（`go run .`、`启动Sookit.bat`）stderr 可见；`go tool mygo build` 的 GUI exe 从终端启动不自动附着父控制台（与旧仓 `console=False` 一致），本次未引入 `AttachConsole`。
- 验证：`CGO_ENABLED=0 go test -count=1 ./internal/applog ./internal/ui/kit`、全量 `CGO_ENABLED=0 go test -count=1 -p 1 ./...` 全部通过；`CGO_ENABLED=0 go build ./...`、`go vet ./...`、`CGO_ENABLED=0 go tool mygo vet ./...`、`gofmt`、`git diff --check` 通过。文档同步决策 139、DEVELOPMENT 模块表/索引、CHANGELOG、本文件。未升版、未 push、未发布。

## 2026-12-22 队列进行中卡片去掉状态竖线并增加右侧封面（决策 140）

- 用户提供任务队列截图并要求“任务队列的卡片太丑了，去掉左侧竖线，同时参考旧仓增加封面显示”。对照旧仓 `src/sookit/widgets/task_card.py` 的 YtDlpTaskCard/FfmpegTaskCard：进行中卡片为左侧信息、右侧 270×152 圆角封面（8 DIP 圆角、铺满裁切、灰底 VIDEO/MUSIC 占位）。
- `internal/ui/pages/queuepage/page.go`：`activeCard` 删除 4 DIP 宽状态色竖线，外层 Row Gap 14→18、Align Center；右侧新增 `activeCover`（固定 270×152、NoShrink、8 DIP 圆角 + Clip、`Fit(ui.Cover)`），无图复用 `taskCoverPlaceholder` 灰底（#DDDDDD/#999999）+ 42 DIP 图标。标题/徽标、进度、chips、输出目录、错误块、分隔线、所有按钮及 Key 不变；已完成页网格与命令条不变。
- `View` 快照 Effect 把 Active 与 Completed 两列表都交给既有 `ensureThumb`，共用 covers 缓存→cover_data→input_img→input_video 抽帧回写→cover_url 来源链，后台加载/抽帧/下载，UI 线程解码/发布；迟到封面可重试，任务完成直接复用已解码位图。`postSnapshot` 发布后调用 `pruneThumbs`，取消/移除后清 thumbState/thumbURL/位图，迟到 c.Post 不再发布无主缩略图。
- 新增 `TestActiveCardLegacyCoverAndNoAccentBar`（270×152 封面几何与图像填满、标题/状态/进度/按钮不碰封面、原左侧竖线区域强调色像素为 0、720 宽仍固定尺寸且不重叠）、`TestActiveCoverPlaceholderLateURLAndCancel`（无来源占位→迟到 cover_url 只下载一次→取消清理状态/URL/位图）、`TestActiveCoverSurvivesCompletion`（完成前后同一 `*ui.Bitmap`，切到已完成直接显示）。用临时测试渲染 1131×760 浅色 Sookit 主题预览目检并删除临时文件。
- 验证：`CGO_ENABLED=0 go test -count=1 ./internal/ui/pages/queuepage/...`、`CGO_ENABLED=0 go test -count=1 ./internal/ui/... .`、`CGO_ENABLED=0 go vet ./internal/ui/pages/queuepage/...`、`CGO_ENABLED=0 go tool mygo vet ./internal/ui/pages/queuepage/...`、`CGO_ENABLED=0 go build ./...`、`git diff --check` 全部通过。同步决策 140、DEVELOPMENT 模块表/数据约定/决策索引、决策 95 修订指向、CHANGELOG、DELIVERY。未升版、未 push、未发布。

## 2026-12-22 进行中任务封面改为嗅探页式等比不裁切（决策 141，修订 140）

- 用户追问“封面能不能学嗅探页一样不裁切”。`internal/ui/pages/queuepage/page.go` 的 `activeCover` 继续以 270×152 作为占位槽位；新增 `activeCoverGeometryFor(*ui.Bitmap)`，按嗅探页 `coverGeometryFor` 规则在 270×152 内取图片原始宽高比的最大等比矩形，外框随图收紧（16:9→270×151.875、4:3→约 202.67×152、1:1→152×152、9:16→85.5×152、21:9→约 270×115.71）。
- 有图时外层去掉背景、圆角与 Overflow Clip，图片改用 `Fit(ui.Contain)` 铺满同比例外框，8 DIP 圆角改由 `ui.Image` 的 `s.Radius(8)` 只裁实际图片；占位继续由 `taskCoverPlaceholder` 画 8 DIP 圆角灰底 + VIDEO/MUSIC 图标。信息列 `Grow(1), MinWidth(0)` 自动扩展，右侧封面对齐；已完成页仍按原网格 Contain 不变，来源链、迟到封面、完成复用与 prune 清理不改。
- 新增 `TestActiveCoverGeometryMatchesSniffPage`（nil 占位及 16:9、4:3、1:1、9:16、630:270 的紧贴比例/槽位上限/尺寸）；新增 `TestActiveCoverShowsWholePictureByAspect`（5 种比例真实 PNG 渲染，外框=图片 rect、比例正确、四边红色边框与蓝色中心像素全部保留，取消清理）；原 `TestActiveCardLegacyCoverAndNoAccentBar` 更名 `TestActiveCardCoverAndNoAccentBar`，16:9 预期更新为 270×151.875，并继续断言去竖线/不重叠/720 宽/清理。临时渲染 4:3 与 9:16 两张封面预览目检（截图与临时测试已删除）。
- 验证：`CGO_ENABLED=0 go test -count=1 ./internal/ui/pages/queuepage/...`、`CGO_ENABLED=0 go test -count=1 ./internal/ui/... .`、`CGO_ENABLED=0 go vet ./internal/ui/pages/queuepage/...`、`CGO_ENABLED=0 go tool mygo vet ./internal/ui/pages/queuepage/...`、`CGO_ENABLED=0 go build ./...`、`git diff --check` 全部通过。文档同步决策 141、决策 140 修订指向、DEVELOPMENT 模块表/决策索引、CHANGELOG、DELIVERY。未升版、未 push、未发布。

## 2026-12-22 修复任务队列暂停不生效：挂起整棵 Windows 进程树（决策 142）

- 用户反馈“任务队列的暂停不生效，请排查”。最初猜测 aria2c 但用户指出 aria2c 不存在；核对用户配置 `use_aria2c=true` 而应用根下没有 `tools/aria2c/aria2c.exe`/`tools/yt-dlp/yt-dlp.exe`，`download` 只在 bundled aria2c 存在时传参，因此实际走 PATH `D:\scoop\shims\yt-dlp.exe`。
- 真实慢速本地 HTTP + PATH yt-dlp 探针抓到进程树：shim 96580 → 真正 `D:\scoop\apps\yt-dlp\current\yt-dlp.exe` 90680 → PyInstaller 子进程 yt-dlp 97196；旧 `Running.Pause` 只 NtSuspendProcess 最外层 shim，内层继续下载并通过继承管道输出进度。修复前用 `cmd.exe /c ping.exe` 复现，暂停 1.8 秒进度行仍 3→5；修复后真实 yt-dlp 探针暂停期间行数 8→8 无增长，Resume 后继续 9、10 行，临时探针及文件已删除。
- `internal/proc/runner.go`：`Running` 新增 `pauseMu`/平台 `pauseState`；`Pause()` 冻结整树（Windows 先挂起根阻止再派生子进程，再 Toolhelp32 递归枚举全部后代、逐个挂起并循环快照到稳定，最多 64 轮）；`Resume()` 逆序先子后根，重复调用幂等；`Wait()` 在 cmd.Wait 返回后立即置 done 并释放保留句柄；非 Windows 以同接口保留单进程信号实现。
- `internal/proc/proc_windows.go`：`pauseState` 用 `OpenProcess(PROCESS_SUSPEND_RESUME|SYNCHRONIZE)` 保存每个被挂起进程的句柄到恢复/退出，避免 PID 复用误操作；跳过已退出/无效 PID，其他失败逆序恢复回滚并返回错误；根进程已结束时不假成功；`resumeHandles` 跳过已退出句柄。`proc.Running` 的旧 `PausePID/ResumePID` 保持单 PID 辅助，队列统一用 Running 方法。
- `internal/queue/manager.go`：`setPaused` 不再吞错误；`Pause`/`Resume` 失败时回滚状态（Paused↔Running）、发布 EventTaskUpdated 与 EventTaskLog `暂停失败: ...`/`继续失败: ...` 并返回 false；不覆盖已完成/取消终态。
- 测试：`proc` 新增 `TestPauseResumeProcessTree`（cmd→ping 输出停止/恢复/幂等）、`TestDescendantPIDsIncludesAllLevelsAndStopsAtCycles`（后代遍历与环保护）；`queue` 的 `TestPauseResumeRealProcess` 改名为 `TestPauseResumeRealProcessTree` 且改为 cmd→ping 父子树；新增 `TestPauseFailureRevertsToRunning`（已结束进程暂停失败、状态 Running、失败事件、可取消；重复 10 次通过）。同步决策 142、DEVELOPMENT 进程约定/索引、CHANGELOG、DELIVERY。
- 验证：首次全量并行 `go test -count=1 ./...` 因高负载出现多个既有取消超时用例及新失败用例时序抖动；修正测试稳定等待退出信号后，受影响包与最终串行 `CGO_ENABLED=0 go test -count=1 -p 1 ./...` 全包通过；`CGO_ENABLED=0 go build ./...`、`CGO_ENABLED=0 go vet ./...`、`CGO_ENABLED=0 go tool mygo vet ./...`、`CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./internal/proc`、`git diff --check` 通过。未升版、未 push、未发布。

## 2026-12-22 yt-dlp 与 ffmpeg 任务日志默认镜像到控制台（决策 143）

- 用户先问“yt-dlp和ffmpeg的日志会打到控制台吗”“可以输出到控制台吗”，随后明确选择“默认一直输出”。`proc.Command` 新增可选 `Tee io.Writer`：读取协程在合并 stdout/stderr、维护 400 行 tail 后把每行同时写 `Tee` 与原 `onLine`；`teeOutput` 把行内 `\r` 拆为独立进度行（跳过空白）、全局 `teeMu` 防并行任务交错、写失败忽略（无控制台的 GUI 版/管道关闭不影响任务）；任务日志、进度解析、`Exit.Tail` 与退出码不变，写入在读取协程不占 UI。
- 默认 `Tee: os.Stderr` 的任务型入口：`internal/download/run.go` `RunArgs`（yt-dlp 下载/字幕）、`internal/media/run.go` `RunFFmpeg`、`internal/media/functions.go` `BurnSubtitles`/`ReplaceAudio` 两阶段/`ExtractAudio`、`internal/gifconv/process.go` `runStreaming`（GIF 的 yt-dlp 下载/ffmpeg 编码）、`internal/subtitle/runner.go` `procRunner.Run`（字幕 yt-dlp/ffmpeg 流式）。`RunFFmpegCaptured` 改为直接走 `runFFmpegCommand` 且不镜像；`sniff -J`、工具版本探测/ffprobe、`gifconv.captureText`/`CaptureBytes*` 等元数据抓取不设置 Tee，避免 JSON/二进制刷屏。
- 测试：`proc_windows_test.go` 新增 `TestTeeMirrorsMergedOutput`（cmd 合并 stdout/stderr 两行，onLine 与 Tee 收到相同两行）与 `TestTeeSplitsCarriageReturnProgress`（`frame=1\rframe=2\r\rframe=3` → 三行）。临时 Go 探针实际调用 `download.RunArgs`（PATH yt-dlp，不可达本地 URL、`Diagnostics:true`）与 `media.RunFFmpeg`（`-version`），终端实际出现 `[debug]`/`[generic]`/`ERROR:` 与 ffmpeg 版本/库原始行；临时探针与文件已删除。
- 验证：相关包 `proc/download/media/gifconv/subtitle` 测试通过，最终串行 `CGO_ENABLED=0 go test -count=1 -p 1 ./...` 全包通过；`CGO_ENABLED=0 go build ./...`、`go vet ./...`、`go tool mygo vet ./...`、`GOOS=linux GOARCH=amd64 go build ./internal/proc ./internal/download ./internal/media ./internal/subtitle`、`git diff --check` 通过。文档同步决策 143、DEVELOPMENT 进程约定与决策索引、CHANGELOG。未升版、未 push、未发布。

## 2026-12-22 安装包核心恢复内置 aria2c（决策 144）

- 用户指出原仓 aria2c 随安装包提供；核对旧仓 `.github/workflows/release.yml` 下载 aria2 1.37.0、校验固定 SHA-256，`packaging/installer.iss` 主文件清单默认整包复制 `tools`（仅排除可选 FFmpeg/yt-dlp），所以原仓所有安装类型都带 aria2c。新仓迁移后的 fetch 脚本只抓 FFmpeg/yt-dlp/Deno，NSIS 也只有可选 FFmpeg/yt-dlp 段，只有旧 Inno 迁移会保留旧 `tools\aria2c`；确认是迁移回归，恢复核心内置。
- `scripts/fetch-installer-components.ps1`：新增 `$Aria2Url`（release-1.37.0 官方 `aria2-1.37.0-win-64bit-build1.zip`）与 `$Aria2Hash=67d015301eef0b612191212d564c5bb0a14b5b9c4796b76454276a4d28d9b288`；`Get-PinnedFile` 校验后缓存；独立临时目录解压并只复制 `aria2c.exe` 到 `build/installer-payload/aria2c/aria2c.exe`；finally 清理临时解压；必需载荷列表加入 aria2c。`scripts/build-installer.ps1` 新增 `Require-File` aria2c 载荷（缺失直接失败）；同步说明注释。
- `packaging/installer/installer.nsi`：在必需 `SecCore` 增加 `SetOutPath "$INSTDIR\tools\aria2c"` / `File "${PAYLOAD}\aria2c\aria2c.exe"`，完整/精简/自定义/静默安装始终安装；FFmpeg/yt-dlp 可选组件仍不覆盖用户已有版本，aria2c 随核心安装包更新（与原仓一致）。组件页说明改为核心与 aria2c 始终安装，升级提示同步。旧 Inno 迁移逻辑保留并在核心段写入 aria2c。
- 文档/许可：README 与 DEVELOPMENT、FEATURE_PARITY_CHECKLIST、MANUAL_FOLLOWUPS、DELIVERY 更新；新增 `docs/decisions/144-bundle-aria2c-in-installer.md` 并在决策 111 标注修订、DEVELOPMENT 索引登记；CHANGELOG 加安装包条目。`THIRD_PARTY_NOTICES/README.md` 改为“安装包内置的外部工具”表（核心 aria2c，可选 FFmpeg/yt-dlp/Deno 的许可与来源），从 aria2 官方 zip 提取 `aria2/COPYING`、`LICENSE.OpenSSL`、`AUTHORS`；声明 aria2c 1.37.0 为 GPL-2.0-or-later（含 OpenSSL 链接例外），这些许可随安装器 `THIRD_PARTY_NOTICES/` 打包。
- 验证：实际运行 `pwsh -NoProfile -File scripts/fetch-installer-components.ps1 -PayloadDir build/installer-payload` 退出 0，输出 FFmpeg 96.8MB/ffprobe 96.6MB/yt-dlp 22.6MB/Deno 96.7MB/aria2c 5.4MB；载荷 aria2c 哈希 `be2099c214f63a3cb4954b09a0becd6e2e34660b886d4c898d260febfe9d70c2`，`--version` 为 1.37.0。实际运行 `pwsh -NoProfile -File scripts/build-installer.ps1 -SkipFetch -OutputDir .tmp/aria2-installer-test` 成功（NSIS 3.13）：`Sookit-Setup-261220.13.exe` 110.3MB，SHA-256 `4ac9bd62447498b8e1d83dd8561e7356782766d2ac723ec4b0b22532067a90bd` 与 `.sha256` 一致；`7z l` 确认 `tools\aria2c\aria2c.exe` 与 3 个 aria2 许可/作者文件在包内；解出的 aria2c 与载荷哈希一致且可执行。首次前台编译超过工具 120 秒超时留下未完成 exe，确认无编译进程后清理并在后台重编成功。临时安装器/解包/payload/cache/stage 已清理；未在真实 Program Files 执行安装/UAC，真机安装与卸载仍按人工后续验证。未改 Go 源码、未升版。
