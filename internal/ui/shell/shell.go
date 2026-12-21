// Package shell is Sookit's native main-window shell: a fixed 200 DIP,
// full-height branded navigation sidebar and a state-preserving page host.
// Its chrome follows mygo-music's hidden-title-bar composition: the native
// buttons stay above the view, the sidebar and a floating transparent strip
// are the drag handles, page content scrolls under the strip, and a glass
// blur covers only the native buttons' top-right rectangle.
package shell

import (
	_ "embed"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/ui/kit"
)

// shellLogoPNG is the original Sookit artwork (resources/icon.png, i.e. the
// old repository's 960x960.png) scaled to 96 px for the sidebar wordmark.
//
//go:embed assets/logo.png
var shellLogoPNG []byte

// Page is one navigable page. ID is a stable English identifier such as
// "sniff", "monitor", "gif", "subtitle", "replace", "extract", "queue" or
// "settings". Title is the sidebar label. Icon may be nil. View is mounted
// once and kept hidden when another page is current, so its signals, inputs
// and scroll position survive switching.
type Page struct {
	ID    string
	Title string
	Icon  *ui.SVG
	View  func()
}

// Notice is a persistent shell-level message shown above the current page.
type Notice struct {
	Text string
	Tone string
}

// Host owns the current page and the shared window chrome.
type Host struct {
	// Current is the ID of the visible page. It is written on the UI thread.
	Current *ui.Signal[string]
	// Pages are mounted in order. "queue" and "settings" are pinned at the
	// bottom of the sidebar; the rest stay in the main navigation list.
	Pages []Page
	// BadgeSignal is the text shown on the queue item; "" hides the badge.
	// SetBadge updates it safely from any goroutine.
	BadgeSignal *ui.Signal[string]
	// AlertSlot, when set, adds content at the top of the main pane (for
	// example kit.Alert bars). It runs once as the view is made, so use
	// ui.Show/ui.Dynamic inside it for reactive messages.
	AlertSlot func()
	// NoticeSignal backs SetAlert/ClearAlert; it is rendered above the page.
	NoticeSignal *ui.Signal[Notice]

	mu          sync.Mutex
	ctx         *ui.Context
	uiGID       uint64
	pendingPost []func()
}

// New makes a Host. Current starts at the first page, or "sniff" when no
// page is supplied. A fresh BadgeSignal and NoticeSignal are created.
func New(pages []Page) *Host {
	start := "sniff"
	if len(pages) > 0 && pages[0].ID != "" {
		start = pages[0].ID
	}
	return &Host{
		Current:      ui.NewSignal(start),
		Pages:        append([]Page(nil), pages...),
		BadgeSignal:  ui.NewSignal(""),
		NoticeSignal: ui.NewSignal(Notice{}),
	}
}

// View returns the window root view. Install it with ui.View(host.View()).
func (h *Host) View() func() {
	return func() {
		c := ui.Current()
		h.bind(c)
		kit.InstallTheme(c)
		if h.Current == nil {
			h.Current = ui.NewSignal("sniff")
		}
		if h.BadgeSignal == nil {
			h.BadgeSignal = ui.NewSignal("")
		}
		if h.NoticeSignal == nil {
			h.NoticeSignal = ui.NewSignal(Notice{})
		}

		// The main pane (and its floating drag strip) lets the window's
		// Vibrancy show through. The root must be transparent for that;
		// the sidebar paints its own opaque Surface over it.
		vib := c.Vibrancy()
		c.Root().Style(s.Dynamic(func() s.Attr {
			if vib.Get() {
				return s.Background(s.Transparent)
			}
			return s.Attr{}
		}))
		ui.Column().Style(
			s.Width(s.Fill), s.Height(s.Fill),
			s.Dynamic(func() s.Attr {
				if vib.Get() {
					return s.Background(s.Transparent)
				}
				return s.Background(mainBackdropFallback)
			}),
		).Children(func() {
			ui.Row().Style(
				s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Align(s.Stretch),
				s.Background(s.Transparent),
			).Children(func() {
				h.sidebar()
				h.mainPane()
			})
		})
	}
}

// Go switches to id. It is safe on the UI thread and from other goroutines:
// a background caller posts through the ui.Context captured by View. Unknown
// IDs are ignored so the shell never lands on a blank page.
func (h *Host) Go(id string) {
	if h == nil || !h.hasPage(id) {
		return
	}
	h.dispatch(func() {
		if h.Current != nil && h.hasPage(id) {
			h.Current.Set(id)
		}
	})
}

