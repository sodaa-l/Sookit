# 决策 95. 已完成页回归原仓缩略图网格、命令条与缩略图来源链

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-20　来源：用户提供旧仓「已完成」页截图并要求「“已完成”页的UI请模仿原仓重做」。
> 修订：命令条面板浅色底色改为纯白 `#FFFFFF`（深色保持 `Palette.Background`），见决策 125；其余布局/交互不变。
> 修复：命令条「打开文件夹」因 Explorer 继承 `HideWindow`/`CREATE_NO_WINDOW` 被创建为隐藏窗口，见决策 126（`proc.Command.ShowWindow` 显式显示窗口）。
> 修订：进行中卡片新增右侧 270×152 封面并移除左侧状态竖线，见决策 140；已完成网格、命令条和删除流程不变。

## 背景与目标

新仓已完成页此前是纵向大列表卡：左侧小缩略图，右侧状态徽标/类型/输出路径，底部常驻「打开文件夹 / 移除记录」按钮。旧仓 QueuePage 的已完成页是无底板的自适应缩略图网格（CompletedThumbnailCard）：只显示 16:9 封面、两行粗体标题、频道/时长单行元信息；点击封面弹出 CommandBarView（打开文件、打开文件夹、删除文件）。本次按旧仓重做已完成视图视觉与交互，同时补齐真实缩略图来源和旧删除流程；进行中列表、顶部标题与既有队列/持久化/取消语义不变。

## 决策

1. **自适应网格**：completedPane 改为单个 CSS Grid：Columns(RepeatAutoFill(Fr(1).Min(250).Max(500)))、GapX(16)、GapY(24)、Padding(8)（旧 AdaptiveFlowLayout min250/max500、水平16/垂直24/边距8）。列数由可用宽度决定（881 宽 3 列、720 宽 2 列、1440 宽 5 列），同一行等宽；记录仍按最新在最前（reversed completed）。
2. **卡片内容（只保留旧仓三要素）**：外层 Column 宽 Fill、内边距 6、间距 6，无背景/边框/阴影/悬停换底；移除状态徽标、类型行、路径条、底部常驻按钮。
   - **封面**：宽 Fill、AspectRatio(16/9) 且 MinHeight(140)，即高度 = max(140, 封面宽 × 9/16)；圆角 8、Overflow Clip、Fit(Contain) 保持图片比例（不裁切）；悬停时叠旧仓 rgba(0,0,0,80/255≈0.314) 透明层。
   - **无图占位**：旧仓灰底 #DDDDDD（亮）/ #999999（暗）并在中心绘 42 DIP VIDEO/MUSIC 图标；规则沿用旧 _load_cover 兜底：有 metadata.input_video 或任务类型 ytdlp 用 video，其余（如提取音频）用 music。
   - **标题**：16 DIP 粗体、行高 1.3、最多 2 行、末尾省略并带 Tooltip（旧 ElidedLabel max_lines=2、12pt Bold）。
   - **元信息**：13 DIP 弱化文字、单行省略 + Tooltip；按旧 "    ".join(...) 口径拼「频道: <channel>」与「时长: HH:MM:SS」（4 个空格间隔，时长固定两位小时、向零取整；字段缺失则省略对应段，全缺不显示空行）。
3. **封面点击命令条**：整块封面是稳定点击锚点（Key task-cover-<id>，无障碍标签「任务操作 <title>」；图片节点保留「任务封面 <title>」标签与 Key task-cover-img-<id>）。点击后用 MyGo ui.Popover 以旧仓 Flyout/CommandBar 形式弹出横向命令条：非批任务显示「打开文件」；始终显示「打开文件夹」；竖分隔线后「删除文件」（危险色）。另加 app.Hooks.OpenFile func(path string) error，桌面实现 desktop.openFile 在后台用 <SystemRoot>/System32/rundll32.exe url.dll,FileProtocolHandler <abs path> 以默认程序打开已存在的本地文件（目录回退 openFolder）。打开文件夹传父目录给现有 Hooks.OpenFolder。旧 _get_output_path 解析顺序「存在的 output_path → 存在的 metadata out/output/out_dir → 原 output_path」保留在 completedTaskPath。
4. **删除流程（对齐旧 CoverAreaWidget / CompletedThumbnailCard）**：
   - 批任务（解析后路径为空或为目录）点击「删除文件」不弹窗，直接清理记录与封面缓存；不删除目录及其中任何文件。
   - 普通任务点击「删除文件」先弹确认框：标题「确定要删除吗？」、复选「同时删除本地文件」（每次打开默认不勾选）、等宽 110 DIP「取消 / 确定删除」。点击空白/Esc 等同取消；取消后记录与文件都不动。
   - 「确定删除」时仅当复选框勾选且解析路径是非目录普通文件才 os.Remove 该输出文件（失败写日志但仍继续清理记录）；随后 Queue.RemoveCompleted 删除记录并持久化，删除 covers/<task_id>.jpg 缓存、清除内存缩略图状态与菜单信号。此行为取代此前 UI 上仅「移除记录」的简化：现在与旧仓一致，可只删记录（默认）或连同输出文件删除。
