# QA E2E 报告 — Windows 真实 mygo-automation + ffmpeg/ffprobe

## 1. 范围与环境

- 执行时间：2026-12-20 16:03:18 – 16:08:47（UTC+8）。
- 被测程序：`D:\project\sookit-mygo\.tmp\sookit-e2e.exe`（26,609,152 字节，16:01 构建，e2e 自动化构建）；本轮没有重新构建或覆盖。
- 自动化客户端：`C:\Users\ZIJIAN\go\bin\mygo-automation.exe`，环境 `MYGO_AUTOMATION=D:\project\sookit-mygo\.tmp\sookit-qa.sock`、`MYGO_AUTOMATION_SESSION=qa`。
- 真实依赖：PATH 上的 `D:\scoop\shims\ffmpeg.exe` / `D:\scoop\shims\ffprobe.exe`（gifconv 自身 `LocateTools` 也解析到这两个路径）。
- 隔离：`VIDEOTOOLBOX_DATA_DIR=.tmp\qa-data`、`VIDEOTOOLBOX_COVER_DIR=.tmp\qa-covers`、`VIDEOTOOLBOX_LOG_DIR=.tmp\qa-log`，socket `.tmp\sookit-qa.sock`。未触碰真实 `%APPDATA%\Sookit`、`%LOCALAPPDATA%\Sookit` 或注册表。
- 仅写：`docs/qa-e2e-report.md`、`.tmp/qa_gif.go` 及 `.tmp/qa-*` 测试产物；未修改业务代码。
- 结论汇总：**通过 8 项 / 失败 0 项 / 未验证（本轮范围外）5 项**。

### 夹具（本次由 ffmpeg 合成，位于 `.tmp/qa-media`）

| 文件 | 大小 | ffprobe 摘要 |
|---|---:|---|
| qa.mp4 | 65,954 B | h264 640×360 25fps，4.000s；aac 48000Hz 单声道，4.000s |
| qa-audio.wav | 264,678 B | pcm_s16le 44100Hz 单声道，3.000s |
| qa.srt | 56 B | 1 条字幕，00:00:00,200 → 00:00:02,500 |

生成命令：

```bash
ffmpeg -y -f lavfi -i testsrc=size=640x360:rate=25 -f lavfi -i sine=frequency=440:sample_rate=48000 -t 4 -c:v libx264 -pix_fmt yuv420p -c:a aac -shortest .tmp/qa-media/qa.mp4
ffmpeg -y -f lavfi -i sine=frequency=660:sample_rate=44100 -t 3 .tmp/qa-media/qa-audio.wav
```

## 2. 通过 / 失败 / 未验证清单

- **通过（8）**：启动隐藏与 8 个导航项；字幕烧录；音频覆盖（默认直接覆盖）；音频提取；任务队列已完成列表与刷新；设置页只读打开；gifconv 真实转换；清理与证据收集。
- **失败（0）**：无。
- **未验证（本轮范围外，5）**：嗅探 / 直播监控 / 动图下载页面的真实任务；设置项修改 / 开机自启 / 注册表 / 检查更新（按要求不操作）；队列移除记录 / 打开文件夹等破坏或系统动作；重启进程后的已完成列表持久化重载；音频覆盖的 FLAC 模式（本轮只测默认直接覆盖）。

### 共同启动命令（后台运行，必须 --silent）

```bash
cd /d/project/sookit-mygo && VIDEOTOOLBOX_DATA_DIR='D:\project\sookit-mygo\.tmp\qa-data' VIDEOTOOLBOX_COVER_DIR='D:\project\sookit-mygo\.tmp\qa-covers' VIDEOTOOLBOX_LOG_DIR='D:\project\sookit-mygo\.tmp\qa-log' MYGO_AUTOMATION='D:\project\sookit-mygo\.tmp\sookit-qa.sock' ./.tmp/sookit-e2e.exe --silent
export MYGO_AUTOMATION='D:\project\sookit-mygo\.tmp\sookit-qa.sock' MYGO_AUTOMATION_SESSION=qa
A=/c/Users/ZIJIAN/go/bin/mygo-automation.exe
$A open
```

## 3. 逐项结果与证据

### PASS-01 启动隐藏、耗时与 8 个导航项

