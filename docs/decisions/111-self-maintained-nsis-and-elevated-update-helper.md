# 决策 111. Program Files 自维护 NSIS 与只让更新器提权（D-05 修订）

> 日期：2026-12-21　来源：用户 m00987 选择“只让更新器提权”路线，并要求 NSIS 支持“卸载时可选删除 %APPDATA%\Sookit 与 %LOCALAPPDATA%\Sookit”“可安装至 Program Files”“自定义组件选择页”；m01015 批准实施。
> 关系：本决策部分取代决策 110。110 的 MyGo plugins/updater 原生窗口、原生自动下载开关和默认 per-user 安装器不再采用；110 的工具后台检查、Ed25519 更新清单、mygo.json updates 与 tagPrefix build. 继续有效。
> 更新（决策 144）：组件清单补充 aria2c 1.37.0，随核心程序始终安装；可选组件仍为 FFmpeg/ffprobe 与 yt-dlp/Deno。

## 背景

MyGo 的 `Updater.Enabled()` 要求更新源/公钥已链接、非开发构建，并且安装目录可写（会在安装目录创建并删除 .mygo-update- 临时目录）。普通权限的 %PROGRAMFILES64%\Sookit 不满足最后一个条件，因此 MyGo 原生 updater 插件在 Program Files 下不可用。用户要求保留 MyGo 核心的签名校验/原子替换/回滚能力，同时让常用 Sookit 只以普通权限运行。

## 更新链路

1. 普通权限主进程负责检查：设置页手动检查或在 AutoSelfUpdateChecks=true 时后台检查，使用现有 `internal/update.CheckSelfUpdate`（GitHub Release 最新版本）以 ReadSelfUpdateStatus 类似的独立界面显示结果；沿用 2s 首查、4h±15% 抖动、失败 5m 指数退避到 1h 的 WatchPolicy（与工具 watcher 同值）。自动检查发现新版本时通知，同一版本仅通知一次。
2. 设置页“下载并安装更新”是唯一安装入口。点击后主进程调用 `update.StartSelfUpdateHelper()`：Windows ShellExecute 的 runas 动词启动同一个 Sookit.exe，参数仅为 `--sookit-update-helper`。不接受命令行传入更新地址、版本、签名或安装目录。用户取消 UAC 时返回错误并在设置页提示。
3. `main.main` 在单实例锁和 normal App 初始化之前识别 helper 参数，调用 `update.RunSelfUpdateHelper(strings.TrimPrefix(appVersion, "build."))` 后退出。该进程不创建窗口，只调用 `mygo.App.SetVersion` 和 MyGo Updater 核心（包内链接的 packageUpdateFeed/packageUpdateKey/target）。helper 先用 `mygo.Updater.Enabled()` 再 `Check(ctx)`，拿到的 Update 调用 `Install(ctx, progress)`。这样验签、差量/全量选择、下载、原子文件替换、`.mygo-files` 旧文件清理、首次启动失败回滚仍由 MyGo 核心负责。
4. 进度与取消通过固定状态文件：`paths.UpdatesDir()/self-update-status.json`（phase starting/checking/downloading/installing/done/failed/cancelled、percent、message、version、updatedAt）和 `.../self-update-cancel`。helper 每 200ms 检查取消标记，下载/安装 context 取消；主进程每 160ms 轮询状态文件，40 分钟超时。普通权限主进程不退出、不提权。
5. helper 成功后主进程调用 `mygo.App.Relaunch()`，重启回来的 Sookit 是主进程的普通权限 token。helper 本身绝不重启或显示窗口。
6. helper 成功后刷新 HKLM Uninstall\com.sookit.desktop 的 DisplayVersion，以匹配本安装器写 HKLM 的位置；MyGo 自己的 RefreshUninstallEntry 只更新 HKCU（其安装器写的位置）。任务关键路径不依赖该登记刷新，失败忽略。
7. 移除 `updater_plugin.go`、`internal/app/selfupdate.go` 和 App.SelfUpdate 接口接线；二进制不链接 plugins/updater，不再有 MyGo 原生更新窗口/自动下载/托盘插件入口。`mygo.json updates` 保留，供 `go tool mygo build -skip-installer` 注入更新 feed/公钥并生成 MyGo 签名归档/manifest；`-skip-installer` 不生成/上传 MyGo 的 NSIS 安装器，这些 update 资产仍由 -upload 上传到 draft Release。
8. 设置页保留 Release 页面按钮与“忽略此版本”（仅点击写入 update.ignore_version）。忽略版本不触发安装按钮。

