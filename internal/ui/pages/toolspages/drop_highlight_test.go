package toolspages

import (
	"image"
	"image/color"
	"math"
	"path/filepath"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/ui/kit"
)

// newDropThemeTester mirrors the shell's theme installation so drag-hint
// palette tokens resolve to Sookit's mint/dodge-blue and light/dark themes.
func newDropThemeTester(t *testing.T, view func()) *ui.Tester {
	t.Helper()
	t.Cleanup(func() { _ = kit.ApplyAccent(kit.DefaultAccent) })
	tt := ui.NewTester(func() {
		kit.InstallTheme(ui.Current())
		view()
	}, 1100, 1100)
	t.Cleanup(tt.Close)
	tt.Frame()
	return tt
}

type toolDropCase struct {
	name      string
	newView   func() func()
	primary   string
	secondary string
	output    string
}

func TestToolDropHighlightTracksActualTarget(t *testing.T) {
	cases := []toolDropCase{
		{"burn", func() func() { p := NewBurn(nil); return p.View }, "视频文件路径", "字幕文件路径", "输出目录路径"},
		{"replace", func() func() { p := NewReplace(nil); return p.View }, "视频文件路径", "音频文件路径", "输出目录路径"},
		{"extract", func() func() { p := NewExtract(nil); return p.View }, "视频文件路径", "", "输出目录路径"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tt := newDropThemeTester(t, tc.newView())
			// Dragging from Explorer leaves Sookit's window inactive. Hover
			// feedback must still use the real theme accent, not the grey fade.
			tt.SetWindowActive(false)
			accent := s.Hex(kit.AccentMint)
			fields := []string{tc.primary, tc.output}
			if tc.secondary != "" {
				fields = append(fields, tc.secondary)
			}
			base := make(map[string]ui.Rect, len(fields))
			for _, label := range fields {
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("%s input %q not found; texts=%q", tc.name, label, tt.Texts())
				}
				base[label] = r
			}
			assertNoDropRings(t, tt, fields, base, accent, "initial")
			assertDropGeometry(t, tt, fields, base, "initial")

			// Hovering each accepting input lights only that exact input.
			chosen := tc.secondary
			if chosen == "" {
				chosen = tc.primary
			}
			if !tt.DragFiles(centerOf(base[chosen])) {
				t.Fatalf("dragged files over %q were not taken", chosen)
			}
			assertDropRings(t, tt, fields, base, accent, "hover "+chosen, map[string]bool{chosen: true})
			assertDropGeometry(t, tt, fields, base, "hover "+chosen)

			// Moving directly between two drop targets hands the hint over
			// instead of leaving both highlighted or the old one stuck.
			if chosen != tc.primary {
				tt.DragFiles(centerOf(base[tc.primary]))
				assertDropRings(t, tt, fields, base, accent, "hover "+tc.primary, map[string]bool{tc.primary: true})
				assertDropGeometry(t, tt, fields, base, "hover "+tc.primary)
			}

			// Output-directory fields do not accept files themselves. Drag hints
			// follow the page-wide destination, which defaults to the primary input.
			tt.DragFiles(centerOf(base[tc.output]))
			assertDropRings(t, tt, fields, base, accent, "hover output fallback", map[string]bool{tc.primary: true})
			assertDropGeometry(t, tt, fields, base, "hover output fallback")

			// Leaving the window removes every hint.
			tt.DragFilesOut()
			assertNoDropRings(t, tt, fields, base, accent, "after drag exit")

			fallback := tc.primary
			if tc.secondary != "" {
				if err := tt.Focus(tc.secondary); err != nil {
					t.Fatalf("focus %q: %v", tc.secondary, err)
				}
				fallback = tc.secondary
				// A focused input already has its focus border; the drag hint is
				// the additional outer ring and must only appear during a drag.
				assertNoDropRings(t, tt, fields, base, accent, "focused second input alone")
				tt.DragFiles(centerOf(base[tc.primary]))
				assertDropRings(t, tt, fields, base, accent, "hover primary while secondary focused", map[string]bool{tc.primary: true})
				tt.DragFilesOut()
				assertNoDropRings(t, tt, fields, base, accent, "after leaving primary while secondary focused")
			} else {
				// Extraction always targets its video input, even when the
				// output-directory input has keyboard focus.
				if err := tt.Focus(tc.output); err != nil {
					t.Fatalf("focus %q: %v", tc.output, err)
				}
				assertNoDropRings(t, tt, fields, base, accent, "focused output alone")
			}

			// Page-wide drops highlight the actual focused fallback, not the
			// output field under the pointer.
			tt.DragFiles(centerOf(base[tc.output]))
			assertDropRings(t, tt, fields, base, accent, "hover output with focused fallback", map[string]bool{fallback: true})
			assertDropGeometry(t, tt, fields, base, "hover output with focused fallback")
			tt.DragFilesOut()
			assertNoDropRings(t, tt, fields, base, accent, "exit before drops")

			// Dropping over the output field fills the highlighted fallback and
			// clears the hint immediately; the output path itself stays untouched.
			fallbackPath := filepath.Join(t.TempDir(), "fallback.mp4")
			if !tt.DropFiles(centerOf(base[tc.output]), fallbackPath) {
				t.Fatal("drop over output field was not taken by the page")
			}
			assertNoDropRings(t, tt, fields, base, accent, "after fallback drop")
			if got := inputValue(t, tt, fallback); got != fallbackPath {
				t.Fatalf("fallback drop filled %q = %q, want %q", fallback, got, fallbackPath)
			}
			if got := inputValue(t, tt, tc.output); got != "" {
				t.Fatalf("output field changed by file drop: %q", got)
			}
			other := tc.primary
			if fallback == tc.primary {
				other = tc.secondary
			}
			if other != "" {
				if got := inputValue(t, tt, other); got != "" {
					t.Fatalf("non-target input %q changed by drop: %q", other, got)
				}
			}

			if err := tt.Focus(tc.primary); err != nil {
				t.Fatalf("focus %q: %v", tc.primary, err)
			}
			primaryPath := filepath.Join(t.TempDir(), "primary.mp4")
			if !tt.DropFiles(centerOf(base[tc.primary]), primaryPath) {
				t.Fatal("drop over primary input was not taken by the input")
			}
			assertNoDropRings(t, tt, fields, base, accent, "after primary drop")
			if got := inputValue(t, tt, tc.primary); got != primaryPath {
				t.Fatalf("primary drop filled %q = %q, want %q", tc.primary, got, primaryPath)
			}
			assertDropGeometry(t, tt, fields, base, "after drops")
			checkClean(t, tt)
		})
	}
}