- 后台启动时 `start_ms=1797753798611`（16:03:18.611）；`qa-log/sookit.log` 首行同为 16:03:18；socket 同一秒出现，<1s 可连；无启动异常文本。
- `mygo-automation windows` → 仅 `w1 [content] "Sookit 0.1.0-mygo" hidden`（窗口隐藏）。
- `snapshot -i` 的 8 个导航项全部存在：`@e5 nav-sniff`、`@e6 nav-monitor`、`@e7 nav-gif`、`@e8 nav-subtitle`、`@e9 nav-replace`、`@e10 nav-extract`、`@e13 nav-queue`、`@e14 nav-settings`（主导航 6 项 + 底部导航 2 项）。
- 日志仅 3 条 INFO，无 WARN/ERROR。
- 结果：**通过**。

### PASS-02 字幕烧录（真实 libx265 + aac 输出）

- 命令：`$A click 'key=nav-subtitle' --settle`；`$A snapshot -i` 确认页面 `burn-page` 与控件。
- 填写：`$A fill 'key=burn-video' 'D:\project\sookit-mygo\.tmp\qa-media\qa.mp4' --settle`；`$A fill 'key=burn-subtitle' 'D:\project\sookit-mygo\.tmp\qa-media\qa.srt' --settle`；`$A fill 'key=burn-output' 'D:\project\sookit-mygo\.tmp\qa-out' --settle`。编码器保持默认 `软编码 (x265)` checked。
- 预览 `key=burn-output-preview`：`D:\project\sookit-mygo\.tmp\qa-out\qa_sub.mkv`。执行 `$A click 'key=burn-start' --settle`。
- 完成状态（`snapshot --full`）：`@e65 [text] "烧录完成" key=burn-status`、`@e66 "100%" key=burn-percent`、`@e67 [progress] value=1 key=burn-progress`。
- 产物：`.tmp/qa-out/qa_sub.mkv`，**77,083 B**，mtime 16:04:03.939。ffprobe：`hevc` 视频 640×360 25fps yuv420p + `aac` 音频 48000Hz 单声道；matroska，duration 4.021s。
- `completed_tasks.json` 记录：task_id `0390898f`，task_type `ffmpeg`，title `字幕烧录 - qa`，output_path `D:\project\sookit-mygo\.tmp\qa-out\qa_sub.mkv`。
- 备注：首次轮询误用 `snapshot -i --full`（-i 会过滤掉非交互的静态文本节点），所以循环未捕获状态文本；随后用 `snapshot --full` 确认已“烧录完成”，产物与任务记录齐全。属于测试命令问题，不是应用失败。
- 结果：**通过**。

### PASS-03 音频覆盖（默认直接覆盖）

- 命令：`$A click 'key=nav-replace' --settle`；`snapshot -i` 确认默认 `@e87 [radio] "直接覆盖(快速)" checked segment`。
- 填写：`$A fill 'key=replace-video' 'D:\project\sookit-mygo\.tmp\qa-media\qa.mp4' --settle`；`$A fill 'key=replace-audio' 'D:\project\sookit-mygo\.tmp\qa-media\qa-audio.wav' --settle`；`$A fill 'key=replace-output' 'D:\project\sookit-mygo\.tmp\qa-out' --settle`。预览为 `D:\project\sookit-mygo\.tmp\qa-out\qa_newaudio.mkv`。
- 执行 `$A click 'key=replace-start' --settle`；轮询 `snapshot --full`，点击后 1s 读到 `replace-status=音频覆盖完成`、`replace-percent=100%`。
- 产物：`.tmp/qa-out/qa_newaudio.mkv`，**287,033 B**（文件名符合 `qa_newaudio.mkv`）。ffprobe：`h264` 640×360 25fps 视频流 + `pcm_s16le` 44100Hz 单声道音频流；matroska。
- 任务记录：task_id `c8c1a02b`，task_type `ffmpeg`，title `音频覆盖 - qa`，metadata `mode=direct`。
- 行为观察（非本轮验收失败）：输出容器 duration 3.000s，视频 nb_read_frames=73（输入 4.0s/100 帧）。源码 `internal/media/functions.go:114-116` 使用 `-map 0:v:0 -map 1:a:0 -shortest`，会按较短的 3s 音频截断；若产品预期保留完整视频时长，请另行确认规格。
- 结果：**通过**。

