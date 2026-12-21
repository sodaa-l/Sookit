# 决策 140. 任务队列进行中卡片移除状态竖线并增加右侧封面

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-22　来源：用户提供任务队列截图并要求“任务队列的卡片太丑了，去掉左侧竖线，同时参考旧仓增加封面显示”。
> 关系：修订决策 81/95 中“进行中卡片保留原有现代列表视觉”的边界；对齐旧仓 `src/sookit/widgets/task_card.py` 的 YtDlpTaskCard/FfmpegTaskCard（右侧 270×152 封面、8 DIP 圆角裁切、灰底图标占位）与 queue_page 的进行中列表。已完成网格及命令条不变。
> 修订：第 2 条的封面不再铺满裁切，改为嗅探页式按图比例收紧、`Fit(ui.Contain)` 完整显示，见决策 141；本文其余布局、来源链与清理决定继续有效。

## 决策

1. **去掉左侧状态竖线**：`internal/ui/pages/queuepage/page.go` 的 `activeCard` 删除 4 DIP 宽、按状态着色的左侧 Box；外层 Row 的间距由 14 改为 18、纵向对齐改为居中，信息列继续 `Grow(1), MinWidth(0)`，内部标题/状态徽标、进度条/百分比、速度/ETA/大小 chips、错误块、输出目录、分隔线与操作按钮的层级及 Key 全部保持不变。卡片自身仍使用原有 Surface、1 DIP 边框、14 DIP 圆角与轻阴影。
2. **右侧固定封面**：信息列之后放置 `activeCover`：固定 270×152 DIP（旧 YtDlpTaskCard/FfmpegTaskCard 尺寸）、`NoShrink`、8 DIP 圆角 + Overflow Clip；有可解码缩略图时用 `ui.Image.Fit(ui.Cover)` 铺满并居中裁切（对应旧版 KeepAspectRatioByExpanding），外层稳定 Key `task-cover-<id>`、无障碍标签“任务封面区域 <title>”，图片 Key `task-cover-img-<id>`、标签“任务封面 <title>”。固定尺寸不随信息列压缩；在应用最小桌面宽度下信息列仍保留约 350 DIP，可正常换行且不重叠。
3. **占位沿用旧仓**：加载中或所有来源都不可用时显示灰底（亮 #DDDDDD / 暗 #999999）与居中 42 DIP 图标，`taskCoverPlaceholder` 由进行中卡片与已完成卡片共用；图标继续按 `completedPlaceholderIcon`：有 input_video 或任务类型 ytdlp 显示 VIDEO，其余（如提取音频）显示 MUSIC。进行中卡片不加悬停蒙层/点击命令条。
4. **复用缩略图来源链**：`View` 的快照 Effect 同时为 `snap.Active` 与 `snap.Completed` 调用既有 `ensureThumb`，不复制加载逻辑、不改队列核心。顺序仍为 covers/<task_id>.jpg → metadata.cover_data → metadata.input_img → metadata.input_video 抽帧回写缓存 → cover_url 下载；后台读取/抽帧/网络与 UI 线程解码/发布边界不变。进行中卡片可立即使用嗅探/动图入队携带的 cover_data、工具页输入图/视频抽帧，迟到 cover_url 在占位失败后重试；任务完成进入已完成页时直接复用同一内存缩略图。
5. **取消与记录移除清理**：`postSnapshot` 在发布快照后调用 `pruneThumbs(snap)`，删除已不在 Active/Completed 中任务的内存缩略图、加载状态与 URL；若仍在加载，删除 loading 状态后迟到的 `c.Post` 不会再发布孤儿位图。已完成记录显式删除仍先清 covers 缓存、状态和位图；未完成/失败但仍留在列表中的任务保持原缩略图状态。
6. **未变范围**：队列并发、暂停/恢复/取消语义、完成持久化、所有操作 Key、已完成页的自适应网格/命令条/删除确认均不改；不升版、不发布。

## 验证

- `TestActiveCardLegacyCoverAndNoAccentBar`：1131×760 Sookit 浅色主题下进行中任务携带 cover_data，断言封面区域与图片同为 270×152、标题与状态/进度/chips/按钮均在左侧且不碰封面；扫描原竖线所在的标题左侧 18 DIP × 整卡高度的像素，强调色像素数为 0（旧实现会命中竖线）；缩至 720 宽后封面仍为固定 270×152 且标题不重叠；取消后缩略图状态/位图已清理。
- `TestActiveCoverPlaceholderLateURLAndCancel`：无来源进行中任务先落到灰底占位（区域 270×152、无图片标签），`UpdateCoverURL` 带来迟到地址后只下载一次并显示封面；取消后 thumbState/thumbURL/thumbSig 均不再保留该任务。
- `TestActiveCoverSurvivesCompletion`：进行中卡片解码后的位图在任务完成后仍是同一 `*ui.Bitmap`，切到已完成页直接显示封面且状态保持 loaded，不重复加载。
- 队列页全包测试、包级静态检查与构建结果见 `docs/progress.md` 对应条目。
