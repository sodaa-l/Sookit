package kit

import (
	"image"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func headerPixel(img *image.RGBA, x, y int) [4]uint8 {
	c := img.RGBAAt(x, y)
	return [4]uint8{c.R, c.G, c.B, c.A}
}

func colorRGBA(c s.Color) [4]uint8 {
	return [4]uint8{c.R, c.G, c.B, c.A}
}

// TestPageHeaderSharedGeometryAndStatusBadge locks the unified page header:
// 44 DIP accent icon tile, 22 DIP bold title, 13 DIP muted description, gap
// 12/2, and the monitor-style status pill (Surface fill, 1 DIP Border, tiny
// tone-colored dot, 13 DIP Medium muted text) inline on the title row.
func TestPageHeaderSharedGeometryAndStatusBadge(t *testing.T) {
	t.Cleanup(func() { _ = ApplyAccent(DefaultAccent) })
	if err := ApplyAccent(AccentMint); err != nil {
		t.Fatal(err)
	}
	label := ui.NewSignal("待命")
	tone := ui.NewSignal("accent")
	var badge ui.Element
	tt := ui.NewTester(func() {
		InstallTheme(ui.Current())
		ui.Column().Style(s.Width(s.Fill), s.Padding(20)).Children(func() {
			PageHeader(PageHeaderOptions{
				Icon:        "sniff",
				Title:       "页面标题",
				Description: "统一页头副标题说明",
				TitleKey:    "test-header-title",
				Badge: func() ui.Element {
					badge = StatusBadge(func() string { return label.Get() }, func() string { return tone.Get() }, "test-header-badge")
					badge.Label("测试状态徽标")
					return badge
				},
				Action: func() {
					ui.Button("操作").Key("test-header-action")
				},
			})
		})
	}, 800, 160)
	t.Cleanup(tt.Close)
	tt.SetDark(false)
	tt.Frame()

	tile, ok := tt.Find("页头图标")
	if !ok {
		t.Fatalf("header icon tile not found; texts=%q", tt.Texts())
	}
	if tile.W < 43.99 || tile.W > 44.01 || tile.H < 43.99 || tile.H > 44.01 {
		t.Errorf("header icon tile = %vx%v, want 44x44 DIP", tile.W, tile.H)
	}
	if tile.X < 19.99 || tile.X > 20.01 || tile.Y < 19.99 {
		t.Errorf("header icon tile origin = (%.2f,%.2f), want at or below the 20 DIP padding", tile.X, tile.Y)
	}
	title, ok := tt.Find("页面标题")
	if !ok {
		t.Fatalf("header title not found; texts=%q", tt.Texts())
	}
	if title.X < tile.X+tile.W+11.99 || title.X > tile.X+tile.W+12.01 {
		t.Errorf("title X = %.2f, want 12 DIP gap after the tile right edge %.2f", title.X, tile.X+tile.W)
	}
	desc, ok := tt.Find("统一页头副标题说明")
	if !ok {
		t.Fatalf("header description not found; texts=%q", tt.Texts())
	}
	if desc.X < title.X-0.01 || desc.X > title.X+0.01 {
		t.Errorf("description X = %.2f, want aligned with title X = %.2f", desc.X, title.X)
	}
	if desc.Y < title.Y+title.H {
		t.Errorf("description Y = %.2f overlaps title bottom %.2f", desc.Y, title.Y+title.H)
	}
	if !tt.HasText("待命") {
		t.Fatalf("inline status badge text missing; texts=%q", tt.Texts())
	}
	badgeRect := badge.Bounds()
	if badgeRect.X < title.X+title.W+50 {
		t.Errorf("badge X = %.2f should be pushed to the far right, clear of the title right %.2f", badgeRect.X, title.X+title.W)
	}
	if badgeRect.Y < title.Y-12 || badgeRect.Y > title.Y+12 {
		t.Errorf("badge Y = %.2f should sit centered on the title row (title Y %.2f)", badgeRect.Y, title.Y)
	}
	action, ok := tt.Find("操作")
	if !ok {
		t.Fatalf("header action button not found; texts=%q", tt.Texts())
	}
	if action.X < badgeRect.X+badgeRect.W+11.99 {
		t.Errorf("action X = %.2f should sit 12 DIP after the right-aligned badge (badge right %.2f)", action.X, badgeRect.X+badgeRect.W)
	}
	if action.X < 700 {
		t.Errorf("action X = %.2f should sit at the far right of the 800 DIP header", action.X)
	}

	theme := LightTheme()
	img := tt.Image()
	dotX, dotY := int(badgeRect.X+15), int(badgeRect.Y+badgeRect.H/2)
	if got, want := headerPixel(img, dotX, dotY), colorRGBA(theme.Accent); got != want {
		t.Errorf("accent badge dot at (%d,%d) = %v, want theme Accent %v", dotX, dotY, got, want)
	}
	// The pill interior is Surface (white in the light theme), not an
	// accent-tinted fill; sample just inside its right curved end.
	fillX, fillY := int(badgeRect.X+badgeRect.W-6), int(badgeRect.Y+badgeRect.H/2)
	if got, want := headerPixel(img, fillX, fillY), colorRGBA(theme.Surface); got != want {
		t.Errorf("badge interior at (%d,%d) = %v, want theme Surface %v", fillX, fillY, got, want)
	}

	tone.Set("success")
	tt.Frame()
	if got, want := headerPixel(tt.Image(), dotX, dotY), colorRGBA(theme.Success); got != want {
		t.Errorf("success badge dot at (%d,%d) = %v, want theme Success %v", dotX, dotY, got, want)
	}
	label.Set("嗅探中")
	tt.Frame()
	if !tt.HasText("嗅探中") || tt.HasText("待命") {
		t.Errorf("badge text did not follow its signal; texts=%q", tt.Texts())
	}
	cleanTester(t, tt)
}
