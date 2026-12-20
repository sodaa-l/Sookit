# MyGo Native UI 能力速查（v1.0.0-beta.14 源码核实）

> 范围：`github.com/egoist/mygo` v1.0.0-beta.14（D:\project\_ref\mygo，与模块缓存一致）。
> 除特别说明外，导入为 `import ( "github.com/egoist/mygo"; s "github.com/egoist/mygo/style"; "github.com/egoist/mygo/ui" )`。
> 文中主程序/样式/控件代码已用一个临时模块对这版 mygo 实际 `go build` 编译通过（Tester 片段还跑过测试）。
> 依据文件：`docs/ui/*.md`、`ui/*.go`、`style/attrs_gen.go`、`docs/app.md`、`docs/windows.md`、`docs/native.md`、`docs/menus.md`、`docs/configuration.md`、`docs/cli.md`、`docs/plugins/*.md`。

## 目录
1. 最小可运行程序与视图模型　2. 布局与样式　3. 控件清单　4. 窗口、托盘、通知、退出　5. mygo.json 与构建　6. 自动更新　7. glass 插件　8. e2e automation　9. ui.NewTester　10. 最易踩的坑　11. 源码索引

## 1. 视图模型（Signal / Memo / For / Show / Dynamic）

视图是一个 `func()`，窗口打开时**只运行一次**；`Content: ui.View(view)` 接收它（`ui.View(func()) *ui.Content`，`ui/engine.go:31` 附近）。元素只在视图、`Children`、`Show`、`For`、`Dynamic` 的函数里创建；在 handler、goroutine、`init`、包变量里创建元素会 panic。

```go
package main

import (
	"log"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func main() {
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title: "Sookit", Width: 960, Height: 640,
			MinWidth: 720, MinHeight: 480, StateKey: "main",
			Content: ui.View(view),
		})
	})
	if err := mygo.App.Run(); err != nil { log.Fatal(err) }
}

func view() {
	n := ui.NewSignal(0)
	ui.Column().Style(s.Gap(12), s.Padding(24)).Children(func() {
		ui.Textf("%d", n).Style(s.FontSize(32), s.FontWeight(s.Bold))
		ui.PrimaryButton("+").OnClick(func() { n.Update(func(v int) int { return v + 1 }) })
	})
}
```

### 1.1 Signal / Memo 精确签名（`ui/reactive.go:107-126`，实现 `internal/reactive/signal.go`）

```go
func NewSignal[T comparable](v T) *Signal[T]
func NewSignalFunc[T any](v T, equal func(a, b T) bool) *Signal[T] // 切片/映射/含不可比较字段的结构
func NewMemo[T comparable](fn func() T) *Memo[T]
func NewMemoFunc[T any](fn func() T, equal func(a, b T) bool) *Memo[T]
// Signal: Get() T; Peek() T; Set(v T); Update(fn func(T) T)
// 派生值示例：
count := ui.NewSignal(0)
count.Set(5)
count.Update(func(n int) int { return n + 1 })
tags := ui.NewSignalFunc([]string{"go"}, slices.Equal) // nil 表示每次 Set 都唤醒
show := ui.NewMemoFunc(func() int { return len(tags.Get()) }, nil)
```
- `Get` 在视图/绑定中读取会建立依赖；`Peek` 只读一次、不跟踪（handler 里读状态用 `Peek` 更清楚）。
- `Set` 用 `==` 比较，相等就不唤醒。切片要 `NewSignalFunc`，且 `Set` 传**新切片**（不要原地改旧切片后再 Set）。
- **Memo 属于创建它的组件**：组件/Show 分支销毁后 memo 不再更新，不能存到 model 或跨分支复用。共享状态放 `*Signal` 或 `*ui.Store`（`ui.NewStore(Model{})`，`st.Update(func(m *Model))`，`st.Select(func(m *Model) T)`）。
- `ui.NewSignalFunc` 的 `equal` 可传 `slices.Equal`，参数是 `func(a,b T) bool`。
- 其他：`ui.NewSelector(selected)` / `ui.NewSet[K]()` 做细粒度选中跟踪。

### 1.2 绑定规则（最重要）

属性参数类型例如 `StringValue = ~string | func() string | *Signal[string] | *Memo[string] | *Async[string]`（`ui/reactive.go:248`）。传值只设置一次；传信号/memo/函数才跟随。

```go
ui.Text("Inbox")                              // 静态
ui.Text(title)                                // *Signal[string]，跟随
ui.Text(func() string { return fmt.Sprintf("%d unread", n.Get()) })
ui.Textf("%d unread", n)                      // 跟随参数里的信号
ui.Button("Send").Disabled(func() bool { return draft.Get() == "" })
ui.Box().Style(s.Width(func() s.Length { return s.Px(w.Get()) }))
ui.Box().Style(s.Dynamic(func() s.Attr {      // 代码式取属性，变了整块重算
	if online.Get() { return s.Of(dot, s.Background(s.Palette.Success)) }
	return dot
}))
```
- 视图函数体里直接 `count.Get()` / `fmt.Sprintf("%d", count.Get())` 只读一次，界面不会更新 → 用 `ui.Text(count)`、`ui.Textf`、函数绑定或 `.Style(s.Width(w))`。
- `ui.Tester.Untracked()` 会返回这类误读位置；`go tool mygo vet .` 也查。
- 在绑定里写信号会循环/glitch；派生用 `NewMemo`，不要用 Effect 抄信号。

### 1.3 结构：Show / For / Dynamic / DynamicOn

```go
func Show[V BoolValue](cond V, then func(), otherwise ...func())
func For[T any, K comparable, V ListValue[T]](items V, key func(T) K, row func(item T))
func Dynamic(fn func())
func DynamicOn[K comparable](key func() K, fn func(K))
func ForStore[T any, K comparable, V ForStoreValue[T]](items V, key func(T) K, row func(item *Store[T]))

ui.Show(loggedIn, func() { ui.Textf("Signed in as %s", user) }, func() { ui.Button("Sign in") })
ui.For(files, func(f File) int { return f.ID }, func(f File) {
	ui.Row().Style(s.Padding(4, 8)).Children(func() { ui.Text(f.Name) })
})
ui.Dynamic(func() {
	switch status.Get() {
	case "loading": ui.Text("Loading…")
	default:        ui.Text("Ready")
	}
})
ui.DynamicOn(page.Get, func(p Page) { /* 只随 key 重建，读别的用 Peek */ })
```
- 普通 `if`/`for` 只执行一次；动态结构必须用 `ui.Show`/`ui.For`/`ui.Dynamic`。
- `For` 的 key 必须稳定唯一（用 ID，不要用 index/地址/常量）；key 不变但 item 变了（`==` 或 `DeepEqual` 不等）整行重建；要保持行内状态用 `ForStore`/`Store` 或把可变字段放成 `*ui.Signal`。
- `Show`/`Dynamic` 一换就销毁旧元素（含输入、滚动、焦点状态）；`ui.Dynamic` 每读一个信号就可能重建，保持小块；大块用 `DynamicOn`。
- `Element.Hidden(func() bool)` 只隐藏不销毁，保留状态（`ui.Column().Hidden(cond).Children(...)`）；`ui.Show` 会卸载重建。

### 1.4 事件、Shortcut、Effect/Watch、Cleanup

```go
ui.Button("Delete").OnClick(func() { remove(selected.Peek()) })
ui.Shortcut(ui.Cmd, ui.KeyS, func() { save() })   // ui.Cmd 在 Windows=Ctrl；修饰符 Shift/Ctrl/Alt/Super
ui.Shortcut(0, ui.KeyEnter, submit)
ui.Watch(draft.Get, func(text, prev string) { saveDraft(text) }) // apply 里可以 Set 信号
ui.Effect(func() { q := query.Get(); ui.OnCleanup(cancelSearch(q)) }) // Effect 不要写信号
ui.OnCleanup(func() { cancel() })
```
- 事件 `OnClick`、`OnSubmit`、`OnKey(func(ui.KeyEvent) bool)`、`OnHover(func(bool))`、`OnFocus(func(bool))`、`OnPointer`、`OnScroll`、`OnChange`（控件用户改后，不是程序 Set 后）。handler 在主线程、帧间批处理。
- 控件本身编辑值：`ui.TextInput(draft)`、`ui.Checkbox(done, "Done")`、`ui.Switch(on, "Sync")`、`ui.Slider(v,0,1)`；**不要**再给控件挂 OnChange 去“同步”（用绑定/Effect/Watch）。
- `ui.Effect` 读并跟随所有读取；不要在 Effect/绑定/memo 里 Set。`ui.Watch` 的 apply 可以写信号。`ui.Untrack(func() T)` 读而不跟踪。`ui.Flush()` 立刻应用挂起更新。
- 全局快捷键：`ui.Shortcut(mods, key, fn)`；元素级 `el.OnShortcut(mods, key, fn)` / `el.OnKey(...)`；`ui.ShortcutText(ui.Cmd, ui.KeyS)` 显示成平台写法。

