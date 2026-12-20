# MyGo UI 速查手册（v1.0.0-beta.14 核实版）

> 依据：`D:\project\_ref\mygo` 的 `docs/ui/*.md`（views/layout/styling/testing/windows 及控件专页）、`docs/windows.md`、`docs/app.md`、`docs/menus.md`、`docs/native.md`、`docs/cli.md`，以及 `examples/counter-native/*`、`examples/gallery/*`。
> 注意：`examples/todo` 是 Web 前端（`URL: "/"`）示例，**不是** native UI 示例；native UI 以 `examples/gallery`、`examples/counter-native` 为准。

```go
import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)
```

---

## 1. 视图与信号

### 1.1 视图与组件
- `ui.View(view func()) *Content` 交给 `WindowOptions.Content`。`Content` 可被多个窗口共用：每个窗口各跑一次 view，各有一份元素与视图内信号。
- **view 只在窗口打开时运行一次**；之后只有绑定（读信号并重设属性）会重跑。
- 组件就是普通函数（无 context 参数），直接调用；`ui.Column()/Row()/Box()/Text()/...` 构造元素并挂到当前父节点。`el.Children(func() { ... })` 立即执行一次，把内容追加到元素末尾（按钮上则跟在 label 后；给按钮空 label 可全自定义内容）。
- 元素可存入变量或 `Ref`；在 goroutine/handler 中直接调用 `ui.*` 造元素会 panic。

```go
// 组件：直接调用即可
func field(label string, value *ui.Signal[string]) {
	ui.Column().Style(s.Gap(4)).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.TextInput(value).Label(label)
	})
}

func view() {
	name := ui.NewSignal("")
	ui.Column().Style(s.Padding(16), s.Gap(8)).Children(func() {
		field("Name", name)
		ui.Textf("Hello, %s", name) // 绑定：随 name 更新
	})
}
```

### 1.2 信号与派生值
| API | 说明 |
|---|---|
| `ui.NewSignal[T comparable](v T) *ui.Signal[T]` | 值相等（==）才唤醒；slice/map 用 `NewSignalFunc` |
| `ui.NewSignalFunc[T any](v T, equal func(a, b T) bool) *ui.Signal[T]` | equal 为 nil 则每次 Set 都唤醒；slice 用 `slices.Equal` |
| `sig.Get() T` / `Peek() T` | Get 在绑定/effect 中会订阅；Peek 只读一次不订阅 |
| `sig.Set(v)` / `Update(func(T) T)` | 修改值（只在主线程 handler、Watch 的 apply 中调用） |
| `ui.NewMemo[T comparable](fn func() T) *Memo[T]` | 记忆派生值；值变化才唤醒读者 |
| `ui.NewMemoFunc[T any](fn func() T, equal func(a, b T) bool) *Memo[T]` | 非可比较类型（如 slice）用 |
| `ui.Effect(func())` | 立即执行并订阅读到的信号；**不得写信号**；重跑/销毁时自动跑其内注册的 OnCleanup |
| `ui.Watch[T comparable](compute func() T, apply func(v, prev T))` | 读时跟踪、apply 时不跟踪；apply 可写信号 |
| `ui.WatchFunc[T any](compute, apply, equal)` | 同上，自定义相等 |
| `ui.OnCleanup(func())` | 组件/Show 分支/For 行销毁或 effect 重跑前调用 |
| `ui.Untrack[T any](fn func() T) T` | 在绑定/effect 内读信号但不订阅 |

```go
count := ui.NewSignal(0)
count.Set(5)
count.Update(func(n int) int { return n + 1 })

tags := ui.NewSignalFunc([]string{"go"}, slices.Equal)

// 记住上次保存的草稿（apply 可写信号）
draft := ui.NewSignal("")
ui.Watch(draft.Get, func(text, prev string) {
	if text != prev { saveDraft(text) }
})

// Effect 内资源清理
ui.Effect(func() {
	q := query.Get()
	cancel := search(q)
	ui.OnCleanup(cancel)
})
```

- Memo 属于创建它的组件，随组件销毁；**不要跨视图共享 memo**（会读到旧值）。跨视图共享的是 Signal；模型自己的派生值在视图外创建。
- `ui.NewStore(Model{})` / `ui.ForStore(todos, key, func(t *ui.Store[Todo]) { ... })` 可保持行状态与焦点（详见 data.md）。
- `ui.NewSelector(sig)` / `ui.NewSet(...)` 用于大量行的选择态优化（可选）。

