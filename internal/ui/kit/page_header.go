package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// PageHeaderTopPadding is the fixed top padding every page uses so its
// page header starts at 48 DIP. The 22 DIP bold title's first ink row sits
// 6 DIP below that (54 DIP), flush with the top of the sidebar navigation's
// first row (12 + 24 + 8 + 10 = 54 DIP). It stays fixed without window controls too.
const PageHeaderTopPadding float32 = 48

// PageHeaderOptions describes a shared page header. Icon names come from
// kit.Get; Title and Description are the only text rows. Badge, when set,
// is placed at the far right of the header row (status/count pills). Action,
// when set, follows it at the far right (for example a refresh button).
type PageHeaderOptions struct {
	Icon        string
	Title       string
	Description string
	TitleKey    string
	Badge       func() ui.Element
	Action      func()
}

// PageHeader is the one page-header block shared by every page: a 44 DIP
// accent-tinted icon tile with a 24 DIP icon, a 22 DIP bold title, an optional
// inline badge on the title row, and a 13 DIP muted single-line description.
func PageHeader(o PageHeaderOptions) ui.Element {
	row := ui.Row().Style(
		s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.NoShrink(true),
	)
	row.Children(func() {
		ui.Box().Style(
			s.Width(44), s.Height(44), s.Radius(12), s.NoShrink(true),
			s.Background(s.Palette.Accent.Alpha(0.14)), s.Align(s.Center), s.Justify(s.Center),
		).Label("页头图标").Children(func() {
			ui.Icon(Get(o.Icon)).Style(s.Width(24), s.Height(24), s.TextColor(s.Palette.Accent))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				title := ui.Text(o.Title).Style(s.FontSize(22), s.FontWeight(s.Bold), s.NoWrap(true))
				if o.TitleKey != "" {
					title.Key(o.TitleKey)
				}
			})
			if o.Description != "" {
				ui.Text(o.Description).Style(
					s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true),
				)
			}
		})
		if o.Badge != nil {
			o.Badge()
		}
		if o.Action != nil {
			o.Action()
		}
	})
	return row
}

// StatusBadge is the monitor-page header pill: Surface fill, a 1 DIP Border,
// a 6 DIP round dot (Accent, or the tone color when tone is provided) and
// 13 DIP Medium TextMuted text. Pass a key to keep an existing automation Key.
func StatusBadge[V ui.StringValue](text V, tone func() string, key ...string) ui.Element {
	row := ui.Row().Style(
		s.Gap(6), s.Padding(5, 11), s.NoShrink(true), s.Radius(999),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Align(s.Center),
	)
	if len(key) > 0 && key[0] != "" {
		row.Key(key[0])
	}
	row.Children(func() {
		dot := ui.Box().Style(s.Width(6), s.Height(6), s.Radius(999), s.NoShrink(true))
		if tone != nil {
			dot.Style(s.Dynamic(func() s.Attr {
				return s.Of(s.Background(toneColor(tone())))
			}))
		} else {
			dot.Style(s.Background(s.Palette.Accent))
		}
		ui.Text(text).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))
	})
	return row
}
