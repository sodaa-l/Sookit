# Sookit MyGo 重构交付说明（DELIVERY）

> 版本：`build.261220.13`（应用内显示/APP_VERSION；打包元数据 `261220.13`；沿用旧版 `build.YYMMDD.rev` 规则，见决策 85）｜平台：Windows 10/11 x64｜框架：MyGo v1.0.0-beta.14 Native｜Go 1.27.5｜CGO_ENABLED=0
> 本文件在最终验证后更新；实际二进制哈希与模块清单见发行包内 `build-info.txt`。
> 2026-12-21 增量：D-01/D-02（107/108）、D-09（109）、D-05（110→111 部分取代）已实现并通过源码测试。D-05 现为自维护 NSIS（默认 Program Files/管理员、组件选择、可选删数据）与普通权限主进程 + UAC 提权 helper 调用 MyGo Updater 核心（签名/原子替换/回滚）；工具 watcher 仍有效。未升版；未 push/打 tag/发布 Release；真实 Program Files/UAC/Release 更新端到端待人工。

> 2026-12-21 P1/P2 增量（用户要求一次完成）：D-03/D-04 监控卡片对齐旧版+封面/自动封面文件+失败自动重试（决策 113）、D-06 组件更新提权助手与取消（114）、D-07 文件/链接拖放（115）、D-08 嗅探手动停止（116）、D-10 通知点击路由与 D-11 status.dark（117）、D-12 格式边界与 B-01～B-07 保留记录（118）；仍不升版、不 push、不发布。

> 2026-12-21 工具页拖放增强（决策 119）：字幕烧录/音频覆盖/音频提取页拖入本地文件时，只给实际接收文件的输入框显示主题强调色边框、2 DIP 外环和淡底纹；输出目录/空白按页面兜底高亮实际目标。使用 `kit.ActiveAccent()` 保证窗口失焦（Explorer 拖入）仍显示真实强调色，亮/暗主题与薄荷绿/道奇蓝均验证；未改任务行为，仍不升版、不 push、不发布。


> 2026-12-21 监控卡片尺寸（决策 123）：直播监控卡片改用「已完成」页同款 250–500 DIP 自适应缩略图网格，封面保持 16:9、MinHeight 140、圆角 8（881 DIP 测试宽度下约 244×140，原接近 500 宽）；卡片内边距/间距/圆角与标题字号等比收紧，三个操作按钮共用 30 DIP 高紧凑样式并等分卡片宽度；不改封面加载、重试、按钮行为与 Key，未升版、未 push、未发布。

> 2026-12-21 监控卡片间距优化（决策 124，修订 123）：用户反馈缩小后卡片内组件过挤、贴边。卡片内边距 8→12、主间隔 8→12、圆角 10→12；详情行距 4→6、标题 15→16；错误块恢复原内距；三按钮高度保持 30 DIP（曾放宽到 34，随后按用户要求改回）、Padding(4,8)，仍随卡片宽度等分；网格与封面 16:9/MinHeight140/圆角 8 不变（881 DIP 测试宽度下封面约 236×140）；不改封面加载、重试、按钮行为与 Key，未升版、未 push、未发布。

> 2026-12-21 完成卡片命令条底色（决策 125，修订 95）：点击已完成卡片封面弹出的横向菜单底色调为纯白 `#FFFFFF`（浅色主题）；深色主题保持原 `Palette.Background`（`#0F1315`）不变，描边/圆角/内距/悬停/按钮与删除流程不变；新增明暗主题像素回归测试。未升版、未 push、未发布。

> 2026-12-21 修复「打开文件夹」不生效（决策 126）：根因是 `desktop.openFolder` 经 `internal/proc` 隐藏属性启动 Explorer，文件夹窗口被创建为 `Visible=False`。新增 `proc.Command.ShowWindow`（Explorer 命令为 true，其余子进程默认仍隐藏/无控制台）；`openFolderCommand` 统一生成目录/文件 `/select,` 命令并记录启动失败。实测修复后实验目录窗口 `Visible=True`，新增属性与命令测试。未升版、未 push、未发布。

> 2026-12-21 主题色切换按钮悬停样式（决策 127）：截图反馈选中“薄荷绿”悬停时发白难看，根因是未覆盖 MyGo Button 默认 Hover/Pressed，导致 `Accent` 底被翻成 `SurfaceHover` 而白字仍在。选中项悬停/按下改为 `AccentHover`/`AccentPressed`（浅色薄荷绿 `#338879`/`#2C7468`）；未选中项悬停/按下改为候选色的 12%/20% 淡底 + 对应描边（道奇蓝 `#E0F2FF`/`#CCEAFF`），文字保持常规深色。新增像素与对比度回归测试。未升版、未 push、未发布。

> 2026-12-21 主题色按钮选中态与悬停态对调（决策 128，修订 127）：用户确认“悬停预览 ↔ 选中样式对调”。选中常态改为原悬停预览：候选色 12% 淡底 + 65% 同色描边 + 深色字（浅色薄荷绿 `#E7F3F1`、道奇蓝 `#E0F2FF`）；悬停任意项改为该选项自身纯色底 + 白字（薄荷绿 `#3A9B8A`、道奇蓝 `#0098ff`）；按下在纯色上混黑 12% 加深（`#338879`/`#0086E0`）。悬停/按下优先于选中，移开回到选中淡色；深色主题跟随底色自动适配。`TestAccentButtonSelectedHoverSwap` 覆盖明暗状态像素与对比度。未升版、未 push、未发布。

> 2026-12-21 主题色按钮配色对齐侧栏选中态（决策 129，修订 128）：选中、悬停（含悬停已选中项）与按下统一使用激活态侧栏选中配色：`s.Palette.SurfacePressed` 底 + `Palette.Text` 字 + 同色描边（浅色薄荷绿主题 `#DCEDE8`、道奇蓝主题 `#D2ECFF`，文字 `#14221F`；深色 `#1D3A35`/`#123C59` + `#ECF3F1`）。未选中常态改为该选项自身颜色的纯色底 + 白字（薄荷绿 `#3A9B8A`、道奇蓝 `#0098ff`）。按用户说明“失焦不适用这几个按钮”，不引入窗口失焦切换（不读 `WindowActive`、未改 kit/shell）；按下不再加深。`TestAccentButtonSidebarSelectedColors` 验证明暗像素、实际文字颜色与对比度。未升版、未 push、未发布。

> 2026-12-21 主题色按钮悬停对应各自主题色并加边框（决策 130，修订 129）：新增 `kit.AccentSurfacePressed(accent)` 按选项自身 accent 返回 SurfacePressed pair（薄荷绿 `#DCEDE8/#1D3A35`、道奇蓝 `#D2ECFF/#123C59`），不再沿用当前激活 accent。选中常态、悬停、按下都带 1px 选项主题色边框（薄荷绿 `#3A9B8A`、道奇蓝 `#0098ff`）；选中常态背景仍为当前 accent 的 `Palette.SurfacePressed` + `Palette.Text`，悬停任意选项背景改为该选项自身主题的 SurfacePressed + `Palette.Text`（薄荷绿选中时悬停道奇蓝为 `#D2ECFF`，蓝色选中时悬停薄荷绿为 `#DCEDE8`），按下同悬停配色；未选中常态保持选项自身纯色底 + 白字；失焦不适用。`TestAccentButtonHoverOwnAccentAndBorder` 验证明暗底色、边框与实际文字颜色；全量 `-p 1` 测试与构建通过。未升版、未 push、未发布。

