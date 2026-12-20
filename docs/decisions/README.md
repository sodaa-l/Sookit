# 决策文档（docs/decisions/）

本目录自 2026-12-20 起按旧仓约定管理：每条设计决策一个 `NN-slug.md`，编号不复用、不改号；索引与硬约束摘要见 [DEVELOPMENT.md 的决策索引](../DEVELOPMENT.md#决策索引)。

## 编号分段

- **01–73（旧版 PyQt6 行为决策迁移）**：仅收录对纯 Go + MyGo 新仓仍有参考价值的行为/产品/算法决策，原文保留并在文件头注明来源。它们不是对当前实现的无条件规范：涉及 PyQt6、QFluentWidgets、QThread、Inno Setup、updater.exe 的实现细节不再直接适用；当前实现映射与新约束以新仓代码、docs/DEVELOPMENT.md、docs/decisions/74 起的新决策与 docs/DELIVERY.md 为准。部分适用的条目已在表中注明。
- **74–（新仓 Go + MyGo 决策）**：74–84 由原 docs/decisions.md 的 D1–D11 摘要归档而来，85 起为后续新决策。旧号段中未迁移的编号（如 10、14、37、69）保留不用，新决策从 74 起，避免与旧注释/旧文档编号冲突。
- 目录中原 `docs/decisions.md` 已按本规范拆分移除；历史审计/研究文档若提到 D1–D11，对应关系为 Dn → 决策 73+n（例如 D6 → 决策 79）。

## 旧仓 73 条决策适用性矩阵

| 旧编号 | 旧主题 | 处理 | 新仓对应/说明 |
|---|---|---|---|
| 1 | 字幕烧录：Windows 驱动器冒号问题 | 迁移（行为参考） | internal/media |
| 2 | 统一任务队列单例 | 迁移（行为参考） | internal/queue |
| 3 | filter_script 策略 | 迁移（行为参考） | internal/media |
| 4 | 配置缓存锁 | 迁移（部分适用：并发安全/未知键保留；旧 Python 缓存实现不适用） | internal/config |
| 5 | 暂停/恢复使用 Windows 原生 API | 迁移（行为参考） | internal/proc |
| 6 | yt-dlp 异常退出码宽容处理 | 迁移（行为参考） | internal/download |
| 7 | 封面三级加载策略 | 迁移（行为参考） | internal/ui/pages/sniffpage、queuepage 等 |
| 8 | 每个 yt-dlp 任务独立 workspace | 迁移（行为参考） | internal/queue、internal/download |
| 9 | 进程树终止：taskkill /T /F | 迁移（行为参考） | internal/proc |
| 10 | updater.exe 独立下载器 | 未迁移：旧独立 updater.exe 架构已取消；改为进程内 internal/update，取消/下载在 goroutine | 决策 79、internal/update |
| 11 | 版本检查走 releases 重定向 | 迁移（行为参考） | internal/update |
| 12 | 单实例互斥体 + 安装/卸载检测 | 迁移（部分适用：单实例由 MyGo 单实例锁实现；旧 Inno 安装/卸载检测不适用） | main.go、desktop.go；安装器见决策 82 |
| 13 | 关闭 Sookit 确认 | 迁移（行为参考；状态计数以新 pendingTaskCount 为准） | desktop.go |
| 14 | 导航栏展开宽度 | 未迁移：PyQt/Fluent 像素值；新侧栏由 MyGo shell 定义 | 决策 76、81 |
| 15 | 功能裁剪记录（2026-08） | 迁移（产品范围记录：M3U8 / X Space / 图片+音频合并不再提供） | 产品范围 |
| 16 | yt-dlp 更新检查与取消的完善 | 迁移（行为参考） | internal/update |
| 17 | 封面机制通用化 | 迁移（行为参考） | internal/sniff、页面封面逻辑 |
| 18 | 封面 loader 代际校验 | 迁移（部分适用：异步结果代际/防陈旧原则；QThread 信号细节属旧版） | sniffpage 等异步页面 |
| 19 | 封面最终兜底 CoverFallbackWorker | 迁移（行为参考） | internal/sniff、internal/media（以代码为准） |
| 20 | StaticComboBox 单项静态化 | 未迁移：旧 QFluentWidgets 控件行为，新 UI 使用 MyGo 原生 Select | 决策 81 |
| 21 | ElidedLabel 多行省略标签与卡片高度自适应 | 未迁移：旧 Qt 自绘控件，新 UI 使用 MyGo 原生文本布局 | 决策 81 |
| 22 | 更新状态 Badge：导航双 badge + 设置页按钮圆点 | 未迁移：旧 InfoBadge/QFluent 实现；新状态提示用 MyGo 组件，自更新流程见决策 79 | 决策 79、81 |
| 23 | 任务队列进入页自动跳转 | 未迁移：旧 Fluent 页面自动切换细节；新导航/页面见 shell 与队列页 | 决策 76、81 |
| 24 | 嗅探格式表：同类型互斥勾选 + 预勾选机制 + 默认合并下载 | 迁移（行为参考） | internal/ui/pages/sniffpage |
| 25 | Sookit 自更新：四态检查 + 常驻 InfoBar | 未迁移旧 InfoBar/自动下载流程：状态语义（newer/ignored/latest/failed）保留在 internal/update；新策略为检查并打开 Release 页 | 决策 79 |
| 26 | 安装包下载移交 updater.exe + sha256 校验 | 迁移（行为参考：下载与 SHA-256 验收；下载执行者改为 Go 进程内） | internal/update |
| 27 | updater 点 X 关窗后进程残留（closeEvent 毒化） | 未迁移：旧 Qt/updater.exe 生命周期缺陷已不适用；新退出清理见决策 78、84 | 不再适用 |
| 28 | yt-dlp 按生效来源挂进主窗口更新周期检查 | 迁移（行为参考） | internal/update、settingspage |
| 29 | MP4 → GIF 自动参数决策转码 | 迁移（行为参考） | internal/gifconv |
| 30 | 「动图下载」页接 UI + 自定义编码质量 | 迁移（部分适用：GIF 解析/勾选/质量预设/自定义参数行为；PyQt 布局细节不适用） | internal/ui/pages/gifpage、internal/gifconv |
| 31 | 任务队列通用 kwargs 通道 | 迁移（设计参考；Go 实现使用 TaskSpec/Metadata/TaskContext） | internal/queue |
| 32 | 路径输入清洗 + InfoBar 定位守卫 | 迁移（部分适用：路径输入清洗规则；旧 QFluent InfoBar 定位细节不适用） | internal/ui/pages、internal/ui/kit |
| 33 | HLS（m3u8）流改用 ffmpeg 下载 | 迁移（历史根因参考；已被决策 38 修订） | 参考 38 |
| 34 | 下载失败时的诊断回放 | 迁移（行为参考） | internal/download |
| 35 | 嗅探页「下载封面」的文件名归属 | 迁移（行为参考） | internal/app、sniffpage |
| 36 | 关闭 yt-dlp 的格式可用性探测（--no-check-formats） | 迁移（行为参考） | internal/sniff、internal/download |
| 37 | 动图页版式重构：解析前后零位移 | 未迁移：旧 Qt/QFluent 布局约束；新页面采用 MyGo layout | 决策 81 |
| 38 | 合并落点预测 + mkv 风险弹窗，移除全局 --hls-prefer-ffmpeg | 迁移（行为参考；具体接入以新 sniff 代码为准） | internal/sniff、sniffpage |
| 39 | HLS 进度改用分片序号 | 迁移（行为参考） | internal/download |
| 40 | 主窗口不在焦点时的 Windows 系统通知 | 迁移（部分适用：通知开关/焦点闸门/点击路由行为；旧 WinRT/Qt 信号桥由 MyGo Notification 取代） | desktop.go、internal/applog |
| 41 | 死代码清理：未使用 import / 零引用函数 / 门面再导出 | 未单独迁移：通用清理原则并入 AGENTS/DEVELOPMENT；旧 Python 门面 import 规则不适用 | AGENTS.md |
| 42 | yt-dlp 来源优先级反转为「内置优先」 | 迁移（行为参考） | internal/sniff（FindYTDLP/BuildYTDLPCmd） |
| 43 | 封面圆角裁剪按控件 rect + 抗锯齿 | 未迁移：旧 Qt 自绘像素细节；新封面圆角由 MyGo/kit 实现 | 决策 81 |
| 44 | 动图页把普通视频也列进列表：「视频 N」+ 默认不勾 | 迁移（行为参考） | internal/sniff、internal/ui/pages/gifpage |
| 45 | aria2c 原生进度行的 ETA/速度格式纠正 + 缺失即清空 | 迁移（行为参考） | internal/download |
| 46 | 恢复「并发分片数」设置，默认 8 | 迁移（行为参考） | internal/config、internal/download |
| 47 | 嗅探页双视图：默认视图（选分辨率即下载）+ 表格视图 | 迁移（行为参考） | internal/sniff、sniffpage |
| 48 | 全局滚动条改为常显极淡、悬停加深 | 未迁移：PyQt/Fluent 全局样式补丁；MyGo 原生滚动条 | 决策 81 |
| 49 | 嗅探页默认视图滚动条贴窗口右缘 | 未迁移：旧像素布局 | 决策 81 |
| 50 | 嗅探页档位卡片的左右留白对称 | 未迁移：旧像素布局 | 决策 81 |
| 51 | 嗅探页档位卡片取消宽度上限 | 未迁移：旧像素布局 | 决策 81 |
| 52 | 嗅探页右面板统一左留白 | 未迁移：旧像素布局 | 决策 81 |
| 53 | 嗅探页档位列表右边距固定 | 未迁移：旧像素布局 | 决策 81 |
| 54 | 嗅探页表格视图右侧与默认视图统一 | 未迁移：旧像素布局 | 决策 81 |
| 55 | 嗅探页表格视图补一圈细边框 | 未迁移：旧像素布局 | 决策 81 |
| 56 | 嗅探页表格视图右下开口 | 未迁移：旧像素布局 | 决策 81 |
| 57 | 格式分类改用 yt-dlp 的 codec 口径 | 迁移（行为参考） | internal/sniff |
| 58 | 多语言视频的默认视图（分辨率 × 语言） | 迁移（行为参考） | internal/sniff、sniffpage |
| 59 | 表格视图新增「ID」列（format_id） | 迁移（行为参考） | internal/ui/pages/sniffpage |
| 60 | 默认视图忽略 dubbed-auto 自动配音音轨 | 迁移（行为参考） | internal/sniff |
| 61 | 视频嗅探的字幕与实时评论下载 | 迁移（行为参考） | internal/subtitle、sniffpage |
| 62 | Chrome 视频页按钮与后台嗅探 | 迁移（行为目标参考；新实现当前仅部分直推动作接入，见决策 80 / DELIVERY） | internal/browser、desktop_browser.go |
| 63 | 设置页 Chrome 扩展引导区改版 | 未迁移旧 Fluent 引导区布局；Chrome 引导功能由新设置页 MyGo 原生实现 | 决策 81、settingspage |
| 64 | Chrome 视频菜单与直接后台下载 | 迁移（行为目标参考；download_best 等已接，直推 sniff/parse_gif/monitor 暂未接页面） | internal/browser、desktop_browser.go |
| 65 | 浏览器静默冷启动的日志、首次窗口尺寸与提示定位 | 迁移（部分适用：--silent、UTF-8 日志、初始窗口尺寸/不提前显示；旧 PyQt InfoBar 定位细节不适用） | desktop.go、internal/applog |
| 66 | 浏览器封面逐档直接下载 | 迁移（行为参考） | desktop_browser.go（异步下载与回退） |
| 67 | 浏览器扩展工具栏面板 | 迁移（行为参考；扩展目录原样复制到新仓 browser-extension/） | browser-extension/ |
| 68 | 系统通知正文点击路由到来源页面 | 迁移（行为参考） | desktop.go、internal/ui/shell |
| 69 | 线上固定 Inno Setup 7 并保留默认防护 | 未迁移：新仓使用 MyGo NSIS（go tool mygo build），无 Inno Setup/ISCC 流程 | 决策 82、CI |
| 70 | 浏览器桥接一键修复 | 迁移（行为参考） | internal/browser（Repair/Diagnose） |
| 71 | 直播监控列表使用封面卡片 | 迁移（部分适用：封面卡片交互/状态参考；旧 Qt 自适应流式布局细节不适用） | internal/ui/pages/monitorpage |
| 72 | 浏览器统一直播 / Premiere 监控入口 | 迁移（行为目标参考；monitor 直推暂未接页面，诚实回执提示手动操作） | internal/browser、desktop_browser.go |
| 73 | 检测旧浏览器桥接并在源码模式后台重建 | 迁移（行为参考） | internal/browser（源码态重建 host） |

## 迁移来源与边界

- 来源：`D:/VideoToolBox/docs/decisions/`（旧仓严格只读，未修改）。迁移日期：2026-12-20。
- 未迁移文件：01–73 中未出现在本目录的旧决策（主要是 PyQt/Fluent 像素布局、旧控件行为、updater.exe/Inno 等已被新架构取代的内容）。它们仍可在旧仓只读查阅。
- 迁移原文中指向 `../DEVELOPMENT.md` 的链接指向新仓 `docs/DEVELOPMENT.md`；指向未迁移旧决策的相对链接仅作历史线索，不代表该旧文件已在新仓提供。
- 新仓硬性约束（无 cgo、无 WebView、无 Bun、纯 Go、CGO_ENABLED=0、自动化仅 e2e、旧仓只读等）优先于任何旧决策原文。
