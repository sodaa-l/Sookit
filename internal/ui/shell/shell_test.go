package shell

import (
	"fmt"
	"image"
	"math"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/ui/kit"
)

func statePage(id, title, heading, icon string) Page {
	return Page{
		ID: id, Title: title, Icon: kit.Get(icon),
		View: func() {
			n := ui.NewSignal(0)
			ui.ScrollView().Style(kit.PageStyle).Children(func() {
				ui.Text(heading).Style(kit.TitleStyle)
				ui.Textf("%s 计数: %d", title, n)
				kit.PrimaryButton("增加 " + title).OnClick(func() {
					n.Update(func(v int) int { return v + 1 })
				})
			})
		},
	}
}

func cleanShellTester(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("static effects: %v", e)
	}
}

// TestSidebarBrandAndFloatingTitleBar locks the mygo-music-style chrome:
// the sidebar fills the window from the top and keeps the original mark and
// Sookit wordmark, while the main pane has no opaque brand row: only a
// draggable glass strip sits over the top of the page and its controls room
// pushes the first page heading down.
func TestSidebarBrandAndFloatingTitleBar(t *testing.T) {
	h := New([]Page{statePage("alpha", "Alpha", "Alpha 页面", "sniff")})
	tt := ui.NewTester(h.View(), 1000, 700)
	t.Cleanup(tt.Close)
	// The production window reports its 46 DIP hidden title bar and the
	// Windows/Linux buttons on the right. The headless Tester starts at zero.
	tt.SetTitleBar(ui.TitleBar{Height: 46, Right: 138})

	logo, ok := tt.Find("Sookit 图标")
	if !ok {
		t.Fatalf("sidebar brand logo not found; texts=%q", tt.Texts())
	}
	title, ok := tt.Find("Sookit")
	if !ok {
		t.Fatalf("sidebar Sookit wordmark not found; texts=%q", tt.Texts())
	}
	if logo.X < 15.5 || logo.X+logo.W > sidebarWidth {
		t.Fatalf("logo rect = %v, want inside the sidebar with a 16 DIP leading inset", logo)
	}
	if title.X < logo.X+logo.W+4 {
		t.Fatalf("wordmark X = %.2f, logo right = %.2f: expected clear spacing", title.X, logo.X+logo.W)
	}
	if logo.Y < 11.5 || logo.Y+logo.H > 36.5 {
		t.Fatalf("logo Y range = %.2f..%.2f, want in the top brand row of the full-height sidebar", logo.Y, logo.Y+logo.H)
	}
	// The floating drag strip is only over the main pane (x >= sidebarWidth), lays
	// over the page rather than pushing it down, and leaves the page heading
	// below it plus the normal 20 DIP page padding.
	edge, ok := tt.Find("窗口顶部拖动区")
	if !ok {
		t.Fatalf("floating top drag strip not found; texts=%q", tt.Texts())
	}
	if edge.X < sidebarWidth-0.01 {
		t.Errorf("drag strip X = %.2f, want inside the main pane (>= %.2f)", edge.X, sidebarWidth)
	}
	if edge.W < 1000-sidebarWidth-1 {
		t.Errorf("drag strip width = %.2f, want full main-pane width", edge.W)
	}
	if edge.Y < -0.01 || edge.Y+edge.H < 45.99 || edge.Y+edge.H > 46.01 {
		t.Errorf("drag strip Y/height = %v, want the 46 DIP title-band starting at the window top", edge)
	}
	heading, ok := tt.Find("Alpha 页面")
	if !ok {
		t.Fatal("page heading not found")
	}
	if heading.Y < 46+20-0.01 {
		t.Errorf("page heading Y = %.2f, want below the 46 DIP drag strip plus 20 DIP page padding", heading.Y)
	}
	if heading.X < sidebarWidth {
		t.Errorf("main content starts at x=%.2f, want >= %.2f (sidebar width)", heading.X, sidebarWidth)
	}
	for _, text := range tt.Texts() {
		if strings.Contains(text, "音视频工具箱") {
			t.Errorf("title area still shows tagline, texts=%q", tt.Texts())
		}
		if strings.Contains(text, "build.") || strings.HasPrefix(strings.TrimSpace(text), "·") {
			t.Errorf("title area still shows version/separator text %q, texts=%q", text, tt.Texts())
		}
	}
	cleanShellTester(t, tt)
}