### 1.5 goroutine 与 ui.Context

```go
c := ui.Current() // 只能在视图、handler、Effect、timer 里拿
go func() {
	got, err := fetchItems()
	c.Post(func() { if err == nil { items.Set(got) } })
}()
```
- **信号只在主线程写**；goroutine 里不能直接 Set。拿 `c := ui.Current()` 后 `c.Post(fn)`；视图外也可 `win.Update(fn)`（`content.go:192`）。
- 不要在 goroutine 或 `init` 调 `ui.Current()`。
- `c` 是 `*ui.Context`，常用：`c.Post`、`c.Toast(msg)`、`c.ToastAction(msg,label,fn)`、`c.AddToast(ui.Toast{...})` / `c.CloseToast(id)`、`c.After(d, fn)` 返回 cancel、`c.Theme()`/`c.SetTheme(t)`、`c.Size()`（`ui.Reader[ui.Size]`）、`c.WindowActive()`、`c.WindowHidden()`、`c.Scale()`、`c.Zoom()`、`c.SetZoom(z)`、`c.WriteClipboard(s)`、`c.OpenURL(url)`。
- 需要取消的 I/O 在 `ui.OnCleanup(cancel)` 注册；陈旧结果不要写回。

## 2. 布局与样式（package `style` 导入为 `s`）

```go
var page = s.Of(
	s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MaxWidth(1200),
	s.Padding(24), s.Gap(16), s.Align(s.Center), s.Justify(s.SpaceBetween),
	s.Direction(s.Vertical), s.Background(s.Palette.Background),
)
ui.Column().Style(page).Children(func() {
	ui.Text("Title").Style(s.FontSize(22), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text("Name").Style(s.Grow(1))
		ui.TextInput(name).Style(s.Width(240))
	})
})
```

| 用途 | 真实属性（都返回 `s.Attr`） |
|---|---|
| 尺寸/伸缩 | `s.Width/Height/MinWidth/MaxWidth/MinHeight/MaxHeight(s.Length 或数字)`、`s.Grow(float32)`、`s.Shrink(0)`、`s.NoShrink(true)`、`s.Basis(s.Percent(50))`、`s.AspectRatio(16.0/9)` |
| 长度值 | `s.Fill`（100% 父内容框）、`s.Auto`（内容大小，默认）、`s.Percent(50)`、`s.Px(v)`；**没有 `s.Hug`**，用 `s.Auto`。`s.Width(0)`（字面量）是 0 宽；`s.Length` 的零值表示“未设置”，变量请用 `s.Px(0)`/`s.Auto` |
| 间距 | `s.Padding(8)` / `s.Padding(8,16)` / `s.Padding(8,12,8,16)`（上右下左）；`s.Padding(s.Pad(...))`；`s.PaddingTop/Right/Bottom/Left/X/Y`；`s.Margin(...)`、`s.Margin(0,0,0,s.AutoMargin)`；`s.Gap(12)`、`s.GapX`、`s.GapY` |
| 排列 | `s.Direction(s.Vertical|s.Horizontal)`、`s.Align(s.Start|s.Center|s.End|s.Stretch|s.Baseline)`、`s.Justify(s.Start|s.Center|s.End|s.SpaceBetween|s.SpaceAround|s.SpaceEvenly)`、`s.AlignSelf`、`s.Wrap(true)`、`s.Reverse(true)`、`s.Order(n)` |
| 定位/层叠 | `s.Position(s.Absolute)` + `s.Top/Right/Bottom/Left(0)`；`s.Position(s.Sticky)`；`s.ZIndex(int16-ish 数值)`；`s.Attach(...)` |
| 裁剪/滚动 | `s.Overflow(s.Clip|s.ClipX|s.ClipY|s.Scroll|s.ScrollX|s.ScrollBoth)`、`s.Invisible(true)`、`s.Opacity(0.5)`、`s.ClipInset(...)` |
| 文本 | `s.FontSize(14)`、`s.FontWeight(s.Thin|s.Light|s.Regular|s.Medium|s.Semibold|s.Bold|s.Black)`、`s.TextColor(color)`、`s.TextAlign(s.Start|s.Center|s.End)`、`s.Font("Segoe UI, Microsoft YaHei, sans-serif")`、`s.Italic(true)`、`s.LineHeight(1.4)`、`s.LetterSpacing(0)`、`s.NoWrap(true)`、`s.SingleLine(true)`、`s.MaxLines(1)`、`s.Underline(true)` |
| 外观 | `s.Background(color)`、`s.BorderWidth(1)`（也可 `(0,0,1,0)` 上右下左）、`s.BorderColor(color)`、`s.BorderStyle(s.Solid|s.Dashed)`、`s.Radius(8)` 或 `s.Radius(tl,tr,br,bl)`、`s.Shadow(s.BoxShadow{X,Y,Blur,Spread,Color,Inset})`、`s.Cursor(s.CursorPointer|s.CursorText|...)` |
| 状态 | `s.Hover(...)`、`s.Pressed(...)`、`s.Focused(...)`、`s.FocusVisible(...)`、`s.Disabled(...)`、`s.Checked(...)`、`s.When(cond, attrs...)`、`s.Dynamic(func() s.Attr)`；`el.Group()` + `s.GroupHover(...)` |
| 网格 | `s.Columns(s.Repeat(3, s.Fr(1)))`、`s.Columns(s.Tracks(s.Fixed(220), s.Fr(1), s.FitContent()))`、`s.AutoRows(...)`、`s.ColumnSpan(-1)`、`s.RowSpan(2)` |
| 颜色 | `s.RGB(r,g,b)`、`s.RGBA(r,g,b,a)`、`s.Hex("#2563eb")`；`s.Palette.Background/Surface/SurfaceHover/SurfacePressed/Border/BorderStrong/Text/TextMuted/Accent/AccentHover/AccentPressed/AccentText/Danger/Warning/Success/Selection/Focus/Scrollbar/Inverse/InverseText`；`s.LightDark(light,dark)` |

- `s.Of(...)` 组合并可嵌套，**后面的覆盖前面的**；`el.Style(a,b,...)` 合并到已有 Style 之上；未设的属性保留控件默认值。
- 默认 `Theme` 跟系统明暗切换；`c.SetTheme(t)` 锁定，`c.SetTheme(nil)` 跟随系统；`t := *ui.LightTheme(); t.Accent = s.Hex(...); c.SetTheme(&t)`。`ui.Themed(t)` 局部主题。
- 交互外观用状态属性（Hover/Pressed/Focused/Disabled/Checked），不要自己 OnHover 建信号（有绑定成本）。
- 容器：`ui.Column()`（纵向、横向拉伸）、`ui.Box()`、`ui.Row()`（横向、竖向居中）、`ui.Spacer()`、`ui.Divider()`、`ui.ScrollView()`。任何元素可用 `s.Columns(...)`/`s.Rows(...)` 变网格（没有 `ui.Grid` 构造器，网格由样式驱动）。

## 3. 控件清单（只列真实存在）

### 3.1 按钮 / 文本 / 输入
```go
ui.Button("Cancel").OnClick(func() {})                 // 普通按钮（无 SecondaryButton）
ui.PrimaryButton("Save").OnClick(func() {})            // 强调按钮
ui.Button("").Label("Delete").Tooltip("Delete").Children(func() { ui.Icon(trash) })
ui.Text("Hello").Style(s.FontSize(16))
ui.Textf("%d items", count)
ui.Text(title).Style(s.MaxLines(1)).TooltipTruncated() // 省略号 + tooltip
ui.Field("Name", func() { ui.TextInput(name) }).Description("Visible hint").Error(errText)

ui.TextInput(query).Placeholder("Search").OnSubmit(func() {}).Label("Search").Style(s.Width(300))
ui.TextInput(pw).Password(true).ReadOnly(func() bool { return busy.Get() })
ui.TextArea(notes).Placeholder("Notes").Label("Notes").Style(s.MinHeight(80), s.Width(s.Fill))
```
- `ui.TextInput(*ui.Signal[string]) *TextInputElement`；`ui.TextArea(...)`；均可 `.Placeholder(v)`、`.Label(v)`、`.ReadOnly(v)`、`.Style(...)`、`.Ref(&el)`。`.OnSubmit(fn)`、`.Password(v)`、`.Search()` 来自 TextInputElement。
- `Label(v)` 只是**可访问名称**（给读屏与 `Tester` 查找），**不画可见标签**；可见标签用 `ui.Field("Name", func(){...}).Description(...).Error(...)`（标签在控件上方；放进 `ui.Form(func(){...})` 时标签排左列）或自己放 `ui.Text` + `.LabelledBy(caption)`。
- TextInput 是单行；TextArea 是多行，支持 `TrackLines()`、`OnTextKey(func(ui.TextKey) bool)`、`Style(s.MinHeight(...))`。
- **链式返回类型陷阱**：`Placeholder/OnSubmit/Password/...` 返回 `*TextInputElement`，而 `.Label/.Style/.Ref` 等 `Element` 方法返回 `ui.Element`。控件专属方法必须写在前面：`ui.TextInput(q).Placeholder("x").OnSubmit(fn).Label("Name").Style(...)`。`ui.Split(...).Limits(...).Style(...)` 同理。