## 自维护 NSIS 安装器

- `packaging/installer/installer.nsi`（NSIS 3  Unicode，MUI2 + nsDialogs，简体中文，图标 build/windows-amd64/sookit.ico）。
- 默认 `$PROGRAMFILES64\Sookit`，管理员，安装目录可改，但目录末级通过 NormalizeInstallDir 规范为 Sookit（避免卸载 RMDir /r 误删其他目录）；`/S` 同规则。安装页文案说明升级不覆盖已存在的可选组件，避免设置页更新后降级。
- 自定义组件页（ComponentsPage）：完整/精简/自定义预设 + FFmpeg+ffprobe、yt-dlp+Deno 复选、开始菜单/桌面快捷方式复选。核心 Sookit 始终必选；静默安装默认 full + 开始菜单。可选组件装到 `$INSTDIR\tools\ffmpeg` 与 `$INSTDIR\tools\yt-dlp`；已存在 ffmpeg.exe 或 yt-dlp.exe 时安装器不覆盖（不降级；后续组件更新走设置页）。
- 核心安装用 `File /r` 复制干净 stage，显式包含 `.mygo-files`（MyGo 核心更新据此清理旧版文件），不包含 MyGo 旧 NSIS/install.ps1/更新归档。
- 写 HKLM `Software\Microsoft\Windows\CurrentVersion\Uninstall\com.sookit.desktop`：DisplayName、DisplayVersion（mygo.json 的 YYMMDD.rev）、Publisher、DisplayIcon、InstallLocation、UninstallString、QuietUninstallString、NoModify/NoRepair；写 $INSTDIR\Uninstall.exe；开始菜单与可选桌面快捷方式。
- 如检测到 HKCU Uninstall\com.sookit.desktop InstallLocation（旧 MyGo per-user 安装），安装前提示先卸载旧版，不自动卸载/删除旧数据。
- 安装/卸载前关闭正在运行的 Sookit（taskkill /F /IM Sookit.exe）并先确认窗口；静默则直接继续。
- 卸载自定义页（un.DataPage）显示两个默认不勾分别选择删除 `%APPDATA%\Sookit` 和 `%LOCALAPPDATA%\Sookit`；静默卸载不显示页，默认保留数据。先删安装目录/快捷方式/HKLM 登记，再按复选 RMDir /r 对应数据目录。
- 安装器完成后不直接自动启动（避免子进程继承管理员 token）；快捷方式由 explorer 以普通权限启动。
- 组件二进制不入库：`scripts/fetch-installer-components.ps1` 使用 `build/installer-payload` / `build/installer-cache` 临时目录。FFmpeg 8.1.1 essentials 固定 URL 与 SHA-256 6f58ce...；yt-dlp.exe 与 Deno 每次查询 GitHub releases/latest API，下载该 latest release 的资产并用 API 的 sha256 digest 校验；读取不到 digest/下载/哈希/解包失败即 throw，不产缺失组件的安装器。
- `scripts/build-installer.ps1`：验证版本与文件，清理并准备 `build/installer-stage`，调用 fetch（-SkipFetch 可用于已有 payload 的本地测试），搜索 makensis（MAKENSIS、PATH、LOCALAPPDATA MyGo nsis、Program Files），传绝对路径 /D 定义编译，输出 `dist/Sookit-Setup-<version>.exe` 和 .sha256；`scripts/build-release.ps1` 用 `go tool mygo build -skip-installer` 并调用该脚本（-SkipInstaller 可跳）。原 MyGo raw NSIS 复制逻辑删除。
- CI：go tool mygo build -skip-installer；choco install nsis -y --no-progress；再 scripts/build-installer.ps1 -OutputDir dist；upload artifact 加 dist/Sookit-Setup-*.exe 与 .sha256，移除 build/windows-amd64/sookit-setup-*.exe。CI 权限仍是 contents: read。
- release.yml：tag build.* 或 workflow_dispatch 仍先创建 draft Release；windows job 安装 NSIS，带 Secret/GH_TOKEN 执行 `go tool mygo build -skip-installer -upload`，再 scripts/build-installer.ps1 -Version $version -OutputDir dist，最后 gh release upload 规范 Sookit-Setup-$version.exe 和 sha256。仍需用户明确允许后才能 push/打 tag/触发 workflow；draft Release 的 Publish 也是用户手动授权步骤。

