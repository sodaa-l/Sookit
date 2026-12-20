# 决策 105. 清理嗅探页冗余文案（等待空态、底栏提示、合并扩展名后缀）

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户截图圈出未嗅探主区空态、底栏“尚未嗅探”和“默认保存到 …”提示，要求“去掉圈出的文案”；随后追加“底栏的合并格式文案也去掉”。
> 关联：决策 103 表格重做、104 表格互斥选择、86 底栏结构、91 底栏摘要精简。未构建发布包，版本仍 .13。

## 去掉的文案与实现

1. **未嗅探主区的重复等待空态**
   - `defaultViewBody()` 的 `info == nil` 分支由 `kit.EmptyState("等待嗅探", "粘贴视频链接并点击「嗅探」，这里会列出可选画质")` 改为直接 `return`；主内容面板保持空白，不再重复标题/引导。
   - `tableViewBody()` 的行滚动区在 `info == nil` 时同样直接 `return`（不再显示该空态）；固定自定义格式行仍在，表头仍仅在格式非空时出现。
   - 保留：信息卡里的 `titleText()=="等待嗅探"`、`metaText()`（未被圈出）；成功嗅探但无可用格式时的 `该视频暂无可用下载格式` 提示；字幕标签的等待提示与 `输出格式:` 行。

2. **底栏的“尚未嗅探”和保存目录提示**
   - `actions.go mediaSummary()`：`info == nil` 返回空字符串（原来返回 `尚未嗅探`）。这个 Text 仍保留 `Grow(1)` 弹性占位，因此主按钮“立即下载”仍靠右，禁用态仍由 `info == nil` 决定；只是不显示该文案。
   - `page.go` 删除 `outDirHint()` 与 `bottomBarView` 第二行 `ui.Text(...).Key("sniff-outdir-hint")`：不再显示“默认保存到 <Downloads>”“保存到指定目录”“留空时保存到系统下载目录”。底栏现在只有一行保存目录输入/浏览/打开目录/摘要/下载按钮，原 `Padding(8,12)` 与圆角不变，高度随内容自然缩到单行。`sniff-outdir-hint` Key 不再存在。
   - 浏览…的 `PickDirFunc`、打开目录、保存目录输入及其状态均未改。

3. **底栏的预测合并扩展名后缀**
   - `mediaSummary()` 的表格摘要改为只返回 `"已选: " + strings.Join(ids, " + ")`，删除 `if ext := p.predictedExt(ids); ext != "" { out += " · 预测合并扩展名: " + ext }`。默认视图的“已选: 视频/音频 <档位>”不变。
   - 删除因此不再被引用的 `(*Page).predictedExt(ids []string) string` 辅助函数。`needsMergeWarning`、`specForSelection`、`sniff.MergedExt`、非标准组合确认对话框与真实下发的 yt-dlp format spec 全部保持原逻辑，不依赖该 UI 文案；无实际下载/合并行为改变。`strings` 仍用于 mediaSummary/其他代码。

## 测试与验证

- `TestInitialEmptyState`：改为断言等待引导文案“粘贴视频链接并点击「嗅探」，这里会列出可选画质”不出现；`countExact(tt.Texts(),"等待嗅探")==1`（只剩信息卡标题）；不出现 `尚未嗅探`、`默认保存到`、`保存到指定目录`、`留空时保存到系统下载目录`；切到字幕仍见字幕等待提示和输出格式，切回音视频后等待空态仍不存在。
- `TestBrowseOutputDirViaInjectedPicker`：选择目录后遍历断言 `保存到指定目录`、`默认保存到`、`留空时保存到系统下载目录`、`尚未嗅探` 均未重新出现；仍验证 `PickDirFunc` 默认目录、选择结果、输入聚焦。
- `TestTableViewSelectionAndViewPreference`：预设/重新选中组合流时摘要期望 `已选: 18`（不再带 `· 预测合并扩展名: mp4`），并断言出现 `预测合并扩展名`/`合并扩展名` 即失败；表格互斥的整条点击序列保持通过。
- `TestNonStandardPairRequiresConfirmation`：预设 140+247 摘要期望 `已选: 140 + 247`，断言无预测扩展名文案；点击立即下载仍弹出“非标准编码组合”确认对话框，证明合并告警/下发逻辑未受文案移除影响。
- 嗅探页全测试通过；全量 `CGO_ENABLED=0 go test -count=1 ./...`、`CGO_ENABLED=0 go vet ./...`、`go tool mygo vet ./...` 结果见 progress 与提交记录。