### 3.2 选择类
```go
ui.Checkbox(done, "Done")                       // *ui.Signal[bool], label string -> ui.Element
ui.Switch(sync, "Sync")
ui.Select(plan, []string{"Free", "Pro"})        // 值信号 *ui.Signal[string], 选项 []string 或信号/函数
ui.SelectNamed(unit, []string{"km","mi"}, func(v string) string { return label(v) }).Label("Unit")
ui.MultiSelect(labels, []string{"Bug","Docs"}).Label("Labels").Placeholder("Any label")
ui.Segmented(view, "List", "Grid").Label("View") // *ui.ChoiceElement; 值信号 *ui.Signal[int]
ui.TabPanels(view, listView, gridView)            // 与 Segmented/Tabs 的 selected int 配套
ui.Tabs(tab, "General", "Appearance").Label("Tabs")
ui.TabPanels(tab, generalPane, appearancePane)
ui.CheckboxState(state, "Partial")               // state *ui.Signal[ui.CheckState]
```
- `Select(selected *Signal[string], options V) Element`；`MultiSelect(...) *MultiSelectElement`；`SelectNamed` 显示名；`.Placeholder()` 可用。
- `Segmented(selected *Signal[int], labels ...string) *ChoiceElement`，有 `.FillEqually()`、`.Choice(i).Disabled(v)`（Tabs 同）。
- `Tabs(...)` 只画标签栏；页面用 `ui.TabPanels(selected ui.Reader[int], panels ...func()) Element`；标签下标 0 起。
- 自定义 Select 外观可用 `ui.SelectBase` / `ui.SelectBaseMultiple`（文档 `docs/ui/select.md`）。

### 3.3 滚动、虚拟列表、表格
```go
ui.ScrollView().Style(s.Grow(1), s.Padding(16)).Children(func() { /* 任意子元素 */ })
ui.Row().Style(s.Overflow(s.ScrollX), s.Gap(12)).Children(...) // 横向滚动
ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.ScrollBoth)).Children(...)

ui.List(items, func(it Item) int { return it.ID }, func(it Item, r ui.ListRow) {
	ui.Text(it.Title) // r.Index()/r.Selected()/r.Element()
}).RowHeight(36).Select(chosen).OnActivate(openItem).Label("Items").Style(s.Grow(1))

cols := []ui.TableColumn{
	{Title: "Name", Sortable: true, MinWidth: 140},
	{Title: "Size", Width: 90, Align: s.End, Sortable: true},
}
order := ui.NewSignal(ui.SortOrder{Column: "Name"})
sorted := ui.NewMemoFunc(func() []File { return sortBy(order.Get(), files.Get()) }, nil)
ui.Table(sorted, func(f File) int { return f.ID }, cols, func(f File, col int) {
	switch col { case 0: ui.Text(f.Name); case 1: ui.Text(f.Size) }
}).Sort(order).RowLabel(func(f File) string { return f.Name }).Label("Files")
```
- `List` 虚拟化：只建可见行（每边 overscan 默认 2）。签名 `ui.List[T,K,V](items V, key func(T) K, row func(T, ui.ListRow)) *ListElement[T,K]`；常用方法：`RowHeight(h float32)`、`EstimatedRowHeight(h)`、`Overscan(n)`、`Select(*Signal[K])`、`SelectMany(*ui.Set[K])`、`OnActivate(func(T))`、`RowLabel(func(T) string)`、`Reorder(func(rows []int, to int))`、`FollowEnd()`、`ScrollToEnd()`、`KeepOffset(v)`。**给列表有界高度或 `s.Grow(1)`，不要塞进 ScrollView 里让它无限撑开（最多 4096 行）**。
- `Table` 也是虚拟化的：`ui.Table(items, key, []ui.TableColumn, cell func(T,int))`；`TableColumn{Title, ID, Width, MinWidth, MaxWidth float32, Align s.Alignment, Sortable, Fixed, Frozen, RowHeader bool}`。`Width: 0` 的列与其它 0 宽列瓜分剩余宽度（最小 60 或 MinWidth）；用户可拖列宽/移动列，双击边界自适应内容；`Columns(*Signal[TableLayout])` 持久化列顺序宽度。`Sort` **只驱动表头箭头和写 order**，排序后的切片要自己用 `NewMemoFunc` 根据 `order` 算好再传入！`SortBy(*Signal[[]SortOrder])` 多列。
- 表格还有 `.Select`、`.SelectMany`、`.OnActivate`、`.HeaderMenu(func(*ui.Menu,int))`、`.CellMenu(func(*ui.Menu,T,int))`、`.RowHeight(h)`。
- 滚动：`ScrollView` 默认纵向；横向/双向用 `s.Overflow(s.ScrollX|s.ScrollBoth)`（Row/Column/Box）；滚轮 40 DIP/格，Shift 横向；可设 `s.Overflow(s.Clip)` 防溢出。`ui.ScrollState`、`.TrackScroll`、`ScrollTo(x,y)`、`el.ScrollIntoView(ui.ScrollIntoViewOptions{...})`、`Element.FollowEnd()` 也可用。

### 3.4 进度、徽章、加载、图片、提示
```go
ui.ProgressBar(func() float64 { return float64(done.Get())/float64(total) }).Label("Uploading")
ui.ProgressBar(-1.0).Label("Connecting")          // <0 = 不确定进度动画
ui.Badge("3").Style(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))
ui.Spinner().Label("Loading")
ui.Button("Share").Label("Share").Tooltip("Share with others") // Element.Tooltip(v)
// 图片：先解码一次，放包变量；不要每帧解码
var logo, _ = ui.DecodeBitmap(logoPNG)
ui.Image(logo).Fit(ui.Contain).Style(s.Width(64), s.Height(64)) // Fit: ui.Contain/Cover
ui.Box().Style(s.Width(200), s.Height(130), s.Radius(8), s.Overflow(s.Clip)).Children(func() {
	ui.Image(cover).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
})
```
- 没有内置 InfoBar/Banner/Callout 控件；内联提示用 `ui.Row/Box` + `s.Background(s.Palette.Warning...)`/`Role(ui.RoleStatus)` 自己拼。
- `ui.Image(src V) *ImageElement`，src 可是 `*ui.Bitmap`/`*ui.SVG`；`DecodeBitmap(data)`、`ParseSVG(data)`、`MustParseSVG(data)`；`ProgressBar` 参数类型是 `FloatValue`（`func() float64`/`*Signal[float64]`）。
- 相关：`ui.Slider(*Signal[float64], lo, hi)`、`ui.Toggle`（按钮切换）、`ui.Toolbar`、`ui.Accordion`、`ui.Tree`、`ui.GridView`、`ui.Meter`、`ui.Avatar`、`ui.Icon`、`ui.Link` 均存在。

