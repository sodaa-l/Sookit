package settingspage

import (
	"image/color"
	"math"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/ui/kit"
)

// TestAccentButtonSidebarSelectedColors pins the new theme-colour chip states:
// selected and hovered use the active-window colours of a selected sidebar row
// (SurfacePressed fill, ordinary Palette.Text text), while an unselected chip
// shows its own solid colour with accent text. Pressed stays on the sidebar
// colours instead of flashing a different fill.
func TestAccentButtonSidebarSelectedColors(t *testing.T) {
	if err := kit.ApplyAccent(kit.AccentMint); err != nil {
		t.Fatal(err)
	}
	_, p := buildTestPage(t, nil, nil)
	tt := mountTest(t, p)
	tt.SetDark(false)

	const mintLabel = "薄荷绿 #3A9B8A"
	const blueLabel = "道奇蓝 #0098ff"
	scrollIntoView(t, tt, mintLabel)

	resolve := func(theme *ui.Theme, c s.Color) color.RGBA {
		c = theme.Resolve(c)
		return color.RGBA{R: c.R, G: c.G, B: c.B, A: c.A}
	}
	light := func(c s.Color) color.RGBA { return resolve(kit.LightTheme(), c) }
	dark := func(c s.Color) color.RGBA { return resolve(kit.DarkTheme(), c) }
	rectOf := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("theme colour button %q not found; texts=%q", label, tt.Texts())
		}
		return r
	}
	// The right-hand padding is clear of the label and icon.
	at := func(r ui.Rect) color.RGBA {
		return tt.Image().RGBAAt(int(r.X+r.W-10), int(r.Y+r.H/2))
	}
	// Exact matches occur in glyph cores, so the count confirms the text colour
	// actually rendered (not just the colour the test expects for contrast).
	textPixels := func(r ui.Rect, want color.RGBA) int {
		img := tt.Image()
		n := 0
		for y := int(r.Y) + 3; y < int(r.Y+r.H)-3; y++ {
			for x := int(r.X) + 3; x < int(r.X+r.W)-3; x++ {
				c := img.RGBAAt(x, y)
				if c.R == want.R && c.G == want.G && c.B == want.B && c.A == want.A {
					n++
				}
			}
		}
		return n
	}
	expectText := func(when string, r ui.Rect, want color.RGBA) {
		t.Helper()
		if n := textPixels(r, want); n < 20 {
			t.Errorf("%s: only %d pixels of expected text colour %v; label is not rendered in that colour", when, n, want)
		}
	}
	assertSurfacePressed := func(when string, r ui.Rect) {
		t.Helper()
		want := light(kit.LightTheme().SurfacePressed)
		if got := at(r); got != want {
			t.Errorf("%s fill = %v, want SurfacePressed %v (same as a selected sidebar row)", when, got, want)
		}
		expectText(when, r, light(kit.LightTheme().Text))
		if ratio := accentContrast(at(r), light(kit.LightTheme().Text)); ratio < 7 {
			t.Errorf("%s text contrast = %.2f, want >= 7", when, ratio)
		}
	}
	mint, blue := rectOf(mintLabel), rectOf(blueLabel)
	mintSolid := color.RGBA{R: 0x3A, G: 0x9B, B: 0x8A, A: 0xFF}
	blueSolid := color.RGBA{R: 0x00, G: 0x98, B: 0xFF, A: 0xFF}

	// Selected mint at rest and while hovered/pressed uses the sidebar
	// selection colours, not the option's solid mint fill.
	assertSurfacePressed("selected mint rest", mint)
	if err := tt.Hover(mintLabel); err != nil {
		t.Fatal(err)
	}
	assertSurfacePressed("selected mint hover", mint)
	center := ui.Point{X: mint.X + mint.W/2, Y: mint.Y + mint.H/2}
	tt.PressButton(center, 0, 1)
	assertSurfacePressed("selected mint pressed", mint)
	tt.ReleaseButton(center, 0)
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Frame()
	assertSurfacePressed("selected mint after pointer leaves", mint)

	// Unselected blue shows its own solid blue with white accent text at rest.
	if got := at(blue); got != blueSolid {
		t.Fatalf("unselected blue rest = %v, want its own solid blue %v", got, blueSolid)
	}
	expectText("unselected blue rest", blue, light(kit.LightTheme().AccentText))
	if ratio := accentContrast(at(blue), light(kit.LightTheme().AccentText)); ratio < 3 {
		t.Errorf("unselected blue rest text contrast = %.2f, want >= 3", ratio)
	}

	// Hovering unselected blue switches to the selected-sidebar colours of the
	// current (mint) accent; pressing keeps them. Clicking switches accent so
	// the SurfacePressed token becomes the blue variant, with the pointer still
	// over the selected chip.
	if err := tt.Hover(blueLabel); err != nil {
		t.Fatal(err)
	}
	assertSurfacePressed("unselected blue hover under mint", blue)
	center = ui.Point{X: blue.X + blue.W/2, Y: blue.Y + blue.H/2}
	tt.PressButton(center, 0, 1)
	assertSurfacePressed("unselected blue pressed under mint", blue)
	tt.ReleaseButton(center, 0)
	waitText(t, tt, "当前主题色：道奇蓝（#0098ff）")
	tt.Frame()
	assertSurfacePressed("selected blue hovered", blue)
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Frame()
	assertSurfacePressed("selected blue rest", blue)
	if got, want := at(blue), (color.RGBA{R: 210, G: 236, B: 255, A: 255}); got != want {
		t.Errorf("selected blue rest = %v, want blue SurfacePressed #D2ECFF %v", got, want)
	}

	// With blue selected, mint is unselected: it rests solid mint and hovers to
	// the blue-accent SurfacePressed (still matching the selected sidebar row).
	if got := at(mint); got != mintSolid {
		t.Fatalf("unselected mint rest under blue accent = %v, want its own solid mint %v", got, mintSolid)
	}
	expectText("unselected mint rest under blue accent", mint, light(kit.LightTheme().AccentText))
	if ratio := accentContrast(at(mint), light(kit.LightTheme().AccentText)); ratio < 3 {
		t.Errorf("unselected mint rest text contrast = %.2f, want >= 3", ratio)
	}
	if err := tt.Hover(mintLabel); err != nil {
		t.Fatal(err)
	}
	assertSurfacePressed("unselected mint hover under blue", mint)
	if got, want := at(mint), (color.RGBA{R: 210, G: 236, B: 255, A: 255}); got != want {
		t.Errorf("unselected mint hover under blue = %v, want blue SurfacePressed #D2ECFF %v", got, want)
	}
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Frame()

	// Dark theme: selected blue rest uses the dark blue SurfacePressed #123C59
	// and ordinary light text; unselected mint still rests solid mint white text.
	tt.SetDark(true)
	waitFor(t, tt, "dark selected blue SurfacePressed", func() bool {
		return at(blue) == dark(kit.DarkTheme().SurfacePressed)
	})
	if got, want := at(blue), (color.RGBA{R: 18, G: 60, B: 89, A: 255}); got != want {
		t.Errorf("dark selected blue rest = %v, want blue SurfacePressed #123C59 %v", got, want)
	}
	expectText("dark selected blue rest", blue, dark(kit.DarkTheme().Text))
	if ratio := accentContrast(at(blue), dark(kit.DarkTheme().Text)); ratio < 7 {
		t.Errorf("dark selected blue rest text contrast = %.2f, want >= 7", ratio)
	}
	if got := at(mint); got != mintSolid {
		t.Fatalf("dark unselected mint rest = %v, want its own solid mint %v", got, mintSolid)
	}
	expectText("dark unselected mint rest", mint, dark(kit.DarkTheme().AccentText))
	if ratio := accentContrast(at(mint), dark(kit.DarkTheme().AccentText)); ratio < 3 {
		t.Errorf("dark unselected mint rest text contrast = %.2f, want >= 3", ratio)
	}
	if err := tt.Hover(mintLabel); err != nil {
		t.Fatal(err)
	}
	if got, want := at(mint), dark(kit.DarkTheme().SurfacePressed); got != want {
		t.Errorf("dark unselected mint hover = %v, want dark blue SurfacePressed %v", got, want)
	}
	expectText("dark unselected mint hover", mint, dark(kit.DarkTheme().Text))
}

// accentContrast is the WCAG sRGB contrast ratio between two opaque colours.
func accentContrast(a, b color.RGBA) float64 {
	lum := func(c color.RGBA) float64 {
		channel := func(v uint8) float64 {
			x := float64(v) / 255
			if x <= 0.03928 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*channel(c.R) + 0.7152*channel(c.G) + 0.0722*channel(c.B)
	}
	x, y := lum(a), lum(b)
	if x < y {
		x, y = y, x
	}
	return (x + 0.05) / (y + 0.05)
}