5. **真实缩略图来源链（queuepage.ensureThumb）**：旧仓 CoverAreaWidget 的加载顺序在后台 goroutine 复刻，解码/发布仍只在 UI 线程 c.Post：
   1) covers/<task_id>.jpg（App.CoverDir 优先，测试回退 DataDir/covers；坏图跳过继续下一来源，不再立刻失败）；
   2) metadata.cover_data 内联字节；
   3) metadata.input_img 文件；
   4) metadata.input_video → media.ExtractVideoFrame 抽一帧，成功后把该帧写回 covers/<task_id>.jpg 供下次直接加载（仅此来源落缓存）；
   5) task.CoverURL 直接 HTTP 下载（UA Mozilla/5.0、10s 超时、2xx、上限 32 MiB、读入内存）并在 UI 线程解码。
   所有来源都不可用则状态置 failed 显示灰底图标占位；同 URL 不反复重试，若之后队列事件带来新的 cover_url（旧仓迟到封面），已失败卡片会重新下载并恢复显示。可解码性先用 stdlib image.DecodeConfig（PNG/JPEG/GIF）在后台初筛，最终仍由 ui.DecodeBitmap 在 UI 线程解码；读取/网络/抽帧/解码均不阻塞 UI。View cleanup 取消后台 context，删除记录后通过 forgetThumb 清状态并阻止迟到回调误显示。测试可注入 extractFrameFn / downloadCoverFn。
   - 上游数据补齐：嗅探页在常规封面加载成功或旧仓三级兜底成功后保存同一轮原始字节 coverData，新嗅探/解析开始时清空；enqueueDownload 将副本写入 metadata.cover_data（与旧 youtube_page 一致）。动图页原有 cover_data 保留；工具页原已写 input_video（烧录/覆盖）或保持纯音频（提取→MUSIC 占位），因此真实完成任务可分别走内联封面、抽帧、下载。
6. **未变的边界**：队列核心并发/workspace/取消/完成持久化不改；旧完成记录字段兼容不改；进行中卡片保留原有现代列表与操作按钮；外部系统直接退出等既有审计残余见 docs/audit-fixes.md。抽帧复用现有 media.ExtractVideoFrame（ffmpeg 30 秒硬超时）；页面关闭后迟到结果不再回写 UI，但抽帧子进程由该超时上限兜底，页面不会等待它。

## 验证

- 更新 TestCompletedTaskPersistRemoveKeepsFile：断言完成卡只含封面锚点/标题（不再出现路径、类型、状态/底部按钮）；点击封面出现命令条，「打开文件」调 OpenFile、「打开文件夹」打开父目录；「删除文件」先确认、默认未勾选、取消保留记录与文件、不勾选确定删除仅移除记录并保留文件，completed_tasks.json 持久化同步。
- 更新 TestLoadedFixtureEnteredShowsNewestFirst：加载旧记录最新在左，元信息严格等于「频道: 频道A    时长: 00:03:37」，无路径/类型。
- 新增 TestCompletedGridMatchesLegacyLook：5 条旧格式记录（不同频道/时长/缺失组合）在 881 宽验证 3 列、封面宽 247/高 140、列距 28（16+2×6）、换行从第一列起、元信息在标题下且左对齐；720 宽变 2 列、封面 304×171（比例驱动高度 >140）；1440 宽变 5 列同一行且不溢出；所有卡片无路径/类型/状态残留；checkClean 通过。
- 新增 TestCompletedDeleteCanDeleteDiskFileAndCoverCache：验证默认未勾选、勾选「同时删除本地文件」后确认真实删除输出文件、记录、covers/<id>.jpg 及内存缩略图状态。
- 新增 TestCompletedDeleteBatchCleansRecordOnly：目录型批任务无「打开文件」、删除时无确认弹窗、立即移除记录与封面缓存但目录和其中文件保留。
- 新增 TestCompletedThumbnailSourcesAndLateCover：同一页面 4 条记录分别命中缓存、input_img、input_video 抽帧（并断言仅它写回 covers 缓存）、cover_url 下载；无来源记录置 failed 显示占位；随后 UpdateCoverURL 带来迟到封面能恢复显示且只下载一次；来源优先级与调用次数断言通过。
- 原 TestCompletedThumbnails（有效图显示、坏图/缺图不显示图片但卡片保留）继续通过；嗅探 TestDownloadEnqueuesYTDLPTask 增加 coverData 与入队 metadata.cover_data 字节等于已加载封面的断言；三页面测试全绿，全量 CGO_ENABLED=0 go test -count=1 ./...、go vet ./...、go tool mygo vet ./... 通过；同日修订版本递增为 build.261220.10 / 261220.10，Release 重新打包。
