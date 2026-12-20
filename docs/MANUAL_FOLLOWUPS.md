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

## 2. 原生自动更新（MyGo updater）
1. 运行 `go tool mygo keygen -o <安全目录>` 生成更新签名密钥对；私钥只放密码管理器/CI Secret（`MYGO_UPDATER_PRIVATE_KEY` 或受控路径），公钥写入 `mygo.json` 的 `updates.publicKey`，并配置 `updates.github` / `updates.url`。
2. 在 `main.go` 启用 MyGo updater 插件（beta.14 的 `plugins/updater` 为纯原生，不拉 WebView；禁止改用 `plugins/updater/native` 或 WebView2 路径）。替换设置页“检查更新仅提示”的降级分支，保留使用签名清单验证/原子替换；接入前必须做篡改清单/离线/中断恢复测试。
3. 版本号/标签策略已按旧规则对齐（决策 85）：应用/窗口/Release tag 使用 `build.YYMMDD.rev`，`mygo.json version` 使用 `YYMMDD.rev`，`internal/update.DefaultCurrentVersion` 同步；`version_test.go`、构建脚本和 CI 校验。正式发布时仍需人工：①升版三处同步；②创建带 `build.` 前缀的 GitHub Release tag（如 `build.261220.13`）；③上传安装器为规范资产名 `Sookit-Setup-YYMMDD.rev.exe` 与同名 `.sha256`（`scripts/build-release.ps1` 会把 MyGo 原始 NSIS 输出复制为该规范名并写入 build-info SHA-256）；④不要改用纯数字 `YYMMDD.rev` tag（会被旧比较规则当语义化版本）。
4. 发布签名清单与安装包到受信任 HTTPS/GitHub Release（当前仅推送功能分支，未创建 GitHub Release、未对外发布）。

## 3. 浏览器扩展/本机宿主
1. 将 `dist/.../browser-extension` 以“加载已解压的扩展程序”载入 Chrome/Chromium（扩展 ID 必须保持 `inplhidhdgncdjkkmbfcocedkabbaghn`，清单与宿主 allowed_origins 已固定）；若要发布到 Chrome Web Store，需开发者账号、隐私政策与商店审核（未做）。
2. 宿主/注册表注册：便携版首启在可写目录写 `com.sookit.browser.json`；在设置 → 浏览器扩展点击“安装引导/重新检查/修复”完成 HKCU 注册（仅当前用户，不写 HKLM）。本机曾检测到旧版安装器注册的 HKLM/HKCU 指向 Program Files，诊断页会列出冲突；请按实际情况移除旧注册、避免指向不存在/旧版 host.exe。**不要**在未确认旧版是否还需使用时盲删旧程序。
3. 若便携目录只读（如放入 Program Files），应用无法写 manifest：将目录放到用户可写位置，或由管理员预置指向同目录 `sookit-native-host.exe` 的 `com.sookit.browser.json` 并完成 HKCU 注册。
4. 浏览器直推 sniff/parse_gif/monitor 已于 2026-12-21 接入页面（决策 107），download_best 也补齐嗅探页设置与迟到 X 封面（决策 108）；仍需在真实 Chrome + 扩展端做一次直推链路人工验证（含忙碌、重复、缺 yt-dlp、总闸关闭场景）。
5. Chrome 商店/签名版扩展与 `nativehost` 路径变更后，运行设置页诊断确认为“正常”。

## 4. 外部工具与依赖
- 正式分发若捆绑 FFmpeg/ffprobe、aria2c、Deno 或 yt-dlp，需自行核对各工具许可证（FFmpeg LGPL/GPL 配置、aria2c GPL、Deno MIT、yt-dlp Unlicense 等）与源码/许可提供义务；当前 Release 不随包捆绑这些工具。
- yt-dlp/Deno 更新下载依赖 GitHub 端点；在受限网络/代理环境请验证可达性。更新路径已做 zip-slip 与大小/写入检查；若未来改为自动安装 Sookit 安装器，应为安装器增加内置 SHA-256 或签名校验并 fail-closed，且清理/替换前校验文件名（当前未接自动安装）。
- 真实 YouTube/X 公网抓取受地区/登录/反爬影响：需要用户网络环境验证，并在必要时升级 yt-dlp、安装 Deno/JS runtime（设置页可下载）或使用 cookies 配置（旧版无 cookies UI，本次未新增）。
- 封面旧仓版最终兜底的真实防盗链/公网分支需在可访问 YouTube/X 的网络手工确认：常规缩略图失败后依次检查 `%LOCALAPPDATA%/Sookit/covers/fallback_<sha1前16位>.*` 缓存命中、落盘 `.img` 解码、`yt-dlp --write-thumbnail` 产物；日志出现「常规封面加载失败，尝试最终兜底」「封面兜底成功/失败」即触发。当前环境已验证缓存/落盘/yt-dlp 参数/格式诊断/取消（含本地 httptest 默认下载与注入 yt-dlp），公网防盗链未实测。

## 5. 平台系统级行为验证（需人工在真机）
- 托盘：Windows 10/11 通知区域图标、开机自启（HKCU Run = 引用路径 + `--silent`）、单实例唤起已有窗口（本机已验证第二静默实例退出与隐藏启动）、关闭动作=隐藏/退出、任务完成动作=退出/关机确认（不要在有未保存工作的机器上测试真实关机）。
- 通知中心：任务完成/失败/浏览器下载开始/封面完成通知的显示与点击跳转。
- 安装/卸载后文件权限、升级覆盖与用户数据保留；真实旧版 `completed_tasks.json` 大量历史记录/长标题/损坏条目的显示（兼容读取与备份策略已实现及单测覆盖）。
- GPU NVENC 硬件编码实际画质/驱动兼容性；真实 FLAC 模式覆盖长视频；真实 X 推文动图解析与字幕下载；多显示器/高 DPI 下标题栏拖动与系统按钮位置（本机 150%+ DPI 截图验证了布局）。

## 6. CI/仓库发布
- `origin` 已配置为 `https://github.com/sodaa-l/Sookit.git`，功能分支已推送；`.github/workflows/ci.yml` 在 GitHub 上运行需 Go 1.27.5 可用（`actions/setup-go@v5` 按 go.mod 安装）。
- CI 仅产出未签名纯 Go 构建并检查许可/依赖标记；正式 Release 请使用带证书/更新私钥的受控 runner（Secrets 不入日志）。