### 1.3 动态结构
```go
ui.Show(loggedIn, func() {
	ui.Textf("Signed in as %s", user)
}, func() {
	ui.Button("Sign in").OnClick(signIn)
})

ui.For(files, func(f File) string { return f.Path }, func(f File) {
	ui.Text(f.Name)
})

ui.Dynamic(func() {
	switch status.Get() {
	case "loading":
		ui.Text("Loading…")
	case "error":
		ui.Text("Could not load").Style(s.TextColor(s.Palette.Danger))
	default:
		ui.Text("Ready")
	}
})

ui.DynamicOn(page.Get, func(p Page) { /* 仅在 key 变化时重建 */ })
```
- `ui.For` 的回调只有 item 一个参数（无 index）；同一 key 下 item 变了会整行重建；行内独立状态请放信号或使用 `ui.ForStore`。
- `ui.Dynamic` 读到的**所有**信号变化都会整体重建；尽量小，或读一次用 `Peek`。
- `ui.DynamicOn(key func() K, fn func(K))` 只在 key 变化时重建（fn 内读信号需用 Peek 或绑定）。

### 1.4 从 goroutine 更新
```go
c := ui.Current() // 必须在启动 goroutine 之前取
items := ui.NewSignalFunc([]Item(nil), nil)
go func() {
	got, err := fetchItems()
	c.Post(func() {
		if err == nil { items.Set(got) }
	})
}()
```
- 视图外（没有 Context）用 `win.Update(func() { ... })`（`func (w *Window) Update(fn func())`）。
- `c.After(d time.Duration, fn func()) (cancel func())` 在主线程时钟上延时执行。
- `ui.Flush()` 可在 handler 内提前应用挂起的写入。

---

## 2. 布局与样式

```go
var card = s.Of(
	s.Padding(18), s.Gap(12), s.Radius(10),
	s.Background(s.Palette.Background),
	s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, 0.06)}),
)

ui.Row().Style(s.Gap(8), s.Padding(12)).Children(func() {
	ui.Icon(folder)
	ui.Text("Documents").Style(s.Grow(1))
	ui.Text("12 items").Style(s.TextColor(s.Palette.TextMuted))
})
```
- `.Style(...)` 接受若干 `s.Attr`（`s.Of(...)` 打包）；后写覆盖先写。属性未设则保留控件/布局默认。
- 每个属性都接受：值，或 `func() T` / `*ui.Signal[T]` / `*ui.Memo[T]`（绑定）。`s.Dynamic(func() s.Attr { ... })`、`s.When(cond, attrs...)`。

### 2.1 容器与尺寸
| 项 | 真实 API |
|---|---|
| 容器 | `ui.Column()`（=竖向，默认 Align Stretch）、`ui.Row()`（横向，默认 Align Center）、`ui.Box()`（=Column）、`ui.Spacer()`、`ui.Divider()`、`ui.ScrollView()` |
| 长度 | `s.Width(s.Length)`、`s.Height`、`s.MinWidth`、`s.MaxWidth`、`s.MinHeight`、`s.MaxHeight`；值：数字(DIP)、`s.Fill`(100%)、`s.Auto`、`s.Percent(50)`、`s.Px(n)`、`s.Offset(-6)` |
| 伸缩 | `s.Grow(float32)`、`s.Basis(s.Length)`、`s.Shrink(float32)`、`s.NoShrink(true)`、`s.AspectRatio(r)` |
| 间距 | `s.Padding(12)` 或 `s.Padding(8, 16)` 或 `s.Padding(s.Pad(8,12,8,16))`；`s.Gap(8)`、`s.GapX`、`s.GapY`、`s.Margin(...)`、`s.AutoMargin` |
| 对齐 | `s.Align(s.Center)`、`s.Justify(s.SpaceBetween)`、`s.AlignSelf(...)`；取值：`s.Start`、`s.Center`、`s.End`、`s.Stretch`、`s.Baseline`；Justify 另有 `s.SpaceBetween`、`s.SpaceAround`、`s.SpaceEvenly` |
| 方向/换行 | `s.Direction(s.Horizontal)`、`s.Direction(s.Vertical)`、`s.Reverse(true)`、`s.Wrap(true)`、`s.WrapReverse(true)` |
| 边框/圆角 | `s.Radius(10)` 或 `s.Radius(tl,tr,br,bl)`；`s.BorderWidth(1)` 或四边；`s.BorderColor(...)`、`s.BorderStyle(s.Dashed)` |
| 背景 | `s.Background(s.Color)`；渐变 `ui.GradientFill(...)`；`s.Opacity(0.5)` |
| 溢出/定位 | `s.Overflow(s.Scroll / s.ScrollX / s.ScrollBoth / s.Clip)`；`s.Position(s.Absolute / s.Sticky)` + `s.Top/Right/Bottom/Left`、`s.ZIndex(n)`；`Element.Hidden(func() bool)` |
| 文字 | `s.FontSize(14)`、`s.FontWeight(s.Bold)`（`s.Thin`100,`s.Light`300,`s.Regular`400,`s.Medium`500,`s.Semibold`600,`s.Bold`700,`s.Black`900）、`s.TextColor(...)`、`s.LineHeight(1.25)`、`s.TextAlign(s.Center)`、`s.Italic(true)`、`s.Underline(true)`、`s.Strikethrough(true)` |
| 截断 | `s.SingleLine(true)`（单行+…，行内可被压到 0 宽）、`s.MaxLines(2)`（多行+…）、`s.Ellipsis("...")`（自定义省略符）、`s.NoWrap(true)`（不换行但**不截断**）、`s.BreakAll(true)`（任意字素处断行，长路径/CJK 用） |

