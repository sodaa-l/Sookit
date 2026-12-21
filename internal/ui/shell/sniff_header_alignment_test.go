package shell

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"sookit/internal/ui/pages/sniffpage"
)

// TestSniffHeaderTitleTopMatchesSelectedSidebarRow locks the requested
// alignment in the real shell: the first dark ink row of the 22 DIP
// "视频嗅探" page title is the same row as the top of the selected sidebar
// row. The alignment is kept both with the 46 DIP hidden title bar (normal
// window) and without window controls (full screen).
func TestSniffHeaderTitleTopMatchesSelectedSidebarRow(t *testing.T) {
	sp := sniffpage.New(nil)
	h := New([]Page{{ID: "sniff", Title: "视频嗅探", View: sp.View}})
	h.Current = ui.NewSignal("sniff")
	tt := ui.NewTester(h.View(), 1131, 731)
	t.Cleanup(tt.Close)
	tt.SetDark(false)

	requireAligned := func(phase string) {
		t.Helper()
		tt.Frame()
		row, ok := tt.Find("视频嗅探")
		if !ok {
			t.Fatalf("%s: selected sidebar row 视频嗅探 not found; texts=%q", phase, tt.Texts())
		}
		if row.Y < 53.99 || row.Y > 54.01 {
			t.Fatalf("%s: selected sidebar row Y = %.2f, want 54 DIP", phase, row.Y)
		}
		// Find the first row painted with the dark title ink. The accent-tinted
		// header icon tile and the accent status badge stay above the threshold;
		// the title starts to the right of the 44 DIP tile and its 12 DIP gap.
		img := tt.Image()
		titleTop := -1
		for y := 0; y < 160 && titleTop < 0; y++ {
			for x := int(sidebarWidth) + 70; x < int(sidebarWidth)+250; x++ {
				c := img.RGBAAt(x, y)
				if c.R < 90 && c.G < 110 && c.B < 110 {
					titleTop = y
					break
				}
			}
		}
		if titleTop < 0 {
			t.Fatalf("%s: title ink not found in the header", phase)
		}
		if titleTop != int(row.Y) {
			t.Errorf("%s: title ink top Y = %d, selected sidebar row top Y = %.2f, want flush", phase, titleTop, row.Y)
		}
	}

	// Normal window: the hidden title bar reports 46 DIP plus the three
	// right-hand caption buttons, as in the production window.
	tt.SetTitleBar(ui.TitleBar{Height: 46, Right: 138})
	requireAligned("with title bar")

	// Full screen removes the title bar but keeps the sidebar; the title must
	// stay on the same line as the selected row.
	tt.SetTitleBar(ui.TitleBar{})
	requireAligned("without title bar")
	cleanShellTester(t, tt)
}