// TestSidebarWhiteMainVibrancyAndFallback locks the requested surfaces:
// light sidebar is opaque #FFFFFF; with no window material both the main
// pane and the floating top strip paint the #F3F3F3 fallback; with Vibrancy
// the sidebar stays opaque white while the main pane and top strip become
// transparent so the system material can show through (no tinted bar).
func TestSidebarWhiteMainVibrancyAndFallback(t *testing.T) {
	h := New([]Page{statePage("alpha", "Alpha", "Alpha 页面", "sniff")})
	tt := ui.NewTester(h.View(), 1000, 700)
	t.Cleanup(tt.Close)
	tt.SetDark(false)
	tt.SetTitleBar(ui.TitleBar{Height: 46, Right: 138})
	img := tt.Image()
	at := func(x, y int) (uint32, uint32, uint32, uint32) {
		c := img.RGBAAt(x, y)
		return uint32(c.R), uint32(c.G), uint32(c.B), uint32(c.A)
	}
	// Pick blanks: below the single sidebar nav item and far right of the
	// short page content; both are inside opaque shells with no text/control.
	requirePixel := func(phase, name string, x, y int, wr, wg, wb, wa uint32) {
		t.Helper()
		r, g, b, a := at(x, y)
		if r != wr || g != wg || b != wb || a != wa {
			t.Errorf("%s %s at (%d,%d) = rgba(%d,%d,%d,%d), want rgba(%d,%d,%d,%d)", phase, name, x, y, r, g, b, a, wr, wg, wb, wa)
		}
	}
	// Without material: opaque #F3F3F3 page fallback on both the main pane
	// and the top strip; the opaque sidebar remains #FFFFFF.
	requirePixel("fallback", "sidebar", 150, 420, 255, 255, 255, 255)
	requirePixel("fallback", "main", 900, 600, 243, 243, 243, 255)
	requirePixel("fallback", "top strip", 900, 20, 243, 243, 243, 255)

	// With Vibrancy: sidebar still opaque white, main pane and top strip are
	// transparent (RGBA 0,0,0,0 here; the OS material paints behind the view).
	// The top strip must not have its own tinted background/bar.
	tt.SetVibrancy(true)
	img = tt.Image()
	requirePixel("vibrancy", "sidebar", 150, 420, 255, 255, 255, 255)
	requirePixel("vibrancy", "main", 900, 600, 0, 0, 0, 0)
	requirePixel("vibrancy", "top strip", 900, 20, 0, 0, 0, 0)

	// Turning the material off returns both to the opaque neutral fallback.
	tt.SetVibrancy(false)
	img = tt.Image()
	requirePixel("fallback again", "main", 900, 600, 243, 243, 243, 255)
	requirePixel("fallback again", "top strip", 900, 20, 243, 243, 243, 255)

	// Dark appearance keeps readable existing dark surfaces when the material
	// is unavailable: sidebar #181E21 and page/top-strip fallback #0F1315.
	tt.SetDark(true)
	img = tt.Image()
	requirePixel("dark fallback", "sidebar", 150, 420, 24, 30, 33, 255)
	requirePixel("dark fallback", "main", 900, 600, 15, 19, 21, 255)
	requirePixel("dark fallback", "top strip", 900, 20, 15, 19, 21, 255)
	cleanShellTester(t, tt)
}

// stripedTopPage paints high-contrast vertical stripes over the whole main
// pane, including the top band under the drag strip, so the rendered image
// shows exactly where the glass blur is applied.
func stripedTopPage() Page {
	return Page{
		ID: "stripes", Title: "Stripes", Icon: kit.Get("sniff"),
		View: func() {
			ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(r, style.RGB(255, 255, 255), 0)
				for x := float32(0); x < r.W; x += 4 {
					p.Fill(ui.Rect{X: r.X + x, Y: r.Y, W: 2, H: r.H}, style.RGB(0, 0, 0), 0)
				}
			})
		},
	}
}

// rowContrast returns how far apart the darkest and lightest red channel
// values are along row y from x0 to x1.
func rowContrast(img *image.RGBA, y, x0, x1 int) int {
	lo, hi := 255, 0
	for x := x0; x < x1; x++ {
		v := int(img.RGBAAt(x, y).R)
		lo, hi = min(lo, v), max(hi, v)
	}
	return hi - lo
}

