package kit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestPageContentCentersAtSharedMaxWidth locks the uniform page frame:
// horizontal padding is always 24 DIP, the content column is centered and
// capped at 1000 DIP on wide windows, and fills the narrower padded area on
// small windows. The fill form also stretches its content to remaining height.
func TestPageContentCentersAtSharedMaxWidth(t *testing.T) {
	if PageHorizontalPadding != 24 || PageMaxWidth != 1000 {
		t.Fatalf("page frame = %.0f/%.0f, want 24/1000", PageHorizontalPadding, PageMaxWidth)
	}
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.PaddingX(PageHorizontalPadding)).Children(func() {
			PageContent(16, false, func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(10)).Label("内容块")
			})
		})
	}, 1440, 200)
	t.Cleanup(tt.Close)
	tt.Frame()
	check := func(phase string, x, w float32) {
		t.Helper()
		r, ok := tt.Find("内容块")
		if !ok {
			t.Fatalf("%s content block not found", phase)
		}
		if absF32(r.X-x) > 0.5 || absF32(r.W-w) > 0.5 {
			t.Errorf("%s content = x %.2f w %.2f, want x %.2f w %.2f", phase, r.X, r.W, x, w)
		}
	}
	check("1440", 220, 1000)
	tt.Resize(1000, 200)
	tt.Frame()
	check("1000", 24, 952)
	tt.Resize(800, 200)
	tt.Frame()
	check("800", 24, 752)
	cleanTester(t, tt)

	var filler ui.Element
	fillTester := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.PaddingTop(48), s.PaddingX(PageHorizontalPadding)).Children(func() {
			PageContent(16, true, func() {
				filler = ui.Box().Style(s.Width(s.Fill), s.Grow(1)).Label("填充内容")
			})
		})
	}, 1440, 300)
	t.Cleanup(fillTester.Close)
	fillTester.Frame()
	fr := filler.Bounds()
	if absF32(fr.X-220) > 0.5 || absF32(fr.W-1000) > 0.5 {
		t.Errorf("filled content = x %.2f w %.2f, want centered x 220 w 1000", fr.X, fr.W)
	}
	if absF32(fr.Y-48) > 0.5 || absF32(fr.H-252) > 0.5 {
		t.Errorf("filled content = y %.2f h %.2f, want y 48 h 252", fr.Y, fr.H)
	}
	cleanTester(t, fillTester)
}

func absF32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