> 2026-12-21 默认下载位置切换（决策 131）：设置页“下载设置”新增系统 Windows“下载”已知文件夹 / 自定义文件夹切换；自定义目录经清洗、绝对路径/目录/可写探测后保存，切回系统保留路径，保存失败回滚 UI 与内存缓存。`App.DefaultDownloadDir()` 统一覆盖任务入队、浏览器封面、嗅探/动图/监控默认值与队列动态回退；显式页面保存目录仍优先，既有任务不改。新增配置、设置页交互、各下载入口与队列回归测试，使用临时目录/注入钩子/本机回环服务，不访问公网或执行真实媒体下载。未升版、未 push、未发布。

> 2026-12-21 浏览器扩展设置卡片合并（决策 132）：设置页“浏览器扩展”的开关、Chrome 扩展安装引导“本机组件”诊断三张卡片合并为一张卡片，内部用分隔线和小标题区分；开关/引导/诊断/修复与全部 Key 保持不变。新增连续表面像素回归与无头截图目检。未升版、未 push、未发布。

> 2026-12-21 嗅探页标题对齐侧栏选中项（决策 133）：`sniffpage.View()` 在 `kit.PageStyle` 后覆盖 `s.PaddingTop(48)`，22 DIP 标题首行深色墨迹上端落在 54 DIP，与侧栏选中项盒顶（12+24+8+10）齐平；44 DIP 页头图标块顶 48 DIP 仍低于 46 DIP 拖动条，全屏/无控件时也保持对齐；不改其他页面 `PageStyle`/`PageTop`、按钮、Key 与行为。新增真实壳层像素对齐回归与无头截图目检。未升版、未 push、未发布。

> 2026-12-22 下载设置拆分为三张卡片（决策 138）：设置页“下载设置”由单张卡片拆为默认下载位置、yt-dlp 并发分片数、aria2c（加速开关+连接数+缺失提示）三张独立卡片；小节标题、16 DIP 卡间距、全部 Key、控件交互、配置保存与回滚不变。设置页测试与构建通过；未升版、未 push、未发布。

> 2026-12-22 全页统一左右 24 DIP 页边距与 1000 DIP 居中内容宽度（决策 137，修订 136；用户将最大宽度定为 1000 DIP）：新增 `kit.PageHorizontalPadding=24`、`kit.PageMaxWidth=1000`、`kit.PageContent(gap,fill,body)`；八页正文统一居中最大 1000 DIP 列，动图 `PaddingX(20)` 与队列 `PaddingX(28)` 改为 24，监控/工具/设置保持 24，删除工具页本地 `pageContent`；1131 宽八页内容左缘 X=224，1440 宽居中 1000 列 X=320。更新队列宽屏网格回归（1440 宽保持三列居中，不再铺满五列，封面 X=234..1206 对称）与 kit 居中/撑满高度测试；页头尺寸、顶部对齐、徽标与业务/Key 不变。未升版、未 push、未发布。

> 2026-12-22 所有页面页头与侧栏导航顶部齐平（决策 136，修订 133/134）：新增 `kit.PageHeaderTopPadding=48`，嗅探/监控/动图/字幕烧录/音频覆盖/音频提取/任务队列/设置八页根容器统一固定顶部 48 DIP，22 DIP 标题墨迹顶 54 DIP 与侧栏导航顶部选中行盒顶（12+24+8+10）齐平，全屏无标题栏时亦然；仅改顶部内边距，页头内部尺寸、徽标样式与靠右、其他内边距/间距/业务/Key 不变。根包八页真实壳层测试逐页断言标题墨迹顶=侧栏导航顶，无头截图与目检通过；未升版、未 push、未发布。

> 2026-12-22 页头徽标靠右（决策 135，修订 134）：`kit.PageHeader` 的 `Badge` 移到文字列之后的页头行末右侧槽位；嗅探动态状态（`sniff-status`）和监控任务计数（`monitor-count`）恢复靠右显示，保留监控页白底描边小圆点 `StatusBadge` 样式；其余统一页头尺寸与删除动图“GIF”/工具页“FFmpeg”徽标不变。更新 kit 位置/像素回归并截图目检嗅探与监控页；未升版、未 push、未发布。

> 2026-12-21 全站页头统一（决策 134）：新增共享 `kit.PageHeader`，八页统一为 44×44 R12 图标块、24 图标、22 Bold 标题、13 Muted 副标题与 12/2 DIP 间距；徽标统一采用监控页白底描边小圆点样式 `kit.StatusBadge`（13 Medium Muted 文字，tone 驱动圆点色）。嗅探动态状态与监控计数徽标移到标题右侧，动图页“GIF”及烧录/覆盖/提取“FFmpeg”独立徽标删除；队列刷新按钮保留右侧，设置 `settings-title` 保留，嗅探顶部 48 DIP 对齐不变；各页业务、顶部起点与既有 Key 保留。新增 kit 几何/像素测试与八页真实壳层集成测试，逐页截图目检，全量测试/vet/build 通过。未升版、未 push、未发布。

## 1. 交付物位置