```go
// 动态样式
ui.Box().Style(s.Dynamic(func() s.Attr {
	if online.Get() {
		return s.Of(dot, s.Background(s.Palette.Success))
	}
	return dot
}))
// 条件样式
ui.Text(title).Style(titleStyle, s.When(t.Done, struck))
// 响应式宽度
ui.Box().Style(s.Width(func() s.Length { return s.Px(w.Get()) }))
```

### 2.2 颜色与主题
- 调色板（20 个，均通过 `s.Palette.X` 读取）：`Background`, `Surface`, `SurfaceHover`, `SurfacePressed`, `Border`, `BorderStrong`, `Text`, `TextMuted`, `Accent`, `AccentHover`, `AccentPressed`, `AccentText`, `Danger`, `Warning`, `Success`, `Selection`, `Focus`, `Scrollbar`, `Inverse`, `InverseText`。
- 造色：`s.Hex("#2563eb")`、`s.RGB(r,g,b)`、`s.RGBA(r,g,b,a)`、`s.Transparent`、`s.LightDark(light, dark)`（自适应对）；`col.Alpha(a)`、`col.Mix(other, t)`、`col.Over(base)`。
- **可以改主题色**（不是只能跟随系统）：

```go
c := ui.Current()
t := *ui.LightTheme()
t.Accent = s.Hex("#7c3aed")
t.AccentHover = s.Hex("#6d28d9")
t.AccentPressed = s.Hex("#5b21b6")
t.Radius = 8
c.SetTheme(&t) // 锁定；c.SetTheme(nil) 恢复跟随系统
```
- 简写：`c.SetTheme(ui.LightTheme().WithAccent(s.Hex("#7c3aed")))`；成对：`c.SetThemes(light, dark)`；跟随系统偏好：`brand.WithPreferences(c.Preferences())`。
- `ui.Theme` 字段：`Dark`、20 个调色板色（`Accent` 等同名）、`Radius`、`FontSize`、`Font`、`Spacing`、`FocusRingWidth`、`FocusRingOffset`、`ScrollbarWidth`、`ScrollbarStyle`、`TooltipDelay`、`TooltipWarm`。`t.Space(n)`（n×Spacing，默认 4 DIP）、`t.Rem(n)`（n×FontSize）。
- 局部主题：`ui.Themed(t).Children(func(){ ... })`；`c.Theme()` 返回当前 `*ui.Theme`。
- 不要直接改 `s.Palette`；改主题走 `Theme` 副本 + `c.SetTheme` / `WithAccent`。

---

## 3. 控件

