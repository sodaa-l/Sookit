# 决策 131. 设置页默认下载位置切换（系统“下载”/自定义文件夹）

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户要求设置页增加默认下载路径切换，并确认方案。
> 关系：在决策 106 的 Windows KnownFolder “下载”基础上增加用户可选默认位置；系统模式仍使用 106 的 KnownFolder，不改其探测与回退规则。

## 决策

1. **配置**：`download` 段新增 `default_dir_mode`（`system` / `custom`，缺省和非法值按 `system`）与 `custom_default_dir`。切回系统模式时保留清洗后的自定义路径，方便再次切回。旧配置无需迁移。`LoadDownloadLocation`/`SaveDownloadLocation` 与吞吐相关配置独立，`SaveDownloadConfig` 不覆盖这两个键。
2. **校验与持久化**：自定义路径清洗首尾空白和成对引号并 `filepath.Clean`；必须是绝对路径、最终为目录，不存在则 `os.MkdirAll`，并在目录内创建后立即删除 `.sookit-write-check-*` 探针验证可写。任何失败拒绝保存。目录检查与配置写入在后台 goroutine 执行，结果经 `ui.Context.Post` 回到 UI。`Store.Update` 在回调或原子写失败时恢复操作前的缓存快照，避免磁盘保存失败后内存仍残留未落盘设置。
3. **统一解析**：`paths.DownloadsDir()` 与 `App.DownloadsDir()` 仍表示系统 Windows“下载”已知文件夹；新增 `App.DefaultDownloadDir()` 读取当前配置，系统模式返回系统目录，自定义模式返回自定义绝对路径，仅在配置缺失或结构非法时回退系统目录。`EnqueueYTDLP`、浏览器封面下载、嗅探 `resolveOutDir`（含 `BrowserDownloadSettings`）、动图 `defaultOutDir`、监控自动封面最终回退统一改用该解析器。
4. **路径优先级**：页面内显式“保存目录/输出目录”仍优先；新建且未指定输出目录的任务按提交时的当前默认位置固化 `OutputDir`/`out_dir`，已排队、运行中及已完成任务不改。队列 `Options.DownloadsDirFunc` 在 workspace 文件无法移入任务目标目录时动态解析当前默认回退目录；空值仍退回静态 `DownloadsDir`（再退回旧默认），不静默改回系统目录。
5. **设置页**：`settingspage` 在“下载设置”卡片顶部新增“默认下载位置”下拉选择（无障碍标签“默认下载位置选择”，Key `download-default-location`），显示系统目录或当前自定义目录与“选择文件夹…”按钮（Key `download-custom-pick`）。首次切入尚无路径的自定义模式自动打开原生文件夹选择器；取消或选择器报错恢复原模式。之后切回自定义直接校验并复用已保存路径。切换、改路径期间控件禁用；保存失败恢复原 UI 模式并显示中文错误，自定义路径信号仅在成功保存后更新。
6. **区块顺序（用户追加）**：“下载设置”整张区块直接排在“常规”下方，顺序为常规 → 下载设置 → 浏览器扩展 → 依赖更新 → 个性化 → 关于；新增顺序回归测试锁定该布局。
7. **空路径提示（用户追加）**：动图下载“输出目录”和直播监控“保存到:”的输入框在路径留空时的占位文案统一为“默认下载目录”；实际未填写时仍按前述规则使用当前配置的默认位置。

## 测试与验证

- `internal/config/download_location_test.go`：默认/旧配置兼容、创建自定义目录与引号清洗、切回系统保留路径、非法路径/文件/未知模式拒绝且不改配置、配置写失败恢复缓存、两套下载设置互不覆盖。
- `internal/ui/pages/settingspage/download_location_test.go`：默认与已保存自定义渲染、首次选择后立即生效并创建目录、修改路径、切回系统再切回自定义复用路径、取消/选择器错误/非法目录/配置写失败回滚及错误提示。
- `internal/app/download_location_test.go`、`internal/queue/workspace_test.go` 及嗅探/动图/监控页新增默认目录测试：空目录使用配置默认值、显式页面目录优先、队列动态回退、任务入队与浏览器封面默认路径、监控自动封面用配置默认目录。浏览器封面用本机 `httptest`；其余新增用例使用注入钩子/临时目录，不访问公网、不运行真实媒体下载。
- `internal/ui/pages/gifpage/download_location_test.go` 与 `internal/ui/pages/monitorpage/download_location_test.go` 新增占位文案断言：输入值为空且 `AccessInfo.Placeholder` 为“默认下载目录”。
- `CGO_ENABLED=0 go vet ./...`、`CGO_ENABLED=0 go tool mygo vet ./...`、`CGO_ENABLED=0 go build ./...` 通过。
- `ui.Tester` 在 881×640 下无头渲染并目视系统默认/自定义两种布局，确认下拉、路径、按钮与现有下载设置卡片无重叠或溢出；临时探针与截图已删除。
- 首次并行全量 `CGO_ENABLED=0 go test -count=1 ./...` 仅 `internal/proc.TestCaptureBytesContextCancelsProcessTree` 在高负载下超过既定取消时限（11.94s，历史同类时序抖动）；单独复测 `internal/proc` 通过（5.595s），随后串行 `CGO_ENABLED=0 go test -count=1 -p 1 ./...` 全量通过。未升版、未 push、未发布。
