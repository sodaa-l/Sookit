package settingspage

import (
	"image/color"
	"math"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/ui/kit"
)

// TestAccentButtonHoverStates pins the two theme-colour chips' interactive
// fills. A selected chip follows the accent shades and keeps readable text
// (the framework Button hover used to turn it SurfaceHover under white text);
// an unselected chip previews its own colour. Light theme is the reported case.
func TestAccentButtonHoverStates(t *testing.T) {
	if err := kit.ApplyAccent(kit.AccentMint); err != nil {
		t.Fatal(err)
	}
	_, p := buildTestPage(t, nil, nil)
	tt := mountTest(t, p)
	tt.SetDark(false)

	const mintLabel = "薄荷绿 #3A9B8A"
	const blueLabel = "道奇蓝 #0098ff"
	scrollIntoView(t, tt, mintLabel)

	resolve := func(c s.Color) color.RGBA {
		c = kit.LightTheme().Resolve(c)
		return color.RGBA{R: c.R, G: c.G, B: c.B, A: c.A}
	}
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
	mint, blue := rectOf(mintLabel), rectOf(blueLabel)

	// Selected chip: rest accent, then the theme's hover/pressed shades.
	if got, want := at(mint), resolve(kit.LightTheme().Accent); got != want {
		t.Fatalf("selected mint rest = %v, want accent %v", got, want)
	}
	if err := tt.Hover(mintLabel); err != nil {
		t.Fatal(err)
	}
	hover := at(mint)
	if want := resolve(kit.LightTheme().AccentHover); hover != want {
		t.Errorf("selected mint hover = %v, want AccentHover %v (not the pale SurfaceHover)", hover, want)
	}
	if got := accentContrast(hover, resolve(kit.LightTheme().AccentText)); got < 3.5 {
		t.Errorf("selected mint hover text contrast = %.2f, want >= 3.5", got)
	}
	mintCenter := ui.Point{X: mint.X + mint.W/2, Y: mint.Y + mint.H/2}
	tt.PressButton(mintCenter, 0, 1)
	if got, want := at(mint), resolve(kit.LightTheme().AccentPressed); got != want {
		t.Errorf("selected mint pressed = %v, want AccentPressed %v", got, want)
	}
	tt.ReleaseButton(mintCenter, 0)
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	if got, want := at(mint), resolve(kit.LightTheme().Accent); got != want {
		t.Errorf("selected mint after pointer leaves = %v, want accent %v", got, want)
	}

	// Unselected chip: neutral rest, then a tint of its own candidate colour
	// (blue #0098ff at 12% / 20% over the white card). Text stays normal.
	if got, want := at(blue), resolve(s.Palette.SurfaceHover); got != want {
		t.Fatalf("unselected blue rest = %v, want SurfaceHover %v", got, want)
	}
	if err := tt.Hover(blueLabel); err != nil {
		t.Fatal(err)
	}
	if got, want := at(blue), (color.RGBA{R: 224, G: 242, B: 255, A: 255}); got != want {
		t.Errorf("unselected blue hover = %v, want its 12%% tint %v", got, want)
	}
	if got := accentContrast(at(blue), resolve(s.Palette.Text)); got < 7 {
		t.Errorf("unselected blue hover text contrast = %.2f, want >= 7", got)
	}
	blueCenter := ui.Point{X: blue.X + blue.W/2, Y: blue.Y + blue.H/2}
	tt.PressButton(blueCenter, 0, 1)
	if got, want := at(blue), (color.RGBA{R: 204, G: 234, B: 255, A: 255}); got != want {
		t.Errorf("unselected blue pressed = %v, want its 20%% tint %v", got, want)
	}
	tt.ReleaseButton(blueCenter, 0)
	waitText(t, tt, "当前主题色：道奇蓝（#0098ff）")
	// The click leaves the pointer over the now-selected blue chip; it follows
	// the blue accent's hover shade instead of showing an unreadable pale fill.
	waitFor(t, tt, "selected blue hover shade", func() bool {
		return at(blue) == resolve(kit.LightTheme().AccentHover)
	})
	if got := accentContrast(at(blue), resolve(kit.LightTheme().AccentText)); got < 3.5 {
		t.Errorf("selected blue hover text contrast = %.2f, want >= 3.5", got)
	}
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
