# 决策 92. 封面响应窗口、区域匹配实际图片、按图圆角与旧仓版最终兜底

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-20　来源：用户要求「做以下改动：1. 尺寸随窗口伸缩。2. 封面区域在没有封面的时候才带边框，有封面的时候不要带边框。3. 圆角只对实际图片区域做裁剪。4. 兜底采用回原仓版」，并追问「能否做到在得到封面后，封面区域与图片区域一致？」。

## 决策

1. **封面槽位随窗口宽度等比伸缩**：`coverGeometryFor(win.Size(), cover)` 以默认窗口宽 1131 DIP 时 211.2×124.8 DIP 为基准，宽度 `windowWidth * 211.2 / 1131`，无上限，下限 176 DIP（放大前 176×104 的宽度）；占位态保持 176:104 比例。默认窗口 211.2×124.8、最小窗口宽 966 → 180.4×106.6、1440 → 268.9×158.9；窗口缩放时通过 `ui.Context.Size()` Reader 驱动 `s.Width/s.Height` 重新布局。
2. **形成封面后外框收缩为图片实际区域**：普通加载尝试全部缩略图 URL 或解码失败后，只要拿到位图，外框按「图片原始宽高比在响应式槽位内的最大等比矩形」收紧；`ui.Image Fit(Contain)` 铺满同比例外框，因此封面区域与绘制图片区域一致，无信箱留边（默认窗口 16:9 图片为 211.2×118.8；4:3 为 166.4×124.8；方图/竖图按高度贴合）。窗口缩放时外框与图片一起等比变化。
3. **边框只在无封面占位态**：无封面时外框绘制 `Palette.Background`、1 DIP `Palette.Border` 与 16 DIP 圆角；有封面时外框背景透明、边框宽度 0、外框圆角 0，且不在外框做 Overflow 裁剪。圆角仅由 `ui.Image` 的 `s.Radius(16)` 实现——MyGo 将圆角应用到实际绘制图片的 shown rect，而不是外框。
4. **最终兜底回原仓版**：常规封面加载全部失败（含解码失败）后触发旧仓 `CoverFallbackWorker` 同款三级链路，页面用 `coverFailed` 信号保持「无法加载封面」占位，成功/失败仅追加页面内部日志：
   - **触发条件**（对齐旧 `_maybe_start_cover_fallback`）：有缩略图列表、当前无进行中兜底、最佳 URL（`thumbs[0]`）在本页面会话的已尝试集合中未出现（集合跨嗅探保留，同 URL 只试一次）；启动日志「常规封面加载失败，尝试最终兜底（落盘下载 + 转码）...」。
   - **0 缓存命中**：`<CoverDir>/fallback_<sha1(url)前16位>.*`（排除 `.img`），按文件名排序后取第一个可被 `ui.DecodeBitmap` 解码的文件，返回其字节与「缓存命中，加载成功」。
   - **1 落盘下载**：`download.DownloadThumbnail`（UA Mozilla/5.0、15s、流式）写 `fallback_<hash>.img`；可解码则读回字节返回「落盘后直接加载成功」，并清理中间 `.img`；失败/不可解码不中断，进入下一级。
   - **2 yt-dlp**：`--skip-download --no-playlist --no-warnings --write-thumbnail --socket-timeout 20 --retries 1 -o <CacheDir>/fallback_<hash>.%(ext)s <最佳URL>`，经 `sniff.BuildYTDLPCmdFor` 补齐当前工具位置/JS runtime 选项，用 `proc.CaptureBytesContext` 执行（5 分钟上限；取消/退出会杀整棵进程树并最多等 5 秒）。结束后扫描非 `.img` 产物：可解码 →「yt-dlp 兜底加载成功」；存在但不可解码 →「yt-dlp 产物无法解码（<魔数格式>）」（JPEG/PNG/WEBP/AVIF/HEIF/HEIC/TIFF/BMP/JPEG XL/SVG/ICO 等，对齐旧 `_sniff_image_format`）；无产物 →「yt-dlp 兜底未产出可用封面」；构建/进程失败 →「yt-dlp 兜底失败: <err>」。
   - **结果与清理**：成功设封面、清 `coverFailed`、日志「封面兜底成功: <消息>」；失败保持空占位与 `coverFailed`、日志「封面兜底失败: <消息>」。`Stop()`（在 `New` 注册为 `App.AddCleanup`）取消嗅探上下文与兜底；重新嗅探先取消旧兜底并丢弃过期结果；取消的结果不写日志/不覆盖新状态。缓存目录优先 `App.CoverDir`，裸测试或未配置时回退 `App.DataDir/covers`，否则 `paths.CoverDir()`。
   - **与旧实现的有意差异/边界**：常规阶段仍保留本项目已实现的多档缩略图顺序尝试，全部失败才进入旧版最终兜底；Go 版把旧版无法中断的线程/子进程改为可取消、对 yt-dlp 加总时限、清理 `.img` 中间文件；可解码能力以 MyGo 的 `ui.DecodeBitmap` 为准（PNG/JPEG/GIF 等已注册，WEBP/AVIF 等会按魔数报格式并保持失败占位，不等同于 Qt 的 WEBP 支持）。测试注入点：`Page.CoverFallbackDownload`、`Page.CoverFallbackYTDLP`。

