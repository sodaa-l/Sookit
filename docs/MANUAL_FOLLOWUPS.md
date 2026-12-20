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

## 2. 原生自动更新（MyGo updater）— 已接入，待 Secret/授权发版

> 2026-12-21 决策 110 后：代码与发布工作流已就绪；本机未 push、未打 tag、未发版。 [x] 已完成，[ ] 仍需人工或用户明确授权。

- [x] 1. 已用 `go tool mygo keygen -o <安全目录>` 生成 Sookit 专用 Ed25519 密钥对；公钥写入 `mygo.json` 的 `updates.publicKey`，配置 `updates.github`、`updates.tagPrefix="build."`。**私钥不在仓库**（本机在仓库外密钥目录）。
- [ ] 2. 将私钥内容保存为 GitHub 仓库 Secret `MYGO_UPDATER_PRIVATE_KEY`（不要提交/粘贴到对话/日志）。若轮换需重新生成密钥对、更新 publicKey 并重新发版（旧客户端只信任旧公钥）。
- [x] 3. 已接 MyGo updater 插件（`updater_plugin.go` 的 `installNativeUpdater()` 在 `mygo.Updater.Enabled()` 为真时执行 `mygo.Use(updater.New(updater.Options{Language:"zh-Hans"}))`；纯原生无 WebView），设置页原生模式（自动检查/自动下载并安装开关、可用版本/上次检查、检查更新）与托盘“检查更新…”。`Enabled()==false`（开发/只读目录/未配置）保留手动检查+打开 Release+忽略版本降级。
- [ ] 4. 真实更新端到端仍需发版后验证：签名清单验签、下载/安装/重启、篡改清单拒绝、离线/中断恢复与回滚；本机尚未做（需要真实 Release/已安装客户端）。
- 5. 版本/tag 规则仍按决策 85：三处同步 `build.YYMMDD.rev`/`YYMMDD.rev`；发版前若升版需同步 `main.go`、`mygo.json`、`internal/update.DefaultCurrentVersion` 并加 `CHANGELOG.md` 对应 `## <version>` 段。`release.yml` 使用 tag `build.<mygo.json.version>`。
- [ ] 6. **发版必须用户明确允许**：当前未 push、未打 tag、未触发 workflow、未发布。获授权后推送 `build.261220.13`（或手动 workflow_dispatch）→ 工作流创建 draft Release，上传签名更新清单/归档/增量包与规范安装器 `Sookit-Setup-<version>.exe` + `.sha256` → 检查 draft 后人工 Publish。首次发布后，旧源码/旧 .13 构建没有相同更新公钥，不能作为更新客户端测试；下一次发版再用签名 feed 验证真实更新。

## 3. 浏览器扩展/本机宿主
1. 将 `dist/.../browser-extension` 以“加载已解压的扩展程序”载入 Chrome/Chromium（扩展 ID 必须保持 `inplhidhdgncdjkkmbfcocedkabbaghn`，清单与宿主 allowed_origins 已固定）；若要发布到 Chrome Web Store，需开发者账号、隐私政策与商店审核（未做）。
2. 宿主/注册表注册：便携版首启在可写目录写 `com.sookit.browser.json`；在设置 → 浏览器扩展点击“安装引导/重新检查/修复”完成 HKCU 注册（仅当前用户，不写 HKLM）。本机曾检测到旧版安装器注册的 HKLM/HKCU 指向 Program Files，诊断页会列出冲突；请按实际情况移除旧注册、避免指向不存在/旧版 host.exe。**不要**在未确认旧版是否还需使用时盲删旧程序。
3. 若便携目录只读（如放入 Program Files），应用无法写 manifest：将目录放到用户可写位置，或由管理员预置指向同目录 `sookit-native-host.exe` 的 `com.sookit.browser.json` 并完成 HKCU 注册。
4. 浏览器直推 sniff/parse_gif/monitor 已于 2026-12-21 接入页面（决策 107），download_best 也补齐嗅探页设置与迟到 X 封面（决策 108）；仍需在真实 Chrome + 扩展端做一次直推链路人工验证（含忙碌、重复、缺 yt-dlp、总闸关闭场景）。
5. Chrome 商店/签名版扩展与 `nativehost` 路径变更后，运行设置页诊断确认为“正常”。

## 4. 外部工具与依赖
- 正式分发若捆绑 FFmpeg/ffprobe、aria2c、Deno 或 yt-dlp，需自行核对各工具许可证（FFmpeg LGPL/GPL 配置、aria2c GPL、Deno MIT、yt-dlp Unlicense 等）与源码/许可提供义务；当前 Release 不随包捆绑这些工具。
- yt-dlp/Deno 更新下载依赖 GitHub 端点；在受限网络/代理环境请验证可达性。更新路径已做 zip-slip 与大小/写入检查；Sookit 本体更新由 MyGo 原生签名 updater 负责（决策110），工具自动检查只提示不自动下载。
- 真实 YouTube/X 公网抓取受地区/登录/反爬影响：需要用户网络环境验证，并在必要时升级 yt-dlp、安装 Deno/JS runtime（设置页可下载）或使用 cookies 配置（旧版无 cookies UI，本次未新增）。
- 封面旧仓版最终兜底的真实防盗链/公网分支需在可访问 YouTube/X 的网络手工确认：常规缩略图失败后依次检查 `%LOCALAPPDATA%/Sookit/covers/fallback_<sha1前16位>.*` 缓存命中、落盘 `.img` 解码、`yt-dlp --write-thumbnail` 产物；日志出现「常规封面加载失败，尝试最终兜底」「封面兜底成功/失败」即触发。当前环境已验证缓存/落盘/yt-dlp 参数/格式诊断/取消（含本地 httptest 默认下载与注入 yt-dlp），公网防盗链未实测。

## 5. 平台系统级行为验证（需人工在真机）
- 托盘：Windows 10/11 通知区域图标、开机自启（HKCU Run = 引用路径 + `--silent`）、单实例唤起已有窗口（本机已验证第二静默实例退出与隐藏启动）、关闭动作=隐藏/退出、任务完成动作=退出/关机确认（不要在有未保存工作的机器上测试真实关机）。
- 通知中心：任务完成/失败/浏览器下载开始/封面完成通知的显示与点击跳转。
- 安装/卸载后文件权限、升级覆盖与用户数据保留；真实旧版 `completed_tasks.json` 大量历史记录/长标题/损坏条目的显示（兼容读取与备份策略已实现及单测覆盖）。
- GPU NVENC 硬件编码实际画质/驱动兼容性；真实 FLAC 模式覆盖长视频；真实 X 推文动图解析与字幕下载；多显示器/高 DPI 下标题栏拖动与系统按钮位置（本机 150%+ DPI 截图验证了布局）。

## 6. CI/仓库发布
- `origin` 已配置为 `https://github.com/sodaa-l/Sookit.git`，功能分支已推送；`.github/workflows/ci.yml` 在 GitHub 上运行需 Go 1.27.5 可用（`actions/setup-go@v5` 按 go.mod 安装）。
- ci.yml 日常仅产出未签名纯 Go 构建（含 NSIS 安装器 artifact）并检查许可/依赖标记。release.yml 为正式 Release 构建（需 Secret MYGO_UPDATER_PRIVATE_KEY；Secrets 不入日志），由 tag/workflow_dispatch 触发，当前未执行；先上传 Secret 并获用户明确授权。