func TestToolDropHighlightFollowsThemeAndAccent(t *testing.T) {
	tp := NewBurn(nil)
	tt := newDropThemeTester(t, tp.View)
	fields := []string{"视频文件路径", "字幕文件路径", "输出目录路径"}
	base := make(map[string]ui.Rect, len(fields))
	for _, label := range fields {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("input %q not found", label)
		}
		base[label] = r
	}
	variants := []struct {
		name   string
		dark   bool
		accent string
	}{
		{"light mint", false, kit.AccentMint},
		{"dark mint", true, kit.AccentMint},
		{"light dodge blue", false, kit.AccentDodgeBlue},
		{"dark dodge blue", true, kit.AccentDodgeBlue},
	}
	for _, tc := range variants {
		t.Run(tc.name, func(t *testing.T) {
			tt.DragFilesOut()
			tt.SetDark(tc.dark)
			tt.SetWindowActive(false)
			if err := kit.ApplyAccent(tc.accent); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			accent := s.Hex(tc.accent)
			other := s.Hex(kit.AccentDodgeBlue)
			if tc.accent == kit.AccentDodgeBlue {
				other = s.Hex(kit.AccentMint)
			}

			assertNoDropRings(t, tt, fields, base, accent, "idle before drag")
			tt.DragFiles(centerOf(base["字幕文件路径"]))
			assertDropRings(t, tt, fields, base, accent, "hover subtitle", map[string]bool{"字幕文件路径": true})
			assertNoDropRings(t, tt, fields, base, other, "hover should not use previous accent")
			// Returning focus to Sookit must not change the drag hint color.
			tt.SetWindowActive(true)
			assertDropRings(t, tt, fields, base, accent, "hover subtitle while window active", map[string]bool{"字幕文件路径": true})
			tt.DragFiles(centerOf(base["视频文件路径"]))
			assertDropRings(t, tt, fields, base, accent, "handoff to video", map[string]bool{"视频文件路径": true})
			tt.SetWindowActive(false)
			assertDropRings(t, tt, fields, base, accent, "hover video after window loses focus", map[string]bool{"视频文件路径": true})
			tt.DragFilesOut()
			assertNoDropRings(t, tt, fields, base, accent, "after drag exit")
			assertDropGeometry(t, tt, fields, base, "after drag exit")
		})
	}
	checkClean(t, tt)
}

