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

## 安装包内置的外部工具

自维护 NSIS 安装包会把下列独立可执行程序放入安装目录的 `tools\`，它们不会链接进 `Sookit.exe`，分别遵循自己的许可证。FFmpeg/ffprobe 与 yt-dlp/Deno 按安装器中选择的组件安装，aria2c 随核心程序始终安装；源码运行时也可由用户自行提供。各工具的源码、版权与完整许可信息以其官方发布为准。

| 组件 | 版本 / 获取方式 | 许可证 |
|---|---|---|
| aria2c | 1.37.0，固定发布包 | GPL-2.0-or-later，含 OpenSSL 链接例外；许可原文见 [aria2/COPYING](aria2/COPYING) 与 [aria2/LICENSE.OpenSSL](aria2/LICENSE.OpenSSL) |
| FFmpeg / ffprobe | 8.1.1 essentials，固定发布包（可选组件） | GPL-3.0（该发布包内的 `LICENSE`） |
| yt-dlp | 构建时 GitHub latest（可选组件） | Unlicense（上游 `LICENSE`） |
| Deno | 构建时 GitHub latest（可选组件） | MIT（上游 `LICENSE.md`） |

更新工具时，Sookit 可从上游下载 yt-dlp/Deno 到本地工具目录。

## 资产

- 应用/托盘图标：原 Sookit 项目（GPL-3.0-or-later）的 `960x960.png` 派生。
- `browser-extension/`：原 Sookit 项目的 Chrome 扩展，原样保留，遵循 GPL-3.0-or-later。
