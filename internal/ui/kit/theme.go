// Package kit holds Sookit's shared MyGo design tokens, icons and widgets.
// Everything is built from the real ui/s packages; colors use s.Palette so
// they follow the active MyGo theme.
package kit

import (
	"runtime"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// WindowTitleBarHeight is the height of the controls area in the main
	// window's hidden title bar (40 DIP strip plus 6 DIP top edge). The shell
	// overlays its drag strip here and pages add this room through PageTop.
	WindowTitleBarHeight    = 46
	windowTitleBarMinHeight = 40
	windowTitleBarEdgePad   = 6

	// AccentMint and AccentDodgeBlue are the two theme colors Sookit has
	// always offered. Mint is the default.
	AccentMint      = "#3A9B8A"
	AccentDodgeBlue = "#0098ff"
	DefaultAccent   = AccentMint

	// SurfacePressed follows the chosen accent's hue. Mint keeps the teal
	// tints; Dodge Blue uses matching pale-blue/deep-blue pressed surfaces so
	// a selected sidebar row does not look green under a blue accent.
	mintSurfacePressedLight      = "#DCEDE8"
	mintSurfacePressedDark       = "#1D3A35"
	dodgeBlueSurfacePressedLight = "#D2ECFF"
	dodgeBlueSurfacePressedDark  = "#123C59"

	// FontFamily is a system-first stack with CJK fallbacks. MyGo accepts a
	// comma-separated family list and uses the later families before its own
	// fallback for glyphs the first one lacks.
	FontFamily = "Segoe UI, Microsoft YaHei UI, Microsoft YaHei, PingFang SC, Hiragino Sans GB, Noto Sans CJK SC, Noto Sans SC, Source Han Sans SC, sans-serif"
)

var (
	// themeRevision lets an installed theme effect notice ApplyAccent. It is
	// read inside an Effect so it is a tracked read, never a static effect.
	themeRevision = ui.NewSignal(0)

	accentMu    sync.RWMutex
	accentColor = s.Hex(DefaultAccent)
)

// ApplyAccent selects the accent used by LightTheme/DarkTheme and windows
// that installed the theme with InstallTheme (Host.View does this). Invalid
// hex input returns an error and leaves the previous accent in place; the
// default is AccentMint. MyGo supports this through ui.Theme.WithAccent,
// which derives hover, pressed, selection and focus shades.
func ApplyAccent(hex string) error {
	c, err := s.ParseHex(hex)
	if err != nil {
		return err
	}
	c.A = 255
	accentMu.Lock()
	accentColor = c
	accentMu.Unlock()
	// themeRevision is a UI signal; call ApplyAccent on the UI thread (a
	// settings handler). Host.View's installed Effect applies the change on
	// the next frame. Do not call this directly from a background goroutine:
	// post it with the window's ui.Context.Post instead.
	themeRevision.Update(func(n int) int { return n + 1 })
	return nil
}

// ActiveAccent returns the selected theme accent without the inactive-window
// fade MyGo applies to Palette.Accent. The result follows ApplyAccent when read
// inside a binding (for example s.Dynamic), and stays colored while dragging
// files into an unfocused window from Explorer.
func ActiveAccent() s.Color {
	themeRevision.Get()
	accentMu.RLock()
	defer accentMu.RUnlock()
	return accentColor
}

func themed(base *ui.Theme) *ui.Theme {
	accentMu.RLock()
	a := accentColor
	accentMu.RUnlock()
	t := base.WithAccent(a)
	dodgeBlue := a == s.Hex(AccentDodgeBlue)
	t.Font = FontFamily
	t.FontSize = 14 // base control size; explicit secondary text floor is 13 DIP (MyGo macOS default is 13)
	t.Radius = 9
	if t.Dark {
		t.Background = s.Hex("#0F1315")
		t.Surface = s.Hex("#181E21")
		t.SurfaceHover = s.Hex("#212A2D")
		t.SurfacePressed = s.Hex(mintSurfacePressedDark)
		if dodgeBlue {
			t.SurfacePressed = s.Hex(dodgeBlueSurfacePressedDark)
		}
		t.Border = s.Hex("#2B373B")
		t.Text = s.Hex("#ECF3F1")
		t.TextMuted = s.Hex("#93A6A1")
		t.Selection = a.Alpha(0.28)
		t.Focus = a.Alpha(0.55)
	} else {
		t.Background = s.Hex("#F1F5F4")
		t.Surface = s.Hex("#FFFFFF")
		t.SurfaceHover = s.Hex("#EFF6F4")
		t.SurfacePressed = s.Hex(mintSurfacePressedLight)
		if dodgeBlue {
			t.SurfacePressed = s.Hex(dodgeBlueSurfacePressedLight)
		}
		t.Border = s.Hex("#DCE7E3")
		t.Text = s.Hex("#14221F")
		t.TextMuted = s.Hex("#617571")
		t.Selection = a.Alpha(0.18)
		t.Focus = a.Alpha(0.45)
	}
	return t
}