// CurrentID returns the current page ID without subscribing the caller.
func (h *Host) CurrentID() string {
	if h == nil || h.Current == nil {
		return ""
	}
	return h.Current.Peek()
}

// SetBadge updates the queue item badge. Pass "" to hide it. Safe from any
// goroutine.
func (h *Host) SetBadge(text string) {
	if h == nil {
		return
	}
	h.dispatch(func() {
		if h.BadgeSignal == nil {
			h.BadgeSignal = ui.NewSignal("")
		}
		h.BadgeSignal.Set(text)
	})
}

// SetAlert shows a persistent shell-level message above the current page.
// Tone is info, warn, error or success. Safe from any goroutine.
func (h *Host) SetAlert(text, tone string) {
	if h == nil {
		return
	}
	h.dispatch(func() {
		if h.NoticeSignal == nil {
			h.NoticeSignal = ui.NewSignal(Notice{})
		}
		h.NoticeSignal.Set(Notice{Text: text, Tone: tone})
	})
}

// ClearAlert removes the shell-level message set by SetAlert.
func (h *Host) ClearAlert() { h.SetAlert("", "") }

func (h *Host) bind(c *ui.Context) {
	h.mu.Lock()
	h.ctx = c
	h.uiGID = goroutineID()
	pending := h.pendingPost
	h.pendingPost = nil
	h.mu.Unlock()
	// Calls that arrived from background goroutines between window creation
	// and the first view mount are deferred to the UI loop, never run inline
	// on the caller's goroutine.
	for _, fn := range pending {
		c.Post(fn)
	}
}

func (h *Host) dispatch(fn func()) {
	h.mu.Lock()
	gid, ctx := h.uiGID, h.ctx
	if gid == 0 || ctx == nil {
		// Before the first mount there is no UI goroutine/context yet (MyGo
		// attaches the view asynchronously after NewWindow). Queue instead of
		// running on a background caller, which could block a window call on
		// a main thread that is itself waiting for that caller during quit.
		h.pendingPost = append(h.pendingPost, fn)
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()
	if goroutineID() == gid {
		fn()
		return
	}
	ctx.Post(fn)
}

const (
	// sidebarWidth is the fixed full-height navigation sidebar width in DIP.
	sidebarWidth float32 = 200

	// sidebarTopInset + brand height + brand gap = 44 DIP, the same vertical
	// budget the old standalone title bar took before the navigation begins.
	sidebarTopInset    float32 = 12
	sidebarBrandHeight float32 = 24
	sidebarBrandGap    float32 = 8
	sidebarBrandLeft   float32 = 16
	sidebarBrandRight  float32 = 14
)

// sidebarHoverTransition is the requested 120 ms colour fade for sidebar rows.
// It matches mygo-music's hoverColor120: colors only, no geometry motion.
var sidebarHoverTransition = ui.Animate(&ui.Transition{
	Animation: ui.Animation{Duration: 120 * time.Millisecond},
	Colors:    true,
})

// inactiveSidebarPressed is the neutral pressed gray used for a selected row
// while the window is not drawn active. MyGo fades Accent to InactiveAccent
// for controls in that state, but SurfacePressed is not dimmed by the theme;
// using the neutral light/dark pressed grays keeps the selected row grayed
// out like those controls without making its icon invisible on the fill.
var inactiveSidebarPressed = s.LightDark(s.Hex("#DDDDE1"), s.Hex("#3C3C41"))

// mainBackdropFallback is the opaque page colour when the window cannot
// show Vibrancy: the requested neutral #F3F3F3 in light appearance. Dark
// appearance keeps the palette's deep background so light text stays legible.
var mainBackdropFallback = s.LightDark(s.Hex("#F3F3F3"), s.Hex("#0F1315"))

// sidebarBrand keeps the original Sookit artwork and wordmark at the top of
// the now full-height sidebar (the old title bar's brand was not dropped).
// It is not its own drag handle: sidebar's Column is the DragWindow region,
// so presses on the non-interactive mark/wordmark move the window too.
func (h *Host) sidebarBrand() {
	ui.Row().Key("sidebar-brand").Style(
		s.Width(s.Fill), s.Height(sidebarBrandHeight), s.NoShrink(true),
		s.Gap(8), s.Align(s.Center),
		s.Padding(0, sidebarBrandRight, 0, sidebarBrandLeft),
		s.Margin(0, 0, sidebarBrandGap, 0),
	).Children(func() {
		if bmp, err := ui.DecodeBitmap(shellLogoPNG); err == nil && bmp != nil {
			ui.Image(bmp).Style(s.Width(24), s.Height(24), s.NoShrink(true), s.Radius(6)).
				Label("Sookit 图标").Key("titlebar-logo")
		}
		ui.Text("Sookit").Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))).
			Key("titlebar-title")
	})
}

