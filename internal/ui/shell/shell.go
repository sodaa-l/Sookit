// Package shell is Sookit's native main-window shell: a fixed 250 DIP
// navigation sidebar and a state-preserving page host.
package shell

import (
	_ "embed"
	"runtime"
	"strconv"
	"strings"
	"sync"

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

		ui.Column().Style(
			s.Width(s.Fill), s.Height(s.Fill),
			s.Background(s.Palette.Background),
		).Children(func() {
			h.titleBar(c)
			ui.Row().Style(
				s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Align(s.Stretch),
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

// titleBarLeadingInset is the breathing room between the window's left edge
// and the brand mark. The right padding still comes from MyGo's TitleBar
// reader so the system caption buttons never overlap the bar.
const titleBarLeadingInset = 16

// titleBar draws the app's own chrome under the native window controls of
// a TitleBarHidden window. It merges with the sidebar surface, carries the
// original Sookit mark and the Sookit wordmark (no tagline or version), and
// doubles as the drag handle (double click still maximizes). The right
// padding reserves the exact room the system caption buttons take, reported
// by MyGo's TitleBar reader.
func (h *Host) titleBar(c *ui.Context) {
	bar := c.TitleBar()
	ui.Column().Style(
		s.Width(s.Fill), s.NoShrink(true), s.Background(s.Palette.Surface),
	).Children(func() {
		ui.Row().Key("titlebar").DragWindow().Style(s.Of(
			s.Width(s.Fill), s.NoShrink(true), s.Background(s.Palette.Surface),
			s.Gap(8), s.Align(s.Center),
			s.Dynamic(func() s.Attr {
				b := bar.Get()
				height := float32(44)
				if b.Height > height {
					height = b.Height
				}
				return s.Of(s.Height(height), s.Padding(0, b.Right, 0, b.Left+titleBarLeadingInset))
			}),
		)).Children(func() {
			if bmp, err := ui.DecodeBitmap(shellLogoPNG); err == nil && bmp != nil {
				ui.Image(bmp).Style(s.Width(24), s.Height(24), s.NoShrink(true), s.Radius(6)).
					Label("Sookit 图标").Key("titlebar-logo")
			}
			ui.Text("Sookit").Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))).
				Key("titlebar-title")
		})
		ui.Box().Style(s.Width(s.Fill), s.NoShrink(true), s.Height(1), s.Background(s.Palette.Border))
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
	mainCount := 0
	for _, p := range h.Pages {
		if !isPinned(p.ID) {
			mainCount++
		}
	}
	ui.Column().Style(
		s.Width(250), s.Height(s.Fill), s.NoShrink(true),
		s.Background(s.Palette.Surface), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border),
	).Children(func() {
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
				ui.Divider()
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
	item := ui.SidebarItem(p.ID, p.Icon, p.Title).Key("nav-" + p.ID)
	if p.ID == "queue" {
		item.Children(func() {
			ui.Show(func() bool { return h.BadgeSignal.Get() != "" }, func() {
				kit.Badge(h.BadgeSignal).Key("nav-queue-badge")
			})
		})
	}
}

func (h *Host) mainPane() {
	ui.Column().Style(
		s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.MinHeight(0),
		s.Background(s.Palette.Background),
	).Children(func() {
		if h.AlertSlot != nil {
			ui.Column().Style(s.Width(s.Fill), s.Padding(12, 24, 0), s.Gap(8)).Children(h.AlertSlot)
		}
		ui.Dynamic(func() {
			n := h.NoticeSignal.Get()
			if n.Text == "" {
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Padding(12, 24, 0)).Children(func() {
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