### 3.5 浮层：Dialog / AlertDialog / Popover / Toast
```go
open := ui.NewSignal(false)
ui.Button("Rename…").OnClick(func() { open.Set(true) })
ui.Dialog(open, func(panel ui.Element) {
	panel.Label("Rename")
	panel.Style(s.Width(360), s.Padding(24), s.Radius(16))
	ui.Text("Rename").Style(s.FontWeight(s.Bold))
	ui.TextInput(name).Label("Name").OnSubmit(save).Focus()
	ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
		ui.Button("Cancel").OnClick(func() { open.Set(false) })
		ui.PrimaryButton("Rename").OnClick(save)
	})
})
ui.AlertDialog(confirm, "Delete “Notes”?", "You can’t undo this.",
	ui.AlertButton{Label: "Cancel"},
	ui.AlertButton{Label: "Delete", Destructive: true, OnClick: deleteNote})
ui.Popover(more, open, func(panel ui.Element) { ui.Button("Rename").OnClick(func() {}) },
	ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 4})
```
- `Dialog(open *Signal[bool], fn func(panel Element))`：模态、背后变暗；点外部或 Esc 会把 open 设 false；内容函数每次打开都会重新执行（**在里面创建的信号每次重置**；要保留的状态放外面）。`DialogFor(item *Signal[T], fn func(v T, panel Element))` 当值非零即开。`DialogBase` 可自定义 backdrop/panel。
- `AlertDialog(open, title, message, buttons ...AlertButton)`：`AlertButton{Label string, Destructive bool, OnClick func()}`；Esc 不选任何按钮直接关闭；最后一个是非破坏按钮为默认/回车按钮。
- `Popover(anchor Element, open *Signal[bool], fn func(panel Element), place ...ui.Placement)`：锚点被隐藏/移除则关；点外/Esc 关；placement：`ui.SideTop|Bottom|Left|Right`、`Align`、`Offset`。
- Toast：`c.Toast("Saved")`、`c.ToastAction("Note deleted","Undo", restore)`、`id := c.AddToast(ui.Toast{Title:"Uploading", Description:"report.pdf", Timeout:-1})`、`c.CloseToast(id)`（需在视图/handler 里取 `c := ui.Current()`）。最多同时显示 3 个；指针悬停暂停计时。
- 自绘浮层：`ui.Overlay(func(){...})`、`ui.PopoverMenuButton`、`el.ContextMenu(func(m *ui.Menu){...})`、`ui.NewMenu` + `m.Popup(win)`。

### 3.6 文件拖放、元素拖放、Split、Grid
```go
ui.Box().Style(s.Padding(12), s.Radius(8)).OnFileDragOver(func(over bool) { hover.Set(over) }).OnFileDrop(func(files []string) {
	loadFiles(files) // 从资源管理器拖进来的文件路径；可读文件/目录
})
ui.Box().Drag(dragID).OnDragging(func(on bool) {}).OnDragOver(func(v dragID, over bool) {}).OnDrop(func(v dragID, at ui.Point) {})
ui.Split(sideWidth, sidebarPane, editorPane).Style(s.Width(s.Fill), s.Height(s.Fill)) // sideWidth *Signal[float32] DIPs
ui.SplitVertical(editorHeight, editorPane, consolePane)
ui.SplitPercent(pct, a, b); ui.SplitVerticalPercent(pct, a, b) // pct *Signal[float32] 0..100
ui.Box().Style(s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(12)).Children(func() { /* 自动填格 */ })
```
- `OnFileDrop(func(files []string))` 只接收**窗口内**拖入文件；`OnFileDragOver(func(bool))`、`OnFileDragMove(func(ui.Point))`。
- Split：`ui.Split(size *Signal[float32], first, second func()) *SplitElement`，可用 `.Second()`、`.Reset(v)`、`.Limits(ui.SplitLimits{FirstMin,FirstMax,SecondMin,SecondMax})`、`.LimitsFunc(func(room float32) ui.SplitLimits)`。窗格至少 40 DIP。
- 网格：`s.Columns(s.Repeat(3, s.Fr(1)))`/`s.Tracks(s.Fixed(220), s.Fr(1), s.FitContent())`，`s.Gap` 同时作为行列间距；`s.ColumnSpan(-1)` 跨全部列。

## 4. 窗口、托盘、通知、退出（package mygo）

### 4.1 WindowOptions 全部字段（`window.go:64`）
`OwnScene, Title, URL string, Width, Height int, UseContentSize bool, X, Y int, Position *Point, MinWidth, MinHeight, MaxWidth, MaxHeight int, FitContent bool, Hidden bool, ConsumeActivationClick bool, Frameless bool, TitleBarStyle TitleBarStyle, TrafficLightPosition *Point, TitleBarHeight int, HideWindowButtons bool, HideTabsWhenPushed bool, DisableResize bool, DisableMove bool, DisableMinimize bool, DisableMaximize bool, DisableClose bool, DisableFocus bool, DisableFullScreen bool, DisableShadow bool, AlwaysOnTop bool, FullScreen bool, Maximized bool, SkipTaskbar bool, AutoHideMenuBar bool, Transparent bool, BackgroundColor string, Vibrancy Vibrancy, VibrancyTint string, CornerRadius int, Opacity float64, IgnoreMouseEvents bool, ContentProtection bool, Parent *Window, Modal bool, Panel bool, Page PageOptions, StateKey string, Content Content`。
- 零值即 800×600 居中、可缩放可见窗口；`Width/Height` 为窗口大小，`UseContentSize:true` 时是内容大小；`X,Y` 都为 0 才自动居中，`Position` 明确左上角。`MinWidth/MinHeight/MaxWidth/MaxHeight` 是缩放限制（0 不限）；可运行时 `win.SetMinimumSize(w,h)`、`win.SetMaximumSize(w,h)`。
- `Content: ui.View(view)` 是纯 Go 原生 UI；与 `URL` 互斥，原生窗口无 page（`Page()` nil）。`StateKey:"main"` 记住位置/大小/最大化（window-state.json 在用户数据目录）。
- 视图在 `NewWindow` 返回之后、主线程运行，所以可引用 `app.win`。`WhenReady` 里刚创建的窗口由主循环下一轮显示；可在 `NewWindow` 后立刻 `win.OnShow(...)`。
- 关闭：`win.Close()` 会走 `OnClose` 监听（可拦），`win.Destroy()` 立即关（不走）；`win.OnClosed` 之后触发。关闭最后一个窗口 app 默认退出；`App.OnWindowAllClosed` 注册监听后可自己决定（macOS 常见保留）。

```go
win.OnClose(func(e *mygo.CloseEvent) {
	if e.Quitting || !dirty.Peek() { return }
	e.PreventDefault()
	go func() {
		res, _ := mygo.Dialog.Message(mygo.MessageOptions{
			Parent: win, Type: mygo.MessageQuestion,
			Message: "Save changes before closing?",
			Buttons: []string{"Save", "Don’t Save", "Cancel"},
		})
		switch res.Button { case 0: save(); win.Destroy(); case 1: win.Destroy() }
	}()
})
```
- 注意模态 `mygo.Dialog.Message/Open/Save` **阻塞直到用户回答**；在主线程的 OnClose/菜单/事件回调里必须开 goroutine 调，或放到绑定方法里。`e.Quitting` 为真表示是 App.Quit/退出流程。
- 其他常用 `Window` 方法：`ID() int`、`Show/ShowInactive/Hide/Focus/Blur/Minimize/Maximize/Unmaximize/Restore/Center`、`SetTitle/Title`、`SetSize/SetContentSize/SetPosition/SetBounds`、`SetResizable/SetMovable/SetClosable/SetAlwaysOnTop/SetSkipTaskbar`、`SetIcon(png []byte) error`、`SetMenu(*Menu)`、`SetProgressBar(p)`、`FlashFrame(bool)`、`SetContentProtection(bool)`、`CapturePage() ([]byte, error)`、`IsVisible/IsMaximized/IsMinimized/IsFocused`、`NativeHandle() uintptr`。事件：`OnClose/OnClosed/OnFocus/OnBlur/OnShow/OnHide/OnReadyToShow/OnResize/OnMove/OnMaximize/OnMinimize/OnRestore/OnFileDrop` 都返回取消函数。

