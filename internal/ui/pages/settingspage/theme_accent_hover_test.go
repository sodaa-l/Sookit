package settingspage

import (
	"image/color"
	"math"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/ui/kit"
)

// TestAccentButtonSelectedHoverSwap pins the swapped theme-colour chip states:
// selected is the soft tinted preview (pale option-colour fill, matching border,
// normal text), while hovering either chip shows the vivid solid fill in that
// option's own colour with accent text. Pressed deepens the solid fill.
// Light theme is the reported case; dark theme is spot-checked too.
func TestAccentButtonSelectedHoverSwap(t *testing.T) {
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
	mint, blue := rectOf(mintLabel), rectOf(blueLabel)
	// Resolved colours of #3A9B8A and #0098ff and their pressed shades (12% black).
	mintSolid := color.RGBA{R: 0x3A, G: 0x9B, B: 0x8A, A: 0xFF}
	blueSolid := color.RGBA{R: 0x00, G: 0x98, B: 0xFF, A: 0xFF}
	mintPressed := color.RGBA{R: 0x33, G: 0x88, B: 0x79, A: 0xFF}
	bluePressed := color.RGBA{R: 0x00, G: 0x86, B: 0xE0, A: 0xFF}
	// Selected fills are the option colour at 12% over the card: #E7F3F1 /
	// #E0F2FF in light, #152C3C for blue in dark.
	lightMintTint := color.RGBA{R: 231, G: 243, B: 241, A: 255}
	lightBlueTint := color.RGBA{R: 224, G: 242, B: 255, A: 255}
	darkBlueTint := color.RGBA{R: 21, G: 44, B: 60, A: 255}

	// Selected mint at rest: the former hover preview, not a solid fill.
	if got := at(mint); got != lightMintTint {
		t.Fatalf("selected mint rest = %v, want tinted selected fill %v", got, lightMintTint)
	}
	if got := accentContrast(at(mint), light(kit.LightTheme().Text)); got < 7 {
		t.Errorf("selected mint rest text contrast = %.2f, want >= 7", got)
	}

	// Hovering the selected chip switches to the vivid former selected fill.
	if err := tt.Hover(mintLabel); err != nil {
		t.Fatal(err)
	}
	if got := at(mint); got != mintSolid {
		t.Errorf("selected mint hover = %v, want solid mint %v", got, mintSolid)
	}
	if got := accentContrast(at(mint), light(kit.LightTheme().AccentText)); got < 3 {
		t.Errorf("selected mint hover text contrast = %.2f, want >= 3", got)
	}
	center := ui.Point{X: mint.X + mint.W/2, Y: mint.Y + mint.H/2}
	tt.PressButton(center, 0, 1)
	if got := at(mint); got != mintPressed {
		t.Errorf("selected mint pressed = %v, want deepened solid fill %v", got, mintPressed)
	}
	tt.ReleaseButton(center, 0)
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Frame()
	if got := at(mint); got != lightMintTint {
		t.Errorf("selected mint after pointer leaves = %v, want tinted selected fill %v", got, lightMintTint)
	}

	// Unselected blue rests neutral, then hover/press use its own solid blue
	// (not the currently selected mint accent).
	if got := at(blue); got != light(kit.LightTheme().SurfaceHover) {
		t.Fatalf("unselected blue rest = %v, want SurfaceHover %v", got, light(kit.LightTheme().SurfaceHover))
	}
	if err := tt.Hover(blueLabel); err != nil {
		t.Fatal(err)
	}
	if got := at(blue); got != blueSolid {
		t.Errorf("unselected blue hover = %v, want its own solid blue %v", got, blueSolid)
	}
	if got := accentContrast(at(blue), light(kit.LightTheme().AccentText)); got < 3 {
		t.Errorf("unselected blue hover text contrast = %.2f, want >= 3", got)
	}
	center = ui.Point{X: blue.X + blue.W/2, Y: blue.Y + blue.H/2}
	tt.PressButton(center, 0, 1)
	if got := at(blue); got != bluePressed {
		t.Errorf("unselected blue pressed = %v, want deepened solid blue %v", got, bluePressed)
	}
	tt.ReleaseButton(center, 0)
	waitText(t, tt, "当前主题色：道奇蓝（#0098ff）")
	// The click leaves the pointer over the now-selected blue chip: while
	// hovered it stays solid; leaving turns it into the blue tinted selection.
	tt.Frame()
	if got := at(blue); got != blueSolid {
		t.Errorf("selected blue while hovered = %v, want solid blue %v", got, blueSolid)
	}
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Frame()
	if got := at(blue); got != lightBlueTint {
		t.Errorf("selected blue rest = %v, want tinted selected fill %v", got, lightBlueTint)
	}
	if got := accentContrast(at(blue), light(kit.LightTheme().Text)); got < 7 {
		t.Errorf("selected blue rest text contrast = %.2f, want >= 7", got)
	}
	// With blue selected, mint is unselected: its hover still previews solid mint.
	if err := tt.Hover(mintLabel); err != nil {
		t.Fatal(err)
	}
	if got := at(mint); got != mintSolid {
		t.Errorf("unselected mint hover under blue accent = %v, want solid mint %v", got, mintSolid)
	}
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Frame()

	// Dark theme: the selected fill is a dark tint of the option colour; hover
	// stays the same solid option fill and its text stays accent text.
	tt.SetDark(true)
	waitFor(t, tt, "dark selected blue tint", func() bool { return at(blue) == darkBlueTint })
	if err := tt.Hover(blueLabel); err != nil {
		t.Fatal(err)
	}
	if got := at(blue); got != blueSolid {
		t.Errorf("dark selected blue hover = %v, want solid blue %v", got, blueSolid)
	}
	if got := accentContrast(at(blue), dark(kit.DarkTheme().AccentText)); got < 3 {
		t.Errorf("dark selected blue hover text contrast = %.2f, want >= 3", got)
	}
	if err := tt.Hover(mintLabel); err != nil {
		t.Fatal(err)
	}
	if got := at(mint); got != mintSolid {
		t.Errorf("dark unselected mint hover = %v, want solid mint %v", got, mintSolid)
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