| 控件 | 构造与常用方法（均已核实） |
|---|---|
| 单行输入 | `ui.TextInput(sig *ui.Signal[string]) *ui.TextInputElement`：`.Placeholder("..."), .OnSubmit(func()), .Label("..."), .ReadOnly(v), .Disabled(v), .Style(...), .Ref(&el)` |
| 多行输入 | `ui.TextArea(sig *ui.Signal[string]) *ui.TextAreaElement`：同上；`.Lines(min, max)` 自适应行高；`OnSubmit` 在 Cmd/Ctrl+Enter 触发；另有 `ui.TextAreaBuffer(*ui.TextBuffer)` |
| 按钮 | `ui.Button(label)`、`ui.PrimaryButton(label)`（label 可为 string 或 `func() string`，返回 `ui.Element`）：`.OnClick(func()), .Disabled(func() bool), .Label("Increment"), .Key("id"), .Tooltip("..."), .Style(...)`；空 label + `.Children(...)` 自定义图标+文字 |
| 复选/开关 | `ui.Checkbox(sig *ui.Signal[bool], "label")`（`.OnChange(func())`）；`ui.Switch(sig *ui.Signal[bool], "label")`；三态 `ui.CheckboxState(*ui.Signal[ui.CheckState], "label")` |
| 下拉 | `ui.Select(sig *ui.Signal[string], options []string)`（options 可为 `*ui.Signal[[]string]`/`*ui.Memo`/`func() []string`）：`.Label("Plan")`；带名值 `ui.SelectNamed(sig, values, func(v) string)`；多选 `ui.MultiSelect(*ui.Signal[[]string], []string).Label(...).Placeholder(...)` |
| 分段控件 | `ui.Segmented(sel *ui.Signal[int], "List", "Grid").Label("View")` 返回 `*ui.ChoiceElement`：`.FillEqually(), .Choice(i).Disabled(func() bool)`；配合 `ui.TabPanels(sel, pane0, pane1, ...)` |
| 标签页 | `ui.Tabs(sel *ui.Signal[int], "General", "Appearance")` + `ui.TabPanels(sel, generalPane, appearancePane)`；`Tabs(...).Choice(i).Disabled(...)`；无外观 `ui.TabsBase(sel)` |
| 侧栏 | `ui.Sidebar(sel *ui.Signal[string], func(){ ... }).Label("Mailboxes").Style(s.Width(220))`；`ui.SidebarSection(title, open *ui.Signal[bool], func(){...})`（open 为 nil 则常开）；`ui.SidebarItem(id string, icon *ui.SVG, label)`（icon 可为 nil；追加尾部用 `.Children`，如 Badge）；`ui.SidebarSectionWith(title, open, ui.SidebarSectionOptions{Action: &ui.SidebarAction{Icon: plusIcon, Label: "New", OnClick: fn}}, fn)` |
| 图片 | `ui.Image(src)`（`*ui.Bitmap`、`*ui.SVG` 或绑定）：`.Fit(ui.Contain / ui.Cover), .ObjectPosition(x, y)`；`ui.DecodeBitmap(pngBytes) (*ui.Bitmap, error)`；`ui.NewBitmap(image.Image)`；**在视图外解析一次**（`//go:embed` + 包级变量） |
| 图标 | `var save = ui.MustParseSVG(saveSVG)` → `ui.Icon(save)`；颜色随 `s.TextColor(...)`，大小随 `s.Width(24), s.Height(24)` 或字号 |
| 进度/加载 | `ui.ProgressBar(v float64 或 func() float64 或 signal).Label("Uploading")`：0..1，负数=不确定进度，NaN=空；`ui.Spinner().Label("Loading")` |
| 徽标 | `ui.Badge("New")` 或 `ui.Badge(func() string { ... })`；样式 `s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText)` |
| 折叠 | `ui.Collapsible("Advanced", open *ui.Signal[bool], func(){ ... })`（关闭时销毁内容）；自定义 `ui.CollapsibleBase(open)` |
| 卡片 | **没有 `ui.Card`**；用 `ui.Column().Style(s.Padding(16), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))` 自搭 |
| 虚拟列表 | `ui.List(items, func(f File) int { return f.ID }, func(f File, r ui.ListRow) { ... }).Select(chosen).RowLabel(...).OnActivate(openFile).Label("Files").Style(s.Grow(1))`；`.RowHeight(h)`、`.EstimatedRowHeight(h)`、`.Overscan(n)`、`.RowStyle(attr)`；items 可为 slice/信号/memo/函数；`r.Index()`, `r.Selected()`, `r.Element()` |
| 表格 | 见下（虚拟化，行只造可见的） |

```go
// 表格：items, key, []ui.TableColumn, cell(item, col)
cols := []ui.TableColumn{
	{Title: "Name", Sortable: true, MinWidth: 140},
	{Title: "Kind", Width: 140, Sortable: true},
	{Title: "Size", Width: 90, Align: s.End, Sortable: true},
}
order := ui.NewSignal(ui.SortOrder{Column: "Name"})
chosen := ui.NewSignal(0)
sorted := ui.NewMemoFunc(func() []File {
	return sortFiles(files.Get(), order.Get())
}, nil)

ui.Table(sorted, func(f File) int { return f.ID }, cols, func(f File, col int) {
	switch col {
	case 0:
		ui.Text(f.Name).Style(s.NoWrap(true))
	case 1:
		ui.Text(f.Kind).Style(s.NoWrap(true))
	case 2:
		ui.Text(f.Size)
	}
}).Sort(order).Select(chosen).RowLabel(func(f File) string { return f.Name }).
	OnActivate(openFile).Label("Files")
```
- `ui.TableColumn` 字段：`Title`, `ID`, `Width`, `MinWidth`, `MaxWidth`, `Align`, `Sortable`, `Fixed`, `Frozen`, `RowHeader`。`Width: 0` 表示共享剩余宽度（每列至少 60 DIP 或 MinWidth）。
- `ui.List`/`ui.Table` 需**高度有界的父容器**（`s.Grow(1)` 或 `s.Height(...)`）；**不要放进 `ScrollView`**（会展开到全部行，最多 4096）。

---

## 4. 反馈与覆盖层

