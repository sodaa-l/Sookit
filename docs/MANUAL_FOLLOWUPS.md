# 人工后续步骤（MANUAL_FOLLOWUPS）

本仓库交付的是**本地未签名开发 Release**。以下事项需要凭据、外部账号或对真实系统的明确授权，自动化过程不代为操作，也不在仓库内伪造密钥。

## 1. 代码签名与发布（Windows）
1. 取得组织的 Authenticode 代码签名证书（PFX 或 HSM/云签名），以 CI Secret 注入，绝不提交仓库。
2. MyGo 支持在 `mygo.json` 的 `windows.certificate`（PFX 路径）或 `windows.signCommand` 配置签名；官方文档参考 `D:/project/_ref/mygo/docs/distribution.md`（Windows 小节，默认时间戳 `http://timestamp.digicert.com`）。示例（占位，不要直接写死密码）：
   ```json
   "windows": { "signCommand": "signtool sign /fd sha256 /tr http://timestamp.digicert.com /td sha256 /f %CERT% %1" }
   ```
3. 至少签名：`Sookit.exe`、`sookit-native-host.exe`、NSIS 安装器；由 CI 提供证书与时间戳网络。签名后在目标机用 `signtool verify /pa` 复核。
4. 在干净 Windows 10/11 VM 上执行安装/卸载（含开始菜单、图标、默认安装目录是否可写）、SmartScreen 体验与杀软扫描；本机交付未实际安装安装器。

## 2. 自维护 NSIS + 只让更新器提权（决策 111）— 已接入，待人工真机/授权发版

> 2026-12-21 决策 111 部分取代 110：不再注册 MyGo updater 插件窗口，也不再用 MyGo 自带安装器。代码/测试/工作流已改；未 push、未打 tag、未发布。`[x]` 完成，`[ ]` 仍需人工或明确授权。

- [x] 1. Ed25519 密钥对已生成（`go tool mygo keygen`），公钥在 `mygo.json updates.publicKey`，`updates.github` 与 `tagPrefix="build."` 保留；私钥仅在仓库外安全目录，不进仓库/日志。
- [x] 2. 已配置 GitHub 仓库 Secret `MYGO_UPDATER_PRIVATE_KEY`（`gh secret list` 已见；不得打印内容）。它供 `go tool mygo build -skip-installer -upload` 生成 MyGo 签名更新归档/manifest 复用。
- [x] 3. 代码改为自维护更新：普通权限主进程设置页/自动 watcher 检查 + 通知/忽略；点“下载并安装更新”经 UAC `ShellExecute runas` 启动同 exe `--sookit-update-helper`，提权 helper 调 `mygo.Updater.Check/Update.Install`；进度/取消经状态文件；成功后普通权限主进程 `App.Relaunch()`。已移除 updater 插件注册/托盘插件入口/原生设置分支。
- [x] 4. 自维护 NSIS 脚本/构建脚本已加入：默认 Program Files、管理员、可改目录、组件选择（完整/精简/自定义；FFmpeg+ffprobe、yt-dlp+Deno）、开始菜单/桌面快捷方式、HKLM 卸载登记、`.mygo-files`、旧 HKCU 安装提示、卸载自定义页（默认不勾删除 %APPDATA%\Sookit / %LOCALAPPDATA%\Sookit；/S 保留）。FFmpeg 8.1.1 固定哈希；yt-dlp/Deno 每次取 GitHub latest release + API SHA-256 digest；组件下载失败中止构建。
- [ ] 5. **真实 UAC / Program Files / 旧 PyQt6 Inno 迁移端到端待人工**：在干净 Windows 10/11 VM 非管理员账号运行安装器 → UAC → 安装到 `$PROGRAMFILES64\Sookit` → 自定义组件与快捷方式 → 启动以普通权限运行（任务管理器完整性级别）→ 更新助手 UAC、进度、取消、成功重启后仍普通权限 → 卸载两个数据复选分别勾选/默认不勾验证。另用真实旧 PyQt6/Inno 安装测试迁移：确认自动沿用旧目录、目录页跳过、提示明确；旧 `tools`（含设置页更新过的版本）和 %APPDATA%/%LOCALAPPDATA% 数据保留；旧 Inno 卸载项/unins000/旧快捷方式消失；旧 HKLM Chrome 注册及迁移后的 `com.sookit.browser.json` 可用；不调用旧卸载器。自动化只覆盖 Go 单测、组件最新下载/哈希、NSIS 占位组件编译与脚本语法；未实际安装到系统、未改真实用户数据。
- [ ] 6. 真实更新端到端另需发布后验证：MyGo 签名清单验签、下载/安装/重启、篡改清单拒绝、离线/中断恢复/回滚；需要真实 Release 和已安装旧版 .13 客户端。首次发版前未通过 Release 验证。
- 7. 版本/tag 规则仍按决策 85：三处同步 `build.YYMMDD.rev`/`YYMMDD.rev`；发版前升版需同步 main.go、mygo.json、internal/update.DefaultCurrentVersion 并加 CHANGELOG `## <version>`。release.yml tag=`build.<mygo.json.version>`。
- [ ] 8. **发版必须用户明确允许**：当前未 push/未打 tag/未触发 workflow/未发布。获授权后推 `build.261220.13` 或 workflow_dispatch → draft Release → windows job 安装 NSIS、`go tool mygo build -skip-installer -upload` 上传签名更新、`scripts/build-installer.ps1` 生成自维护安装器+sha256 → 人工 Publish。旧 .13 源码构建无同一更新公钥，首次发布后可利用下一次发版测试真实更新。
- [ ] 9. 未做 Authenticode 签名；SmartScreen/杀软体验需按第 1 节证书与真机步骤处理。