### 4.2 App 生命周期（`app.go`）
```go
func main() {
	if !mygo.App.RequestSingleInstanceLock() { return }
	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		if w := mainWindow(); w != nil { w.Restore(); w.Focus() }
	})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) { /* e.PreventDefault() 取消退出 */ })
	mygo.App.OnQuit(func() { /* 事件循环结束，Run 返回前 */ })
	mygo.App.WhenReady(func() { /* 建窗口 */ })
	if err := mygo.App.Run(); err != nil { log.Fatal(err) }
}
```
- `App.Run()` 运行原生事件循环，**必须在主 goroutine 调用**，直到退出才返回。`WhenReady(fn)` 若已就绪立即执行。`OnReady(fn) func()`、`OnQuit(fn) func()`、`OnBeforeQuit`、`OnWillQuit`、`OnQuitCanceled`、`OnWindowAllClosed`、`OnActivate(func(bool))`、`OnDidBecomeActive/OnDidResignActive`、`OnWindowCreated(func(*Window))`。
- `App.Quit()` 关全部窗口（会被 OnClose/OnBeforeQuit 拦）后退出；`App.Exit(code)` 立即退（无事件）；`App.Relaunch(args...)` 退出后重启。`Run` 之前只能做设置类调用（Bind、SetName/Version、SetMenu、注册 URL scheme、SetOpenAtLogin、OnOpenURL 等）；大部分桌面 API 在 `WhenReady` 后调用，否则 panic。
- 线程：MyGo 的 Go API 可从任意 goroutine 调用（内部 hop 到主线程）；但 ui 信号/元素仍遵守主线程规则。`mygo.RunOnMain(fn)`。
- 单实例：`mygo.App.RequestSingleInstanceLock() bool`（第二实例返回 false 并把命令行/workingDir 转发给第一实例，应先调后 `OnSecondInstance(func(args []string, workingDir string))`）。锁是用户私有目录里的 lock 文件 + 本机 socket，进程退出/崩溃由系统释放。
- 深链接：配置 `urlSchemes: ["sookit"]`；`mygo.App.OnOpenURL(func(rawURL string))` 在 `Run` 前注册；便携版可 `mygo.App.RegisterURLScheme("sookit") error`（`UnregisterURLScheme`、`IsURLSchemeRegistered`）。Windows/Linux 上 URL 启动第二实例 → 单实例锁把它转到第一实例。
- 文件关联：配置 `fileAssociations:[{ext:[...],name,mimeType}]`；`App.OnOpenFile(func(path string))`。
- 开机自启：`mygo.App.SetOpenAtLogin(true) error`、`OpenAtLogin() bool`、`WasOpenedAtLogin() bool`（Windows 写当前用户 Run 注册表项；卸载器会清理）。
- 其他：`App.SetBadgeCount(n)`、`App.SetName/Name`、`App.SetVersion/Version`、`App.IsPackaged/IsDev`、`App.Path(mygo.PathUserData|PathCache|PathLogs|PathResources|PathTemp|PathExe|PathDocuments|... ) (string,error)`、`App.SetPath(...)`、`App.Locale()/SetLocale()`、`App.Exit`。

### 4.3 托盘（Tray）与菜单
```go
mygo.App.WhenReady(func() {
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID: "sookit-tray", Icon: trayPNG, IconIsTemplate: false, ToolTip: "Sookit",
		Menu: mygo.NewMenu([]*mygo.MenuItem{
			{Label: "Open Sookit", Click: func(_ *mygo.MenuItem, _ *mygo.Window) { showMain() }},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}),
	})
	_, _ = tray, err
})
```
- `NewTray(opts TrayOptions) (*Tray, error)`：`TrayOptions{ID string, Icon []byte(PNG), IconIsTemplate, Title string, MonospacedTitle bool, ToolTip string, Removable bool, Menu *Menu}`。方法：`SetIcon(png, template) error`、`SetTitle(string)`、`SetToolTip(string)`、`SetMenu(*Menu)`、`SetVisible(bool)`、`Destroy()`、`OnClick(func())`（无 menu 时）、`OnRightClick(func())`、`Dark() bool`、`OnAppearanceChange`。Windows 图标是通知区域（PNG 即可）；设置 `ID` 可记住用户是否把它收进 overflow。
- 应用菜单：`mygo.App.SetMenu(menu)` / `win.SetMenu(menu)`（在 `WhenReady` 里）；`menu := mygo.NewMenu([]*mygo.MenuItem{...})`。`MenuItem{ID, Label, Accelerator string, Click func(item *mygo.MenuItem, win *mygo.Window), Role MenuItemRole, Type MenuItemType, Submenu []*MenuItem, Checked, Disabled, Hidden, ToolTip, ...}`；`Type: mygo.MenuItemNormal|MenuItemCheckbox|MenuItemRadio|MenuItemSubmenu|MenuItemSeparator`；分隔用 `mygo.Separator()`。
- `Accelerator` 字符串如 `"CmdOrCtrl+S"`, `"CmdOrCtrl+Shift+Z"`；Windows 菜单点击回调的 `win` 是拥有该菜单栏的窗口。`Role` 标准项：`mygo.RoleAppMenu`、`RoleEditMenu`、`RoleWindowMenu`、`RoleClose`、`RoleQuit`、`RoleAbout`、`RoleToggleFullScreen` 等（`docs/menus.md`）。
- 全局快捷键：`mygo.GlobalShortcut.Register("CmdOrCtrl+Shift+Space", func(){...}) error`、`Unregister`、`IsRegistered`；在后台也生效。

### 4.4 通知（Windows 现状）
```go
n := mygo.NewNotification(mygo.NotificationOptions{
	ID: "sookit-done:"+taskID, Title: "Export finished", Body: "notes.mp4 saved",
	Image: coverPNG, // 可选 PNG/JPEG 字节；Windows 作为气泡大图标
})
n.OnClick(func() { win.Focus(); n.Close() })
if err := n.Show(); err != nil { log.Println(err) }
mygo.App.OnNotificationClick(func(id string) { /* 也可在 Run 前注册，含上次运行的通知 */ })
```
- `NotificationOptions{ID, Title, Subtitle, Body string, Silent bool, Level NotificationLevel, Group string, Image []byte, Sender *NotificationSender}`；默认 `NotificationActive`，`NotificationPassive` 在 Windows 仍会弹出只是无声（非历史静默）。`Show() error`、`ShowContext(ctx) error`、`Close()`、`OnClick(func()) (off func())`。
- **Windows 实现是 `Shell_NotifyIconW` 的通知区域 balloon（Win10+ 显示为 toast），不是带按钮的 WinRT Toast**：没有 `Actions`/回复框/按钮 API；只有 `OnClick`/`App.OnNotificationClick`（`internal/windows/tray.go:509-583`、`ninBalloonUserClick` 处理）。`ID` 相同会替换；`Image` 支持。`mygo.NotificationsSupported()` 可查。macOS 才有 `Sender`/Group 等完整特性。

### 4.5 系统对话框、Shell、Clipboard
```go
paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
	Parent: win, Title: "Import", Multiple: true,
	Filters: []mygo.FileFilter{{Name: "Videos", Extensions: []string{"mp4","mkv","mov"}}},
})
path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: win, DefaultPath: "out.json"})
res, err := mygo.Dialog.Message(mygo.MessageOptions{
	Parent: win, Type: mygo.MessageWarning, Message: "Delete?", Detail: "Cannot undo.",
	Buttons: []string{"Cancel", "Delete"}, DestructiveButtons: []int{1}, CheckboxLabel: "Don’t ask again",
}) // res.Button 0-based, res.CheckboxChecked
mygo.Shell.OpenPath(path)                 // 默认程序打开文件/文件夹
mygo.Shell.ShowItemInFolder(path)         // 资源管理器定位文件
_ = mygo.Shell.RevealItem(path)            // 同上但返回 error
_ = mygo.Shell.OpenExternal("https://…")
mygo.Clipboard.WriteText("hello"); _ = mygo.Clipboard.ReadText()
mygo.Clipboard.WriteImage(png); _ = mygo.Clipboard.ReadImage()
```
- `Dialog.Open` 返回 `([]string, error)`（取消为 nil）；`Save` `(string, error)`（取消 ""）；`Message` `(mygo.MessageResult, error)`。**全部阻塞**，在 handler 里请放 goroutine；它们自身线程安全。`OpenDialogOptions{Parent, Title, DefaultPath, ButtonLabel, Filters, Directory, Multiple, ShowHiddenFiles, CreateFolders?…}`（完整：Parent, Title, DefaultPath, ButtonLabel, Message, Filters, Directory, Multiple, ShowHiddenFiles, CreateDirectories, TreatPackagesAsDirectories）；`SaveDialogOptions` 同源（NameFieldLabel 等）；`MessageOptions{Parent, Type, Title, Message, Detail, Buttons, DefaultButton, CancelButton, DestructiveButtons, CheckboxLabel, CheckboxChecked}`。
- `mygo.Dialog.Error("Import failed", err.Error())` 简单报错。
- Shell：`OpenExternal(url) error`、`OpenPath(path) error`、`ShowItemInFolder(path)`、`RevealItem(path) error`、`TrashItem(path) error`、`Beep()`、`FileIcon(path,size int) ([]byte,error)`；`PreviewItem` 仅 macOS；`OpenPath` 传文件夹即用资源管理器打开目录。
- Clipboard：`mygo.Clipboard.WriteText(text)`、`ReadText() string`、`WriteHTML/ReadHTML`、`WriteImage(png) error`、`ReadImage() []byte`、`AvailableFormats() []string`、`Clear()`；`mygo.Clipboard.Write(transfer.Data)`、`Read(formats...)`。ui 侧 `c.WriteClipboard(s)`。
- 剪贴板/通知等桌面 API 在 Run 之前调用会 panic（除文档注明的少数）。

