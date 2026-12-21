package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// PageHorizontalPadding is the uniform left/right inset of every page.
	PageHorizontalPadding float32 = 24
	// PageMaxWidth is the widest the centered page content column may grow.
	PageMaxWidth float32 = 1000
)

// PageContent centers a page's content column inside its full-width page
// padding, capped at the shared 1000 DIP readable width. gap is the vertical
// spacing between the column's children. fill stretches the column to the
// remaining height for non-scrolling pages; false is for ScrollView content.
func PageContent(gap float32, fill bool, body func()) ui.Element {
	row := ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Align(s.Start))
	if fill {
		row.Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch))
	}
	row.Children(func() {
		col := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(PageMaxWidth), s.Gap(gap))
		if fill {
			col.Style(s.MinHeight(0))
		}
		col.Children(body)
	})
	return row
}
