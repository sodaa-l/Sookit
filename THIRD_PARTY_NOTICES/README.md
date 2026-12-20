# 第三方许可声明

Sookit 自身以 **GPL-3.0-or-later** 发布（见仓库根 `LICENSE`）。发布二进制中链接了以下第三方组件；各组件完整许可原文保存在本目录的对应子目录中。

## 发布二进制内嵌的 Go 模块

| 模块 | 版本 | 许可证（见对应 LICENSE） |
|---|---|---|
| github.com/egoist/mygo | v1.0.0-beta.14 | MIT（Copyright (c) 2026 MyGo contributors） |
| github.com/ebitengine/purego | v0.11.1 | Apache-2.0 |
| github.com/go-text/typesetting | v0.3.5 | Unlicense / BSD-3-Clause（许可文件载明） |
| golang.org/x/net | v0.59.0 | BSD-3-Clause（Go Authors） |
| golang.org/x/sys | v0.50.0 | BSD-3-Clause（Go Authors） |
| golang.org/x/text | v0.43.0 | BSD-3-Clause（Go Authors） |
| Go 标准库（编译进二进制） | Go 1.27.5 | BSD-3-Clause（见 `go-standard-library/LICENSE`） |

`go.mod`/`go.sum` 中其余条目用于构建工具或间接依赖解析，不会链接进发布的 `Sookit.exe`（可用 `go version -m Sookit.exe` 核对实际嵌入模块）。

## 外部工具（不随本项目发布包捆绑）

Sookit 在运行时调用用户环境中的 FFmpeg/ffprobe、yt-dlp、aria2c、Deno 等外部程序；它们各自遵循独立许可证，本项目不重新分发这些二进制（用户可通过设置页下载 yt-dlp/Deno 到本地工具目录）。

## 资产

- 应用/托盘图标：原 Sookit 项目（GPL-3.0-or-later）的 `960x960.png` 派生。
- `browser-extension/`：原 Sookit 项目的 Chrome 扩展，原样保留，遵循 GPL-3.0-or-later。
