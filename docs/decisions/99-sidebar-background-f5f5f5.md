# 决策 99. 侧栏浅色背景改为 #F5F5F5

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-20　来源：用户“侧栏 background改为#F5F5F5，小改动不用构建包了”。
> 关联：仅取代决策 98 中“浅色侧栏 #FFFFFF”的颜色值；主区/顶部条 Vibrancy、回退 #F3F3F3、布局与拖动规则全部不变。

## 决策

- 在 shell 中新增包级颜色 `sidebarBackground = s.LightDark(s.Hex("#F5F5F5"), s.Hex("#181E21"))`，sidebar 的 Column 改为静态 `s.Background(sidebarBackground)`；不再使用 `Palette.Surface` 作为侧栏底色（避免改到其他所有 Surface 控件）。
- 浅色侧栏为不透明 `#F5F5F5`（RGB 245,245,245），不参与 Vibrancy；深色外观继续使用 `#181E21`，保证现有浅色文字/图标的对比度。侧栏拖动手势、品牌与分隔线均保持原样。
- 用户明确本次为小改动、不构建发布包：不运行发布构建，不生成 .14 便携目录/zip/安装器；`dist/Sookit-261220.13-*` 与 `dist/Sookit-Setup-261220.13.exe` 保留为上一已构建版本（其中仍是 #FFFFFF）。源码版本三处同步升为 `build.261220.14` / `261220.14`，仅用于标识源码变化。

## 验证

- shell 像素测试改名 `TestSidebarNeutralGrayMainVibrancyAndFallback`：无 Vibrancy 浅色时侧栏 (220,420)=rgba(245,245,245,255)，主区 (900,600) 与顶部条 (900,20)=rgba(243,243,243,255)；`SetVibrancy(true)` 后侧栏仍为 rgba(245,245,245,255)，主区与顶部条透明；关闭材质后侧栏仍 #F5F5F5、主区/顶部条回 #F3F3F3；深色无材质时侧栏仍 #181E21、主区/顶部条 #0F1315，不受本次改动影响。
- 全量 CGO_ENABLED=0 go test -count=1 ./...（24 个包）通过；CGO_ENABLED=0 go vet ./...、go tool mygo vet ./... 无输出。未运行发布构建，按用户要求不生成 .14 发布包。
