# 决策 122. 源码模式浏览器桥接产物自动准备

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户反馈源码运行时设置页显示“本机组件需要处理”，诊断列出 build/browser-bridge 清单、source-launch.json 缺失、HKCU 指向旧安装目录，且没有修复按钮。
> 关联：决策 70/73（旧仓桥接修复参考）、决策 80、107/108（浏览器桥接与直推）；旧仓 scripts/register_browser_bridge.py 的源码开发初始化行为。

## 问题

旧仓源码开发由 `scripts/register_browser_bridge.py` 首次生成独立冻结 host、`source-launch.json` 与 host 清单并注册 HKCU；`source-launch.json` 用 `[sys.executable, "-m", "sookit", "--silent"]` 直接运行源码。新仓迁移时只实现打包态 `ensurePackagedBrowserManifest` 与对已完整源码布局的注册修复/旧 host 重建，没有任何生产代码生成 `build/browser-bridge/` 产物，也没有等价脚本。于是全新源码检出或缺失产物的源码布局永远被判为“组件文件不完整”，`CanRepair=false`，设置页只显示“重新检查”，无法通过“修复”完成首次注册。

## 决策

1. `internal/browser.PrepareSourceBridge(layout)` 仅接受源码布局：用 Go 工具链构建 `build/browser-bridge/sookit-native-host/sookit-native-host.exe`（`CGO_ENABLED=0`，`./internal/browser/nativehost`）；在 host 旁写 `source-launch.json`，command 为 `[解析后的 go.exe 绝对路径, "run", ".", "--silent"]`、cwd 为源码根；写 `com.sookit.browser.json`（固定扩展 origin、stdio、指向该 host 绝对路径）。它不写注册表，不改扩展目录。
2. 采用 Go 对应旧仓“解释器直接跑源码”的 `go run` 方案（方案 B），不预构建桌面应用 exe；冷启动由宿主经现有 `SpawnDetached` 读取该配置。构建宿主失败、Go 工具链缺失或构建后 host 不存在时返回错误，不写清单或启动配置；`go run ./cmd/browser-bridge [--build-only]` 与 `scripts/register_browser_bridge.ps1` 提供命令行入口。
3. `Repair` 在源码布局且扩展文件完整、本地问题仅来自生成的桥接产物（缺失或损坏）时，先调用 `PrepareSourceBridge`（可注入覆盖），再按原流程校验 host 能力（过旧时重建）、最后写 HKCU。准备失败、扩展损坏或打包布局仍拒绝修复且不探测/不写注册表。
4. `Diagnose` 对同样的源码布局情况给出 `CanRepair=true`，但本地产物缺失时仍跳过 host 能力探测；打包布局的缺失组件保持不可修复、提示重装。注册只写 HKCU，不改 HKLM/Program Files；Chrome 扩展未加载或需重新加载不由修复伪造。
5. 新增 `cmd/browser-bridge` 与 `scripts/register_browser_bridge.ps1` 包装 `go run ./cmd/browser-bridge`（`-BuildOnly` 只准备产物）；设置页沿用现有“浏览器桥接需要修复/修复中/修复成功”交互与后台 goroutine，无 UI 布局变化。

## 验证

- `internal/browser/source_bridge_test.go`：准备产物内容/绝对 go 路径/`go run . --silent` 启动配置、打包/缺 Go/构建失败/产物缺失不写元数据、源码缺失或损坏产物 `CanRepair`、扩展损坏与打包缺失不可修复、修复的 prepare→probe→write 顺序、准备失败不探测不写注册、构建参数顺序回归。
- 真实源码工作区执行 `go run ./cmd/browser-bridge --build-only` 生成 `build/browser-bridge/...`，经 `go run ./cmd/browser-bridge` 走真实能力探测后写 HKCU。
- 定向 `CGO_ENABLED=0 go test ./internal/browser/... ./internal/ui/pages/settingspage/ -count=1`；门禁结果见 `docs/progress.md` 对应条目。