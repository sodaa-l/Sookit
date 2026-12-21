# 决策 143. yt-dlp 与 ffmpeg 任务日志默认镜像到控制台

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-22　来源：用户询问“yt-dlp和ffmpeg的日志会打到控制台吗”“可以输出到控制台吗”，随后确认“默认一直输出”。

## 决策

- `proc.Command` 新增可选 `Tee io.Writer`。`Start` 的读取协程在合并 stdout/stderr、更新尾部缓冲之后，把每条输出行同时写入 `Tee`，再交给原有 `onLine` 回调和任务进度解析。`Tee` 不改变 `Exit.Tail`、日志过滤、错误判定或 UI 事件。
- `teeOutput` 将行内的 `\r` 拆为独立行输出（跳过空白段），让 ffmpeg 回车覆盖式进度在终端保持可读；写入用全局互斥锁避免并行任务行交错。控制台写失败仅忽略（GUI 发布版无控制台/管道关闭不得让任务失败）；写入在读取协程，不占 UI 主线程。
- 默认常开，不加环境变量/设置项：任务型入口显式设置 `Tee: os.Stderr`——`internal/download.RunArgs`（yt-dlp 下载/字幕等）、`internal/media.RunFFmpeg` 与 `BurnSubtitles`/`ReplaceAudio`/`ExtractAudio`（实际转码/烧录/提取），`internal/gifconv.runStreaming`（yt-dlp 下载与 ffmpeg 编码），`internal/subtitle.procRunner.Run`（字幕 yt-dlp/ffmpeg 流式执行）。队列任务原有的 `TaskContext.Log`、`EventTaskLog` 与进度 parser 保留，因此终端看到的是工具原始输出，任务卡仍用原任务日志。
- 元数据/探测/抓取入口不设置 `Tee`：`sniff` 的 yt-dlp `-J`、各工具版本探测与 ffprobe、`media.RunFFmpegCaptured`（改为直接走 `runFFmpegCommand`，不镜像）、`gifconv.captureText`/`CaptureBytes*` 等。避免将巨大 JSON/二进制输出刷到终端，也避免测试子进程默认污染控制台。`RunFFmpegCaptured` 的返回与回调行为不变，只少了控制台镜像。
- 输出目标是应用进程的 `os.Stderr`，即启动 Sookit 的终端（开发时 `go run .`）。Windows 仍 `CREATE_NO_WINDOW` 启动子进程，不额外弹控制台、不继承子进程自身控制台；GUI 发布版如无控制台则不可见。控制台被暂停/阻塞可能拖慢任务读取，这是默认镜像的已知取舍，仅影响读取协程。

## 验证

- `internal/proc/proc_windows_test.go`：`TestTeeMirrorsMergedOutput` 用 `cmd /c` 同时输出 stdout/stderr，断言 `onLine` 收到合并两行且 `Tee` 写入同样两行；`TestTeeSplitsCarriageReturnProgress` 断言 `frame=1\rframe=2\r\rframe=3` → 三行。
- 临时 Go 探针实际调用 `download.RunArgs`（PATH 的 yt-dlp，本地不可达 URL、诊断开启）与 `media.RunFFmpeg(..., -version)`：终端实际出现 `[debug]`、`[generic]`、`ERROR:` 与 ffmpeg 版本/库等原始输出，临时探针及文件已删除。
- 受影响包与全仓测试、构建、vet 结果见 `docs/progress.md`；未改版本号，未 push。
