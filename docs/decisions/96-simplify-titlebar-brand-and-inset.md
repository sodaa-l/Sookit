# 决策 96. 顶栏精简为 Sookit 品牌标志并增加左侧留白

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-20　来源：用户反馈“title bar 去掉‘音视频工具箱’和版本号，同时 logo 不要贴着左侧，要留点空间”。

## 决策

1. **顶栏只保留原版 logo 与 Sookit 字标**：shell.titleBar 移除竖分隔线、“音视频工具箱”说明文字和版本号文本（包括“· build.YYMMDD.rev”）；仍使用内嵌原版 96px Sookit 标志以 24 DIP 圆角 6 显示，后接 14 DIP 粗体 Sookit，间距 8 DIP。顶栏高度、背景 Surface、底部 1 DIP 分隔线、DragWindow 拖动/双击最大化、右侧 b.Right 系统按钮占位、亮暗主题与强调色同步均不变。
2. **左侧增加固定 16 DIP 留白**：新增 titleBarLeadingInset = 16；左内边距从 b.Left 改为 b.Left + titleBarLeadingInset，右侧仍只预留 b.Right。Windows 上 b.Left 为 0 时 logo 左缘从 16 DIP 开始，不贴窗口左边；若系统返回左侧占位则在其上继续叠加。标题栏总高度仍为 max(44, b.Height)，logo 在 44 DIP 顶栏内垂直居中。
3. **移除失效的 Host.Version 注入**：版本不再渲染在顶栏，删除 shell.Host.Version 字段及 desktop.setup 对其的赋值；版本号仍由 main.appVersion、设置页“关于”、窗口标题与更新检查使用，三处版本同步规则不变。
4. **可测试稳定标记**：logo 设置无障碍标签“Sookit 图标”与 Key titlebar-logo，字标设置 Key titlebar-title；用于无头几何断言与后续自动化定位。字号仍满足 13 DIP 下限（顶栏字标 14 DIP）。

## 验证

- internal/ui/shell/shell_test.go 新增 TestTitleBarShowsBrandOnlyWithLeadingInset（1000×700 挂载）：断言“Sookit 图标”存在且 X ≥ 16 DIP、logo 在 44 DIP 顶栏内、“Sookit”字标在 logo 右侧并留出间距；遍历可见文本确认不再出现“音视频工具箱”、build. 版本串或“·”分隔文本；cleanShellTester 无未跟踪读取/静态副作用。
- shell 包全量测试（含导航状态保留、Badge、滚动区域、挂载前投递等）通过；全量 CGO_ENABLED=0 go test -count=1 ./...、go vet ./...、go tool mygo vet ./... 通过；同日版本递增为 build.261220.11 / 261220.11，Release 重新打包。
