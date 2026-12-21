package settingspage

import (
	"image/color"
	"math"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/ui/kit"
)

// TestAccentButtonHoverOwnAccentAndBorder pins the theme-colour chip states:
// selected uses the active accent's SurfacePressed fill, Palette.Text text and
// a 1px border in its own accent colour; hovering either chip previews that
// hovered option's own accent SurfacePressed fill (not the active accent's),
// ordinary text and a 1px border in the option's own colour. Pressed stays on
// the hover colours. Unselected rests solid in its own colour with accent text.
func TestAccentButtonHoverOwnAccentAndBorder(t *testing.T) {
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
	// The top-centre pixel of the 1px border (button tops sit at a fractional
	// y, so the painted border row is ceil(Y); verified by pixel inspection).
	borderAt := func(r ui.Rect) color.RGBA {
		return tt.Image().RGBAAt(int(r.X+r.W/2), int(math.Ceil(float64(r.Y))))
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
	checkState := func(when string, r ui.Rect, wantBg, wantBorder, wantText color.RGBA, minContrast float64) {
		t.Helper()
		if got := at(r); got != wantBg {
			t.Errorf("%s fill = %v, want %v", when, got, wantBg)
		}
		if got := borderAt(r); got != wantBorder {
			t.Errorf("%s border = %v, want its own accent border %v", when, got, wantBorder)
		}
		if n := textPixels(r, wantText); n < 20 {
			t.Errorf("%s: only %d pixels of expected text colour %v; label is not rendered in that colour", when, n, wantText)
		}
		if ratio := accentContrast(wantBg, wantText); ratio < minContrast {
			t.Errorf("%s text contrast = %.2f, want >= %v", when, ratio, minContrast)
		}
	}
	mint, blue := rectOf(mintLabel), rectOf(blueLabel)
	mintSolid := color.RGBA{R: 0x3A, G: 0x9B, B: 0x8A, A: 0xFF}
	blueSolid := color.RGBA{R: 0x00, G: 0x98, B: 0xFF, A: 0xFF}
	mintPressedLight := color.RGBA{R: 0xDC, G: 0xED, B: 0xE8, A: 0xFF}
	bluePressedLight := color.RGBA{R: 0xD2, G: 0xEC, B: 0xFF, A: 0xFF}
	mintPressedDark := color.RGBA{R: 0x1D, G: 0x3A, B: 0x35, A: 0xFF}
	bluePressedDark := color.RGBA{R: 0x12, G: 0x3C, B: 0x59, A: 0xFF}
	if got := light(kit.AccentSurfacePressed(kit.AccentMint)); got != mintPressedLight {
		t.Fatalf("mint surface pair light = %v, want %v", got, mintPressedLight)
	}
	if got := light(kit.AccentSurfacePressed(kit.AccentDodgeBlue)); got != bluePressedLight {
		t.Fatalf("blue surface pair light = %v, want %v", got, bluePressedLight)
	}
	if got := dark(kit.AccentSurfacePressed(kit.AccentMint)); got != mintPressedDark {
		t.Fatalf("mint surface pair dark = %v, want %v", got, mintPressedDark)
	}
	if got := dark(kit.AccentSurfacePressed(kit.AccentDodgeBlue)); got != bluePressedDark {
		t.Fatalf("blue surface pair dark = %v, want %v", got, bluePressedDark)
	}

	// Mint selected in light mode: selected fill equals the sidebar's
	// SurfacePressed, with a visible mint border even before hover.
	if got := light(kit.LightTheme().SurfacePressed); got != mintPressedLight {
		t.Fatalf("active mint theme SurfacePressed = %v, want %v", got, mintPressedLight)
	}
	checkState("selected mint rest", mint, mintPressedLight, mintSolid, light(kit.LightTheme().Text), 7)
	if err := tt.Hover(mintLabel); err != nil {
		t.Fatal(err)
	}
	checkState("selected mint hover", mint, mintPressedLight, mintSolid, light(kit.LightTheme().Text), 7)
	center := ui.Point{X: mint.X + mint.W/2, Y: mint.Y + mint.H/2}
	tt.PressButton(center, 0, 1)
	checkState("selected mint pressed", mint, mintPressedLight, mintSolid, light(kit.LightTheme().Text), 7)
	tt.ReleaseButton(center, 0)
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Frame()
	checkState("selected mint after pointer leaves", mint, mintPressedLight, mintSolid, light(kit.LightTheme().Text), 7)

	// Unselected blue rests solid blue + white text. Hovering it previews the
	// BLUE accent's SurfacePressed (#D2ECFF) and bluer border, not the active
	// mint accent's #DCEDE8 fill.
	checkState("unselected blue rest", blue, blueSolid, blueSolid, light(kit.LightTheme().AccentText), 3)
	if err := tt.Hover(blueLabel); err != nil {
		t.Fatal(err)
	}
	checkState("unselected blue hover under mint accent", blue, bluePressedLight, blueSolid, light(kit.LightTheme().Text), 7)
	center = ui.Point{X: blue.X + blue.W/2, Y: blue.Y + blue.H/2}
	tt.PressButton(center, 0, 1)
	checkState("unselected blue pressed under mint accent", blue, bluePressedLight, blueSolid, light(kit.LightTheme().Text), 7)
	tt.ReleaseButton(center, 0)
	waitText(t, tt, "当前主题色：道奇蓝（#0098ff）")
	tt.Frame()
	if got := light(kit.LightTheme().SurfacePressed); got != bluePressedLight {
		t.Fatalf("active blue theme SurfacePressed = %v, want %v", got, bluePressedLight)
	}
	checkState("selected blue while hovered", blue, bluePressedLight, blueSolid, light(kit.LightTheme().Text), 7)
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Frame()
	checkState("selected blue rest after leave", blue, bluePressedLight, blueSolid, light(kit.LightTheme().Text), 7)

	// With blue selected, unselected mint rests solid mint and hovers to the
	// MINT accent's SurfacePressed (#DCEDE8) with mint border, not blue's fill.
	checkState("unselected mint rest under blue accent", mint, mintSolid, mintSolid, light(kit.LightTheme().AccentText), 3)
	if err := tt.Hover(mintLabel); err != nil {
		t.Fatal(err)
	}
	checkState("unselected mint hover under blue accent", mint, mintPressedLight, mintSolid, light(kit.LightTheme().Text), 7)
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Frame()

	// Dark theme: each hover still picks its own accent's dark SurfacePressed.
	tt.SetDark(true)
	waitFor(t, tt, "dark selected blue SurfacePressed", func() bool {
		return at(blue) == bluePressedDark
	})
	if got := dark(kit.DarkTheme().SurfacePressed); got != bluePressedDark {
		t.Fatalf("active blue dark SurfacePressed = %v, want %v", got, bluePressedDark)
	}
	checkState("dark selected blue rest", blue, bluePressedDark, blueSolid, dark(kit.DarkTheme().Text), 7)
	checkState("dark unselected mint rest", mint, mintSolid, mintSolid, dark(kit.DarkTheme().AccentText), 3)
	if err := tt.Hover(mintLabel); err != nil {
		t.Fatal(err)
	}
	checkState("dark unselected mint hover under blue accent", mint, mintPressedDark, mintSolid, dark(kit.DarkTheme().Text), 7)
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
