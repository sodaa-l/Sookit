# 决策 88. 全站最小字号下限 13 DIP

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-20　来源：用户要求「改一下，全部区域的字号必须大于等于14DIP」，随后在交付前明确改为「改为抬到至少13DIP」。

## 决策

- 全站界面文字最小字号为 **13 DIP**；不再允许 11/12 DIP 的过小字号。
- 只把原来显式 `FontSize(11)` / `FontSize(12)` 的 57 处统一提高到 `FontSize(13)`（覆盖 kit 公共样式、shell 标题栏版本号与 8 个页面）；原来已经是 13 DIP 的 20 处保持不变，14/15/16/17 DIP 的标题与强调文字保留，维持原有信息层级。
- `kit.themed` 显式把主题基准 `FontSize` 固定为 14 DIP（MyGo Windows 默认 14、macOS 默认 13），保证未显式指定字号的按钮/输入框/选项卡等基础控件不小于 13 DIP。
- 嗅探页默认视图的格式规格行（monospace）在 13 DIP 下限下，长 HLS 规格在三列卡片中可能放不进一行，因此由单行省略改为最多两行换行（`MaxLines(2)` + `LineHeight(1.25)`，仍保留完整 Tooltip）；卡片标题保持 14 DIP semibold。短规格仍单行显示，不增加卡片高度。
- 新增守护测试 `internal/ui/kit/font_floor_test.go` 的 `TestFontFloor13DIP`：扫描 `internal/ui` 下所有非测试 Go 源码中的静态 `FontSize(N)`，断言 N >= 13，并断言亮/暗主题基准字号 >= 13；后续新增界面不得回退。

## 验证

- 全量 `CGO_ENABLED=0 go test -count=1 ./...`、`go vet ./...`、`go tool mygo vet ./...` 通过；`grep` 复核非测试 UI 源码无 `< 13` 的显式 `FontSize`。
- 曾以全站 14 DIP 中间态逐页截图检查 8 个页面（亮色、默认窗口 1131×731），顶栏/侧栏/页头/卡片/底栏均无溢出；最终 13 DIP 版本另用无头渲染检查嗅探默认视图 HLS 夹具（3 视频 + 3 音频、单行规格与两行换行）并确认卡片同排、无裁剪。
- 版本按同日递增规则发布为 `build.261220.4` / `261220.4`。
