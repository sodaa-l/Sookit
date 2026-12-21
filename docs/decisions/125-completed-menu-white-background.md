# 决策 125. 已完成卡片命令条浅色底色改为纯白 #FFFFFF（修订 95）

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户要求“底色改为#FFFFFF”。
> 关系：修订决策 95 的完成卡片 Popover 命令条外观；交互、圆角、内距、按钮/Key 与删除流程不变。

## 背景

完成卡片封面点击弹出的横向命令条使用 MyGo `ui.Popover`，其默认面板底色为 `Palette.Background`，Sookit 浅色主题下是 `#F1F5F4`（与窗口背景同色），深色主题下是 `#0F1315`。用户要求把底色改为 `#FFFFFF`。

## 决策

1. `internal/ui/pages/queuepage/page.go` 的 `completedMenu` 给面板样式增加 `s.Background(completedMenuBackground)`；`completedMenuBackground` 是包级 `s.LightDark(s.Hex("#FFFFFF"), s.Palette.Background)`：浅色主题恒为纯白 `#FFFFFF`，深色主题继续使用 `Palette.Background`（`#0F1315`）不变，避免深色下白底配浅色文字不可读。
2. 面板原样保留横向方向、居中对齐、`Gap(2)`、`Padding(4)`、`Radius(10)`；1px `Palette.Border` 描边和 Popover 阴影来自 MyGo 默认外观。菜单项悬停/按下底色、危险色、打开文件/打开文件夹/删除文件流程与 Key 均不变。

## 验证

- 新增 `internal/ui/pages/queuepage/menu_style_test.go` 的 `TestCompletedMenuBackgroundColor`：安装 Sookit 明暗主题后打开完成卡片命令条，在面板左侧内边距采样像素，浅色为 `#FFFFFF`，深色保持 `#0F1315`；修改前浅色采样为 `#F1F5F4`（测试失败），修改后通过。
- `CGO_ENABLED=0 go test -count=1 ./internal/ui/pages/queuepage/...`、`CGO_ENABLED=0 go build ./...` 通过；`gofmt` 与 `git diff --check` 无差异。未升版、未 push、未发布。
