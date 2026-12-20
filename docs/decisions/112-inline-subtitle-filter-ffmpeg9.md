# 决策 112. 字幕烧录改用内联 -vf 滤镜（FFmpeg 9 兼容）

> 日期：2026-12-21　来源：手动 CI run 50675746349 中 FFmpeg 9.1.0 的 TestBurnSubtitlesIntegration 失败：`ffmpeg 执行失败: 退出码 2880417800: Error splitting the argument list: Option not found`。

## 背景

决策 03（旧仓行为参考）与 `internal/media/functions.go` 原先将 `subtitles=<字幕 basename>` 写入临时 .ff 文件，并用 `-filter_script:v` 传给 ffmpeg。FFmpeg 8.1.1 已把该选项标为 deprecated（建议 `-/filter`），FFmpeg 9.1.0 已不再接受它；CI 的 `choco install ffmpeg` 安装 9.1.0 后真实烧录集成测试报 Option not found。仅靠 Pin 旧 FFmpeg 会让当今安装的 ffmpeg 仍不可用，因此改实现。

## 决定

- `BurnSubtitles` 使用 `-vf "subtitles=<subtitle basename>"` 内联滤镜，不再创建临时 .ff 文件，不再使用 `-filter_script:v`。子进程工作目录仍设为字幕文件目录，滤镜只传 basename，继续避免 Windows 盘符冒号进入滤镜参数（旧决策 03 的核心目的）。
- 其他编解码/封装参数（software: libx265 preset slow crf 18；hardware: h264_nvenc ...；音频 copy）、进程注册/取消/日志回传递均不变。
- `internal/media/functions_test.go` 同时改为断言 `-vf` 参数与子进程 cwd；删除已无意义的 .ff 临时文件/清理断言。`internal/media/helpers_test.go` 的旧 filter 读取逻辑不再被触发，保留兼容无妨。

## 验证与边界

- 本机 FFmpeg 8.1.1-full 下 `CGO_ENABLED=0 go test -count=1 ./internal/media` 通过（含 TestBurnSubtitlesCommandArgs 与 TestBurnSubtitlesIntegration，中文/空格路径真实烧录、ffprobe 检查 hevc+aac）。
- 手动 CI（FFmpeg 9.1.0）需再跑验证。字幕文件名中的逗号、冒号等高级滤镜转义未在本决策新增；沿用 basename 的旧限制，后续若需要可单独做滤镜参数转义。
- 本决策局部取代 03 在新仓的字幕烧录实现；03 的旧仓原文保留为只读参考。