## 3. 浏览器扩展/本机宿主
1. 将 `dist/.../browser-extension` 以“加载已解压的扩展程序”载入 Chrome/Chromium（扩展 ID 必须保持 `inplhidhdgncdjkkmbfcocedkabbaghn`，清单与宿主 allowed_origins 已固定）；若要发布到 Chrome Web Store，需开发者账号、隐私政策与商店审核（未做）。
2. 宿主/注册表注册：便携版首启在可写目录写 `com.sookit.browser.json`；在设置 → 浏览器扩展点击“安装引导/重新检查/修复”完成 HKCU 注册（仅当前用户，不写 HKLM）。本机曾检测到旧版安装器注册的 HKLM/HKCU 指向 Program Files，诊断页会列出冲突；请按实际情况移除旧注册、避免指向不存在/旧版 host.exe。**不要**在未确认旧版是否还需使用时盲删旧程序。
3. 若便携目录只读（如放入 Program Files），应用无法写 manifest：将目录放到用户可写位置，或由管理员预置指向同目录 `sookit-native-host.exe` 的 `com.sookit.browser.json` 并完成 HKCU 注册。
   - 源码开发：运行 `go run ./cmd/browser-bridge` 或 `scripts/register_browser_bridge.ps1` 生成 `build/browser-bridge/` 产物并写 HKCU；`--build-only`/`-BuildOnly` 只准备产物不写注册表。设置页“修复”在扩展完整且仅桥接产物缺失/损坏时也会自动执行准备（决策 122）。`source-launch.json` 使用绝对 `go.exe run . --silent`，冷启动依赖本机 Go 工具链与模块缓存。
4. 浏览器直推 sniff/parse_gif/monitor 已于 2026-12-21 接入页面（决策 107），download_best 也补齐嗅探页设置与迟到 X 封面（决策 108）；仍需在真实 Chrome + 扩展端做一次直推链路人工验证（含忙碌、重复、缺 yt-dlp、总闸关闭场景）。
5. Chrome 商店/签名版扩展与 `nativehost` 路径变更后，运行设置页诊断确认为“正常”。