// Post runs fn on the UI goroutine, or immediately when already there. It
// lets the desktop shell marshal background callers (for example the browser
// bridge's activate request) without blocking the UI thread.
func (h *Host) Post(fn func()) {
	if h == nil || fn == nil {
		return
	}
	h.dispatch(fn)
}

func (h *Host) hasPage(id string) bool {
	for _, p := range h.Pages {
		if p.ID == id {
			return true
		}
	}
	return false
}

func isPinned(id string) bool { return id == "queue" || id == "settings" }

func (h *Host) findPage(id string) (Page, bool) {
	for _, p := range h.Pages {
		if p.ID == id {
			return p, true
		}
	}
	return Page{}, false
}

func (h *Host) sidebar() {
	c := ui.Current()
	bar := c.TitleBar()
	mainCount := 0
	for _, p := range h.Pages {
		if !isPinned(p.ID) {
			mainCount++
		}
	}
	ui.Column().Style(
		s.Width(sidebarWidth), s.Height(s.Fill), s.NoShrink(true),
		// The sidebar is always opaque; in the light palette Surface is the
		// requested #FFFFFF (dark appearance keeps its #181E21 Surface).
		s.Background(s.Palette.Surface),
		s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border),
		// On macOS the traffic lights sit above the sidebar, so the brand
		// starts below them (mygo-music's sidebar rule). Elsewhere the brand
		// takes the same 44 DIP band as the old title bar.
		s.Dynamic(func() s.Attr {
			top := sidebarTopInset
			if bar.Get().Left > 0 {
				top = kit.WindowTopInset() + 4
			}
			return s.PaddingTop(top)
		}),
	).DragWindow().Children(func() {
		h.sidebarBrand()
		if mainCount > 0 {
			ui.Sidebar(h.Current, func() {
				for _, p := range h.Pages {
					if !isPinned(p.ID) {
						h.sidebarItem(p)
					}
				}
			}).Label("主导航").Key("nav-main").Style(
				s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Background(s.Transparent),
			)
		} else {
			ui.Spacer()
		}
		if h.hasPinned() {
			ui.Column().Style(s.NoShrink(true), s.Grow(0)).Children(func() {
				ui.Sidebar(h.Current, func() {
					for _, id := range []string{"queue", "settings"} {
						if p, ok := h.findPage(id); ok {
							h.sidebarItem(p)
						}
					}
				}).Label("底部导航").Key("nav-footer").Style(
					s.Grow(0), s.Shrink(0), s.Background(s.Transparent),
				)
			})
		}
	})
}

func (h *Host) hasPinned() bool {
	_, q := h.findPage("queue")
	_, s := h.findPage("settings")
	return q || s
}

func (h *Host) sidebarItem(p Page) {
	// Keep ui.SidebarItem for tree semantics, keyboard navigation and its
	// shared Current-signal selection. Its built-in chosen styles depend on
	// whether the Sidebar itself has keyboard focus (solid Accent + AccentText
	// when focused), which is not the Sookit sidebar look. The later styles
	// below override that chosen state so every selected row is consistently
	// SurfacePressed with ordinary text. The built-in icon is omitted and
	// drawn by us: its chosen+focused color would switch to AccentText, while
	// Sookit wants the icon to stay Accent in every state.
	item := ui.SidebarItem(p.ID, nil, p.Title).Key("nav-" + p.ID).Label(p.Title)
	selected := ui.NewMemo(func() bool { return h.Current.Get() == p.ID })
	hovered := ui.NewSignal(false)
	windowActive := ui.Current().WindowActive()
	item.OnHover(func(in bool) { hovered.Set(in) })
	item.Style(
		s.Height(34),
		// Same content position as the old 8 left padding + 16 icon + 8 gap;
		// the icon overlay sits in the leading inset and is out of flow.
		s.Padding(0, 8, 0, 32),
		s.TextColor(s.Palette.Text),
		// Clear the built-in hover layer: a state style always merges over the
		// base attributes, so a constant Hover(SurfaceHover) would also tint an
		// already-selected row. OnHover lets one binding choose SurfacePressed
		// while selected and SurfaceHover only for unselected hovering rows.
		s.Hover(),
		s.Background(func() s.Color {
			if selected.Get() {
				if windowActive.Get() {
					return s.Palette.SurfacePressed
				}
				return inactiveSidebarPressed
			}
			if hovered.Get() {
				return s.Palette.SurfaceHover
			}
			return s.Transparent
		}),
		sidebarHoverTransition,
	)
	item.Children(func() {
		if p.Icon != nil {
			ui.Icon(p.Icon).Key("nav-icon-"+p.ID).Style(
				s.Position(s.Absolute), s.Left(8), s.Top(9),
				s.Width(16), s.Height(16), s.TextColor(s.Palette.Accent),
			)
		}
		if p.ID == "queue" {
			ui.Show(func() bool { return h.BadgeSignal.Get() != "" }, func() {
				kit.Badge(h.BadgeSignal).Key("nav-queue-badge")
			})
		}
	})
}