### PASS-04 音频提取

- 命令：`$A click 'key=nav-extract' --settle`；填写 `$A fill 'key=extract-video' 'D:\project\sookit-mygo\.tmp\qa-media\qa.mp4' --settle`；`$A fill 'key=extract-output' 'D:\project\sookit-mygo\.tmp\qa-out' --settle`；预览 `...\qa-out\qa.m4a`。
- 执行 `$A click 'key=extract-start' --settle`；轮询 `snapshot --full`，点击后 1s 读到 `extract-status=音频提取完成`、`extract-percent=100%`。
- 产物：`.tmp/qa-out/qa.m4a`，**36,560 B**。ffprobe：`aac` 48000Hz 单声道，~69.6 kbps；容器 `mov,mp4,m4a`，duration 4.000s；只有音频流（预期）。
- 任务记录：task_id `590ab29a`，task_type `ffmpeg`，title `音频提取 - qa`。
- 结果：**通过**。

### PASS-05 任务队列页（只读）

- `$A click 'key=nav-queue' --settle` 后：`@e119 key=queue-refresh`、`@e121 key=queue-tab-active`、`@e122 key=queue-tab-completed`，`@e123 "共 3 个任务"`，进行中标签显示 `暂无进行中的任务`。
- `$A click 'key=queue-tab-completed' --settle`：3 条已完成卡片可见：`task-card-590ab29a` 音频提取 - qa（`...\qa.m4a`）、`task-card-c8c1a02b` 音频覆盖 - qa（`...\qa_newaudio.mkv`）、`task-card-0390898f` 字幕烧录 - qa（`...\qa_sub.mkv`），均为“已完成”。
- `$A click 'key=queue-refresh' --settle` 后三条记录保持不变；未点“移除记录”。截图：`.tmp/qa-out/qa-queue.png`（417,350 B）。
- 结果：**通过**。

### PASS-06 设置页（只读快照）

- `$A click 'key=nav-settings' --settle` → `@e154 [scroll] key=settings-page`、`@e155 [text] "设置" key=settings-title`。
- `snapshot -i` 正常返回控件：`settings-autostart`、`settings-close-action`、`settings-complete-action`、`settings-toast`、`browser-enabled`、`theme-mode`、`about-check-update`、`tools-update` 等；窗口未崩溃，随后切回队列仍可操作。
- 仅读取快照，未切换开机自启，未点检查更新，未改动注册表。截图：`.tmp/qa-out/qa-settings.png`（496,709 B）。
- 结果：**通过**。

### PASS-07 gifconv 真实转换（非 UI）

- 测试程序：`.tmp/qa_gif.go`（package main），调用 `gifconv.ConvertToGIF(input, output, gifconv.Options{Quality: gifconv.QualityStandard, Context: context.Background(), ...})`，FFmpeg/FFprobe 未显式传入，由 `LocateTools` 解析。
- 执行：`go run .tmp/qa_gif.go > .tmp/qa-out/gif-convert.log 2>&1`（同样带隔离环境变量）。退出码 0。
- `TOOLS: ffmpeg=D:\scoop\shims\ffmpeg.exe ffprobe=D:\scoop\shims\ffprobe.exe`；`ELAPSED_MS: 2886`（2.886s，<90s）。
- `RESULT_JSON`: `{"path":"D:\\project\\sookit-mygo\\.tmp\\qa-out\\qa.gif","width":640,"height":360,"fps":25,"colors":256,"size":1299179,"budget":4194304,"within_budget":true,"quality":"标准","dither":"none"}`。
- 文件 `.tmp/qa-out/qa.gif` **1,299,179 B**，与 Result.Size 一致；ffprobe：gif 640×360，r_frame_rate=25/1，avg_frame_rate=25/1，nb_read_frames=100，duration 4.000s。
- 日志关键行：`质量档位: 标准`、`128色 达标` → 起点 128 色、试编码 320×180 0.29MB、`第1次 640×360 → 0.84MB 可用`、`色数升级 128→256: 1.24MB 采用`、`完成: qa.gif 1.24 MB · 640×360 · 25fps · 256 色`。
- 结果：**通过**。