// TestTitleBarBlurCoversOnlyWindowControls locks the requested glass scope:
// the blur sits over the top-right 138x46 DIP caption-button rectangle only.
// Content scrolling under the rest of the top band stays sharp, and the
// overlay takes no input so the full-width transparent drag strip still moves
// the window. Fallback and full-screen geometry retain their old behaviour.
func TestTitleBarBlurCoversOnlyWindowControls(t *testing.T) {
	h := New([]Page{stripedTopPage()})
	tt := ui.NewTester(h.View(), 1000, 700)
	t.Cleanup(tt.Close)
	tt.SetDark(false)
	tt.SetTitleBar(ui.TitleBar{Height: 46, Right: 138})
	tt.SetVibrancy(true)

	glassRect, ok := tt.Find("窗口按钮玻璃")
	if !ok {
		t.Fatal("window-controls glass overlay not found")
	}
	if math.Abs(float64(glassRect.X-862)) > 0.01 || math.Abs(float64(glassRect.Y)) > 0.01 ||
		math.Abs(float64(glassRect.W-138)) > 0.01 || math.Abs(float64(glassRect.H-46)) > 0.01 {
		t.Fatalf("glass rect = %v, want top-right 138x46 DIP at (862,0)", glassRect)
	}

	img := tt.Image()
	if got := rowContrast(img, 20, 300, 820); got != 255 {
		t.Errorf("unblurred top strip stripes contrast = %d, want 255 (full width must not be frosted)", got)
	}
	if got := rowContrast(img, 20, 900, 980); got > 8 {
		t.Errorf("controls glass stripes contrast = %d, want blurred (<= 8)", got)
	}

	// The overlay ignores input: its center still resolves to the drag strip
	// and a press there moves the window as before.
	if !tt.DragRegionAt(glassRect.Center()) {
		t.Fatalf("controls glass center %v blocked the window drag region", glassRect.Center())
	}
	drags := tt.WindowDrags()
	tt.ClickAt(glassRect.Center())
	if tt.WindowDrags() <= drags {
		t.Errorf("pressing over the controls glass did not move the window (drags=%d)", tt.WindowDrags())
	}

	// Without Vibrancy the opaque fallback strip still covers the whole top
	// band; the glass layer adds no material there.
	tt.SetVibrancy(false)
	img = tt.Image()
	for _, x := range []int{300, 900} {
		if c := img.RGBAAt(x, 20); c.R != 243 || c.G != 243 || c.B != 243 || c.A != 255 {
			t.Errorf("fallback top strip at (%d,20) = rgba(%d,%d,%d,%d), want opaque #F3F3F3", x, c.R, c.G, c.B, c.A)
		}
	}

	// With fewer buttons the blur narrows to just their room; in full screen
	// both dimensions collapse so no glass band remains.
	tt.SetVibrancy(true)
	tt.SetTitleBar(ui.TitleBar{Height: 46, Right: 46})
	if g, ok := tt.Find("窗口按钮玻璃"); !ok || math.Abs(float64(g.X-954)) > 0.01 || math.Abs(float64(g.W-46)) > 0.01 {
		t.Errorf("close-only glass = %v (ok=%v), want 46 DIP wide at x=954", g, ok)
	}
	tt.SetTitleBar(ui.TitleBar{})
	if g, ok := tt.Find("窗口按钮玻璃"); !ok || g.W > 0.01 || g.H > 0.01 {
		t.Errorf("full-screen controls glass = %v (ok=%v), want zero width and height", g, ok)
	}
	cleanShellTester(t, tt)
}