## 4. 外部工具与依赖
- 正式分发自维护 NSIS 的核心 aria2c 1.37.0 与可选 FFmpeg/ffprobe、Deno、yt-dlp 由固定/最新官方 release 下载到 build/installer-payload（不入库）；需自行核对各工具许可证（aria2c GPL-2.0-or-later、FFmpeg LGPL/GPL 配置、Deno MIT、yt-dlp Unlicense 等）与源码/许可提供义务。
- yt-dlp/Deno 更新下载依赖 GitHub 端点；在受限网络/代理环境请验证可达性。更新路径已做 zip-slip 与大小/写入检查；Sookit 本体由提权 helper 调 MyGo 核心更新（决策111），工具自动检查只提示不自动下载。
- 组件更新提权助手（决策 114，2026-12-21 接入）：在真实 Program Files/只读目录验证 yt-dlp/Deno 更新预检转提权、UAC 接受/拒绝、进度百分比、取消标记中止并清理 .part/.aria2/临时 zip/临时文件、部分成功（yt-dlp 更新后 Deno 失败/取消）逐组件结果可读；确认真实 GitHub 下载/替换后版本探测刷新。单测/集成已用注入覆盖，未在真机提权执行。
- 文件/链接拖放（决策 115）：在真实 Explorer/浏览器将视频/字幕/音频文件拖到工具页各输入框及页面空白处、拖 URL 文本到嗅探/监控/动图输入区，确认真实 OLE 拖放在 MyGo OnFileDrop/OnDataDrop 下生效与提示正确。
- 真实 YouTube/X 公网抓取受地区/登录/反爬影响：需要用户网络环境验证，并在必要时升级 yt-dlp、安装 Deno/JS runtime（设置页可下载）或使用 cookies 配置（旧版无 cookies UI，本次未新增）。
- 封面旧仓版最终兜底的真实防盗链/公网分支需在可访问 YouTube/X 的网络手工确认：常规缩略图失败后依次检查 `%LOCALAPPDATA%/Sookit/covers/fallback_<sha1前16位>.*` 缓存命中、落盘 `.img` 解码、`yt-dlp --write-thumbnail` 产物；日志出现「常规封面加载失败，尝试最终兜底」「封面兜底成功/失败」即触发。当前环境已验证缓存/落盘/yt-dlp 参数/格式诊断/取消（含本地 httptest 默认下载与注入 yt-dlp），公网防盗链未实测。

## 5. 平台系统级行为验证（需人工在真机）
- 托盘：Windows 10/11 通知区域图标、开机自启（HKCU Run = 引用路径 + `--silent`）、单实例唤起已有窗口（本机已验证第二静默实例退出与隐藏启动）、关闭动作=隐藏/退出、任务完成动作=退出/关机确认（不要在有未保存工作的机器上测试真实关机）。
- 通知中心：任务完成/失败/浏览器下载开始/封面完成通知的显示与点击跳转。
- 通知中心（决策 117）：确认任务完成点击同时切队列已完成标签并打开存在输出目录、失败/下载开始切进行中标签、监控/嗅探/动图/浏览器封面/设置页通知点击路由与焦点门控；MyGo beta.14 无动作按钮，确认产品接受“打开文件夹”并入完成点击。
- 安装/卸载后文件权限、升级覆盖与用户数据保留；真实旧版 `completed_tasks.json` 大量历史记录/长标题/损坏条目的显示（兼容读取与备份策略已实现及单测覆盖）。
- GPU NVENC 硬件编码实际画质/驱动兼容性；真实 FLAC 模式覆盖长视频；真实 X 推文动图解析与字幕下载；多显示器/高 DPI 下标题栏拖动与系统按钮位置（本机 150%+ DPI 截图验证了布局）。

## 6. CI/仓库发布
- `origin` 已配置为 `https://github.com/sodaa-l/Sookit.git`，功能分支已推送；`.github/workflows/ci.yml` 在 GitHub 上运行需 Go 1.27.5 可用（`actions/setup-go@v5` 按 go.mod 安装）。
- ci.yml 仅由 pull_request 或手动 workflow_dispatch 触发（普通 push 不自动跑 CI）；测试前用 choco 安装 FFmpeg/ffprobe 以满足 gifconv 真实编码夹具，并产出未签名纯 Go 构建、自维护 NSIS 安装器 artifact（choco NSIS + build-installer.ps1）并检查许可/依赖标记。release.yml 为正式 Release 构建（需 Secret MYGO_UPDATER_PRIVATE_KEY；Secrets 不入日志），由 tag/workflow_dispatch 触发，当前未执行；仍须用户明确授权。
