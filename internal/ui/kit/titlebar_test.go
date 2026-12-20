package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPageTopFollowsTitleBarInset(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.ScrollView().Style(PageStyle).Children(func() {
			ui.Text("页面标题").Style(TitleStyle)
		})
	}, 600, 400)
	t.Cleanup(tt.Close)

	before, ok := tt.Find("页面标题")
	if !ok {
		t.Fatal("page heading not found")
	}
	if before.Y < 19.99 || before.Y > 20.01 {
		t.Fatalf("heading Y without window controls = %.2f, want the page's 20 DIP top padding", before.Y)
	}
	tt.SetTitleBar(ui.TitleBar{Height: 46, Right: 138})
	after, _ := tt.Find("页面标题")
	if d := after.Y - before.Y; d < 45.99 || d > 46.01 {
		t.Errorf("heading moved by %.2f DIP with a 46 DIP title bar, want 46", d)
	}
	if after.Y < 65.99 {
		t.Errorf("heading Y = %.2f, want below the drag strip + top padding", after.Y)
	}
	tt.SetTitleBar(ui.TitleBar{})
	back, _ := tt.Find("页面标题")
	if back.Y < before.Y-0.01 || back.Y > before.Y+0.01 {
		t.Errorf("heading Y in full screen = %.2f, want back to %.2f", back.Y, before.Y)
	}
	cleanTester(t, tt)
}
