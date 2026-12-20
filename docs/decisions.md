# 设计决策与取舍（ADR 摘要）

> 每条记录：背景 → 决策 → 回退/影响。详细旧行为见 docs/research/old-repo-spec.md。

## D1 版本与框架锁定
- 使用 MyGo v1.0.0-beta.14（go.mod tool/require 精确版本），native 模板，不含 Bun/前端运行时。
- 理由：本地源码/文档实测 API 与 beta.14 行为一致；避免浮动版本破坏构建。
- 回退：锁定 go.mod/go.sum 与 go tool mygo 版本。

## D2 纯 Go / CGO_ENABLED=0 / 无 WebView
- 全部自研包只依赖标准库与 MyGo（纯 Go、Win32 经由 x/sys 等）。禁止 import "C"、ui.WebView、plugins/updater/WebView2 路径；不引入 SQLite（旧项目配置为 JSON 文件，继续 JSON 读写）。
- 自动化仅 automation_e2e.go（//go:build e2e）导入 plugins/automation；Release go tool mygo build 不链接它。

## D3 架构分层
- 领域包（media/sniff/subtitle/gifconv/queue/browser/update/download）不依赖 UI；进程统一经 internal/proc（隐藏窗口、合并 stdout/stderr、CREATE_NEW_PROCESS_GROUP、taskkill /T /F 树终止、NtSuspend/NtResume 暂停）。
- internal/app 持有配置/日志/队列与桌面钩子；页面在 internal/ui/pages/*，各自拥有信号与可注入测试接口；shell 常驻隐藏页面保留状态。
- 回退：旧仓保持只读原样，用户可继续运行旧版并沿用原数据目录格式。

## D4 数据目录与旧数据兼容
- 默认继续 %APPDATA%/Sookit 与 %LOCALAPPDATA%/Sookit/{covers,log}，保留 VIDEOTOOLBOX_* 覆盖；config.Store 保留未知键（含 QFluentWidgets 段）与 UseNumber；损坏配置：普通读取默认值，Web 扩展开关 fail-closed；保存为原子写。
- completed_tasks.json 旧数组格式 {task_id,task_type,title,output_path,metadata}；active_workspaces.json 字符串数组；workspace ._sookit_tmp_<ULID> 隐藏属性，成功移动产物（重名 _N，失败回退 ~/Downloads），失败/取消清理，启动只清登记项。
- 不迁移、不修改真实用户目录；测试全部临时目录隔离。

## D5 通知与桌面生命周期
- 主窗 1131×731 / 最小 966×644 / StateKey main；单实例 RequestSingleInstanceLock + OnSecondInstance（--silent 二次启动保持静默）。
- close_action=0 隐藏到托盘；=1 直接退出，有 RUNNING 任务先系统对话框确认。退出：取消全部队列任务（杀进程树/清 workspace）→ App.Quit → OnQuit 关闭队列与日志；托盘常驻，菜单“显示主窗口/退出”。
- 通知仅在开关开启（默认 true）且主窗不在前台时显示；MyGo Windows 通知为系统气泡（无按钮），点击跳队列页/回调。
- task_complete_action：0 无；1 等队列 Active 清空后 2 秒退出；2 等清空后系统对话框确认再 shutdown /s /t 20，非“所有任务完成即触发”可能略异于旧版按页触发，但避免多任务时误解、更安全。
- 托盘行为差异：MyGo 托盘有菜单时左键弹菜单（旧版双击切换显隐）；保留“显示主窗口”入口，记入已知差异。

## D6 更新策略（无签名密钥降级）
- 旧仓是 Python/Inno 更新器协议，不适用于原生版；不携带旧 updater.exe。MyGo 原生自动更新需要更新签名公钥 + 构建私钥与发布源（mygo.json updates），本仓库没有这些凭据，禁止伪造。
- 决策：设置页保留检查更新（internal/update + 配置的发布源/默认旧源检查）并提示新版本可打开 Release 页面；组件（yt-dlp/Deno）下载更新仍完整可用。待签名信息齐全后按 docs/MANUAL_FOLLOWUPS.md 接入 mygo.Use(updater.Plugin)/updater.New 原生插件并发布签名清单。

## D7 浏览器桥接
- internal/browser 复刻协议/本机命名管道 Sookit.Browser.<sha16>.<session>/Native Messaging host/诊断/修复；host 为独立 sookit-native-host.exe（3.65 MB stripped），源码态 rebuild 走 go build ./internal/browser/nativehost。
- 扩展目录从旧仓复制（108 KB，不改内容）；打包时随 resources 放 exe 同目录。
- 本地 IPC 已接入 status/activate/download_best/download_cover。sniff/parse_gif/monitor 的页面直推未接页面，诚实回执“尚未接入，请在页面粘贴链接”，不伪造成功。download_best 仍走队列 + workspace + 通知；download_cover 顺序回退并写 {sanitized}_cover.ext。回退路径：用户在对应页面手动嗅探/解析/监控。

## D8 页面日志移除与视觉升级（用户反馈 15:39）
- 用户明确“UI 有点丑/有用 MyGo UI 库吗/每页不要放日志/每页截图自检现代感”。
- 决策：页面不再放日志控制台；日志仅内部或队列/全局诊断，不在每页展示；界面使用 MyGo 原生控件 + kit 统一设计：原始 Sookit 图标（旧仓 960x960.png 派生 side bar logo/tray）、浅色 F1F5F4 背景+白卡片、深色 0F1315 背景+18 1E21 面、mint 品牌强调、圆角 12、微阴影、页头图标块、清晰层级与主次操作。每页截图检查。

## D9 构建与分发
- 保留原始 GPL-3.0-or-later 许可证（复制旧仓 LICENSE）；mygo.json 标 license/publisher/copyright。
- Release 由脚本 scripts/build-release.ps1 产出：先构建 sookit-native-host.exe → go tool mygo build（无 e2e/无 WebView）→ dist 便携目录（Sookit.exe、宿主、扩展、清单初始化、README/许可）。NSIS 安装器仅在 mygo 可用时产出，不作为唯一交付。
- 无代码签名证书：本地未签名构建，CI 预留环境变量与人工步骤，见 docs/MANUAL_FOLLOWUPS.md。

## D10 一体化原生标题栏与主题同步（用户反馈 16:03）
- 用户：“title bar 请跟界面 UI 融为一体”。
- 决策：采用 MyGo TitleBarHidden（TitleBarHeight 44，BackgroundColor=light-dark(#F1F5F4,#0F1315)）保留系统最小化/最大化/关闭原生按钮（Overlay 子窗口），shell 自绘顶栏：原始 Sookit 图标 24px + Sookit + 音视频工具箱 · 版本，放在 Surface 色带并带 1px 底部分隔线；整条 Row DragWindow 支持拖动/双击最大化；通过 c.TitleBar() 动态右 padding 为系统按钮预留空间。移除侧栏顶部重复品牌区，使顶栏与侧栏/内容无缝融合。
- 主题：启动时 kit.ApplyAccent(LoadThemeColor) 恢复强调色，mygo.Theme.SetSource(saved ThemeMode) 控制原生按钮/菜单/对话框外观；设置页切换模式通过 app.Hooks.SetThemeSource 钩子同步（无头测试无 hook 自动跳过，避免 mygo.Theme onMain 在测试中阻塞）。亮/暗两套与道奇蓝主题已截图检查。
- 回退：若需系统默认标题栏，删除 WindowOptions.TitleBarStyle/Height/BackgroundColor 并在 shell.View 不调用 titleBar；页面布局无需改动。

## D11 审计修复与发布策略更新
- Round1 审计的 2 高危、12 中危均已修复或落地（H-1 activate 异步化与 download_cover 后台化；M-1..M-10 并发/取消/超时/路径/持久化修复；M-11 发布脚本 CI 文档；M-12 第三方许可）；详见 docs/audit-fixes.md。
- 产物：scripts/build-release.ps1 先测后建：go test/vet/mygo vet → 构建 host exe → go tool mygo build（NSIS）→ dist 便携目录含 Sookit.exe/host/extension/图标/LICENSE/README/THIRD_PARTY_NOTICES/docs(DELIVERY,MANUAL_FOLLOWUPS,decisions)/build-info → zip；安装器副本在 dist 根。CI windows-latest 做无 CGO 测试、vet、标记检查、许可文件检查、无 installer 构建与产物上传；不发布到远端。
