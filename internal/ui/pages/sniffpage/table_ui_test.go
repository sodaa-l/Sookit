package sniffpage

import (
	"fmt"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sookit/internal/sniff"
	"sookit/internal/ui/kit"
)

func mountRedesignedTable(t *testing.T, width, height float32) (*Page, *ui.Tester) {
	t.Helper()
	env := newTestEnv(t)
	p := env.page
	info := sampleInfo()
	p.info.Set(info)
	p.buildTable(info)
	p.viewMode.Set(ViewTable)
	tt := ui.NewTester(func() {
		kit.InstallTheme(ui.Current())
		p.View()
	}, width, height)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	return p, tt
}

// TestTableHeaderAndRowsShareResponsiveColumns verifies the redesign at both
// the normal and minimum main-pane widths: all seven tracks fit without
// overlap, data columns fill to the right inner edge instead of stopping
// after a fixed-width block, and header cells align with row cells.
func TestTableHeaderAndRowsShareResponsiveColumns(t *testing.T) {
	for _, width := range []float32{930, 766} {
		t.Run(fmt.Sprintf("width_%d", int(width)), func(t *testing.T) {
			p, tt := mountRedesignedTable(t, width, 820)
			headers := []string{"选择", "ID", "类型", "质量", "编码", "语言", "扩展名"}
			rects := make([]ui.Rect, len(headers))
			prevRight := float32(-1)
			for i, label := range headers {
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("header %q not found; texts=%q", label, tt.Texts())
				}
				rects[i] = r
				if r.X <= prevRight {
					t.Fatalf("header %q at X=%.2f overlaps or does not follow previous column ending at %.2f", label, r.X, prevRight)
				}
				if r.W < 12 {
					t.Fatalf("header %q has implausibly narrow width %.2f", label, r.W)
				}
				prevRight = r.X + r.W
			}
			// The last column ends near the card right inner edge, not around the
			// old fixed-width table end. With kit theme and Tester at this width,
			// expected ext label right edge is width-61 (24 page side + 14 outer
			// inset + 14 cell inset + 8 cell right padding + 1 border).
			if prevRight < width-68 {
				t.Fatalf("table columns stop at X=%.2f in a %.0f wide pane; they should fill the width (expected right edge >= %.2f)", prevRight, width, width-68)
			}
			// Row 137 has unique values in the ID/codec columns and is visible.
			rowChecks := []struct {
				col  int
				text string
			}{
				{1, "137"}, {2, "视频流"}, {3, "1080p"}, {4, "avc1"}, {6, "mp4"},
			}
			for _, rc := range rowChecks {
				r, ok := tt.Find(rc.text)
				if !ok {
					t.Fatalf("row cell %q not found; texts=%q", rc.text, tt.Texts())
				}
				if math.Abs(float64(r.X-rects[rc.col].X)) > 0.6 {
					t.Fatalf("row %q X=%.2f differs from header %q X=%.2f", rc.text, r.X, headers[rc.col], rects[rc.col].X)
				}
				if math.Abs(float64(r.W-rects[rc.col].W)) > 0.6 {
					t.Fatalf("row %q W=%.2f differs from header %q W=%.2f", rc.text, r.W, headers[rc.col], rects[rc.col].W)
				}
			}
			// The checkbox sits at the same left edge as its header label.
			cb, ok := tt.Find("选择 137")
			if !ok {
				t.Fatalf("checkbox 选择 137 not found; texts=%q", tt.Texts())
			}
			if math.Abs(float64(cb.X-rects[0].X)) > 0.6 {
				t.Fatalf("checkbox X=%.2f differs from 选择 header X=%.2f", cb.X, rects[0].X)
			}
			// Row pitch: every row is 44*2/3 = 29.333 DIP tall after the
			// follow-up request to cut row vertical space by one third.
			formats := p.tableFormats.Peek()
			if len(formats) < 2 {
				t.Fatalf("need at least two rows, got %d", len(formats))
			}
			prevY := float32(0)
			for i, f := range formats {
				r, ok := tt.Find(f.FormatID)
				if !ok {
					t.Fatalf("row %s not found; texts=%q", f.FormatID, tt.Texts())
				}
				if i > 0 {
					if pitch := r.Y - prevY; math.Abs(float64(pitch-tableRowHeight)) > 0.2 {
						t.Fatalf("row %d pitch=%.3f DIP, want %.3f (two thirds of the original 44 DIP)", i, pitch, tableRowHeight)
					}
				}
				prevY = r.Y
			}
		})
	}
}