## 验证

- `TestCoverGeometryTracksWindowAndPictureAspect`：占位态在窗口宽 966/1131/1440/3000 下分别为 180.4×106.6、211.2×124.8、268.9×158.9、560.2×331.0 DIP；16:9、4:3、方图、竖图、超宽图在 880/1131/1440 宽度下均在响应式槽位内紧贴并保持原图宽高比。
- `TestCoverBorderOnlyPlaceholderAndPictureAreaMatchesBox`（MyGo `ui.NewTester` 几何与像素断言）：1131×900 下占位框 211.2×124.8，顶边像素（217,217,222）与内部背景（255,255,255）不同，确认占位有边框；载入 16:9 纯色测试图后外框=图片 rect（容差 0.8 DIP），尺寸 211.2×118.8、比例 16:9；中心与顶边中线像素均为图片色（有封面无边框）；四角像素不是图片色（圆角只裁实际图片且四角均裁剪）；缩放到 1440→预期 268.9×151.3 且外框仍等于图片 rect，缩放到 966 时封面比默认窄。
- `TestOldCoverFallbackRunsInPageAndTriesBestURLOnce`：常规加载失败 → 页面兜底先走落盘（注入 403）再走 yt-dlp，核对传参完全匹配旧版顺序与路径，成功后 `coverFailed=false`、日志「封面兜底成功: yt-dlp 兜底加载成功」；同一最佳 URL 再次嗅探失败后不再启动兜底（下载/yt-dlp 调用次数保持 1，占位显示「无法加载封面」）。
- `TestCoverFallbackCanceledWhenNewSniffStarts`、`TestAppCloseCancelsCoverFallbackProcess`：新嗅探或 `App.Close()` 通过 context 取消正在运行的兜底 yt-dlp；取消结果被丢弃、不写成功/失败日志、不污染新封面。`internal/app` 的 `TestAddCleanupRunsOnceInReverseOrderOnClose` 校验清理只执行一次且逆序。
- 兜底单元测试：缓存键与旧算法 SHA1 前 16 位一致（`c55eb19b0612b76a`）；缓存命中不调用下载/yt-dlp；`.img` 不参与缓存命中且跳过不可解码产物；落盘成功用默认 httptest 服务验证 UA 与字节并清理 `.img`；yt-dlp 参数逐项比较；进程错误/未产出/AVIF 不可解码/取消分别返回旧版消息；魔数格式表覆盖 JPEG/PNG/WEBP/AVIF/HEIC/MP42/TIFF/BMP/JXL/SVG/ICO/未知。
- 全量 `CGO_ENABLED=0 go test -count=1 ./...`（heavy 并发时 `internal/proc` 的 `TestCaptureBytesContextCancelsProcessTree` 曾因并行负载超 4s 阈值失败，单独复测 0.88s 通过，随后全量复跑通过）、`go vet ./...`、`go tool mygo vet ./...` 通过；版本同步递增为 `build.261220.8` / `261220.8`，不含 cgo/e2e/WebView。