// TestTitleBarDragRegionsAndTrafficLightInset checks the two drag handles
// added by the mygo-music-style layout: the sidebar brand (the whole
// full-height sidebar column is a DragWindow region) and the floating strip
// over the main pane. It also checks macOS/Linux traffic-light padding:
// when controls sit on the left, the brand moves below them; full screen
// (all TitleBar fields zero) returns to the compact top inset.
func TestTitleBarDragRegionsAndTrafficLightInset(t *testing.T) {
	h := New([]Page{statePage("alpha", "Alpha", "Alpha 页面", "sniff")})
	tt := ui.NewTester(h.View(), 1000, 700)
	t.Cleanup(tt.Close)
	tt.SetTitleBar(ui.TitleBar{Height: 46, Right: 138})
	edge, ok := tt.Find("窗口顶部拖动区")
	if !ok {
		t.Fatal("floating top drag strip not found")
	}
	logo, ok := tt.Find("Sookit 图标")
	if !ok {
		t.Fatal("sidebar brand logo not found")
	}
	if !tt.DragRegionAt(edge.Center()) {
		t.Fatalf("main-pane top strip center %v is not a window drag region", edge.Center())
	}
	if !tt.DragRegionAt(logo.Center()) {
		t.Fatalf("sidebar brand logo center %v is not a window drag region", logo.Center())
	}
	drags := tt.WindowDrags()
	tt.ClickAt(edge.Center())
	if tt.WindowDrags() <= drags {
		t.Errorf("pressing the floating strip did not move the window (drags=%d)", tt.WindowDrags())
	}
	drags = tt.WindowDrags()
	tt.ClickAt(logo.Center())
	if tt.WindowDrags() <= drags {
		t.Errorf("pressing the sidebar brand did not move the window (drags=%d)", tt.WindowDrags())
	}
	doubles := tt.TitleBarDoubleClicks()
	tt.ClickCount(edge.Center(), 2)
	if tt.TitleBarDoubleClicks() != doubles+1 {
		t.Errorf("double click on floating strip: TitleBarDoubleClicks=%d, want %d", tt.TitleBarDoubleClicks(), doubles+1)
	}
	// On macOS (or a left-button desktop) TitleBar.Left reports room for the
	// controls over the sidebar; the brand row starts below that band.
	tt.SetTitleBar(ui.TitleBar{Height: 40, Left: 80, Right: 138})
	below, ok := tt.Find("Sookit 图标")
	if !ok {
		t.Fatal("brand logo disappeared with left title-bar controls")
	}
	if below.Y < 45.99 {
		t.Errorf("logo Y = %.2f with 80 DIP left controls, want below the title-bar room (>= 46)", below.Y)
	}
	// In full screen ui.TitleBar is zero: the strip collapses and the page
	// no longer reserves an inset.
	tt.SetTitleBar(ui.TitleBar{})
	full, ok := tt.Find("Sookit 图标")
	if !ok || full.Y > 12.5 {
		t.Errorf("logo Y in full screen = %v (ok=%v), want compact 12 DIP top inset", full, ok)
	}
	if e, ok := tt.Find("窗口顶部拖动区"); !ok || e.H > 0.01 {
		t.Errorf("drag strip in full screen = %v (ok=%v), want zero height", e, ok)
	}
	cleanShellTester(t, tt)
}

func TestHostNavigationPreservesPageState(t *testing.T) {
	var captured *ui.Context
	alpha := statePage("alpha", "Alpha", "Alpha 页面", "sniff")
	alphaView := alpha.View
	alpha.View = func() {
		captured = ui.Current()
		alphaView()
	}
	pages := []Page{
		alpha,
		statePage("beta", "Beta", "Beta 页面", "monitor"),
		statePage("gamma", "Gamma", "Gamma 页面", "gif"),
	}
	h := New(pages)
	if h.CurrentID() != "alpha" {
		t.Fatalf("initial CurrentID = %q, want alpha", h.CurrentID())
	}
	tt := ui.NewTester(h.View(), 1000, 700)
	t.Cleanup(tt.Close)
	if !tt.HasText("Alpha 页面") {
		t.Fatalf("first page not shown; texts=%q", tt.Texts())
	}
	if err := tt.Click("增加 Alpha"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Alpha 计数: 1") {
		t.Errorf("alpha count did not update; texts=%q", tt.Texts())
	}
	if err := tt.Click("Beta"); err != nil {
		t.Fatal(err)
	}
	if h.CurrentID() != "beta" || !tt.HasText("Beta 页面") {
		t.Errorf("sidebar click did not switch to beta: id=%q texts=%q", h.CurrentID(), tt.Texts())
	}
	if tt.HasText("Alpha 页面") {
		t.Error("hidden alpha page still shows text")
	}
	if err := tt.Click("增加 Beta"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Beta 计数: 1") {
		t.Errorf("beta count did not update; texts=%q", tt.Texts())
	}
	h.Go("gamma")
	tt.Frame()
	if h.CurrentID() != "gamma" || !tt.HasText("Gamma 页面") {
		t.Errorf("Go(gamma) failed: id=%q texts=%q", h.CurrentID(), tt.Texts())
	}
	h.Go("alpha")
	tt.Frame()
	if !tt.HasText("Alpha 计数: 1") {
		t.Errorf("alpha state was lost after switching back; texts=%q", tt.Texts())
	}
	// Other goroutines use the ui.Context captured in the view.
	if captured == nil {
		t.Fatal("view did not capture a context")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		captured.Post(func() { h.Go("beta") })
	}()
	<-done
	tt.Frame()
	if h.CurrentID() != "beta" || !tt.HasText("Beta 计数: 1") {
		t.Errorf("context.Post switch failed: id=%q texts=%q", h.CurrentID(), tt.Texts())
	}
	// Go itself is safe from a background goroutine: it posts through the
	// captured context instead of writing the signal there.
	done = make(chan struct{})
	go func() {
		defer close(done)
		h.Go("gamma")
	}()
	<-done
	tt.Frame()
	if h.CurrentID() != "gamma" || !tt.HasText("Gamma 页面") {
		t.Errorf("background Go failed: id=%q texts=%q", h.CurrentID(), tt.Texts())
	}
	h.Go("does-not-exist")
	tt.Frame()
	if h.CurrentID() != "gamma" {
		t.Errorf("unknown id changed CurrentID to %q", h.CurrentID())
	}
	cleanShellTester(t, tt)
}