func (h *Host) mainPane() {
	c := ui.Current()
	vib := c.Vibrancy()
	bar := c.TitleBar()
	ui.Box().Style(
		s.Grow(1), s.MinWidth(0), s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0),
		s.Dynamic(func() s.Attr {
			if vib.Get() {
				return s.Background(s.Transparent)
			}
			return s.Background(mainBackdropFallback)
		}),
	).Children(func() {
		// Flow content starts at the window top. Pages add WindowTopInset()
		// to their own top padding, so at rest they clear the window buttons
		// and while scrolling their content passes under the glass strip.
		ui.Column().Style(
			s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0),
		).Children(func() {
			if h.AlertSlot != nil {
				ui.Column().Style(s.Width(s.Fill), s.PaddingTop(kit.PageTop(12)), s.PaddingX(24), s.Gap(8)).Children(h.AlertSlot)
			}
			ui.Dynamic(func() {
				n := h.NoticeSignal.Get()
				if n.Text == "" {
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.PaddingTop(kit.PageTop(12)), s.PaddingX(24)).Children(func() {
					kit.Alert(n.Text, n.Tone, "host-alert")
				})
			})
			// Pages are all mounted once and hidden with Element.Hidden. Hidden
			// takes no space/input and keeps signals, inputs and scroll state.
			// Each page owns its scrolling (usually ScrollView with kit.PageStyle);
			// the shell only clips this viewport and never adds a nested scroller.
			ui.Box().Style(
				s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Overflow(s.Clip),
			).Children(func() {
				for _, p := range h.Pages {
					page := p
					ui.Box().Style(
						s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip),
					).Hidden(func() bool { return h.Current.Get() != page.ID }).Children(func() {
						if page.View != nil {
							page.View()
						}
					})
				}
			})
		})
		// A floating, draggable strip over the page's first row: MyGo keeps
		// the native minimize/maximize/close controls above it. It shares
		// the main pane's Vibrancy/fallback background; without Vibrancy it
		// still paints the opaque #F3F3F3 fallback across the strip. With no
		// controls (full screen or a headless Tester) its height is zero and
		// it takes no input.
		ui.Box().Key("page-top-edge").Label("窗口顶部拖动区").DragWindow().Style(
			s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0),
			s.Height(func() float32 { return kit.WindowTopInset() }),
			s.Dynamic(func() s.Attr {
				if vib.Get() {
					return s.Background(s.Transparent)
				}
				return s.Background(mainBackdropFallback)
			}),
		)
		// Limit the blur to the native caption buttons' rectangle instead of
		// painting a full-width frosted band. TitleBar.Right is the room the
		// right-side controls take in DIPs (46 per button; 0 when hidden or in
		// full screen); IgnoreInput passes presses through to the drag strip.
		// The material stays off without Vibrancy, where the opaque fallback
		// strip above already covers the page.
		ui.Box().Key("window-controls-glass").Label("窗口按钮玻璃").IgnoreInput(true).Style(
			s.Position(s.Absolute), s.Top(0), s.Right(0),
			s.Width(func() float32 { return bar.Get().Right }),
			s.Height(func() float32 { return kit.WindowTopInset() }),
			s.Background(s.Transparent),
		).MaterialFunc(func() ui.Material {
			if vib.Get() && bar.Get().Right > 0 {
				return glass.Blur{Radius: 6}
			}
			return nil
		})
	})
}

// goroutineID reads the runtime's own goroutine header. Go has no public
// goroutine-local API; this is only used to tell whether Go/SetBadge is
// already on the UI goroutine so main-thread switches stay immediate while
// other goroutines go through Context.Post, as MyGo requires.
func goroutineID() uint64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	s := strings.TrimPrefix(string(buf[:n]), "goroutine ")
	if i := strings.IndexByte(s, ' '); i > 0 {
		if id, err := strconv.ParseUint(s[:i], 10, 64); err == nil {
			return id
		}
	}
	return 0
}