// WindowTopInset is the room a page leaves for the hidden title bar's
// controls and the shell's floating drag strip. It follows
// ui.Context.TitleBar, so it is zero in an ordinary/headless window and
// in full screen, and the real inset in the main window. On macOS the
// system traffic lights use a shorter band than the drag strip; the
// returned value includes that strip. Use it only while building a view
// (inside a style function or Dynamic), where the TitleBar read is tracked.
func WindowTopInset() float32 {
	c := ui.Current()
	if c == nil {
		return 0
	}
	b := c.TitleBar().Get()
	if b.Height <= 0 && b.Left <= 0 && b.Right <= 0 {
		return 0
	}
	if runtime.GOOS == "darwin" {
		return max(windowTitleBarMinHeight, b.Height) + windowTitleBarEdgePad
	}
	if b.Height > WindowTitleBarHeight {
		return b.Height
	}
	return WindowTitleBarHeight
}

// PageTop returns a reactive top padding: base content padding plus the
// current window's title-bar inset. Pages scroll under the shell's glass
// strip while their first element still clears the window controls.
func PageTop(base float32) func() float32 {
	return func() float32 { return base + WindowTopInset() }
}

// LightTheme returns the light MyGo theme with Sookit's accent and CJK font
// stack. The palette remains MyGo's; only accent and font are customized.
func LightTheme() *ui.Theme { return themed(ui.LightTheme()) }

// DarkTheme returns the dark MyGo theme with Sookit's accent and CJK font
// stack.
func DarkTheme() *ui.Theme { return themed(ui.DarkTheme()) }

// AccentSurfacePressed returns the light/dark SurfacePressed pair for a Sookit
// accent, regardless of the accent currently selected on the window. Theme
// colour buttons use it so hovering an option previews that option's own
// selected-sidebar fill; any accent other than AccentDodgeBlue gets the mint
// pair, matching themed.
func AccentSurfacePressed(accent string) s.Color {
	if accent == AccentDodgeBlue {
		return s.LightDark(s.Hex(dodgeBlueSurfacePressedLight), s.Hex(dodgeBlueSurfacePressedDark))
	}
	return s.LightDark(s.Hex(mintSurfacePressedLight), s.Hex(mintSurfacePressedDark))
}

// ApplyTheme applies the current light/dark pair to c and keeps following
// the system appearance. Call InstallTheme instead to also react to later
// ApplyAccent calls.
func ApplyTheme(c *ui.Context) {
	if c == nil {
		return
	}
	c.SetThemes(LightTheme(), DarkTheme())
}

// InstallTheme applies the Sookit theme pair now and again when ApplyAccent
// changes it. It reads themeRevision so the Effect is tracked. Host.View
// installs this automatically; custom views can call it too.
func InstallTheme(c *ui.Context) {
	if c == nil {
		return
	}
	ui.Effect(func() {
		_ = themeRevision.Get()
		ApplyTheme(c)
	})
}

// Shared style bundles. They are values, not per-view state: s.Of decodes
// them once and their palette tokens resolve in the active window theme.
var (
	// CardStyle is the surface of a standard content card.
	CardStyle = s.Of(
		s.Padding(20),
		s.Gap(12),
		s.Radius(12),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 6, Spread: -1, Color: s.RGBA(15, 35, 31, 0.06)}),
	)
	CardTitleStyle    = s.Of(s.FontSize(15), s.FontWeight(s.Bold))
	TitleStyle        = s.Of(s.FontSize(24), s.FontWeight(s.Bold))
	SubtitleStyle     = s.Of(s.FontSize(16), s.FontWeight(s.Semibold))
	SectionTitleStyle = s.Of(s.FontSize(17), s.FontWeight(s.Semibold))
	MutedStyle        = s.TextColor(s.Palette.TextMuted)
	SmallStyle        = s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	MonoStyle         = s.Of(s.Font("monospace"), s.FontSize(13), s.LineHeight(1.45))
	PageStyle         = s.Of(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(20, PageHorizontalPadding, 28), s.PaddingTop(PageTop(20)), s.Gap(16))
	PagePadding       = s.Of(s.Padding(20, PageHorizontalPadding, 28), s.PaddingTop(PageTop(20)))
	ButtonRowStyle    = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center))
	FieldRowStyle     = s.Of(s.Direction(s.Horizontal), s.Gap(12), s.Align(s.Center))
	FieldLabelStyle   = s.Of(s.Width(112), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
	SectionStyle      = s.Of(s.Width(s.Fill), s.Gap(8))
)