func simplePage(id, title, heading, icon string) Page {
	return Page{
		ID: id, Title: title, Icon: kit.Get(icon),
		View: func() {
			ui.ScrollView().Style(kit.PageStyle).Children(func() {
				ui.Text(heading).Style(kit.TitleStyle)
			})
		},
	}
}

func TestHostPinnedNavigationBadgeAndLayout(t *testing.T) {
	pages := []Page{
		simplePage("alpha", "Alpha", "Alpha 页面", "sniff"),
		simplePage("queue", "任务队列", "队列页面", "queue"),
		simplePage("settings", "设置", "设置页面", "settings"),
	}
	h := New(pages)
	tt := ui.NewTester(h.View(), 1000, 700)
	t.Cleanup(tt.Close)
	alphaRect, ok := tt.Find("Alpha")
	if !ok {
		t.Fatal("Alpha sidebar item not found")
	}
	queueRect, ok := tt.Find("任务队列")
	if !ok {
		t.Fatal("queue sidebar item not found")
	}
	settingsRect, ok := tt.Find("设置")
	if !ok {
		t.Fatal("settings sidebar item not found")
	}
	if !(alphaRect.Y < queueRect.Y && queueRect.Y < settingsRect.Y) {
		t.Errorf("pinned order wrong: alpha=%v queue=%v settings=%v", alphaRect, queueRect, settingsRect)
	}
	mainRect, ok := tt.Find("Alpha 页面")
	if !ok {
		t.Fatal("page heading not found")
	}
	if mainRect.X < sidebarWidth {
		t.Errorf("main content starts at x=%v, want >= %.2f (sidebar width)", mainRect.X, sidebarWidth)
	}
	if err := tt.Click("任务队列"); err != nil {
		t.Fatal(err)
	}
	if h.CurrentID() != "queue" || !tt.HasText("队列页面") {
		t.Errorf("queue navigation failed: id=%q texts=%q", h.CurrentID(), tt.Texts())
	}
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if h.CurrentID() != "settings" || !tt.HasText("设置页面") {
		t.Errorf("settings navigation failed: id=%q texts=%q", h.CurrentID(), tt.Texts())
	}
	h.SetBadge("12")
	tt.Frame()
	if !tt.HasText("12") {
		t.Errorf("SetBadge(12) not shown; texts=%q", tt.Texts())
	}
	h.BadgeSignal.Set("7")
	tt.Frame()
	if !tt.HasText("7") {
		t.Errorf("BadgeSignal update not shown; texts=%q", tt.Texts())
	}
	h.SetBadge("")
	tt.Frame()
	if tt.HasText("12") || tt.HasText("7") {
		t.Errorf("badge still shown after SetBadge(\"\"); texts=%q", tt.Texts())
	}
	if err := tt.Click("Alpha"); err != nil {
		t.Fatal(err)
	}
	if h.CurrentID() != "alpha" || !tt.HasText("Alpha 页面") {
		t.Errorf("return to alpha failed: id=%q texts=%q", h.CurrentID(), tt.Texts())
	}
	cleanShellTester(t, tt)
}