## 5. mygo.json 与 `go tool mygo build`（`cmd/mygo/config.go` + docs/configuration.md、docs/cli.md）
当前 `mygo.json` 模板：`name, identifier, version, out:"build"`。原生 UI 无需 JS；同一字段集也可写 `mygo.config.ts`（两者只能用一个）。**没有顶层 `build` 对象**；构建相关是这些字段：

```json
{
  "name": "Sookit", "slug": "sookit", "identifier": "com.example.sookit",
  "version": "0.1.0", "copyright": "© 2026 …", "publisher": "…",
  "icon": "resources/icon.png", "main": ".", "out": "build",
  "resources": ["third_party/licenses"], "urlSchemes": ["sookit"],
  "fileAssociations": [{"ext": ["mp4"], "name": "Video", "mimeType": "video/mp4"}],
  "windows": {
    "icon": "resources/icon.ico", "displayName": "Sookit", "installDirName": "Sookit",
    "certificate": "", "installerInclude": "build/installer.nsh"
  },
  "updates": {"publicKey": "…", "github": "owner/repo"}
}
```

| 字段 | 说明 |
|---|---|
| `name` | 用户看到的应用/可执行文件名（Windows exe = `<name>.exe`），默认目录名；`slug` 是纯 ASCII 文件名/安装包/更新文件名（默认由 name 推导，发布后别改）|
| `identifier` | 反向 DNS，唯一，系统用它 key 偏好/权限/协议；`version` 默认 `0.1.0`，`App.Version()` 与更新比较用；`copyright`、`publisher` 写进 Windows 文件属性 |
| `icon` | 方形 PNG（建议 1024），默认 `resources/icon.png`；`-dev` 变体（如 `icon-dev.png`）给 mygo dev |
| `main` | Go 主包，默认 `.`；`out` 默认 `dist`（模板设 `build`）|
| `windows.icon` | `.ico`，替代 PNG 生成的 exe/installer 图标（可分别画小尺寸）；`windows.displayName` 只改用户可见名（安装器/快捷方式/设置项），不改 exe 名；`windows.installDirName` 改安装目录；`windows.certificate` pfx 代码签名（密码 env `MYGO_WINDOWS_CERTIFICATE_PASSWORD`）；`windows.installerInclude` 自定义 NSIS 脚本；`windows.packageIdentity` sparse MSIX 身份；`windows.timestampUrl`、`signCommand` |
| `updates` | `publicKey`（必需，含 `mygo-update.pub` 内容）+ `github:"owner/repo"` 或 `url:"https://…"`（必需二选一）；另见下节 |
| `resources` / `resourcesExclude` | 复制进包的文件/目录与排除 glob；Go 源文件总是排除 |
| `urlSchemes` / `fileAssociations` | 深链接 scheme、文件关联；`i18n`、macos/linux/ios/android 段同字段集 |

**版本信息**：`mygo build` 会把 name/version/copyright/publisher/图标/manifest（per-monitor DPI aware）写进 exe；主包若有自己的 `.syso` 会**整体替换**这些资源。`-version <v>`（如 git tag，前导 v 会剥掉）覆盖配置的 version；`go run`/`go build` 的 `App.Version()` 为空，可用 `mygo.App.SetVersion` 在 Run 前设置。

**CLI**（项目内用 `go tool mygo …`，版本 1.0.0-beta.14；`go.mod` 的 `tool github.com/egoist/mygo/cmd/mygo` 已固定）：
- `go tool mygo dev`：开发重载；`go tool mygo vet .`：检查 signal 误读/绑定错误；`go tool mygo skills get maintenance`。
- `go tool mygo build [flags] [dir]`：默认本机平台（当前 windows/amd64），写 `<out>/<os>-<arch>/`。Windows 产物：`<out>/windows-amd64/Sookit.exe`、同目录其他文件、安装器 `<out>/windows-amd64/sookit-setup-0.1.0-amd64.exe`；开启 updates 时另出 `update-windows-amd64.json`、更新归档与 `install.ps1`。
- flags：`-platform windows/amd64`（逗号可多平台）、`-o <dir>`、`-debug`（保留 inspector/自动化能力，release 默认移除）、`-version v`、`-skip-installer`（**不生成安装器、不下载 NSIS，也不生成 install.ps1**）、`-skip-dmg`、`-skip-notarize`、`-skip-build-command`、`-sign`、`-upload`（需要私钥）、`-max-size <MB>`。
- `-skip-installer` 的 release 目录只剩 exe/资源（可移植）；默认 `mygo build` 在 Windows 首次会下载 NSIS 3.13 到 `%LOCALAPPDATA%\mygo`，离线或想快可加 `-skip-installer`。NSIS 安装到 `%LOCALAPPDATA%\Programs\<name>`（无需管理员）、加开始菜单/卸载项，注册协议和文件关联；`/S` 静默安装。
- 纯原生无 webview 可在 `GOFLAGS=-tags=mygo_nowebview go tool mygo build`（或 `go build -tags mygo_nowebview`）缩小体积并去掉 WebView2 依赖；`NewWindow` 对无 Content 的窗口 panic。
- `go build`（非 mygo）不嵌图标/版本/资源；`mygo build` 是 release 流程。默认 `CGO_ENABLED=0`。

## 6. 自动更新（updates）
- **核心 API**：`mygo.Updater.Enabled() bool`、`mygo.Updater.Check(ctx) (*mygo.Update, error)`（已是最新返回 nil,nil）、`up, err := ...; up.Version/Notes/Date`、`up.Install(ctx, func(downloaded, total int64)) error`；装好后调用 `mygo.App.Relaunch()`（或下次启动生效）；`mygo.CompareUpdateVersions(a,b)`；`mygo.ErrUpdatesDisabled`。`mygo.Updater.SetHTTPClient(*http.Client)`、`SetSource(UpdateSource)`、`SetPrereleases(bool)`。
- **插件**：`github.com/egoist/mygo/plugins/updater`。`mygo.Use(updater.Plugin)`，或 `mygo.Use(updater.New(updater.Options{Interval: 12*time.Hour, DisableAutomaticChecks: true, OfferRelaunch: true, Icon: png, Language: "zh-Hans", Strings: …, ErrorDetail: func(error) string}))`；`updater.CheckForUpdates()`、`updater.MenuItem() *mygo.MenuItem`、`AutomaticChecks/SetAutomaticChecks/AutomaticDownloads/SetAutomaticDownloads/LastCheck/AvailableVersion/OnChange/OnInstalled/LocalizedStrings`。插件 UI 本身用原生 UI 绘制（不依赖 webview），支持中文。
- **确实不存在 `plugins/updater/native`**（`find plugins/updater` 只有 `plugins/updater` 与 internal；`docs/ui/migration.md` 明说 former `updater/native`, which is gone）。旧代码的 `updater/native` 不可用。
- **配置要求**：`updates.publicKey` + `updates.github`（release tag 默认 `v<version>`，可用 `tagPrefix`）或 `updates.url`（HTTPS 目录，目录下放 `update-<platform>.json` 与归档/增量）。先 `go tool mygo keygen`（写 `mygo-update.key/.pub` 到配置目录的 `mygo/update-keys`）；构建时 `MYGO_UPDATER_PRIVATE_KEY`（或 `updates.privateKey` 路径）签名。还可设 `updates.publicKeys/privateKeys`（后量子如 ml-dsa-65）、`deltas`、`changelog`、`updates.s3`；`-upload` 发布到 GitHub draft release/S3。
- **无密钥/无配置的降级**：`mygo build` 没有私钥时仍构建应用但跳过更新文件（上传才报错）；没有 `updates` 配置时构建不带 `mygo_updates` tag，`mygo.Updater.Enabled()` 为 false，`Check` 返回 `mygo.ErrUpdatesDisabled`；`IsDev()`（go run/go build/dev build）同样禁用。插件检测到不可用会显示 “Unavailable / DevelopmentBuild” 的原生窗口（`plugins/updater/session.go:353`）。因此没配更新时无需为“编译”担心，但按钮点击不会更新。
- 自更新只对可写的安装目录生效：Windows 需用 NSIS 安装的 `%LOCALAPPDATA%\Programs\<name>`（或便携目录）；包管理器安装/无权限目录 Enabled=false。Windows 安装器在 Settings > Apps 里会随自制更新更新版本号。安装插件与 `mygo.Updater` 只能用于 `mygo build` 且带 `updates` 的包。

