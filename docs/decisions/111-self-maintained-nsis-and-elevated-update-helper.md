# 决策 111. Program Files 自维护 NSIS 与只让更新器提权（D-05 修订）

> 日期：2026-12-21　来源：用户 m00987 选择“只让更新器提权”路线，并要求 NSIS 支持“卸载时可选删除 %APPDATA%\Sookit 与 %LOCALAPPDATA%\Sookit”“可安装至 Program Files”“自定义组件选择页”；m01015 批准实施。
> 关系：本决策部分取代决策 110。110 的 MyGo plugins/updater 原生窗口、原生自动下载开关和默认 per-user 安装器不再采用；110 的工具后台检查、Ed25519 更新清单、mygo.json updates 与 tagPrefix build. 继续有效。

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

## 验证与边界

- 已运行（2026-12-21 本轮实现后）：CGO_ENABLED=0 go test -count=1 ./... 全部 24 包 ok；go vet ./...、go tool mygo vet ./...、go build ./... 通过；gofmt / git diff --check 通过。
- 新测试：internal/update/selfupdate_status_test.go（状态文件往返、取消标记、清理）；selfupdate_helper_windows_test.go（helper 参数）；settingspage 新 selfupdate_test（手动检查→下载进度→取消→重试→成功 Relaunch；忽略版本；自动检查通知去重/取消；旧 TestAboutSelfUpdateFlow 更新）。
- 已实际下载 latest 组件并通过摘要校验：yt-dlp 2026.12.12（hash 4ecf...）、Deno v2.9.9（hash efdeb...）、FFmpeg 8.1.1（hash 6f58...）；build-installer.ps1 先后以占位 payload 和真实组件 + 重建后的 Sookit.exe 成功编译安装器（最终约 108.6 MB，SHA-256 f75dbbcc...）。另用隔离数据目录直接运行 --sookit-update-helper，确认提权入口可达 MyGo Updater.Check（本机当前发布源最高 build.* 仍是旧发布、没有 MyGo 清单而返回 404 并写 failed 状态；未安装/改系统）。真机安装/UAC/卸载与真实 Release 更新端到端尚未验证。
- 未做/风险：无 Authenticode 证书，UAC/SmartScreen 仍显示未知发布者；每次更新一次 UAC；真实 Program Files 安装、UAC helper 端到端、旧 HKCU 迁移提示和卸载复选框需人工在真机验证；MyGo 核心的签名更新 + helper 在 App.Run 前的 App.SetVersion/Enabled 行为已按源码核实，但尚未用真实发布更新做完整端到端。
- 不 push/tag/release；版本三处保持 build.261220.13 / 261220.13 / build.261220.13，未升版；旧仓 D:/VideoToolBox 只读；不碰真实用户数据。

## 相关文件

- 更新：internal/update/selfupdate_status.go、internal/update/selfupdate_helper_windows.go、main.go、desktop.go、internal/app/app.go、internal/ui/pages/settingspage/{page.go,selfupdate.go,deps.go,selfupdate_test.go,deps_test.go}；删除 updater_plugin.go、internal/app/selfupdate.go。
- 安装器/发布：packaging/installer/installer.nsi、scripts/fetch-installer-components.ps1、scripts/build-installer.ps1、scripts/build-release.ps1、.github/workflows/{ci,release}.yml。
- 文档：本决策、DEVELOPMENT 索引/更新段、FEATURE_PARITY_CHECKLIST D-05、DELIVERY、MANUAL_FOLLOWUPS、README、CHANGELOG、progress。
