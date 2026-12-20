package shell

import (
	"fmt"
	"sync"
	"testing"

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
	if mainRect.X < 250 {
		t.Errorf("main content starts at x=%v, want >= 250 (sidebar width)", mainRect.X)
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