| 类别 | 路径 |
|---|---|
| 源代码仓库 | `D:/project/sookit-mygo`，分支 `feat/mygo-native-rewrite`（`origin` 已配置，功能分支已推送；未创建 GitHub Release） |
| 旧仓库（严格只读，未改） | `D:/VideoToolBox` |
| 便携目录（最终） | `D:/project/sookit-mygo/dist/Sookit-261220.13-windows-amd64/` |
| 便携 zip | `D:/project/sookit-mygo/dist/Sookit-261220.13-windows-amd64.zip` |
| 未签名安装器（开发/本地验证，不随仓库追踪） | 规范资产名 `dist/Sookit-Setup-261220.13.exe` + `.sha256`，由自维护 `packaging/installer/installer.nsi` / `scripts/build-installer.ps1` 编译（NSIS 3，默认 Program Files、自定义组件页、卸载可选删数据）；不再使用 MyGo 自带 NSIS |
| 构建元数据 | `dist/build-info.txt`（Go 版本、嵌入模块、SHA-256） |
| 发布脚本 | `scripts/build-release.ps1`（`-SkipTests`/`-SkipInstaller`/`-SkipComponentFetch`）；`go tool mygo build -skip-installer` 后调用 `build-installer.ps1` |
| CI | `.github/workflows/ci.yml`（windows-latest：版本、CGO=0 测试、vet、mygo vet、依赖标记、许可、`go tool mygo build -skip-installer`、choco NSIS + `build-installer.ps1 -OutputDir dist`，上传 `dist/Sookit-Setup-*.exe` 与 sha256） |
| 线上发布工作流（决策 110/111，未触发） | `.github/workflows/release.yml`：push tag `build.*` 或 workflow_dispatch → CHANGELOG draft Release → windows-latest 安装 NSIS → `go tool mygo build -skip-installer -upload`（Go/MyGo 签名更新归档/manifest/增量包）→ `build-installer.ps1` 生成自维护规范安装器+`.sha256` → gh upload 到草稿；需人工 Publish。需 Secret `MYGO_UPDATER_PRIVATE_KEY` |
| 许可证/第三方声明 | `LICENSE`（GPL-3.0-or-later）、`THIRD_PARTY_NOTICES/`（MyGo MIT、Go、purego、typesetting、x/* 等原文；安装包内置 aria2c 的 GPL-2.0/OpenSSL 例外原文及 FFmpeg、yt-dlp、Deno 许可说明） |
| 文档 | `docs/`（[DEVELOPMENT.md](DEVELOPMENT.md) 架构/约定/版本/决策索引、`docs/decisions/` 逐条决策、规格、进度、交付、人工步骤、审计、QA、调研）；便携目录随包附 DEVELOPMENT.md 与 decisions/ |

## 2. 运行与重建

- 直接运行：解压便携目录，双击 `Sookit.exe`。首次启动会在可写的程序目录旁生成 `com.sookit.browser.json`（Chrome 宿主清单，指向同目录 `sookit-native-host.exe`）。不要把便携目录放进只读位置。
- 静默后台启动：`Sookit.exe --silent`（不显示主窗，驻留托盘）。
- 数据：默认沿用 `%APPDATA%\Sookit`（config / completed_tasks / active_workspaces）与 `%LOCALAPPDATA%\Sookit\{covers,log}`；支持 `VIDEOTOOLBOX_DATA_DIR`/`_COVER_DIR`/`_LOG_DIR`/`_TOOLS_DIR`/`_YTDLP_DIR` 隔离。首次运行不会导入/修改旧版真实数据以外的文件；旧格式可直接读取。
- 重建：`powershell -NoProfile -ExecutionPolicy Bypass -File scripts/build-release.ps1`（tests → host exe → `go tool mygo build` → dist/zip）。只测/构建前端：`$env:CGO_ENABLED='0'; go test ./...`。
- 外部工具：安装版核心内置 aria2c 1.37.0；完整安装可选内置 FFmpeg/ffprobe 与 yt-dlp/Deno，精简/自定义安装按选择提供；也可由运行环境或 Sookit 工具目录提供（缺失时沿用原查找/降级语义）。

## 3. 功能对照表（旧 PyQt6 → 新纯 Go + MyGo Native）

| 功能 | 新实现/状态 | 验证与备注 |
|---|---|---|
| 视频嗅探：输入/Enter/超时取消、封面回退、标题/格式、默认多列卡片与表格视图、互斥单选、扩展名预测、非标准组合确认、自定义格式 | 完成（internal/sniff + sniffpage） | 真实 yt-dlp 对本地直链嗅探 E2E；“已嗅探 · 1 个格式/标题 test/表格格式行”；YouTube 公网被本机反爬阻断，底层用单元/夹具测试覆盖；默认视图 5 档画质（2160P/1440P/1080P/720P/480P）末行固定列轨道测试：五卡同宽 262.0 DIP，720P/480P 对齐首行第 1/2 列，决策 93 |
| 封面显示与旧仓版最终兜底：随窗口等比伸缩、有封面后外框=实际图片区域且无边框、圆角只裁图片、常规失败后缓存→落盘→yt-dlp | 完成（sniffpage/cover_fallback*.go） | 几何/像素断言：1131 宽占位 211.2×124.8、载入 16:9 后外框=图片 211.2×118.8、无边框、四角裁剪，1440 增至 268.9×151.3；旧仓三级链 + 同 URL 只试一次 + 新嗅探/App.Close 取消子进程树；默认落盘下载用 httptest 验证 UA/字节；真实公网 yt-dlp 防盗链链路受反爬限制未跑 |
| 嗅探字幕：轨道/自动字幕/评论、语言/格式选择、进度、严格清单下载 | 完成（internal/subtitle + sniffpage） | 单测 86.9% 覆盖；真实公网字幕下载受反爬限制未跑 |
| 嗅探下载：精确格式入队、真实 download.DownloadVideo、配置并发/aria2c、元数据/封面、防重入 | 完成 | 真实链路：嗅探 → 表格选 mp4 → 填入输出目录 → 任务入队 → 本地 `test.mp4` 43,151B → completed_tasks 记录；嗅探已加载的封面原始字节写入 `metadata.cover_data`（兜底成功同样复用），供已完成页离线显示 |
| 直播/首映自动监控：YouTube 视频/频道/@handle、30/60s 轮询、is_upcoming 倒计时+立即开始、was_live/live 自动入队 bestvideo+bestaudio/best、防重复、状态/进度/移除取消、设置热更新、连续 3 次失败 | 完成（internal/sniff + monitorpage） | 17 项 UI 测试（注入时钟/检查函数）；未对真实公网直播跑整链路；监控卡片已对齐旧版（封面/标题/频道/状态/预计开播/观看、立即开始、删除）、封面后台加载与完成后自动标题_cover.jpg、失败清理并等待重试（决策 113，2026-12-21，来源测试全部通过）；浏览器 monitor 直推已接入（决策 107） |
| X 动图/视频解析：条目分类、选择、质量五档/自定义参数、封面、转 GIF 任务（不建 workspace） | 完成（internal/gifconv + gifpage） | 真实 gifconv 标准质量转换 2.886s → 1,299,179B、640×360/25fps/100 帧；核心 25 测试覆盖预设、预算、宽度/色数升级、取消杀进程、路径含中文/空格；UI 行为测试注入 Fetch/Convert；未联网真实 X 解析。选择区按旧仓重做（决策94）：240 DIP 平铺封面 228×135、无底板/描边/文字徽标/meta，选中显示封面右上角 22×22 圆形对勾并标题变色，三列网格/操作行 180 与 96 DIP 按钮几何断言通过 |
| 字幕烧录：软编 libx265 slow crf18 / NVENC、`{base}_sub.mkv`、输出目录默认同视频、进度/取消/入队 | 完成（internal/media + toolspages） | 真实 E2E 两次：Lead srt+mp4 → `test_sub.mkv` 49,804B hevc/aac；QA → `qa_sub.mkv` 77,083B hevc/aac 640×360；NVENC 未在 NVIDIA GPU 上实测 |
| 音频覆盖：直接 copy / 转 FLAC 48k s32 再封装、输出 `{base}_newaudio.mkv` | 完成（internal/media + toolspages） | QA 真实直接覆盖：`qa_newaudio.mkv` 287,033B，h264+pcm_s16le（3s 音频 -shortest → 3s/73 帧与旧参数一致）；FLAC 模式单测/ffmpeg 参数覆盖，真实 UI E2E 仅默认直接覆盖 |
| 音频提取：`-vn -c:a copy` → `{base}.m4a` | 完成（internal/media + toolspages） | QA 真实：`qa.m4a` 36,560B，aac 48kHz 单声道 4s |
| 任务队列：默认 3 并发、等待/运行/暂停/恢复/取消/完成/失败、移除记录、进度/速度/ETA/大小、进度解析（yt-dlp/HLS/aria2c/ffmpeg）、完成记录、workspace 隐藏临时目录、成功移出重名 _N/失败清理、启动只清登记项 | 完成（internal/queue + queuepage） | 队列测试用真实 PowerShell→ping 验证进程树、整棵进程树暂停/恢复（决策142）、取消；暂停失败回滚状态并记录任务日志；真实 PATH yt-dlp（scoop shim→真正 yt-dlp→PyInstaller 子进程）探针验证暂停无进度、恢复继续；UI 测试异步取消；旧 completed_tasks.json/active_workspaces.json 形状兼容；PowerShell/自带 CLI 解析表驱动测试。进行中卡片按旧仓（决策140）去掉左侧状态竖线，信息列右侧显示最大 270×152 的圆角封面；封面按嗅探页规则（决策141）随图片比例收紧外框并用 Contain 完整显示，不裁切、不留黑边；无图灰底 VIDEO/MUSIC 占位，取消/移除清理缩略图；已完成页按旧仓重做（决策95）：自适应缩略图网格（卡片只留封面/两行标题/频道+时长 meta，占位灰底 VIDEO/MUSIC 图标），点击封面 Popover 命令条（打开文件/打开文件夹/删除文件），普通任务删除确认且默认不删本地文件，勾选后删输出文件；批任务/目录记录清理不删目录；两列表共用缩略图链 covers 缓存→cover_data→input_img→input_video 抽帧回写缓存→cover_url 下载，迟到封面重试；UI 几何/去竖线像素/四边完整性/删除/来源/迟到封面包测试通过 |
| 关闭行为：隐藏到托盘/直接退出（有活跃任务先确认）；托盘菜单显示/退出；单实例；–silent | 完成（root desktop/main） | 实测 Release 隐藏启动、第二实例 0s 返回 0；关闭确认现在覆盖 RUNNING+WAITING；task_complete_action 1 可取消定时器；动作 2 结束后弹关机确认并 `shutdown /s /t 20`（未实际执行关机测试）；托盘左键在 MyGo 显示菜单而非双击切换（差异已记） |
| 系统通知：任务完成/失败/浏览器下载开始/浏览器封面下载完成/动图解析结果（成功含数量摘要、失败/超时、未找到动图；开关+仅窗口非焦点） | 完成 | 设置开关默认开；MyGo 原生通知无自定义动作按钮（决策 117 已核查并记录）；任务完成通知单次点击合并切队列已完成标签并打开存在输出目录；失败/下载开始点击追问队列进行中；动图解析（109）与转换完成、监控频道嗅探、嗅探成功/失败、浏览器封面完成/失败点击经 ShowPage 回对应页（monitor/sniff/gif/settings）；工具新版本/组件更新完成/自更新通知点击回设置页；保持 toast 开关与焦点门控及递增通知 ID；测试未在真机通知中心逐个点验 |
| 设置：开机自启(HKCU Run, --silent)、关闭行为、任务完成动作、通知、浏览器扩展总闸/诊断/修复/安装引导、yt-dlp/Deno 版本与更新、下载分片/aria2c 连接与缺失保留、外观主题/强调色、检查 Sookit 更新 | 完成（settingspage + config/proc/autostart/update/browser） | 27 项 UI 测试（-count=3 稳定）；开机自启只在 scratch 注册表键测试；真实 UI 只读验证+截图；Sookit 本体更新正常构建由 MyGo 原生 updater 接管（可用版本/上次检查/自动检查/自动下载下次启动生效；决策 110），无更新器时降级为手动检查+打开 Release+忽略版本；yt-dlp/Deno 后台检查恢复 2s→4h±15%/失败 5m→1h 退避；yt-dlp/Deno 下载工具已实现且受限目录预检/ErrNeedsElevation 自动转同 exe 提权组件更新助手（`--sookit-tools-update-helper`，状态/取消文件、逐组件结果与部分失败可读，取消清理临时文件、不启 Deno）；可写目录仍进程内并支持取消（决策 114，2026-12-21，deps_helper_test.go + tools_helper_test.go）；真实 Program Files/UAC GitHub 下载升级待真机 |
| 浏览器桥接：Native Messaging 宿主（stdio 4 字节帧+JSON≤16KiB）、本地命名管道（当前用户+SYSTEM DACL）、5s/单消息、URL 白名单、错误回执、status/activate/download_best/download_cover/sniff/parse_gif/monitor | 完成（internal/browser + nativehost + desktop_browser） | 51 测试含 94 旧向量差分；Release 本地 IPC 探针：status ok/enabled/theme_color，非法 download_best 拒绝；activate 改为 Context.Post 异步避免退出死锁；download_cover 恢复旧版异步“封面下载已开始”并由通知回报（不返回路径）；2026-12-21 D-01/D-02：sniff/parse_gif/monitor 经 callOnUI 接真实页面（107），download_best 共享嗅探页目录/增强嗅探开关、缺 yt-dlp 预检、X 迟到封面回写（108）；`desktop_browser_direct_test.go` 12 项测试；status.dark 读取当前窗口解析主题（无窗口按 ThemeSource+系统回退），切换无需重启（决策 117） |
| Chrome 扩展、原始图标、GPL 许可 | 完成 | `browser-extension/` 原样；`resources/icon.png` 与旧 960x960.png 同 SHA1；LICENSE 与旧仓同文件；附 THIRD_PARTY_NOTICES |
| Firefox/其他旧平台/旧安装器协议 | 不适用/替换 | 保留 MyGo 官方 NSIS 安装器（未签名、仅本地验证），不携带旧 Python/Inno updater.exe；不发布到远端 |

## 4. 架构变化

- **纯 Go 分层**：领域包不依赖 UI；`internal/proc` 统一隐藏窗口、合并输出、进程组、`taskkill /T /F` 树终止、NtSuspend/NtResume 暂停（仅主 PID，旧限制一致）；核心不引 SQLite（沿用 JSON 配置/状态），零 cgo、零 ui.WebView、无 Bun/Python 运行时。
- **MyGo Native UI**：应用壳 `internal/ui/shell` + 设计套件 `internal/ui/kit`（MyGo 真实控件，自定义调色板/字体/圆角/微阴影，亮暗两套）；8 页在启动时挂载并隐藏保活，切换不丢状态；每页移除了日志面板（日志仅内部/队列诊断），使用稳定 Key 驱动 `ui.NewTester` 无头测试与 `mygo-automation` E2E。
- **融合标题栏与表面材质（决策 97/98/120，借鉴 mygo-music；替代决策 83/96 的全宽布局）**：`WindowOptions.TitleBarStyle=TitleBarHidden`、`TitleBarHeight=46`（`kit.WindowTitleBarHeight`）、`TrafficLightPosition=(20,20)`、`Vibrancy=mygo.VibrancyUnderPage`（Windows 11 映射 DWM Mica），`BackgroundColor=light-dark(#F3F3F3,#0F1315)`；系统最小化/最大化/关闭按钮由 MyGo 原生保留，不自行绘制。全宽不透明 `shell.titleBar` 已移除；250 DIP 侧栏贯穿窗口全高并作为 `DragWindow`（内部导航先接收点击），顶部保留原版 24 DIP logo（圆角 6）+ 14 DIP 粗体 Sookit 字标（左 16/右 14/行高 24/底距 8，普通桌面 12+24+8=44 使导航起点不变，无标语/版本）；`TitleBar.Left>0`（macOS 交通灯等）时品牌下移到 `WindowTopInset()+4` 之后；底部导航上方不再绘制 `Divider`（决策 121）。按用户指定（决策 98），侧栏改为始终不透明 `Palette.Surface`（浅色 #FFFFFF；深色沿用 #181E21 保持可读），不再透出材质；主内容区 `mainPane` 与绝对定位 `page-top-edge`（Label「窗口顶部拖动区」、`DragWindow`、`Height=kit.WindowTopInset()`）随 `c.Vibrancy()` 切换：系统材质可用时背景透明，让同一份窗口级 Mica/UnderPage 材质透出；不可用（Win10/无控件等）浅色回退 #F3F3F3、深色 #0F1315。顶部条不再用会画出固定 #F1F5F4 色带与硬边的 `glass.ScrollEdge`；`page-top-edge` 继续负责全宽拖动与无材质时的 #F3F3F3 回退遮罩，但不再承载材质（决策 120）。另叠同级 `window-controls-glass`（Label「窗口按钮玻璃」、`IgnoreInput(true)`、右上角绝对定位、宽 `TitleBar.Right`、高 `kit.WindowTopInset()`）：仅 Vibrancy=true 且 `Right>0` 时经 `MaterialFunc` 返回无着色 `glass.Blur{Radius:6}`，只模糊最小化/最大化/关闭三键所在的 138×46 DIP 矩形，顶部其余内容保持清晰且无全宽色带/发丝线；按钮减少时宽度随之收窄，全屏归零；Vibrancy=false 时返回 nil，回退不变。页面经 `kit.PageStyle` / `kit.PageTop(base)` 增加响应式顶部安全区，ScrollView 从窗口顶部开始、滚动内容经顶部条下方；告警/宿主提示也预留安全区。全屏或没有控件时 inset 与拖动条高度归零。`mygo.Theme.SetSource` 启动读持久化 ThemeMode，设置页切换时通过 `app.Hooks.SetThemeSource` 在主线程同步，原生按钮/托盘菜单跟随应用内深浅主题。与 mygo-music 的差异：顶部条在存在窗口控件时始终存在（但 Vibrancy 下无着色/无发丝线），暂不按滚动/悬停淡入淡出，也无其前进/后退按钮；系统材质仅能选材料种类，Windows 不接受 `VibrancyTint`/强度/模糊参数。
- **原仓风格 UI 回归（决策 94/95）**：动图选择区去掉现代卡片底板/描边/文字徽标/额外计数徽标/meta，改为 240 DIP 固定宽无边框平铺网格（228×135 圆角封面 + 15 DIP 标题），选中只显示封面内右上角 22×22 主题色圆形对勾（悬停半透明遮罩），操作行计数左置、96 DIP 全选 + 180 DIP 带下载图标主按钮；整卡点击与选择/全选作用域不变。已完成页由纵向列表卡改为旧仓 CompletedThumbnailCard 风格自适应缩略图网格（RepeatAutoFill 250–500，卡片仅 16:9 封面/2 行粗体标题/频道·时长单行 meta）；封面点击弹 MyGo Popover 命令条，新增 `app.Hooks.OpenFile`（rundll32 以默认程序打开）与 `OpenFolder`；删除按旧流程支持仅删记录（默认）或勾选「同时删除本地文件」，并清理 covers 缓存与 UI 缩略图状态。真实缩略图来源链在后台 goroutine 顺序尝试缓存→`cover_data`→`input_img`→`input_video` 抽帧（成功后回写缓存）→`cover_url` HTTP 下载，迟到封面 URL 可重试；嗅探页常规/兜底成功封面均保存原始字节并随入队写 `metadata.cover_data`。完成卡片解码/发布仍只在 UI 线程，View cleanup 取消后台 context。
- **线程与生命周期**：所有外部进程/磁盘/网络在 goroutine；UI 回写走 `ui.Context.Post` / `Host.Post`；挂载前来自后台的 Host.Post 进入 pendingPost 队列，首次 bind 时经 Context.Post 投递（绝不在调用者内联）；浏览器 activate 异步回 UI 线程，download_cover 立即返回并后台下载，bgCtx 关闭时取消。退出：UI 线程只置 quitting、取消自动定时器并记日志，后台 goroutine 顺序执行 closeBrowserBridge（Close 等短 handler 结束；bgCtx 取消封面任务）→ Queue.CancelAll(true)（杀进程树/清 workspace）→ App.Quit；App.Quit 完成后 OnQuit/App.Close 在主线程关闭队列与日志；App.AddCleanup 按逆序执行页面清理，嗅探页 Stop 取消嗅探与旧仓版封面兜底的 yt-dlp（context 取消触发进程树终止），新嗅探也会取消上一轮兜底并丢弃过期结果。Running/Waiting/Paused 任务触发关闭确认，FAILED 卡片不触发；动作 2 关机确认返回后复检设置/任务/ quitting 并使用 SystemRoot\System32\shutdown.exe。
- **健壮化（审计修复）**：配置读取锁内快照、JSON 尾随内容判损坏 fail-closed；设置工具探测统一 20s 超时+25s 恢复刷新；YouTube HTML 回退带 ctx/4MiB 上限/状态检查；GIF 帧分析进程支持 ctx 取消并杀树（最多 5s 等退出）；自动退出 2s 定时器可取消并复检设置/队列；队列工作区仅清理绝对路径+合法 ULID，封面 task_id 限制单文件名；队列取消移出 UI 线程；applog Close 后不再重开文件；队列封面使用 App.CoverDir 与写入目录一致。详见 docs/audit-fixes.md 与 docs/audit-report-round2.md。
- **更新策略（决策 111，部分取代 110）**：不注册 MyGo `plugins/updater` 原生窗口。普通权限主进程用 `internal/update.CheckSelfUpdate` 手动/自动检查（沿用 2s 首查、4h±15%、失败 5m→1h）、通知与忽略；点“下载并安装更新”后 `ShellExecute runas` 启动同一 `Sookit.exe --sookit-update-helper`，提权 helper 用 `mygo.Updater.Check/Update.Install` 做签名校验、差量/全量下载、原子替换、`.mygo-files` 清理和回滚，进度/取消经 `%APPDATA%\Sookit\updates\self-update-status.json` / `self-update-cancel` 文件，成功后普通主进程 `App.Relaunch()`。`mygo.json updates` 保留给 `go tool mygo build -skip-installer` 注入；MyGo 签名归档/manifest 仍由 -upload 上传，但不再上传 MyGo 安装器。自维护 NSIS 默认 `$PROGRAMFILES64\Sookit`，管理员，可选改目录（末级规范为 Sookit）、自定义组件（完整/精简/自定义；核心始终含 aria2c，可选 FFmpeg/ffprobe、yt-dlp/Deno）、HKLM 卸载项、`$INSTDIR\tools`，已存在可选组件不覆盖（不降级）；卸载自定义页默认不勾 `%APPDATA%\Sookit`/`%LOCALAPPDATA%\Sookit`，静默卸载默认保留。组件 FFmpeg 8.1.1 与 aria2c 1.37.0 固定哈希；aria2c 始终装入核心；yt-dlp/Deno 每次取 GitHub latest release 并用 API 的 SHA-256 摘要校验。检测到旧 PyQt6/Inno Setup 安装（旧 GUID 卸载键）时沿用旧目录、跳过目录页并确认迁移：保留 `tools`（含用户更新的 FFmpeg/yt-dlp/Deno/aria2c）与 %APPDATA%/%LOCALAPPDATA% 用户数据，清理旧 PyQt6 文件/快捷方式/旧卸载器与旧卸载登记，不运行旧卸载器；安装器 stage 还预置 `com.sookit.browser.json`（Go 诊断可解析相对路径），迁移后旧 HKLM Chrome 注册继续指向同路径清单。真实 UAC/Program Files/旧 Inno 迁移/Release 端到端待人工。

## 5. 验证记录（均在 2026-12-20 本机 Windows 实测）

| 验证 | 结果 |
|---|---|
| 纯 Go 全量测试 `CGO_ENABLED=0 go test -count=1 ./...` | 通过（.10 最终源码全量所有包 ok，含 root/app/applog/autostart/browser/config/download/gifconv/media/paths/proc/queue/sniff/subtitle/kit/六个页面/shell/update，共 24 个测试包，无 cgo；历史新增 `cover_fallback_test.go`、`cover_ui_test.go`、`internal/app/cleanup_test.go` 覆盖旧仓三级兜底、默认落盘下载 httptest、魔数格式、响应式几何/像素裁剪/边框、同 URL 只试一次与取消清理；重负载下 proc/download 取消超时断言曾偶发一次，单独及多次全量复跑通过） |
| `go vet ./...`、`go tool mygo vet ./...` | 通过（无输出） |
| 隐藏自动化 E2E（Lead） | 真实 yt-dlp 本地 HTTP 直链嗅探 → 表格选择 → 下载 mp4 43,151B；真实字幕烧录 → mkv 49,804B；均落盘 completed_tasks |
| QA 独立 E2E（docs/qa-e2e-report.md） | 8 项通过/0 失败：隐藏启动+8 导航、字幕烧录、音频覆盖、音频提取、队列只读、设置只读、gifconv 真实转换、清理；3 条 ffmpeg 记录与产物齐全；未验证 5 项列于报告 |
| Release 打包（.13，D-05 之前） | 由 scripts/build-release.ps1 -SkipTests 在干净提交重建（`go tool mygo build` 含 NSIS 3.13；脚本先做版本三处同步校验并重建 host）；`go version -m` 确认 vcs.modified=false、CGO_ENABLED=0、仅 stdlib+纯 Go 模块、无 automation/inspector/WebView 标记（该次 .13 构建早于 D-05；D-05 后 updater 为正式依赖）；.13 实测 Sookit.exe 17,586,688B、host 3,655,680B、extension/图标/文档/许可、未签名 NSIS 安装器、dist 便携目录与 zip（105 个条目，无 com.sookit.browser.json/e2e）；最终 vcs.revision 与 SHA-256 见 `dist/build-info.txt` |
| Release 烟测 | 最终 dist 便携目录内隐藏启动成功；自动写 `com.sookit.browser.json`（指向同目录 host；烟测后已移除，zip 不含）；log 监听命名管道；IPC status/activate(1ms)/status/download_best/parse_gif 回执符合预期；对已 activate 的窗口发送 WM_CLOSE 后 8 秒内优雅退出（日志“退出请求：取消全部任务 / Sookit 退出”，进程 exit 0）；单实例第二实例 0s 退出；go version -m 仅纯 Go 模块，无 automation/WebView/WebView2 标记（D-05 之前构建） |
| 逐页视觉自检（用户要求） | Lead 逐页截图并查看：嗅探/直播监控/动图/字幕烧录/音频覆盖/音频提取/队列（空态+完成卡片）/设置；去日志、统一页头、圆角卡片、徽标/分段/开关等；另截深色+道奇蓝主题；标题栏融合后截亮/暗两套确认。截图位于 .tmp/shot-*.png（不随 Release 分发） |
| 本轮 UI 回归（决策 94/95，.10） | 动图页新增 `TestGifSelectionMatchesLegacyCardLook`（881×900 五张卡：封面 228×135、徽标 22×22 精确位置、三列间距、按钮 180/96、点击切换徽标且矩形不变）；队列页新增 `TestCompletedGridMatchesLegacyLook`（720/881/1440 三档宽度 2/3/5 列、封面比例与最小高、meta 空格格式）、`TestCompletedDeleteCanDeleteDiskFileAndCoverCache`、`TestCompletedDeleteBatchCleansRecordOnly`、`TestCompletedThumbnailSourcesAndLateCover`（五级来源、仅抽帧回写缓存、迟到 URL 重试），并更新旧完成/删除/缩略图测试；嗅探 `TestDownloadEnqueuesYTDLPTask` 断言 `coverData` 与 `metadata.cover_data` 字节一致；三个页面包全绿 |
| 顶栏精简（决策 96，.11） | shell 新增 `TestTitleBarShowsBrandOnlyWithLeadingInset`：logo 左缘 ≥ 16 DIP（b.Left + 16）、位于 44px 顶栏内、Sookit 字标在 logo 右侧留间距；可见文本不含“音视频工具箱”、build. 版本号或“·”；移除 Host.Version 注入；原有 shell 导航/Badge/滚动/挂载前投递测试通过 |
| 融合标题栏（决策 97，.12） | 新增 `TestSidebarBrandAndFloatingTitleBar`：250 DIP 全高侧栏顶部保留原版 24 DIP logo（X≈16、Y≈12）与 Sookit 字标间距；拖动条仅覆盖主区域、位于 y=0 高 46，页面标题 Y≥66；无“音视频工具箱”/版本/分隔符。新增 `TestTitleBarDragRegionsAndTrafficLightInset`：品牌与玻璃条中心均为 DragRegionAt；点击均增加 WindowDrags，拖动条双击增加 TitleBarDoubleClicks；模拟 Left=80 时品牌 Y≥46，全屏零控件时品牌回 12、拖动条高度 0。`TestHostPageScrollsInsideMainPane` 增加标题栏模拟：内容滚动后顶部元素上移 >80 DIP，而玻璃条 Rect 不变且仍是拖动区。kit `TestPageTopFollowsTitleBarInset`：页头 Y 20→66→20（精确 +46）。全量 24 包测试与 go vet/mygo vet 通过 |
| 白色侧栏/主区 Vibrancy（决策 98，.13） | 新增 `TestSidebarWhiteMainVibrancyAndFallback`（Tester 1000×700，SetDark(false)，模拟 TitleBar 46/Right138）读取 `Tester.Image()` 空白像素：无材质时侧栏 rgba(255,255,255,255)、主区与顶部条 rgba(243,243,243,255)；`SetVibrancy(true)` 后侧栏仍纯白不透明、主区与顶部条均 rgba(0,0,0,0)（只透出同一窗口材质，顶部无独立色带/硬边）；关闭材质后回到 #F3F3F3；深色回退侧栏 #181E21、主区/顶部条 #0F1315 保持可读；既有拖动/滚动/安全区断言继续通过 |
| 独立审计 | Round 1：高 2/中 12/低 8；Round 2 复核确认原高/中已修，但发现 2 项残余中危（R2-1 挂载前 Host.Post 内联；R2-2 退出取消清理仍在 UI 线程）与若干低危；已全部修复 R2-1/R2-2 及 R2-3/4/7（pendingPost 队列+bind 投递、退出清理后台化、关机复检、pendingTaskCount 排除 FAILED、标题栏 b.Left）；新增 post_mount/pending_tasks 等回归测试；Round 3 聚焦复核结论：高危 0 / 中危 0，无新发现（docs/audit-report-round3.md）；残余低危（系统直接退出路径主线程 Queue.Close、动作 2 极窄 TOCTOU、pendingPost 非严格 FIFO、桌面生命周期无真机自动化为人工烟测）已记录。详见 docs/audit-fixes.md |

### 2026-12-21 P1/P2 本轮验证

- 单元/集成：`CGO_ENABLED=0 go test ./...`（全量；期间 `internal/proc` 取消用例在高负载下出现一次偶发 6.9s 超时，单独 `-count=2` 均通过，未改该包）；新增/更新测试覆盖监控卡片/封面/自动封面/重试（`cover_retry_test.go`）、拖放（kit/toolspages/sniff/monitor/gif）、嗅探手动停止、组件助手状态与序列（`tools_helper_test.go`）及设置页提权/取消/部分失败（`deps_helper_test.go`）、通知路由与主题解析（`desktop_d10_d11_test.go` + 各页 route_test）。
- 最终门禁（2026-12-21）：`CGO_ENABLED=0 go test -count=1 ./...` 全部 24 个包通过（含 `internal/proc`）；`CGO_ENABLED=0 go vet ./...`、`CGO_ENABLED=0 go tool mygo vet ./...`、`CGO_ENABLED=0 go build ./...`、`git diff --check` 通过，`gofmt -l` 无输出。全量测试曾暴露监控快速完成/失败早于 owner 映射登记的竞态：`finishEnqueueUI` 现按 taskID 读取 Active/Completed 最新快照并以 `terminalHandled` 去重，不会覆盖已处理的重试/完成状态；`internal/ui/pages/monitorpage -count=5` 通过。
- 待人工真机：真实 Program Files 下 yt-dlp/Deno 经 UAC 助手更新并校验可执行文件替换/取消清理、自更新 UAC/Release 验签、真实 Chrome 扩展与公网直播/封面、通知中心逐条点击、Explorer 文件/浏览器链接拖放。

### 2026-12-21 工具页拖放目标高亮（决策 119）

- 实现：三页拖放悬停只高亮实际接收输入框；固定 1 DIP 边框宽度 + 2 DIP 强调色外环/8% 底纹不变几何；输出目录/空白按页面兜底映射，切换/离开/放下即清除。用 `kit.ActiveAccent()` 绕开 MyGo 失焦时对 `Palette.Accent` 的 `InactiveAccent` 灰化，资源管理器拖入（本窗口失焦）仍显示真实薄荷绿/道奇蓝。
- 回归：新增 `drop_highlight_test.go`（三页目标交接/兜底/离开放下清除/几何稳定 + 亮暗 × 两套主题色 + `SetWindowActive(false/true)` 像素断言），以及 `TestRecordDropOverIgnoresStaleLeave` 交接防护单测。亮暗主题与两套强调色快照已人工核对。
- 验证：定向测试、隔离复跑计时敏感包（`proc ×3`、`monitorpage ×5`、`download ×3`、`queue ×3`）通过；修改最终版 `CGO_ENABLED=0 go test -p 1 -count=1 ./...` 全包通过；`CGO_ENABLED=0 go test ./...`、`go vet ./...`、`go tool mygo vet ./...`、`go build ./...`、`gofmt` 与 `git diff --check` 均通过。默认并行全量最初偶发未改动包的进程超时/3 秒 UI 计时抖动（资源竞争），隔离多轮通过，非本次改动引入。仍不升版、不 push、不发布。

## 6. 实测体积与运行时（当前 Windows amd64）

| 产物 | 大小 |
|---|---:|
| Sookit.exe（Release，无 e2e） | 16.77 MiB（17,586,688 bytes；精确哈希见发行包 build-info.txt） |
| sookit-native-host.exe（stripped） | 3,655,680 bytes（≈3.49 MiB） |
| browser-extension/ | 108 KiB（原样） |
| Sookit-Setup-261220.13.exe（dist 规范名；raw: sookit-setup-261220.13-amd64.exe） | ≈6.85 MiB（未签名；内嵌构建时间戳使字节数随构建略变，精确字节/哈希见 build-info.txt） |
| 便携目录 Sookit-261220.13-windows-amd64/ | ≈21.1 MiB（含许可/文档/图标） |
| 便携 zip Sookit-261220.13-windows-amd64.zip | ≈8.97 MiB（105 个条目） |
| 构建信息/SHA-256 | dist/build-info.txt |
| 运行时依赖 | Go 标准库 + MyGo（纯 Go）；无 Node/Bun/Python/.NET/WebView2 必需；外部 FFmpeg/yt-dlp 等按功能调用 |

## 7. 已知限制与上游 beta 绕行

> 新旧仓逐项差异、证据和验收清单见 [FEATURE_PARITY_CHECKLIST.md](FEATURE_PARITY_CHECKLIST.md)；下文为实现/验证阶段已记录的限制，两者以差异清单为待办跟踪入口。

1. **自更新与签名**：Authenticode 仍未配置；决策 111 只让提权 helper 调用 MyGo 核心验签/替换/回滚，普通权限主进程负责检查/界面/重启。更新私钥在 GitHub Secret `MYGO_UPDATER_PRIVATE_KEY`（已配置，可复用）；未授权 push/tag/Release 前无已发布更新。真实 Program Files 安装、UAC helper 端到端、更新/篡改清单/离线/回滚尚未执行；手工步骤见 MANUAL_FOLLOWUPS。
2. **浏览器直推页面**：7 个本地动作已全部接入（status/activate/download_best/download_cover/sniff/parse_gif/monitor）。sniff/parse_gif/monitor 经 callOnUI 调同一页面实例，成功后才切页、不激活窗口（107）；download_best 已共享嗅探页保存目录与增强嗅探开关、缺 yt-dlp 同步预检、X 无已知封面后台补写 cover_url（108）。`desktop_browser_direct_test.go` 覆盖回执、忙碌、重复、缺依赖、总闸与迟到封面；真实 Chrome 扩展端直推/公网 X/YouTube 仍未在本轮复测；动图解析结果系统通知已由决策 109 补齐（成功含数量摘要、失败/超时、未找到动图；点击回 gif 页）。
3. **托盘交互差异**：MyGo 托盘带菜单时左键弹菜单；旧版双击切换显示/隐藏。提供“显示主窗口/退出”菜单与二次启动唤起。
4. **通知与自动动作**：MyGo beta.14 通知无自定义动作按钮（旧独立“打开文件夹”按钮无法 1:1 复原，已记入决策 117；任务完成点击合并切队列已完成标签并打开存在输出目录）；页面级通知点击已路由；task_complete_action=2 在整个队列清空后询问关机（非单页完成）；=1 的 2s 定时器可被新任务/设置取消；dialog 文案明确等待任务也会取消。
5. **监控/动图/字幕联网依赖**：本机公网 YouTube/X 访问受反爬/登录限制，未做真实公网站点全链路；对应模块由大量单测+夹具+本地直链真实 E2E 覆盖。联网可用性取决于用户网络/yt-dlp 版本/Deno。
6. **媒体编码**：HEVC 软件/NVENC 逻辑与参数对齐旧版；NVENC 需 NVIDIA GPU+驱动，本机未实测；音频覆盖 FLAC 模式仅单测覆盖 ffmpeg 参数；`-shortest` 行为沿用旧版可能按较短音频截断视频。
7. **gifconv 算法细节**：Go 中位切/MAE 为近似 Pillow 的实现，起始色数/MAE 边界可能略异；预设与预算/升级/取消/原子替换均已真实验证；BEST/CUSTOM 直接编码。
8. **无 -race 检测**：环境无 gcc/cgo，不能运行 Go race detector；通过锁语义审查与并发读写功能测试（config/queue 等）缓解。
9. **仅 Windows 桌面**：Windows 专有注册表/命名管道/进程树/tray；非 Windows 不在此次范围。安装器为自维护未签名 NSIS（默认 Program Files/管理员；旧 MyGo per-user 安装检测提示先卸载），本机尚未真实系统安装/UAC 更新；避免修改系统时可继续用便携目录。若安装到只读目录，首启写 manifest 可能失败，需管理员或改用可写目录/手动注册（MANUAL_FOLLOWUPS）。
10. **上游 beta.14**：Window.SetWindowButtonsTheme 已具备；隐藏标题栏的系统按钮由 MyGo 子窗口绘制（自动化截图仅捕获客户区，按钮在屏幕实际可见）。版本已按旧规则对齐（决策 85）：应用内/窗口/标签 `build.261220.13`，mygo.json `261220.13`，internal/update 默认 `build.261220.13`；Release tag 使用 `build.YYMMDD.rev`，发布资产名 `Sookit-Setup-YYMMDD.rev.exe`。
11. **低风险未完全处理项**：暂停仅挂起主 PID（旧版一致）；封面兜底已支持新嗅探/App.Close 取消并杀 yt-dlp 进程树，但常规缩略图 HTTP 请求使用独立 goroutine + 15s 超时且仅按代次丢弃结果，App.Close 不等其结束；sniffpage 无卸载生命周期（页面常驻）；Sookit 本体由提权 helper 调用 MyGo Updater 核心处理签名清单/验签/替换/回滚（主进程 UI 自维护；不再注册插件）；部分低风险已修：taskkill 绝对路径、applog Close 后不重开、关闭确认含等待任务、输出路径防覆盖输入、主题色/打开链接校验。详见 docs/audit-fixes.md 与 Round 2。
12. **封面格式边界（决策 118，保留）**：可解码能力以 MyGo `ui.DecodeBitmap`（PNG/JPEG/GIF）为准；旧 Qt `QImage` 额外支持的 WEBP/AVIF 等在嗅探兜底按魔数报 `yt-dlp 产物无法解码（WEBP）` 并占位，监控卡片按 `image.DecodeConfig` 初筛失败显示“暂无封面”，已完成页/动图页同样显式占位；不静默降级、不崩溃、不阻塞轮询/队列/下载/自动封面.jpg 写盘。若产品后续要求显示 WEBP/AVIF，再在 MyGo 允许的纯 Go 解码路径加受限解码与尺寸/内存测试。旧仓兜底链路的真实公网 yt-dlp 防盗链分支未在反爬环境实测，已由注入测试与默认落盘 httptest 覆盖。
13. **已完成缩略图加载边界（决策 95）**：真实视频抽帧复用 `media.ExtractVideoFrame`（按旧仓取 30% 时长位置、30 秒硬超时）；页面关闭后只取消页面 context 并丢弃迟到回写，正在运行的 ffmpeg 抽帧不由页面 context 中断（最多 30 秒自行结束）。远程 `cover_url` 在内存中下载（10 秒超时，UA Mozilla/5.0），不写缓存；仅 input_video 抽帧成功结果写回 `covers/<task_id>.jpg`。初始可解码性筛选按 PNG/JPEG/GIF（与 ui.DecodeBitmap 一致），WebP/AVIF 等远程封面会回落灰底 VIDEO/MUSIC 占位。删除本地文件仅针对解析到存在的普通文件；批任务/目录记录只清理记录和封面缓存，不递归删除目录。旧已完成记录如仅有 `out`/`output` 键也按旧解析顺序定位文件。

## 8. 质量门禁结论

- Phase 0 环境/基线：完成（MyGo v1.0.0-beta.14；旧仓只读）。
- Phase 1 规格冻结：完成（old-repo-spec、migration-spec、docs/decisions/）。
- Phase 1+ 文档与版本治理：完成（旧 AGENTS 通用守则与旧 docs 适用部分迁入 docs/DEVELOPMENT.md 与 docs/decisions/01–73；新仓决策按 docs/decisions/NN-slug.md 规范拆分 74–85；版本沿用旧 `build.YYMMDD.rev` 规则并有测试/脚本/CI 校验）。
- Phase 2 纯 Go 核心：完成（各领域包测试全绿，CGO=0）。
- Phase 3 UI Shell/8 页：完成（真实页面接入、Tester 测试全绿、逐页截图自检）。
- Phase 4 真实 E2E：真实媒体/嗅探/队列/设置/浏览器 IPC 已实测；公网反爬项与未覆盖差异已诚实记录；QA 8/0。
- Phase 5 审计与 Release：高/中危修复并复核；Release、脚本、CI、许可声明、DELIVERY/MANUAL 交付；无 push/对外发布。