```go
c := ui.Current()

// Toast（4 秒；带动作 8 秒）
ui.Button("Save").OnClick(func() { c.Toast("Saved") })
ui.Button("Delete").OnClick(func() {
	c.ToastAction("Note deleted", "Undo", func() { restore() })
})

// 常驻/自定义 Toast
id := c.AddToast(ui.Toast{
	Title: "Uploading", Description: "report.pdf",
	Timeout: -1, // 负数=直到手动关闭
})
c.CloseToast(id) // c.CloseToast("") 关闭全部

// 常驻错误条（没有 InfoBar / ui.Card）
ui.Show(func() bool { return errMsg.Get() != "" }, func() {
	ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(8), s.Align(s.Center),
		s.Background(s.Palette.Danger)).Children(func() {
		ui.Textf("%s", errMsg).Style(s.TextColor(s.Palette.AccentText), s.Grow(1))
		ui.Button("Dismiss").OnClick(func() { errMsg.Set("") })
	})
})
```
- `ui.Toast` 字段：`ID`, `Title`, `Description`, `Type`（`"error"` 用 Danger 底色）, `Timeout`, `Action`, `OnAction`, `OnClose`。`ui.ToastViewport(func(v ui.Element){...})` 可改位置；`c.AddToast` 最多同时 3 条。
- **AlertDialog**：
```go
asking := ui.NewSignal(false)
ui.Button("Move to Trash").OnClick(func() { asking.Set(true) })
ui.AlertDialog(asking, "Move “Notes” to the Trash?", "You can put it back from the Trash.",
	ui.AlertButton{Label: "Cancel"},
	ui.AlertButton{Label: "Move to Trash", Destructive: true, OnClick: trash},
)
```
  - `ui.AlertDialog(open *ui.Signal[bool], title, message, buttons ...ui.AlertButton)`；`AlertButton{Label string; Destructive bool; OnClick func()}`。点击按钮自动关闭并执行 OnClick；Escape 关闭但不选；点外面无效；最后一个非 Destructive 按钮是默认/聚焦/Enter 触发。
- **Dialog**：`ui.Dialog(open *ui.Signal[bool], func(panel ui.Element) { ... })`；点外面或 Escape 会 `open.Set(false)`；每次打开重新构建内容；`panel.Style(...)`、`panel.Label("Rename")`；`ui.DialogFor(sig *ui.Signal[*Contact], func(c *Contact, panel ui.Element){...})` 按非零值显示。关闭后焦点归还。
- **Popover / 菜单**：
```go
open := ui.NewSignal(false)
more := ui.Button("More ▾").OnClick(func() { open.Set(!open.Peek()) })
ui.Popover(more, open, func(panel ui.Element) {
	ui.Button("Rename").OnClick(func() { open.Set(false) })
})

ui.MenuButton("Sort by", func(m *ui.Menu) {
	m.Item("Name").Checked(true).OnClick(func() { sortBy.Set("Name") })
	m.Separator()
	m.Item("Date").Disabled(false).OnClick(func() { sortBy.Set("Date") })
})
```
  - `ui.Popover(anchor ui.Element, open *ui.Signal[bool], fn func(panel ui.Element))`；`ui.MenuButton(label string, build func(m *ui.Menu))`；`ui.PopoverMenuButton(label, build)`；菜单项 API：`m.Item(label).OnClick(fn).Checked(bool).Disabled(bool).Shortcut(...)`，`m.Separator()`。
  - `Element.ContextMenu(func(m *ui.Menu) { ... })` 挂右键菜单。
- **没有 `ui.InfoBar`**：常驻提示/错误条用 `ui.Show` + 自绘 `ui.Row`，或用 `c.AddToast(ui.Toast{Type:"error", Timeout:-1})`。

---

## 5. 窗口、应用、托盘、通知

```go
func main() {
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "Notes", Width: 900, Height: 600,
			MinWidth: 600, MinHeight: 400,
			StateKey: "main",
			Content:  ui.View(app.view),
		})
		win.OnClosed(func() { log.Println("closed") })
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
```
- `mygo.WindowOptions` 常用字段：`Title`, `Width`, `Height`, `X`, `Y`, `MinWidth`, `MinHeight`, `MaxWidth`, `MaxHeight`, `StateKey`, `Hidden`, `Frameless`, `TitleBarStyle`, `BackgroundColor`, `Content`, `URL`（页面）。零值 = 800×600 居中、可见、可缩放。`StateKey` 记住位置/大小/最大化。**view 在 `NewWindow` 返回后主线程运行一次**，可安全引用保存的 `*mygo.Window`。
- **关闭拦截**：
```go
win.OnClose(func(e *mygo.CloseEvent) {
	if !doc.Dirty() { return }
	e.PreventDefault()
	go func() {
		res, _ := mygo.Dialog.Message(mygo.MessageOptions{
			Parent: win, Type: mygo.MessageQuestion,
			Message: "Save changes before closing?",
			Buttons: []string{"Save", "Don't Save", "Cancel"},
		})
		switch res.Button {
		case 0:
			doc.Save()
			win.Destroy()
		case 1:
			win.Destroy()
		}
	}()
})
```
  - `e.PreventDefault()`（不是 `e.Prevent`）；`e.Quitting` 表示应用正在退出。`win.Close()` 会先问 OnClose；`win.Destroy()` 立即关闭。`win.OnClosed(func())`。