## 7. glass 插件
```go
import "github.com/egoist/mygo/plugins/glass"
ui.Row().Style(s.Padding(8, 16), s.Gap(8), s.Radius(22)).Material(glass.Glass{}).Children(func() {
	ui.Text("On glass")
})
```
- 导入路径 `github.com/egoist/mygo/plugins/glass`；无需 `mygo.Use`，纯 Go 着色器（GPU/CPU），**macOS、Windows、Linux 都可用**（docs/plugins/glass.md 首段；有 `gpu_windows_test.go`、`glass.hlsl`）。
- `glass.Glass{Style glass.Style, Tint s.Color, Interactive bool, Native bool, Clarity float32}`；`Style`: `glass.Regular`（默认，磨砂）/ `glass.Clear`（更透明）；`Interactive: true` 按压时略放大、hover 亮边；`Native: true` 仅在支持的窗口请求系统原生玻璃（macOS 26+；别处回退着色器）。
- 用法：`.Material(glass.Glass{...})` 或 `.MaterialFunc(func() ui.Material)`；元素的 `s.Radius` 定形状。只显示**同一窗口内已绘制在其后面的内容**（如位置 Absolute 的悬浮栏覆盖滚动内容），不是桌面背后（那是 `mygo.Vibrancy`/`WindowOptions.Vibrant`）。
- 其他材质：`glass.Blur{Radius float32, Mask *ui.LinearGradient}`、`glass.ScrollEdge{Hard, Bottom bool, Background s.Color}`。可不用；不用也能活。

