# 决策 110. D-05：MyGo 原生更新与工具后台检查

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户确认按 MyGo Music 路线做 D-05（m00613），并明确：发版才推送 tag/Release，需用户明确允许才能发版。
> 状态：代码、测试、文档完成；**未 push、未打 tag、未发布 Release**；版本仍 261220.13。
>
> **2026-12-21 部分取代**：[决策 111](111-self-maintained-nsis-and-elevated-update-helper.md) 改为只让提权 helper 调用 MyGo Updater 核心；不再注册 `plugins/updater` 原生窗口，改用自维护超集 NSIS（Program Files、自定义组件、可选删除数据）。本决策的工具后台检查、签名清单/公钥配置与发布草稿流程仍有效，但本体不再默认 per-user 或由插件调度。

## 决策

### Sookit 本体

1. 采用 MyGo 原生更新插件 `github.com/egoist/mygo/plugins/updater`（beta.14，纯原生 UI）替代旧版自建更新条/红点/updater.exe 路线；不再用 `internal/update` 在正常构建里承担 Sookit 本体更新检查。
2. mygo.json 新增：
   ```json
   "updates": {
     "publicKey": "<go tool mygo keygen 生成的 mygo-update.pub 内容>",
     "github": "<当前仓库 owner/name>",
     "tagPrefix": "build."
   }
   ```
   版本仍为 `261220.13`；`tagPrefix` 为 `build.`，Release tag = tagPrefix + version = `build.261220.13`（沿用旧规则 `build.YYMMDD.rev`）。更新密钥为 Sookit 专用 Ed25519 对：公钥入库（mygo.json）；私钥不在仓库，仅在仓库外密钥目录/CI Secret `MYGO_UPDATER_PRIVATE_KEY`。
3. `main` 在 `App.Run` 之前（`desktop.run` 开头）调用 `installNativeUpdater()`：仅当 `mygo.Updater.Enabled()` 为真时 `mygo.Use(updater.New(updater.Options{Language: "zh-Hans"}))`，并安装 `app.SelfUpdate` 适配器。Enabled=false（开发构建/未配置/只读安装目录）返回 nil，设置页保留手动检查 + 打开 Release 页面 + 忽略此版本降级 UI。
4. `app.SelfUpdater` 接口（internal/app/selfupdate.go）暴露：CheckForUpdates、AutomaticChecks/SetAutomaticChecks、AutomaticDownloads/SetAutomaticDownloads、LastCheck、AvailableVersion、OnChange。实现位于根包 updater_plugin.go。设置页在 `viewAbout` 中按 `app.SelfUpdate != nil` 切换原生/降级模式：
   - 原生模式：说明“使用 MyGo 原生更新…”，显示“有新版本 X 可用”“上次检查：…”（`selfUpdateRev` 由 OnChange 刷新），开关“自动检查更新”“自动下载并安装”（关闭检查时后者禁用）；“检查 Sookit 更新”调用 `updater.CheckForUpdates()`。开关通过 `ui.Watch`→`SetAutomaticChecks/SetAutomaticDownloads` 保存（插件写入自己的 updater.json）。
   - 降级模式：保留 `CheckSelfUpdate` 手动检查/Release 链接/四态提示；新增“忽略此版本”按钮，仅用户点击时写 config `update.ignore_version`（`SaveIgnoredUpdateVersion`）；再次检查从 opts.Ignored 读取并显示“（该版本此前已被忽略）”；不被自动写入。
   - 托盘菜单在 SelfUpdate!=nil 时加“检查更新…”项。
5. MyGo 插件行为（与旧仓不同，已由本决策替换）：原生更新窗口（更新说明、安装更新、稍后提醒、跳过此版本）、启动后约 10 秒首查、之后每日检查（可配 Interval，但本项目用默认）、下载进度、重启提示/自动下载下次启动生效、签名验证、失败回滚。旧仓“更新条/导航红点/旧忽略逻辑/独立 updater.exe/运行安装器+UAC/4h 检查+退避”不再用于 Sookit 本体。`update.ignore_version` 只作用于手动降级 UI，不传给 MyGo 插件。

### 工具（yt-dlp/Deno/PATH yt-dlp）

1. 保留 `internal/update` 的检查和下载能力；新增旧节奏调度（internal/update/watch.go `WatchPolicy` / `ToolWatchPolicy`）：
   - 首个 delay 2s；
   - 成功：4h × (1 + (2r−1)×0.15) 的 ±15% 抖动（r∈[0,1)），失败计数清零；
   - 失败：5m × 2^(n−1)，封顶 1h；
   - 仅检查，不自动下载。