// TestTableStickyHeaderZebraAndFill checks the visual layers of the redesign:
// a tinted header band, alternating row fills, and a header that stays put
// while the format rows scroll beneath it.
func TestTableStickyHeaderZebraAndFill(t *testing.T) {
	p, tt := mountRedesignedTable(t, 930, 820)
	img := tt.Image()
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	headerID, ok := tt.Find("ID")
	if !ok {
		t.Fatalf("ID header not found; texts=%q", tt.Texts())
	}
	headerProbeX := int(headerID.X + headerID.W - 4)
	headerProbeY := int(headerID.Y + headerID.H/2)
	headerPixel := img.RGBAAt(headerProbeX, headerProbeY)
	if headerPixel == white {
		t.Fatalf("header band is plain white, expected an accent-tinted fill: %v", headerPixel)
	}
	// Header height: the tinted band was 40 DIP and must now be 40*3/4=30
	// DIP after the follow-up. Scan a blank column inside the band (near the
	// right of the ID header cell, away from rounded corners and glyphs).
	top, bottom := headerProbeY, headerProbeY
	for top > 0 && img.RGBAAt(headerProbeX, top-1) != white {
		top--
	}
	for bottom+1 < 820 && img.RGBAAt(headerProbeX, bottom+1) != white {
		bottom++
	}
	if got := float32(bottom - top + 1); math.Abs(float64(got-tableHeaderHeight)) > 1.0 {
		t.Fatalf("header band painted height=%.2f DIP, want %.2f (three quarters of the original 40 DIP)", got, tableHeaderHeight)
	}
	formats := p.tableFormats.Peek()
	if len(formats) < 3 {
		t.Fatalf("need at least 3 formats, got %d", len(formats))
	}
	// Sample a blank area of the ID cell for row index 1 (zebra tint) and
	// index 2 (the plain surface). Row 0 is the pre-selected accent row.
	rowPixel := func(formatID string) color.RGBA {
		t.Helper()
		r, ok := tt.Find(formatID)
		if !ok {
			t.Fatalf("row %s not found; texts=%q", formatID, tt.Texts())
		}
		return img.RGBAAt(int(r.X+r.W-5), int(r.Y+r.H/2))
	}
	odd := rowPixel(formats[1].FormatID)
	even := rowPixel(formats[2].FormatID)
	if odd == even {
		t.Fatalf("alternating rows share the same fill %v (ID cells: %s/%s)", odd, formats[1].FormatID, formats[2].FormatID)
	}
	if even != white {
		t.Fatalf("even row should show the white surface, got %v", even)
	}
	// The sample's six rows fit at the new 29.33 DIP pitch, so add extra audio
	// formats to force overflow and exercise the sticky header.
	info := p.info.Peek()
	if info == nil {
		t.Fatal("table info missing")
	}
	for i := 0; i < 18; i++ {
		info.Formats = append(info.Formats, sniff.Format{
			FormatID: fmt.Sprintf("extra-%02d", i), Ext: "mp4", Type: sniff.TypeAudioOnly,
			Quality: fmt.Sprintf("%dkbps", 10+i), ACodec: "aac", Abr: 10 + i,
		})
	}
	p.buildTable(info)
	tt.Frame()
	tt.Frame()
	formats = p.tableFormats.Peek()
	if len(formats) < 6 {
		t.Fatalf("need at least six rows for overflow test, got %d", len(formats))
	}
	// Sticky header: wheel inside a visible row near the top; rows move up
	// but the header stays. Index 4 leaves room for a 60 DIP scroll to stay
	// below the fixed header rather than being clipped above it.
	rowID := formats[4].FormatID
	rowBefore, ok := tt.Find(rowID)
	if !ok {
		t.Fatalf("row %s not found before scroll; texts=%q", rowID, tt.Texts())
	}
	hover := ui.Point{X: 300, Y: rowBefore.Y + rowBefore.H/2}
	tt.MoveTo(hover)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	tt.Wheel(hover, 0, 60, true, 0)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	headerAfter, ok := tt.Find("ID")
	if !ok {
		t.Fatalf("ID header disappeared after scrolling")
	}
	rowAfter, ok := tt.Find(rowID)
	if !ok {
		t.Fatalf("row %s disappeared after scrolling", rowID)
	}
	if math.Abs(float64(headerAfter.Y-headerID.Y)) > 0.1 {
		t.Fatalf("table header moved while scrolling: before Y=%.2f after Y=%.2f", headerID.Y, headerAfter.Y)
	}
	if rowAfter.Y >= rowBefore.Y {
		t.Fatalf("wheel did not scroll rows under the header: before=%+v after=%+v", rowBefore, rowAfter)
	}
	// The scrolled rows must stay below the fixed header chip.
	if rowAfter.Y < headerAfter.Y+headerAfter.H+8 {
		t.Fatalf("scrolled row %s overlaps the fixed header: header=%+v row=%+v", rowID, headerAfter, rowAfter)
	}
}