### PASS-08 清理、残留与最终日志

- 执行 `$A close` 结束自动化会话，再执行 `taskkill //IM sookit-e2e.exe //F`：PID 54344 被终止；随后 `tasklist //FI "IMAGENAME eq sookit-e2e.exe"` 返回无任务。
- 已删除 `.tmp/sookit-qa.sock`（`ls` 报不存在）。后台作业因进程被 taskkill 结束返回 exit code 1（预期，非应用报错）。
- `find .tmp -maxdepth 5 -name '._sookit_tmp_*'` 无结果；`qa-out/qa-media/qa-data/qa-log/qa-covers` 无 `*.tmp` 残留；`/tmp` 下没有本轮新增的 `sookit_gif_*` 临时目录（已有旧目录未动）。
- 结果：**通过**。

## 4. completed_tasks.json 概要（3 条）

| task_id | task_type | title | output_path |
|---|---|---|---|
| 0390898f | ffmpeg | 字幕烧录 - qa | D:\project\sookit-mygo\.tmp\qa-out\qa_sub.mkv |
| c8c1a02b | ffmpeg | 音频覆盖 - qa | D:\project\sookit-mygo\.tmp\qa-out\qa_newaudio.mkv |
| 590ab29a | ffmpeg | 音频提取 - qa | D:\project\sookit-mygo\.tmp\qa-out\qa.m4a |

`completed_tasks.json` 文件大小 491 B；另有 `active_workspaces.json` 内容为 `[]`。

## 5. 产物与证据文件清单（`.tmp/qa-out`）

| 文件 | 字节 | 说明 |
|---|---:|---|
| qa_sub.mkv | 77,083 | 字幕烧录产物；hevc + aac |
| qa_newaudio.mkv | 287,033 | 音频直接覆盖产物；h264 + pcm_s16le |
| qa.m4a | 36,560 | 音频提取产物；aac 单流 |
| qa.gif | 1,299,179 | gifconv 标准质量产物；640×360 25fps 100 帧 |
| gif-convert.log | 1,360 | gifconv 真实运行日志（含 Result） |
| qa-queue.png | 417,350 | 队列“已完成”截图 |
| qa-settings.png | 496,709 | 设置页只读截图 |

其他：`.tmp/qa-data/completed_tasks.json` 491 B、`.tmp/qa-data/active_workspaces.json` 2 B、`.tmp/qa-log/sookit.log` 228 B。

## 6. sookit.log 最后 20 行（该文件共 3 行，全部列出）

```text
16:03:18 [INFO] [app] Sookit 0.1.0-mygo 启动，数据目录 D:\project\sookit-mygo\.tmp\qa-data
16:03:18 [INFO] [ui] 已恢复主题色 #3A9B8A
16:03:19 [INFO] [browser] 本地通道已监听 Sookit.Browser.c4ab55e07a698371.1
```

无 ERROR/WARN。

## 7. 失败项与错误原文

本轮无失败项，无应用错误原文。范围外未验证项见第 2 节。

## 8. 复现 Key 索引

- 导航：`nav-sniff`、`nav-monitor`、`nav-gif`、`nav-subtitle`、`nav-replace`、`nav-extract`、`nav-queue`、`nav-settings`。
- 字幕烧录：`burn-video`、`burn-subtitle`、`burn-output`、`burn-start`、`burn-status`、`burn-percent`、`burn-progress`、`burn-output-preview`。
- 音频覆盖：`replace-video`、`replace-audio`、`replace-output`、`replace-mode`、`replace-start`、`replace-status`、`replace-percent`、`replace-output-preview`。
- 音频提取：`extract-video`、`extract-output`、`extract-start`、`extract-status`、`extract-percent`、`extract-output-preview`。
- 队列：`queue-refresh`、`queue-tab-active`、`queue-tab-completed`、`task-card-<id>`、`task-open-<id>`、`task-remove-<id>`；设置：`settings-page`、`settings-title`、`settings-autostart`、`settings-close-action`、`about-check-update`。

注：`snapshot -i` 只返回交互控件，`burn-status` 等 `[text]` 需用 `snapshot --full` 或普通 `snapshot` 读取。