func TestRecordDropOverIgnoresStaleLeave(t *testing.T) {
	sig := ui.NewSignal("")
	recordDropOver(sig, dropTargetVideo, true)
	recordDropOver(sig, dropTargetSubtitle, true)
	// A late leave from the previous input must not erase the new target.
	recordDropOver(sig, dropTargetVideo, false)
	if got := sig.Peek(); got != dropTargetSubtitle {
		t.Fatalf("current drag target = %q after stale leave, want %q", got, dropTargetSubtitle)
	}
	// Leaving the current target clears it.
	recordDropOver(sig, dropTargetSubtitle, false)
	if got := sig.Peek(); got != "" {
		t.Fatalf("drag target = %q after current leave, want empty", got)
	}
}

func inputValue(t *testing.T, tt *ui.Tester, label string) string {
	t.Helper()
	info, ok := tt.AccessNamed(label)
	if !ok {
		t.Fatalf("input %q not found in accessibility tree", label)
	}
	return info.Value
}

func centerOf(r ui.Rect) ui.Point {
	return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
}

func assertDropGeometry(t *testing.T, tt *ui.Tester, fields []string, want map[string]ui.Rect, phase string) {
	t.Helper()
	for _, label := range fields {
		got, ok := tt.Find(label)
		if !ok {
			t.Fatalf("%s: input %q disappeared", phase, label)
		}
		w := want[label]
		if math.Abs(float64(got.X-w.X)) > 0.01 || math.Abs(float64(got.Y-w.Y)) > 0.01 ||
			math.Abs(float64(got.W-w.W)) > 0.01 || math.Abs(float64(got.H-w.H)) > 0.01 {
			t.Fatalf("%s: input %q geometry changed from %+v to %+v", phase, label, w, got)
		}
	}
}

func assertDropRings(t *testing.T, tt *ui.Tester, fields []string, rects map[string]ui.Rect, accent s.Color, phase string, want map[string]bool) {
	t.Helper()
	img := tt.Image()
	for _, label := range fields {
		got := hasDropRing(img, rects[label], accent)
		if got != want[label] {
			t.Fatalf("%s: input %q accent ring=%v, want %v (accent=%+v; nearby=%v)", phase, label, got, want[label], accent, nearbyPixels(img, rects[label]))
		}
	}
}

func assertNoDropRings(t *testing.T, tt *ui.Tester, fields []string, rects map[string]ui.Rect, accent s.Color, phase string) {
	t.Helper()
	assertDropRings(t, tt, fields, rects, accent, phase, nil)
}

// hasDropRing scans a narrow band immediately outside each edge, away from
// the rounded corners. The normal focus border is inside the input; only the
// drag-over hint paints the 2 DIP accent shadow outside it.
func hasDropRing(img *image.RGBA, r ui.Rect, accent s.Color) bool {
	x0 := int(math.Floor(float64(r.X)))
	x1 := int(math.Ceil(float64(r.X + r.W)))
	y0 := int(math.Floor(float64(r.Y)))
	y1 := int(math.Ceil(float64(r.Y + r.H)))
	midX, midY := (x0+x1)/2, (y0+y1)/2
	match := func(x, y int) bool {
		if !image.Pt(x, y).In(img.Rect) {
			return false
		}
		c := img.RGBAAt(x, y)
		if c.A < 240 {
			return false
		}
		return abs8(c.R, accent.R) <= 2 && abs8(c.G, accent.G) <= 2 && abs8(c.B, accent.B) <= 2
	}
	for d := 1; d <= 4; d++ {
		for off := -4; off <= 4; off++ {
			if match(x0-d, midY+off) || match(x1-1+d, midY+off) ||
				match(midX+off, y0-d) || match(midX+off, y1-1+d) {
				return true
			}
		}
	}
	return false
}

func nearbyPixels(img *image.RGBA, r ui.Rect) []color.RGBA {
	x0 := int(math.Floor(float64(r.X)))
	x1 := int(math.Ceil(float64(r.X + r.W)))
	y0 := int(math.Floor(float64(r.Y)))
	y1 := int(math.Ceil(float64(r.Y + r.H)))
	midX, midY := (x0+x1)/2, (y0+y1)/2
	var out []color.RGBA
	for d := 1; d <= 3; d++ {
		for _, p := range [][2]int{{x0 - d, midY}, {x1 - 1 + d, midY}, {midX, y0 - d}, {midX, y1 - 1 + d}} {
			if image.Pt(p[0], p[1]).In(img.Rect) {
				out = append(out, img.RGBAAt(p[0], p[1]))
			}
		}
	}
	return out
}

func abs8(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}