2. 设置页挂载时 `startAutoToolsWatch`（`AutoUpdateChecks` 仅在 `desktop.setup` 的 `d.pages.settings.AutoUpdateChecks=true` 时开启，headless tests 默认为关）。每轮按当前生效来源：`tools` → `checkToolsUpdate` / `CheckToolsUpdate` hook（yt-dlp+Deno）；`path` → `checkPathUpdate` / `CheckPathUpdate` hook；未安装为 idle success。失败驱动退避，结果通过 `c.Post` 回 UI 线程。
3. 自动检查结果仍写入现有 `ytNotice`（“自动检查：yt-dlp 有新版本：当前…最新…”/“Deno 未安装”/“PATH 中的 yt-dlp 可更新…”；无更新时清空自动提示，失败不改写）。有 `ytBusy` 或 `ytNoticeManual` 时后台结果不覆盖手动提示。`refreshToolsWorker` 在 AutoUpdateChecks=true 时不再挂载即额外拉一次网络检查，避免重复请求。
4. 新版本系统通知（`app.Notify`，遵守 toast 开关与焦点门控）：同一个版本/同一通知 key 在每个会话只弹一次；title “yt-dlp 有新版本”/“yt-dlp / Deno 有更新”/“Deno 有新版本”；点击 `ShowPage("settings")`；PATH 来源仅提醒，不代下载。yt-dlp/Deno 更新成功后也发“组件更新完成”通知（点击设置页）。
5. 旧仓 Sookit 本体的 4h 抖动/退避检查不再实现（由 MyGo 插件 daily 调度替换）；工具后台检查使用旧节奏。

### 发布与 CI

1. 新增 `.github/workflows/release.yml`（仿 MyGo Music）：push tag `build.*` 或 workflow_dispatch → ubuntu job 校验/创建 tag、根据 CHANGELOG 生成 draft Release → windows-latest job：编译 host → `go tool mygo build -upload`（env GH_TOKEN + MYGO_UPDATER_PRIVATE_KEY）→上传安装器、更新归档、update-windows-amd64.json、增量包 → PowerShell 复制规范名 `Sookit-Setup-<version>.exe` 并生成 `.sha256` 上传（--clobber）。**手动 Publish release** 后已安装客户端才会看到更新。
2. `ci.yml`：`go tool mygo build -skip-installer` 改为 `go tool mygo build`（runner 自动使用 NSIS 3.13，无私钥时只跳过签名更新文件）；artifact 增加 `build/windows-amd64/sookit-setup-*.exe`；移除对 modules 中 `plugins/updater` 的禁止匹配（updater 现在是正式依赖）。
3. 新增 `CHANGELOG.md`（`## 261220.13`），MyGo 生成 manifest 的 release notes 使用该段。
4. 用户约束：“发版即推 release，但需要我明确允许后才发版”。因此本轮没有 push、没有 tag、没有触发 workflow_dispatch、没有发布；上传私钥到 GitHub Secrets 与首次发版由用户执行/授权。
5. 本地 `go tool mygo build`（无 MYGO_UPDATER_PRIVATE_KEY）实测成功：产出 installer，并提示 “Not signing an update...”。

## 测试

- internal/update/watch_test.go：策略常量；成功抖动 0/0.5/1 边界；失败 5m→10m→20m→40m→1h 封顶；成功清零失败。
- settingspage/selfupdate_test.go：原生模式开关、检查按钮、OnChange 更新可用版本/上次检查；手动降级忽略版本持久化、按钮隐藏、后续 check 显示已忽略。
- settingspage/tools_watch_test.go：真实调度循环（注入短策略）tools 源自动提示/通知/点击/去重/新版本第二通知/取消停止；PATH 源单轮检查、提示、通知点击、重复不重弹。
- 原有 settingspage tests（手动降级 Release 流程）保持通过。

## 关联

- 更新 [开发文档](../DEVELOPMENT.md) 决策索引/打包与发布/已知边界；[DELIVERY](../DELIVERY.md)、[FEATURE_PARITY_CHECKLIST](../FEATURE_PARITY_CHECKLIST.md) D-05、[MANUAL_FOLLOWUPS](../MANUAL_FOLLOWUPS.md) §2、[progress](../progress.md)。
- 旧决策 79 的“不启用原生 updater、仅手动 Release”已被本决策对正常构建替代；79 仍适用于无更新密钥/只读安装目录的降级路径说明。旧决策 82/85 的本地打包与版本/规范名规则仍有效，发布由本地 script 改为 GitHub Actions 补全。
