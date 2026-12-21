# 决策 132. 浏览器扩展设置三张卡片合并为一张

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户附带截图要求“把这三个卡片合并”。
> 关系：仅调整设置页“浏览器扩展”区块的视觉分组；不改扩展开关、安装引导、诊断/修复逻辑或 Key。

## 决策

- `internal/ui/pages/settingspage/browser.go` 的 `viewBrowser` 由依次创建三张 `kit.Card` 改为创建一张 `kit.Card`（Key `browser-settings-card`），内部依次放：允许浏览器扩展调用 Sookit 的开关行、`rowDivider()`、`Chrome 扩展` 标题与说明/安装引导按钮、`rowDivider()`、`本机组件` 标题与诊断状态/操作/问题详情。
- `viewBrowserToggle`、`viewBrowserGuide`、`viewBrowserDiagnose` 改为只向当前卡片追加内容；后两者保留原 `Chrome 扩展`、`本机组件` 子标题样式 `kit.CardTitleStyle`。安装引导展开后仍位于 `Chrome 扩展` 小节内（原有内部 `rowDivider()` 保留），诊断问题详情仍在 `本机组件` 小节内。
- 保留原开关、按钮、文本、Tooltip、异步诊断/修复、失败回滚与全部 Key；只去掉两个卡片外框和相应外部间距，内部改用分隔线组织。

## 验证

- 新增 `TestBrowserSettingsCardsShareOneContinuousSurface`：无头渲染后滚动到“本机组件”，检查“Chrome 扩展”“本机组件”上方原会落在独立卡片之间页面背景的位置，现在与所属卡片内边距同为连续表面像素，防止回退为多卡。
- 881×640 无头渲染目检合并后的区块：三组内容在同一张卡片内，由细分隔线区分，无重叠或溢出；临时探针与 `.tmp` 截图已删除。
- `CGO_ENABLED=0 go test -count=1 -run 'TestBrowser|TestRenderAllSections|TestSettingsSectionOrder' ./internal/ui/pages/settingspage` 通过（含现有开关/回滚、安装引导复制/打开目录、诊断/修复与渲染测试）。未升版、未 push、未发布。
