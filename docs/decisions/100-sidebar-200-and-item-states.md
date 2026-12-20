# 决策 100. 侧栏 200 DIP、导航项状态样式与失焦灰化

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-20　来源：用户依次要求侧栏宽度减三分之一再改 200 DIP；导航项固定 34 DIP、选中统一 SurfacePressed、文字普通色、图标恒强调色、悬停 120ms 过渡；已选中项悬停不变色；窗口失焦时选中底色也灰化。
> 关联：布局来源仍见决策 97；材质/主区规则见决策 98。本决策更新当前侧栏宽度与导航项表面状态，不重建发布包、不递增版本。

## 侧栏宽度

- 当前 `internal/ui/shell/shell.go` 中 `sidebarWidth float32 = 200`（此前曾短暂改为 250×2/3≈166.67，最终以用户指定的 200 DIP 为准）；`sidebar()` 的 Column 使用 `s.Width(sidebarWidth)`。`ui.Sidebar` 内置 padding 10，导航项实测占 179 DIP 宽（右侧 1 DIP 侧栏边线），高度固定 34 DIP。
- 用户说小改不跑测试/不构建时仍同步更新了测试坐标；本次按钮状态改造运行了测试，但未构建发布包，版本仍为 .13（dist 为之前构建产物）。

## 导航项样式（sidebarItem）

- 仍用 MyGo 内置 `ui.SidebarItem` 保留树语义、键盘导航与 Current 信号选择；传 nil 图标并加 `.Label(p.Title)`。内置 chosen 状态在 Sidebar 有焦点时会用 `Accent` 底 + `AccentText` 字且图标变 `AccentText`，不符合本设计：在 `ui.SidebarItem` 之后追加的样式覆盖其背景/文字色，图标改为自己绘制。
  * 高度 `s.Height(34)` 固定；`s.Padding(0, 8, 0, 32)`，内容起点保持原布局（左 8 + 图标 16 + 间距 8）；文字仍为内置 Text（14 DIP/Regular，单行）。
  * 图标：`ui.Icon(p.Icon)` Key `nav-icon-<ID>`，绝对定位 `Left(8), Top(9)`、16×16，`TextColor(s.Palette.Accent)`；不随选中/焦点切换为白色。窗口失焦时 MyGo 自动把 Accent 调色板解析为 InactiveAccent（#71717a 灰），图标随其他强调控件一起变灰。
  * 文字：`s.TextColor(s.Palette.Text)`，选中/焦点/悬停均保持普通文字色。
  * 选中背景：选中时用 `s.Palette.SurfacePressed`，不再区分焦点。`TestSidebarItemLookAndHoverTransition` 验证点击使 Sidebar 获得焦点后仍是 `rgba(220,237,232,255)`（薄荷绿浅色 SurfacePressed），文字深色像素与强调色图标像素仍存在。
  * 悬停：原 MyGo 状态样式 Hover 是常量且状态样式总是盖在基础绑定上，无法按 selected 条件选色。因此 `item.Style(s.Hover())` 清掉内置 hover 层，用每项的 `hovered := ui.NewSignal(false)` + `item.OnHover(in => hovered.Set(in))` 驱动一个 `s.Background(func() s.Color)` 绑定：选中 → SurfacePressed（悬停也不变）；未选中悬停 → SurfaceHover；否则 Transparent。加 `ui.Animate(&ui.Transition{Animation: ui.Animation{Duration:120*time.Millisecond}, Colors:true})`（包级 `sidebarHoverTransition`），未选中项从白到 #EFF6F4 在 16ms/56ms 时仍为中间色、约 120ms 后到位；选中项悬停 200ms 后仍精确为 SurfacePressed。
- **窗口失焦**：`windowActive := ui.Current().WindowActive()`，背景绑定在选中且 !windowActive.Get() 时返回 `inactiveSidebarPressed = s.LightDark(s.Hex("#DDDDE1"), s.Hex("#3C3C41"))`。这两个是 MyGo 中性 pressed 灰（与默认主题 SurfacePressed 一致），既对齐“其他强调控件失焦变灰”的语义，又避免若直接用 #71717a 让灰图标落在同色底上不可见。`Tester.SetWindowActive(false)` 验证薄荷绿与道奇蓝的选中行 200ms 后都变为浅灰 #DDDDE1，重新激活后 200ms 恢复对应强调色-tinted SurfacePressed。未选中项悬停不受失焦条件影响（悬停是独立状态）。

## SurfacePressed 随强调色取色（internal/ui/kit/theme.go）

- 新增常量 `dodgeBlueSurfacePressedLight = "#D2ECFF"`、`dodgeBlueSurfacePressedDark = "#123C59"`；`themed` 解析出 `a := accentColor` 后以 `a == s.Hex(AccentDodgeBlue)` 判断，道奇蓝时替换 `t.SurfacePressed`；薄荷绿保持 `#DCEDE8`（浅）/ `#1D3A35`（深）。
- 选择：`#D2ECFF`（210,236,255）与 `#123C59`（18,60,89）分别是道奇蓝同色相的浅/深 pressed 表面，亮度与薄荷版本接近且 B>G>R；不影响 Accent、AccentHover/AccentPressed、其他 Surface 控件。`TestSurfacePressedFollowsAccentHue` 验证 Mint 原值、DodgeBlue 新值及色相方向。

## 验证与范围

- 新增 `internal/ui/shell/sidebar_style_test.go` 的 `TestSidebarItemLookAndHoverTransition`（像素断言）、`internal/ui/kit/kit_test.go` 的 `TestSurfacePressedFollowsAccentHue`。覆盖：固定 34 DIP 高；选中背景在焦点前后一致；选中/焦点后文字仍深色普通色、图标仍有对应 Accent 像素；已选中悬停 200ms 不变色；未选中悬停 16/56ms 为中间色并在 150ms 后到达 SurfaceHover；窗口失焦 → 中性灰 #DDDDE1，重新激活恢复；道奇蓝选中的 #D2ECFF 与失焦灰。
- 全量 `CGO_ENABLED=0 go test -count=1 ./...`（24 个包）通过；`CGO_ENABLED=0 go vet ./...`、`go tool mygo vet ./...` 无输出。未运行发布构建、未生成新安装包/zip（dist 仍为之前的 .13 构建）。