### 旧 PyQt6 / Inno Setup 迁移（m01267 补充）

- 旧版 Inno 的卸载键是 HKLM/HKCU `Software\Microsoft\Windows\CurrentVersion\Uninstall\{F3A8B7C2-5E4D-4A2B-9C1E-8B7D6A5F4E3D}_is1`（旧 installer.iss 的 AppId；不是 MyGo 的 com.sookit.desktop）。旧版目录一般是 `%PROGRAMFILES64%\Sookit`，也可能被用户改到其他目录。
- 安装器 .onInit 先 SetRegView 64（un.onInit 同样），DetectInnoInstall 依次读取旧 Inno 卸载键的 InstallLocation / Inno Setup: App Path（HKLM 再 HKCU）。发现旧安装后 gInnoMigration=1，沿用旧目录；目录页 PRE（DirectoryPagePre）直接跳过，/D 也不会把迁移改到别处，保证原地升级。非迁移安装仍走 NormalizeInstallDir（末级 Sookit）。
- 非静默时弹出确认，明确告知：沿用旧目录、保留 tools 与用户数据、替换其余程序文件、移除旧 Inno 卸载器/登记、不运行旧卸载器。取消则 Abort；静默安装不弹框直接按迁移流程。检测到旧 MyGo per-user 的 HKCU com.sookit.desktop 时仍沿用 110 的“请先卸载旧版 Go 安装”提示，不自动删旧数据。
- Core 节安装新文件前调用 MigrateFromOldInno：
  1. 若旧目录存在 `tools\*`，先 Rename 到同卷兄弟目录 `$INSTDIR.migrating-tools`；rename 失败则中止且不删除文件（不拿用户 tools 冒险）。
  2. 删除旧桌面/开始菜单快捷方式、`RMDir /r $INSTDIR` 清掉旧 PyQt6 程序与旧 unins000.*、重建 $INSTDIR，再把暂存的 tools Rename 回 `$INSTDIR\tools`；恢复失败则保留暂存目录并提示，不静默继续。
  3. DeleteRegKey HKLM/HKCU 的旧 Inno 卸载键（在 SetRegView 64 下）；不再执行旧卸载器（其 UninstallDelete 默认会删 %APPDATA%/LOCALAPPDATA 用户数据）。
  4. 不触碰 %APPDATA%\Sookit（配置、任务、更新状态）与 %LOCALAPPDATA%\Sookit（封面/日志/缓存）；旧 tools 及其里用户更新的 yt-dlp、Deno、FFmpeg、aria2c 等全部原样保留。后续可选组件节若发现 `tools\ffmpeg\ffmpeg.exe` / `tools\yt-dlp\yt-dlp.exe` 已存在，跳过覆盖，不降级。
