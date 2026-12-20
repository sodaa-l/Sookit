package sniffpage

import (
	"fmt"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sookit/internal/sniff"
)

// TestContentScrollbarFlushWithSharedWhiteCardEdge drives the default-view
// scroll area with enough formats to overflow and checks the painted
// scrollbar thumb: it must end at the shared white card border with no white
// gap, while the content keeps its right inset.
func TestContentScrollbarFlushWithSharedWhiteCardEdge(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	opts := make([]sniff.ViewOption, 24)
	for i := range opts {
		opts[i] = sniff.ViewOption{ID: fmt.Sprintf("v%d", i), Kind: sniff.OptionKindVideo, Title: fmt.Sprintf("画质%02d", i), Subtitle: "avc1 · mp4", Spec: "mp4"}
	}
	p.info.Set(&sniff.Info{Title: "滚动测试", Channel: "测试频道", ID: "abc123DEF45"})
	cols := sharedOptionColumns(len(opts), 0)
	if cols != 3 {
		t.Fatalf("shared columns for 24 videos = %d, want 3", cols)
	}
	p.videoRows.Set(buildOptionRows(sniff.OptionKindVideo, opts, cols))
	tt := ui.NewTester(p.View, 880, 820)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	tabs, ok := tt.Find("音视频")
	if !ok {
		t.Fatalf("tabs not found; texts=%q", tt.Texts())
	}
	firstBefore, ok := tt.Find("画质00 · avc1 · mp4")
	if !ok {
		t.Fatalf("first format card not found; texts=%q", tt.Texts())
	}
	hover := ui.Point{X: 500, Y: tabs.Y + 80}
	tt.MoveTo(hover)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	tt.Wheel(hover, 0, 80, true, 0)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	firstAfter, ok := tt.Find("画质00 · avc1 · mp4")
	if !ok {
		t.Fatalf("first format card missing after wheel; texts=%q", tt.Texts())
	}
	if firstAfter.Y >= firstBefore.Y {
		t.Fatalf("wheel did not scroll the formats: before=%+v after=%+v", firstBefore, firstAfter)
	}

	// A point inside the scroll viewport where the vertical thumb is painted.
	probeY := int(tabs.Y + 120)
	img := tt.Image()
	// In this page-level Tester (no shell/kit theme) the page background is
	// MyGo default white and the card surface is #F4F4F5. Scan from the right
	// page margin to the first non-white pixel: that is the shared card border.
	borderX := -1
	for x := 879; x >= 800; x-- {
		if img.RGBAAt(x, probeY) != (color.RGBA{R: 255, G: 255, B: 255, A: 255}) {
			borderX = x
			break
		}
	}
	if borderX < 0 {
		t.Fatalf("shared white card border not found at y=%d", probeY)
	}
	border := img.RGBAAt(borderX, probeY)
	thumb := img.RGBAAt(borderX-1, probeY)
	surface := img.RGBAAt(borderX-7, probeY)
	if thumb == border || thumb == surface {
		t.Fatalf("no scrollbar thumb flush against white card border x=%d y=%d: border=%v thumb=%v left=%v", borderX, probeY, border, thumb, surface)
	}
	for i := 1; i <= 6; i++ {
		if got := img.RGBAAt(borderX-i, probeY); got != thumb {
			t.Fatalf("scrollbar thumb not contiguous at x=%d (border x=%d): got=%v want=%v", borderX-i, borderX, got, thumb)
		}
	}
	if surface.R < 235 {
		t.Fatalf("left of scrollbar should be the white card surface, got %v at x=%d", surface, borderX-7)
	}
	// The content right padding (14 DIP) keeps the last card inside the white
	// area rather than under the scrollbar: the thumb starts at borderX-6,
	// while a rightmost card ends 14 DIP before the card border.
	third, ok := tt.Find("画质02 · avc1 · mp4")
	if !ok {
		t.Fatalf("third format card not found; texts=%q", tt.Texts())
	}
	if gap := float32(borderX) - (third.X + third.W); gap < 13 || gap > 15 {
		t.Fatalf("rightmost content card ends %.2f DIP before card border x=%d, want about 14: card=%+v", gap, borderX, third)
	}
}