- **应用钩子**（均返回取消订阅函数）：
  - `mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) { e.PreventDefault() })` — 退出开始、窗口关闭前；`e.SessionEnding` 为系统结束会话时不可取消。
  - `mygo.App.OnWillQuit(func(e *mygo.QuitEvent))`；`mygo.App.OnQuitCanceled(func())`；`mygo.App.OnQuit(func())`（无参，事件循环停止、Run 返回前）。
  - `mygo.App.OnWindowAllClosed(func())`（默认最后一个窗口关闭即退出；传空函数可阻止并常驻）、`OnActivate(func(hasVisibleWindows bool))`、`OnReady(func())`、`mygo.App.WhenReady(func())`。
- **菜单**（字段是 `Click`，不是 `OnClick`）：
```go
menu := mygo.NewMenu([]*mygo.MenuItem{
	{Role: mygo.RoleAppMenu},
	{Label: "File", Submenu: []*mygo.MenuItem{
		{Label: "New Note", Accelerator: "CmdOrCtrl+N", Click: func(item *mygo.MenuItem, win *mygo.Window) { newNote() }},
		mygo.Separator(),
		{Role: mygo.RoleClose},
	}},
	{Role: mygo.RoleEditMenu},
	{Label: "View", Submenu: []*mygo.MenuItem{
		{ID: "sidebar", Label: "Show Sidebar", Type: mygo.MenuItemCheckbox, Checked: true, Click: toggleSidebar},
	}},
})
mygo.App.SetMenu(menu) // 或 win.SetMenu(menu)
```
  - `MenuItem` 字段：`Label`, `Accelerator`, `Click func(*mygo.MenuItem, *mygo.Window)`, `Role`, `Submenu []*mygo.MenuItem`, `Type`（`mygo.MenuItemNormal / MenuItemCheckbox / MenuItemRadio / MenuItemSeparator / MenuItemSubmenu`）, `Checked`, `Disabled`, `Hidden`, `ToolTip`, `Icon`, `ID`。常用 Role：`RoleQuit`, `RoleClose`, `RoleAppMenu`, `RoleEditMenu`, `RoleWindowMenu`, `RoleToggleDevTools`, `RoleToggleFullScreen`, `RoleCopy`, `RolePaste` 等。
- **托盘**（Icon 是 PNG bytes，理想 16×16 pt / 32×32 px；在 `WhenReady` 后创建）：
```go
//go:embed resources/tray.png
var trayIcon []byte

tray, err := mygo.NewTray(mygo.TrayOptions{
	Icon: trayIcon, IconIsTemplate: true, ToolTip: "Notes",
	Menu: mygo.NewMenu([]*mygo.MenuItem{
		{Label: "Open Notes", Click: func(*mygo.MenuItem, *mygo.Window) { openMainWindow() }},
		mygo.Separator(),
		{Role: mygo.RoleQuit},
	}),
})
_ = tray // 有 Menu 时点击显示菜单；无 Menu 时点击进 OnClick
// tray.OnClick(func(){...}); tray.OnRightClick(func(){...})
// tray.SetIcon(png, template), tray.SetMenu(m), tray.SetToolTip(s), tray.Destroy()
```
  - `TrayOptions` 字段：`ID`, `Icon []byte`, `IconIsTemplate`, `Title`, `MonospacedTitle`, `ToolTip`, `Menu`, `Removable` 等。
- **通知**：
```go
n := mygo.NewNotification(mygo.NotificationOptions{
	Title: "Export finished",
	Body:  "notes.json was saved to Documents.",
	ID:    "export-done", // 可选；相同 ID 替换旧通知
})
n.OnClick(func() { mainWindow().Focus(); n.Close() })
if err := n.Show(); err != nil {
	log.Println(err) // macOS 未授权时 mygo.ErrNotificationsDenied
}
```
  - `NotificationOptions`：`ID`, `Title`, `Subtitle`, `Body`, `Silent`, `Level`, `Group`, `Image []byte`（PNG/JPEG）。`Show() error`、`ShowContext(ctx) error`、`Close()`、`OnClick(func())`；`mygo.NotificationsSupported()`。Windows 以通知区气泡显示。

---

## 6. 测试