- 新增仓库内 `packaging/com.sookit.browser.json`（旧 Inno 也安装的同名清单；path 为相对 sookit-native-host.exe，Go 版诊断会相对清单目录解析），build-installer 的干净 stage 现在包含它。旧 Inno 写的 HKLM Chrome NativeMessagingHosts 指向 `$INSTDIR\com.sookit.browser.json`，迁移后同路径有效，浏览器宿主不会因清理旧目录而丢清单；全新 Program Files 安装也有可用的本地清单（设置页安装引导再写 HKCU 注册）。build-release 的便携目录也复制该清单。
- 迁移只在旧 Inno 兼容性层面由 NSIS 完成，未执行旧卸载器、不删用户数据；已用占位组件编译验证新脚本通过（makensis 3.13）以及脚本语法解析；真实旧版 Inno 安装 → 迁移 → 保留 tools → 旧卸载项消失的端到端仍需在 Windows VM 人工验证（没有真实旧版注册表环境，不伪造）。

## 验证与边界

- 已运行（2026-12-21 本轮实现后）：CGO_ENABLED=0 go test -count=1 ./... 全部 24 包 ok；go vet ./...、go tool mygo vet ./...、go build ./... 通过；gofmt / git diff --check 通过。
- 新测试：internal/update/selfupdate_status_test.go（状态文件往返、取消标记、清理）；selfupdate_helper_windows_test.go（helper 参数）；settingspage 新 selfupdate_test（手动检查→下载进度→取消→重试→成功 Relaunch；忽略版本；自动检查通知去重/取消；旧 TestAboutSelfUpdateFlow 更新）。
- 已实际下载 latest 组件并通过摘要校验：yt-dlp 2026.12.12（hash 4ecf...）、Deno v2.9.9（hash efdeb...）、FFmpeg 8.1.1（hash 6f58...）；build-installer.ps1 先后以占位 payload 和真实组件 + 重建后的 Sookit.exe 成功编译安装器（最终约 108.6 MB，包含旧 Inno 迁移版重编后的 SHA-256 为 a350c93a...）。另用隔离数据目录直接运行 --sookit-update-helper，确认提权入口可达 MyGo Updater.Check（本机当前发布源最高 build.* 仍是旧发布、没有 MyGo 清单而返回 404 并写 failed 状态；未安装/改系统）。真机安装/UAC/卸载与真实 Release 更新端到端尚未验证。
- 未做/风险：无 Authenticode 证书，UAC/SmartScreen 仍显示未知发布者；每次更新一次 UAC；真实 Program Files 安装、UAC helper 端到端、旧 HKCU 迁移提示、旧 Inno 就地迁移/tools 保留/旧卸载项清理和卸载复选框需人工在真机验证；MyGo 核心的签名更新 + helper 在 App.Run 前的 App.SetVersion/Enabled 行为已按源码核实，但尚未用真实发布更新做完整端到端。
- 不 push/tag/release；版本三处保持 build.261220.13 / 261220.13 / build.261220.13，未升版；旧仓 D:/VideoToolBox 只读；不碰真实用户数据。

## 相关文件

- 更新：internal/update/selfupdate_status.go、internal/update/selfupdate_helper_windows.go、main.go、desktop.go、internal/app/app.go、internal/ui/pages/settingspage/{page.go,selfupdate.go,deps.go,selfupdate_test.go,deps_test.go}；删除 updater_plugin.go、internal/app/selfupdate.go。
- 安装器/发布：packaging/installer/installer.nsi、scripts/fetch-installer-components.ps1、scripts/build-installer.ps1、scripts/build-release.ps1、.github/workflows/{ci,release}.yml。
- 文档：本决策、DEVELOPMENT 索引/更新段、FEATURE_PARITY_CHECKLIST D-05、DELIVERY、MANUAL_FOLLOWUPS、README、CHANGELOG、progress。