## 8. e2e 自动化（plugins/automation + mygo-automation CLI）
**接入**（只放在 build-tag 文件，例如 `e2e_automation.go`）：
```go
//go:build e2e

package main

import _ "github.com/egoist/mygo/plugins/automation"
```
- 插件在 `init` 里登记，只有环境变量 `MYGO_AUTOMATION` 非空时才监听；app ready 后开始。**仅 inspector 存在时编译/生效**：release `mygo build` 默认去掉了 inspector，会忽略该环境变量并向 stderr 报 `MYGO_AUTOMATION is ignored…`；要用 `go build -tags e2e .` 的 dev 构建，或 `mygo build -debug` / `MYGO_INSPECTOR=1`。
- **Windows 用 Unix domain socket（AF_UNIX），不是 npipe，也不是默认 TCP**：`internal/windows` 无关，`plugins/automation/listen.go:23` 对普通路径 `net.Listen("unix", path)`，`listen_other.go` 注释说明 Windows 文件无 mode、靠所在目录 ACL；真实监听代码见 `listen.go:21-46`，Windows 10 1803+ 支持。路径放用户私有、短的目录，如 `%TEMP%\sookit-e2e.sock` / `C:\Users\<you>\AppData\Local\Temp\sookit-e2e.sock`；`MYGO_AUTOMATION` 设该路径（不要用 `npipe:`/`\\?\pipe\`，那不会被 net.Listen("unix") 接受）。特殊前缀 `@name`（Android abstract）与 `tcp:host:port`（手机 adb forward）由 `strings.CutPrefix(path,"tcp:")` 支持。
- **安装 CLI**（版本跟着 go.mod）：在 app 模块目录 `go install github.com/egoist/mygo/plugins/automation/cmd/mygo-automation`（本仓库 pin `v1.0.0-beta.14`）；或任意处 `go install github.com/egoist/mygo/plugins/automation/cmd/mygo-automation@v1.0.0-beta.14`。装到 `$(go env GOBIN)` 或 `$(go env GOPATH)/bin`；`mygo-automation version`、`mygo-automation skills` 打印内置指南。只依赖标准库，Windows 可运行。

```sh
go build -tags e2e -o e2e\sookit.exe .
$env:MYGO_AUTOMATION = "C:\Users\me\AppData\Local\Temp\sookit-e2e.sock"
.\e2e\sookit.exe &
mygo-automation open --socket C:\Users\me\AppData\Local\Temp\sookit-e2e.sock
mygo-automation snapshot -i
mygo-automation press @e2 --settle
mygo-automation fill @e3 "Ada" --settle
mygo-automation screenshot e2e\shot.png
mygo-automation close   # 只结束会话，不退出 app
```
（PowerShell 设置 env；git-bash 可 `MYGO_AUTOMATION="$TEMP/sookit-e2e.sock" ./e2e/sookit.exe &`。）已有 `docs/research/mygo-automation.md` 是改命令 `skills` 原文，可作详细手册。

**命令/限制**（`docs/plugins/automation.md`, `plugins/automation/cmd/mygo-automation/SKILL.md`）：
- `open [--socket path]`（无参取 `$MYGO_AUTOMATION`）、`windows`、`window <w>|auto`、`snapshot [-i] [--json] [--full]`、`press`、`focus`、`fill <sel> <text>`、`act <sel> <action> [args]`、`click <sel>|<x> <y> [--button left|right|middle] [--clicks 2] [--mods shift,ctrl,alt,super,cmdOrCtrl]`、`pointer move|down|up`、`wheel <sel>|<x> <y> <dx> <dy> [--precise]`、`type <text>`、`key <accelerator>...`（如 `Enter`、`Shift+Tab`、`CmdOrCtrl+A`，`--down/--up`）、`menu <label>...`、`wait [sel | --text s] [--gone] [--timeout]`、`screenshot <file.png>`、`diff`、`eval <script>`（仅页面窗口）、`close`。`--settle` 等窗口 idle 后打印 `+/-/=` diff；语义化动作优先（`press`/`fill` 不依赖坐标焦点），`key` 只发按键不发文本（文本用 `type`）。
- 选择器：`@eN`/`eN`（snapshot 给的短 ref）、`key=<key>`（来自 `Element.Key("add")`，要求唯一；是自动化最稳的选择器）、`id=<digits>`。`Element.Key` 仅用于 automation/无障碍，不是 Tester 的查找键；给按钮/输入显式加 `.Key("...")`。
- 会话：`--session <name>` 或 `MYGO_AUTOMATION_SESSION`，状态文件在用户 cache 的 `mygo/automation/<name>.json`；`close` 不杀 app；`open` 重置 refs；ref 在元素消失后 stale。
- 限制：只能看/操作**可访问性树里的元素**（只有布局的 Row/Box 不出现）；网页窗口只能 `eval`，原生窗口里的 WebView 是单个 webview 节点；**应用菜单可用 `menu`（Windows 取窗口菜单栏），但右键上下文菜单、托盘/Dock 菜单不能选**（不要用 `click --button right` 后 menu）；`idle` 不等 `c.After` 定时器/后台工作（用 `wait`），永不 settle 的 spinner 会超时；不能 start/quit app；输入（点击/键入/滚轮）只在原生 UI 窗口生效。
- 协议：socket 上 newline-delimited JSON；请求 `{id,method,params}`；方法 `windows/tree/act/input/menu/capture/eval/idle`；`tree` 的 `key` 即 Element.Key；`act` 的 `press/focus/setValue/insertText/selectText/scrollIntoView/expand/collapse/increment/decrement`。
- 安全：能连 socket 即可驱动 app 并执行页面脚本；插件只应进 e2e 构建，不要发布。

## 9. ui.NewTester（无窗口测试）

```go
func TestCounter(t *testing.T) {
	count := ui.NewSignal(0)
	tt := ui.NewTester(func() {
		ui.Column().Children(func() {
			ui.Textf("%d", count)
			ui.Button("Increment").OnClick(func() { count.Update(func(n int) int { return n + 1 }) })
		})
	}, 320, 240)
	defer tt.Close()
	if err := tt.Click("Increment"); err != nil { t.Fatal(err) }
	if count.Peek() != 1 || !tt.HasText("1") { t.Fatalf("texts=%q", tt.Texts()) }
	if u := tt.Untracked(); len(u) > 0 { t.Errorf("untracked: %v", u) }
}
```
- `ui.NewTester(view func(), width, height float32) *Tester`（`ui/tester.go:227`）；`ui.NewTesterWith(view, w, h, ui.TesterOptions{Preferences, Dark, ReduceMotion, Now time.Time})`；`tt.Close()`。
- **按文字或 Label 查找，不按 key/placeholder**：`tt.Click(s) error`、`Hover(s) error`、`Focus(s) error`、`RightClick(s) error`、`Focused(s) bool`、`Find(s) (ui.Rect, bool)`；`ClickAt(p ui.Point)`、`RightClickAt`、`MoveTo`、`Drag(from,to)`、`Scroll(p,dx,dy)`、`Wheel(p,dx,dy,precise,mods)`、`Press(p,mods)`、`Release(p)`。**没有 `tt.Fill`**（填框是 `tt.Click("Name"); tt.Type("Ada")`，或真实 app 用 CLI `fill`）。
- 键盘：`tt.Type(s)`（提交文本给焦点元素）、`tt.Key(mods, key)`、`tt.KeyPress/KeyRelease/KeyUp/KeyRepeat`、`tt.Compose(s,caret)`、`tt.Command("copy")`、`tt.SetClipboard(s)`、`tt.Clipboard()`。
- 文本断言：`tt.Texts() []string`（实际显示文本 + 元素 label，不含 placeholder）、`tt.HasText(s)`（子串）、`tt.HasExactText(s)`、`tt.Checked(s)`。
- 窗口规模：`NewTester(view,w,h)` 初始按 w×h 布局；`tt.Resize(w,h)` 改尺寸；`tt.SetScale(s)` 只改 DPR 不改 DIP 尺寸；`tt.SetZoom(z)`；`tt.SetDark(bool)`。
- 帧/时钟：虚拟时钟从 `time.Unix(1_000_000, 0)` 起（`TesterOptions.Now` 可改）；**不要 time.Sleep**：`tt.Frame()` 排空 Post、前进 16ms、跑定时器、布局绘制；`tt.Advance(d)` 推进 d + 一帧（16ms）。每次输入/改窗口成功后自动走一帧（+16ms）。`tt.Timers()/NextTimer()/FrameRequested()/Animating()`。
- 诊断：`tt.Untracked()`（视图外误读位置）、`tt.StaticEffects()`（首跑没读信号的 Watch/Effect）、`tt.OwnedWrites()`、`tt.StoreWrites()`、`tt.DisposedMemos()`、`tt.Remakes()`；`tt.Stats()` 含 `Frames/Made/Measured/Painted/Bindings/...`，可断言一次变化没有重建节点。
- 其他：`tt.Image() *image.RGBA`（最后一帧 CPU 渲染）、`tt.Advance`、`tt.SetFocused(bool)`、`tt.Access()/AccessByRole/Announcements/Alerts`、`tt.DropFiles(p, paths...)`、`tt.Menu()/ChooseMenuItem(...)`（Tester 的 RightClick 上下文菜单可测，与 automation 不同）、`tt.UseScreenReader()`。
- 并行测试：同一个进程的视图/信号图共享一个调度；`t.Parallel()` 的测试必须先 `ui.TakeTurn(t)`（否则多个 Tester 同时出帧会 panic）。非并行不用。
- `go test ./...` 默认 `CGO_ENABLED=0` 可跑；`go tool mygo vet .` 能静态查 signal 误读/元素创建错误。

## 10. 最易踩的 10 个坑（源码/维护指南确认）
1. **视图只跑一次**：`ui.Text(fmt.Sprintf("%d", n.Get()))` 永远不变；要 `ui.Textf("%d", n)` / 函数绑定 / 把信号直接给属性。结束时用 `tt.Untracked()` 自查。
2. **视图外造元素/在 handler/goroutine 改信号都错**：元素只能由 view、`Children`、`Show`、`For`、`Dynamic` 创建；goroutine 用 `c.Post`（先 `c := ui.Current()` 再启动 goroutine）或 `win.Update`；不能 `ui.Current()` 于 goroutine/init。
3. **普通 if/for 不会跟着变**：用 `ui.Show`、`ui.For`、`ui.Dynamic`（小块）或 `DynamicOn`；`Dynamic` 每变一次全重建（焦点/滚动/输入值丢失），`Show` 分支销毁后 memo/effect 也销毁。
4. **Memo 生命周期**：组件内 `ui.NewMemo` 留在 model 或跨 Show 分支复用会“冻住”；共享信号放 model，派生在各自 view 内再 memo；长期 memo 只能建在视图外。
5. **切片信号/For key**：`NewSignal` 不接受切片（用 `NewSignalFunc` + 等值函数，`Set` 传新切片）；`For` key 用稳定 ID，不要 index/地址；同 key item 变了会重建整行，行内可变状态放 `*Signal` 或改用 `ForStore/Store`。
6. **绑定里写信号 / Effect 里写信号**：用 `NewMemo` 派生，用 handler 或 `Watch` 的 apply 写；`Effect` 只做读+副作用；不要在 `Draw`（paint pass，无跟踪）里 `Get`——用 `Peek` + `Effect`/`Watch` 调 `el.Repaint()`。
7. **控件链式顺序**：控件专属方法（TextInput 的 `Placeholder/OnSubmit`、Split 的 `Limits` 等）返回控件类型；`.Label/.Style/.Ref` 等返回 `ui.Element`，写在前面才能继续链。`Label` 只设无障碍名字，**不画标签**；可见标签用 `ui.Field(label, func(){...}).Description(...).Error(...)`。
8. **滚动/列表布局**：`ScrollView` 必须拿到有界高（`s.Grow(1)` 或 Height）；`ui.List/ui.Table` 不要再塞进 ScrollView（虚拟列表自己滚，需要 bounded 父高度）；横向滚动要 `s.Overflow(s.ScrollX)`。长列表千万别用 `For` 铺全部行。
9. **阻塞对话框**：`mygo.Dialog.Open/Save/Message` 在调用线程等到用户答复；主线程 handler/OnClose 里必须 `go func(){...}()`（或绑定方法），不要卡住事件循环。`ui.Dialog`/`ui.AlertDialog` 不是阻塞 API，它们是视图里由信号 toggle 的 element；其内容函数每次打开重跑，状态别建在里面。
10. **自动化/发布错配**：`mygo build` 默认（release）去掉 inspector，`plugins/automation` 不监听，即便 `-tags e2e` 也需 `-debug`/`MYGO_INSPECTOR=1` 或改用 `go build -tags e2e`；Windows socket 是 `net.Listen("unix", 路径)` 不是 npipe，路径要短且私有；`-skip-installer` 连 `install.ps1` 都不生成。另外旧 `plugins/updater/native` 已删除，用 `plugins/updater` 或 `mygo.Updater`。

补充稳定性：`ui.Element` 引用只在元素存在时有效（`Valid()`）；`Show/For/Dynamic` 销毁后 `.Focus/Repaint` 无效；`ui.OnCleanup` 停掉 goroutine/timer；对信号/选择做细粒度 `NewSelector/NewSet`；只给会变的属性绑定，静态样式用 `s.Of` 包变量。

## 11. 源码依据索引
- 视图/信号：`ui/reactive.go:107-126,248-260`，`internal/reactive/signal.go:7-48,81-121`，`ui/views` 文档 `docs/ui/views.md`。
- 构造器/控件：`ui/engine.go:2184-2224`，`ui/text.go:18,47`，`ui/bases.go`、`ui/widgets.go`、`ui/textinput.go`、`ui/indicators.go`（Button、Checkbox、Switch、TextInput、Spinner、Badge、ProgressBar 等），`ui/list.go:244/524/627`，`ui/table.go:171/486-726`，`ui/select.go:49/67/162`，`ui/tabs.go:66/106/86`，`ui/scroll` 见 `ui/widgets.go`，`ui/split.go:106-123`，`ui/grid.go`，`ui/image.go:347`，`ui/overlay.go:19/185/234/331`，`ui/popover.go:55`，`ui/toast.go`，`ui/tooltip.go:256`。
- 样式：`style/style.go`（Length/Fill/Auto/Percent/Px），`style/layout.go`（AutoMargin、枚举），`style/attrs_gen.go:680-3020`（Width/Height/Gap/Grow/Align/背景/边框/文本等），`style/attrs.go:218-600`（Padding/Margin/BorderWidth/Radius/Shadow）。
- 窗口：`window.go:64`（WindowOptions），`window.go:609`（NewWindow），`content.go:192`（Window.Update），`events.go:21`（CloseEvent.PreventDefault），`app.go`（WhenReady 187, OnQuit 627, Run 125），`single_instance.go:88`，`deeplink.go`，`modules.go:1329-1640`（Notification），`modules.go:1037-1325`（Tray），`dialog.go:37-130`。
- 文档：`docs/ui/{views,layout,styling,text,input,drag-and-drop,scroll,list,table,select,segmented,tabs,dialog,alert-dialog,popover,toast,tooltip,testing,windows,custom-widgets,drawing}.md`；`docs/{app,windows,native,menus,configuration,cli,updates,distribution}.md`；`docs/plugins/{automation,updater,glass}.md`。
- 构建配置：`cmd/mygo/config.go`（Config 29、Windows 见 winsign.go:19、Updates 见 updates.go:34），`cmd/mygo/build.go`；`go tool mygo build -h` 输出（已实际运行）。
- automation：`plugins/automation/listen.go:21-46`、`listen_other.go:10`、`automation.go:18-35`、`plugins/automation/cmd/mygo-automation/SKILL.md`、`main.go`。
- updater：`updater.go:88-121,170-251,316`、`plugins/updater/updater.go:34-95`、`plugins/updater/session.go:353`。