```go
func TestCounter(t *testing.T) {
	count := ui.NewSignal(0)
	tt := ui.NewTester(func() {
		ui.Column().Children(func() {
			ui.Textf("%d", count)
			ui.Button("Increment").OnClick(func() {
				count.Update(func(n int) int { return n + 1 })
			})
			ui.TextInput(query).Label("Search").Placeholder("Search")
		})
	}, 320, 240)
	t.Cleanup(tt.Close)

	if err := tt.Click("Increment"); err != nil { t.Fatal(err) }
	tt.Key(0, ui.KeyUp) // Key(mods, key)
	if err := tt.Focus("Search"); err != nil { t.Fatal(err) }
	tt.Type("hello") // 写入当前焦点控件；没有 Fill 方法
	if !tt.HasText("1") || !tt.HasExactText("1") { t.Errorf("%q", tt.Texts()) }
	if tt.Untracked() != nil { t.Error(tt.Untracked()) }
}
```
- 真实方法名：`ui.NewTester(view func(), width, height float32) *Tester`；`ui.NewTesterWith(view, w, h, ui.TesterOptions{Dark: true, Now: ...})`。
- 查找/点击：`tt.Click(s) error`、`tt.ClickAt(p ui.Point)`、`tt.RightClick(s)`、`tt.Hover(s)`、`tt.Focus(s) error`、`tt.Focused(s) bool`、`tt.Find(s)`、`tt.Checked(s) bool`。按 `Label` 或文本查找（**不是**按 Key；Key 是自动化插件用的）。
- 键盘/文本：`tt.Key(mods, key)`、`tt.KeyPress(mods, key)`、`tt.KeyUp/KeyRelease`、`tt.Type(s string)`（提交文本到焦点元素）、`tt.Compose(s, caret)`、`tt.Clipboard()`、`tt.SetClipboard(s)`。
- 断言：`tt.Texts() []string`、`tt.HasText(s)`（子串）、`tt.HasExactText(s)`、`tt.Stats()`、`tt.Untracked() []string`（视图体里被读一次的跟踪值）、`tt.StaticEffects() []string`（首次运行没读任何信号的 Watch/Effect）、`tt.OwnedWrites()`、`tt.StoreWrites()`、`tt.DisposedMemos()`、`tt.Remakes()`、`tt.Announcements()`、`tt.Alerts()`、`tt.Access()`。
- 时间/窗口：`tt.Frame()`、`tt.Advance(d)`（测试**不要 sleep**，用虚拟时钟）、`tt.Resize(w,h)`、`tt.SetDark(true)`、`tt.SetScale(s)`、`tt.Scroll(p, dx, dy)`、`tt.Wheel(...)`、`tt.Drag(from, to)`。并行测试先 `ui.TakeTurn(t)`。
- 控件稳定 Key：`ui.Button("Add").Key("add").OnClick(add)`（`func (el Element) Key(k any) Element`，链式返回 Element）。
- 静态检查：`go tool mygo vet .`（文档写作 `mygo vet [dir]`；先跑 Go vet 再查 native UI 误用：视图体读信号、在视图外造元素、Effect/视图体写信号、goroutine 里 ui.Current、For key 不稳定、s.When/状态里放动态属性等）；`-json` 供 CI/编辑器。

---

## 7. 陷阱清单