// TestSidebarHasNoFooterDivider keeps the bottom navigation visually light:
// the footer stays pinned with the same items and styles, but without the
// separator line above it.
func TestSidebarHasNoFooterDivider(t *testing.T) {
	pages := []Page{
		simplePage("alpha", "Alpha", "Alpha 页面", "sniff"),
		simplePage("queue", "任务队列", "队列页面", "queue"),
		simplePage("settings", "设置", "设置页面", "settings"),
	}
	h := New(pages)
	tt := ui.NewTester(h.View(), 1000, 700)
	t.Cleanup(tt.Close)
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleSeparator {
			t.Errorf("sidebar still exposes separator %q at %v, want footer divider removed", info.Name, info.Bounds)
		}
	}
	cleanShellTester(t, tt)
}

func TestHostPageScrollsInsideMainPane(t *testing.T) {
	page := Page{
		ID: "scroll", Title: "Scroll", Icon: kit.Get("queue"),
		View: func() {
			ui.ScrollView().Style(kit.PageStyle).Children(func() {
				ui.Text("顶部").Style(kit.TitleStyle)
				for i := 0; i < 80; i++ {
					ui.Text(fmt.Sprintf("日志行 %d", i))
				}
				ui.Text("底部").Style(kit.TitleStyle)
			})
		},
	}
	h := New([]Page{page, simplePage("other", "Other", "Other 页面", "settings")})
	tt := ui.NewTester(h.View(), 900, 520)
	t.Cleanup(tt.Close)
	tt.SetTitleBar(ui.TitleBar{Height: 46, Right: 138})
	edgeBefore, hasEdge := tt.Find("窗口顶部拖动区")
	if !hasEdge || edgeBefore.H < 45.99 {
		t.Fatalf("floating drag strip missing before scrolling: %v (ok=%v)", edgeBefore, hasEdge)
	}
	topBefore, ok := tt.Find("顶部")
	if !ok {
		t.Fatal("top text not found")
	}
	bottomBefore, ok := tt.Find("底部")
	if !ok {
		t.Fatal("bottom text not found")
	}
	if bottomBefore.Y <= 520 {
		t.Fatalf("test content is not tall enough: bottom y=%v", bottomBefore.Y)
	}
	for i := 0; i < 4; i++ {
		b, _ := tt.Find("底部")
		if b.Y+b.H <= 520 {
			break
		}
		tt.Scroll(ui.Point{X: 650, Y: 300}, 0, 2000)
	}
	topAfter, ok := tt.Find("顶部")
	if !ok {
		t.Fatal("top text missing after scroll")
	}
	bottomAfter, ok := tt.Find("底部")
	if !ok {
		t.Fatal("bottom text missing after scroll")
	}
	if bottomAfter.Y >= bottomBefore.Y || topAfter.Y >= topBefore.Y {
		t.Errorf("page did not scroll: top %v -> %v, bottom %v -> %v", topBefore, topAfter, bottomBefore, bottomAfter)
	}
	if bottomAfter.Y+bottomAfter.H > 520 {
		t.Errorf("bottom text still outside viewport after scroll: %v", bottomAfter)
	}
	if topAfter.Y >= topBefore.Y-80 {
		t.Errorf("top content did not scroll under the floating strip: %v -> %v", topBefore, topAfter)
	}
	edgeAfter, _ := tt.Find("窗口顶部拖动区")
	if edgeAfter != edgeBefore {
		t.Errorf("floating drag strip moved with page content: %v -> %v", edgeBefore, edgeAfter)
	}
	if !tt.DragRegionAt(edgeAfter.Center()) {
		t.Errorf("floating strip lost the drag region after scrolling")
	}
	cleanShellTester(t, tt)
}

func TestHostEmptyDefaultsToSniff(t *testing.T) {
	h := New(nil)
	if h.CurrentID() != "sniff" {
		t.Fatalf("empty Host CurrentID = %q, want sniff", h.CurrentID())
	}
	if h.Current == nil || h.BadgeSignal == nil || h.NoticeSignal == nil {
		t.Fatal("New did not initialize signals")
	}
	var wg sync.WaitGroup
	wg.Add(1)
	// No view is mounted yet, so Go is a direct signal write.
	go func() {
		defer wg.Done()
		h.Go("sniff")
	}()
	wg.Wait()
	if h.CurrentID() != "sniff" {
		t.Errorf("CurrentID = %q, want sniff", h.CurrentID())
	}
}
