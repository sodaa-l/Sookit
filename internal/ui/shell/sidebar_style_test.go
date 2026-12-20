package shell

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sookit/internal/ui/kit"
)

// TestSidebarItemLookAndHoverTransition locks the requested navigation look:
// fixed 34 DIP rows, SurfacePressed selection in and out of sidebar focus,
// ordinary text color and Accent icons in every state, a 120 ms hover color
// fade, and blue SurfacePressed tokens when the accent is Dodge Blue.
func TestSidebarItemLookAndHoverTransition(t *testing.T) {
	t.Cleanup(func() { _ = kit.ApplyAccent(kit.DefaultAccent) })
	if err := kit.ApplyAccent(kit.AccentMint); err != nil {
		t.Fatal(err)
	}
	h := New([]Page{
		statePage("alpha", "Alpha", "Alpha 页面", "sniff"),
		statePage("beta", "Beta", "Beta 页面", "settings"),
	})
	h.Current = ui.NewSignal("alpha")
	tt := ui.NewTester(h.View(), 1000, 700)
	t.Cleanup(tt.Close)
	tt.SetDark(false)

	alpha, ok := tt.Find("Alpha")
	if !ok {
		t.Fatalf("Alpha sidebar item not found; texts=%q", tt.Texts())
	}
	if alpha.H < 33.99 || alpha.H > 34.01 {
		t.Errorf("Alpha row height = %.2f, want fixed 34 DIP", alpha.H)
	}
	// Right-hand blank part of the row, clear of its icon (left 8..24) and
	// text (from left 32); all geometry is in DIP and the Tester is 1x.
	sampleX, sampleY := int(alpha.X+alpha.W-20), int(alpha.Y+alpha.H/2)
	rgba := func(x, y int) string {
		c := tt.Image().RGBAAt(x, y)
		return "rgba(" + itoa(int(c.R)) + "," + itoa(int(c.G)) + "," + itoa(int(c.B)) + "," + itoa(int(c.A)) + ")"
	}
	at := func(x, y int) [4]uint8 {
		c := tt.Image().RGBAAt(x, y)
		return [4]uint8{c.R, c.G, c.B, c.A}
	}
	requireColor := func(phase string, x, y int, r, g, b, a uint8) {
		t.Helper()
		if got := at(x, y); got != [4]uint8{r, g, b, a} {
			t.Errorf("%s at (%d,%d) = %s, want rgba(%d,%d,%d,%d)", phase, x, y, rgba(x, y), r, g, b, a)
		}
	}
	// Warm dark pixels in the label area and mint-accent pixels in the 16x16
	// icon area. Both counts stay present after clicking: focused selection
	// must not turn the icon AccentText/white or the text white.
	labelInk := func(r ui.Rect) int {
		n := 0
		im := tt.Image()
		for y := int(r.Y + 6); y < int(r.Y+r.H-6); y++ {
			for x := int(r.X + 32); x < int(r.X+110); x++ {
				c := im.RGBAAt(x, y)
				if c.R < 90 && c.G < 110 && c.B < 110 {
					n++
				}
			}
		}
		return n
	}
	accentInk := func(r ui.Rect, ar, ag, ab int) int {
		n := 0
		im := tt.Image()
		for y := int(r.Y + 9); y < int(r.Y+25); y++ {
			for x := int(r.X + 8); x < int(r.X+24); x++ {
				c := im.RGBAAt(x, y)
				if absInt(int(c.R)-ar) < 70 && absInt(int(c.G)-ag) < 70 && absInt(int(c.B)-ab) < 70 {
					n++
				}
			}
		}
		return n
	}

	// Initially Alpha is chosen while the Sidebar has no focus.
	requireColor("mint selected row", sampleX, sampleY, 220, 237, 232, 255) // SurfacePressed #DCEDE8
	if ink := labelInk(alpha); ink < 20 {
		t.Errorf("selected row label dark/ordinary-color pixels = %d, want >= 20", ink)
	}
	if ink := accentInk(alpha, 58, 155, 138); ink < 20 {
		t.Errorf("selected row accent icon pixels = %d, want >= 20", ink)
	}

	// Clicking Alpha focuses the Sidebar. Move the pointer off the row and let
	// the color transition finish: the chosen background must stay
	// SurfacePressed, not become the old focused Accent fill.
	if err := tt.Click("Alpha"); err != nil {
		t.Fatal(err)
	}
	tt.MoveTo(ui.Point{X: 900, Y: 600})
	tt.Advance(200 * time.Millisecond)
	if !tt.Focused("Alpha") {
		t.Fatal("Alpha click did not focus its Sidebar tree")
	}
	requireColor("focused selected row", sampleX, sampleY, 220, 237, 232, 255)
	if ink := labelInk(alpha); ink < 20 {
		t.Errorf("focused selected row label dark/ordinary-color pixels = %d, want >= 20", ink)
	}
	if ink := accentInk(alpha, 58, 155, 138); ink < 20 {
		t.Errorf("focused selected row accent icon pixels = %d, want >= 20", ink)
	}

	// Hovering the already-selected Alpha row must not change its background:
	// it stays SurfacePressed in full, also with the Sidebar focused.
	tt.MoveTo(ui.Point{X: float32(sampleX), Y: float32(sampleY)})
	tt.Advance(200 * time.Millisecond)
	requireColor("selected row while hovered", sampleX, sampleY, 220, 237, 232, 255)
	tt.MoveTo(ui.Point{X: 900, Y: 600})
	tt.Advance(200 * time.Millisecond)

	// When the window loses the user's input, the selected SurfacePressed row
	// uses the neutral pressed grays instead of its accent-tinted value, like
	// the accent controls MyGo dims via InactiveAccent. Re-activating restores
	// the accent-tinted #DCEDE8 after the same 120 ms color fade.
	tt.SetWindowActive(false)
	tt.Advance(200 * time.Millisecond)
	requireColor("inactive selected row", sampleX, sampleY, 221, 221, 225, 255) // #DDDDE1
	tt.SetWindowActive(true)
	tt.Advance(200 * time.Millisecond)
	requireColor("reactivated selected row", sampleX, sampleY, 220, 237, 232, 255)

	// Unselected Beta: its hover background fades from transparent/white to
	// SurfaceHover #EFF6F4 (239,246,244) over 120 ms. Immediately after the
	// 16 ms frame of MoveTo it is partway through, not at either endpoint.
	beta, ok := tt.Find("Beta")
	if !ok {
		t.Fatalf("Beta sidebar item not found; texts=%q", tt.Texts())
	}
	if beta.H < 33.99 || beta.H > 34.01 {
		t.Errorf("Beta row height = %.2f, want fixed 34 DIP", beta.H)
	}
	bx, by := int(beta.X+beta.W-20), int(beta.Y+beta.H/2)
	requireColor("Beta before hover", bx, by, 255, 255, 255, 255)
	tt.MoveTo(ui.Point{X: float32(bx), Y: float32(by)})
	half := at(bx, by)
	if half == [4]uint8{255, 255, 255, 255} || half == [4]uint8{239, 246, 244, 255} {
		t.Errorf("Beta after first 16 ms hover frame = %s, want an intermediate fading color", rgba(bx, by))
	}
	tt.Advance(40 * time.Millisecond)
	if mid := at(bx, by); mid == [4]uint8{255, 255, 255, 255} || mid == [4]uint8{239, 246, 244, 255} {
		t.Errorf("Beta after 56 ms hover = %s, want still fading toward SurfaceHover", rgba(bx, by))
	}
	tt.Advance(150 * time.Millisecond)
	requireColor("Beta hover settled", bx, by, 239, 246, 244, 255) // SurfaceHover #EFF6F4

	// Dodge Blue keeps the same sidebar rules, but SurfacePressed must come
	// from the blue theme tokens rather than the old mint-tinted surface.
	tt.MoveTo(ui.Point{X: 900, Y: 600})
	tt.Advance(200 * time.Millisecond)
	if err := kit.ApplyAccent(kit.AccentDodgeBlue); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	requireColor("Dodge Blue selected row", sampleX, sampleY, 210, 236, 255, 255) // #D2ECFF
	if ink := accentInk(alpha, 0, 152, 255); ink < 5 {
		t.Errorf("Dodge Blue selected icon accent pixels = %d, want >= 5 of #0098ff", ink)
	}
	// The inactive neutral gray applies under Dodge Blue too.
	tt.SetWindowActive(false)
	tt.Advance(200 * time.Millisecond)
	requireColor("Dodge Blue inactive selected row", sampleX, sampleY, 221, 221, 225, 255) // #DDDDE1
	tt.SetWindowActive(true)
	cleanShellTester(t, tt)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [3]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