1. **view 只运行一次**：在视图体直接 `sig.Get()` 拼字符串只读一次；用绑定 `ui.Textf("%d", sig)`、`ui.Text(func() string {...})`、属性函数、`ui.Show/For/Dynamic`。故意读一次用 `Peek`（开发构建与 `tt.Untracked()` 会报告未跟踪读取）。`c.Theme()/Preferences()/Zoom()/Modifiers()/Direction()` 同理，一次读用 `ui.Untrack(c.Theme)`。
2. **信号写入位置**：只能在事件 handler 与 `Watch` 的 apply 中写；**不能在视图体、Effect、memo/绑定中写**，也不能从 goroutine 直接写（用 `c.Post`/`win.Update`）。Effect 是"只读+副作用"，Watch 才是"响应变化去写另一个信号"。
3. **非可比较值**（slice/map/带 slice 的 struct）不能 `NewSignal`/`NewMemo`，改用 `NewSignalFunc(fn, slices.Equal)`/`NewMemoFunc(fn, eq)`；`NewSignalFunc(v, nil)` 表示每次都唤醒。
4. **Memo 随创建组件销毁**：不要存到模型或跨 `Show/Dynamic/For` 复用；跨视图共享 Signal，在每个视图里各自派生。开发构建会报用已销毁 memo（`tt.DisposedMemos()`）。
5. **在视图外造元素 panic**：goroutine、事件 handler 里不要调 `ui.*` 构造器；元素只由 view/`Children`/`Show`/`For`/`Dynamic` 生成。要改已存在元素用保存的 `ui.Element`（`Ref(&el)`），元素销毁后其方法无操作。
6. **Ref/Focus**：`var in ui.Element; ui.TextInput(q).Ref(&in)`；`in.Focus()`。`Element.Focus(options ...ui.FocusOptions)` 无返回值（不能继续链式调用，文档示例把它放最后）。
7. **For 行是值语义**：同一 key 的 item 变了会整行重建（丢焦点/输入态）；用 `ui.ForStore` 或把独立字段放信号里。key 必须唯一且稳定（不要用 index 或每次新建的指针）。
8. **文字省略与 CJK**：`s.SingleLine(true)` 单行截断加 "…"（可被行压到 0 宽）；`s.MaxLines(n)` 多行截断；`s.Ellipsis("...") ` 换省略符；`s.NoWrap(true)` 只禁换行不截断；长英文/CJK 无空格串用 `s.BreakAll(true)`；`Element.Truncated()` 读是否被截断。`MaxLines` 需有宽度约束才生效。
9. **ScrollView 尺寸**：`ui.ScrollView()` 默认竖向滚动、`s.Overflow(s.Scroll)`，需有界高度或 `s.Grow(1)`（放在有界高度父容器中）。**不要把 `ui.List`/`ui.Table` 放进 ScrollView**（它们自己虚拟化滚动，需 `s.Grow(1)` 或 `s.Height` 的有界父容器，否则在 ScrollView 中最多展开 4096 行）。横向滚动用 `s.Overflow(s.ScrollX/ScrollBoth)`。
10. **Dialog/Alert 的状态信号**：`open` 由外部创建并 `Set(true)`；`Dialog` 内容每次打开重新构建，关闭即销毁；`AlertButton.OnClick` 在按钮关闭后执行；Escape 关闭 Alert 不选按钮，点外面无效；Dialog 点外面关闭。
11. **Toast**：默认 4 秒，`Timeout: -1` 常驻；`Type: "error"` 为错误样式；`CloseToast("")` 全关；最多同时显示 3 条；测试里用 `tt.Advance` 推进计时器。
12. **窗口**：`OnClose` 里用 `e.PreventDefault()`；异步确认后调用 `win.Destroy()` 真正关闭（不要递归 `win.Close()` 否则再次进 OnClose）。view 在 `NewWindow` 返回后才运行。
13. **原生菜单字段是 `Click`**（`func(*mygo.MenuItem, *mygo.Window)`），而 UI 的 `ui.Menu` 项是 `.OnClick(func())`；两套 API 不要混。
14. **Tray 图标必须是 PNG bytes**（`[]byte`，`//go:embed`）；macOS 模板图标用黑色+透明；`NewTray` 在 `WhenReady` 后调用并检查 err。
15. **测试无 `Fill`/`Press`**：输入用 `tt.Focus(label)` + `tt.Type(text)`（或先 `tt.Click(label)`）；键盘用 `tt.Key(mods, key)`。`Press(p, mods)` 是显式坐标按下，不是按键名。测试结束 `t.Cleanup(tt.Close)`，并行先 `ui.TakeTurn(t)`。
16. **Theme 读取**：`c.Theme()` 在视图体读会算未跟踪读取；需要一次性值用 `ui.Untrack(c.Theme)`，或在绑定/Dynamic 中读以跟随主题切换。自定义主题用 `Theme` 副本（`t := *ui.LightTheme()`）后 `c.SetTheme(&t)`，不要改 `s.Palette`。
17. **控件标签**：`ui.Button("−").Label("Decrement")` 的 `Label` 是辅助技术/测试用名称（显示仍是 "−"）；`TextInput` 无 Label 时 Placeholder 兼作可访问名。`tt.Click/HasText` 也能匹配 Label。
18. **动画/计时**：`c.After`、toast 计时用窗口时钟，测试用 `tt.Advance(time.Second)`；`tt.Stats()` 可在操作前后比较 `Made/Painted/Bindings` 做工作预算断言。

---

### 已核实不存在的 API（避免踩空）
- `ui.Card` — 不存在（用样式化 `ui.Column/Row/Box`）。
- `ui.InfoBar` — 不存在（`ui.Show` 自绘错误条，或常驻 error Toast）。
- `ui.Tester.Fill` — 不存在（`Focus` + `Type`）。
- `CloseEvent.Prevent` — 不存在，正确为 `e.PreventDefault()`。
- `MenuItem.OnClick` — 不存在，原生菜单用 `Click` 字段；`ui.Menu` 的 item 才用 `.OnClick`。
- `s.SingleLine` 不是省略号参数，省略符用 `s.Ellipsis(str)`；`s.NoWrap` 不截断。
