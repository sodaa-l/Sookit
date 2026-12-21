package monitorpage

import (
	"context"
	"testing"
	"time"

	"sookit/internal/sniff"
)

func rectDiff(a, b float32) float32 {
	if a > b {
		return a - b
	}
	return b - a
}

// TestMonitorCardGridMatchesCompletedThumbnailSize guard the monitor grid: the
// 16:9 covers follow the same 250-500 DIP auto-fill columns as the completed
// page, and the card chrome and action buttons shrink with them instead of
// keeping the old half-pane 520 DIP card.
func TestMonitorCardGridMatchesCompletedThumbnailSize(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = time.Hour
	scheduled := 0.0
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		return &sniff.LiveStatus{LiveStatus: "is_upcoming", Title: "布局测试视频", Channel: "测试频道", ScheduledStartTime: &scheduled}, nil
	}
	h.p.FetchCover = func(context.Context, string) ([]byte, error) { return testCoverPNG(t), nil }
	scheduled = h.p.nowUnix() + 3600
	h.addURL("https://www.youtube.com/watch?v=abcdefghijk")
	h.waitText("布局测试视频")
	h.waitText("立即开始")
	h.waitFor("cover bitmap loaded", func() bool {
		_, ok := h.tt.AccessNamed("监控封面")
		return ok
	})

	check := func(tag string) {
		t.Helper()
		title, ok := h.tt.Find("布局测试视频")
		if !ok {
			t.Fatalf("%s: title not found", tag)
		}
		cover, ok := h.tt.AccessNamed("监控封面")
		if !ok {
			t.Fatalf("%s: loaded cover image not found", tag)
		}
		wantH := title.W * 9.0 / 16.0
		if wantH < 140 {
			wantH = 140 // same MinHeight as the completed page cover
		}
		if rectDiff(cover.Bounds.W, title.W) > 0.5 || rectDiff(cover.Bounds.H, wantH) > 0.5 {
			t.Errorf("%s: cover = %.1fx%.1f, want %.1fx%.1f (fill card width, 16:9, min 140)",
				tag, cover.Bounds.W, cover.Bounds.H, title.W, wantH)
		}
		if title.W < 228 || title.W > 300 {
			t.Errorf("%s: cover width = %.1f, want the completed grid's 230-295 DIP range", tag, title.W)
		}
		var bw, bh float32
		for _, label := range []string{"观看", "立即开始", "删除"} {
			r, ok := h.tt.Find(label)
			if !ok {
				t.Fatalf("%s: button %q not found", tag, label)
			}
			if bw == 0 {
				bw, bh = r.W, r.H
			}
			// The plain buttons carry a 1 DIP border the accent button does not;
			// allow that 2 DIP difference while keeping the three equal share.
			if rectDiff(r.W, bw) > 2.5 || rectDiff(r.H, bh) > 0.5 {
				t.Errorf("%s: button %q = %.1fx%.1f, want equal-width buttons %.1fx%.1f", tag, label, r.W, r.H, bw, bh)
			}
		}
		if rectDiff(bh, 34) > 0.5 {
			t.Errorf("%s: button height = %.1f, want the comfortable 34 DIP style", tag, bh)
		}
		// Page padding 24 + grid padding 8 + card border 1 + card padding 12:
		// content must stay clear of the card surface edge.
		if title.X < 45-0.5 {
			t.Errorf("%s: content starts at x=%.1f, want at least 45 DIP from the window edge", tag, title.X)
		}
	}

	check("881")
	h.tt.Resize(1400, 640)
	h.tt.Frame()
	check("1400")
	h.tt.Resize(700, 640)
	h.tt.Frame()
	check("700")
	h.checkClean()
}
