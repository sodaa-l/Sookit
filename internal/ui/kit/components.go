package kit

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Alert tones. Unknown tones fall back to info.
const (
	ToneInfo    = "info"
	ToneWarn    = "warn"
	ToneError   = "error"
	ToneSuccess = "success"
)

func normalizeTone(tone string) string {
	switch strings.ToLower(strings.TrimSpace(tone)) {
	case ToneWarn, "warning":
		return ToneWarn
	case ToneError, "danger":
		return ToneError
	case ToneSuccess, "ok":
		return ToneSuccess
	default:
		return ToneInfo
	}
}

func toneColor(tone string) s.Color {
	switch normalizeTone(tone) {
	case ToneWarn:
		return s.Palette.Warning
	case ToneError:
		return s.Palette.Danger
	case ToneSuccess:
		return s.Palette.Success
	default:
		return s.Palette.Accent
	}
}

func toneIcon(tone string) string {
	switch normalizeTone(tone) {
	case ToneWarn:
		return "warning"
	case ToneError:
		return "error"
	case ToneSuccess:
		return "success"
	default:
		return "info"
	}
}

// Alert is a persistent, tinted InfoBar. The palette tokens come from MyGo,
// so the bar follows light/dark themes. Its automation Key defaults to
// "alert"; pass a unique key as the optional third argument (or override
// with .Key) when more than one Alert can exist in the window.
func Alert[V ui.StringValue](text V, tone string, key ...string) ui.Element {
	tone = normalizeTone(tone)
	fg := toneColor(tone)
	k := "alert"
	if len(key) > 0 && key[0] != "" {
		k = key[0]
	}
	return ui.Row().Style(
		s.Width(s.Fill), s.Padding(10, 12), s.Gap(8), s.Align(s.Start),
		s.Radius(8), s.Background(fg.Alpha(0.12)),
		s.BorderWidth(1), s.BorderColor(fg.Alpha(0.42)),
	).Key(k).Children(func() {
		ui.Icon(Get(toneIcon(tone))).Style(s.Width(16), s.Height(16), s.TextColor(fg), s.NoShrink(true))
		ui.Text(text).Style(s.Grow(1), s.FontSize(13), s.LineHeight(1.35))
	})
}

// Card is a padded surface with an optional bold title and a body made by
// body. It returns its Column so callers can add .Style or .Key.
func Card(title string, body func()) ui.Element {
	return ui.Column().Style(CardStyle).Children(func() {
		if title != "" {
			ui.Text(title).Style(CardTitleStyle)
		}
		if body != nil {
			body()
		}
	})
}

// Section groups a title, an optional description and a body, without the
// card surface. Use it for subsections within a page or a card.
func Section(title, desc string, body func()) ui.Element {
	return ui.Column().Style(SectionStyle).Children(func() {
		if title != "" {
			ui.Text(title).Style(SectionTitleStyle)
		}
		if desc != "" {
			ui.Text(desc).Style(SmallStyle)
		}
		if body != nil {
			body()
		}
	})
}

// Labeled stacks a small muted label above its control. It is suited to
// compact forms and settings rows.
func Labeled(label string, control func()) ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		if label != "" {
			ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))
		}
		if control != nil {
			control()
		}
	})
}

// Field is a horizontal form row with a muted label on the left. Call it as
// Field("输出目录", func() { ...control... }) or Field("输出目录").Children(...).
// With a body the control is wrapped in a growing box so it fills the row.
func Field(label string, body ...func()) ui.Element {
	return ui.Row().Style(FieldRowStyle).Children(func() {
		if label != "" {
			ui.Text(label).Style(FieldLabelStyle)
		}
		if len(body) > 0 && body[0] != nil {
			ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(body[0])
		}
	})
}

// DropHint is a dashed, centered folder hint for a drop area. It is only a
// visual hint; put the actual drop handlers on a surrounding element.
func DropHint(text string) ui.Element {
	if text == "" {
		text = "将文件拖放到这里"
	}
	return ui.Column().Style(
		s.Width(s.Fill), s.Padding(14, 16), s.Gap(6), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(8), s.Background(s.Palette.Background),
		s.BorderWidth(1), s.BorderStyle(s.Dashed), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Icon(Get("folder")).Style(s.Width(22), s.Height(22), s.TextColor(s.Palette.TextMuted))
		ui.Text(text).Style(smallCenteredStyle)
	})
}

var smallCenteredStyle = s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))

// EmptyState is a centered empty-list placeholder with an inbox icon, title
// and description.
func EmptyState(title, desc string) ui.Element {
	return ui.Column().Style(
		s.Width(s.Fill), s.Padding(32, 24), s.Gap(8), s.Align(s.Center), s.Justify(s.Center),
	).Children(func() {
		ui.Icon(Get("inbox")).Style(s.Width(32), s.Height(32), s.TextColor(s.Palette.TextMuted))
		if title != "" {
			ui.Text(title).Style(s.FontSize(16), s.FontWeight(s.Semibold), s.TextAlign(s.Center))
		}
		if desc != "" {
			ui.Text(desc).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
		}
	})
}

// LogView is a fixed-height, scrollable monospace log area. It accepts
// either a []string snapshot or a *ui.Signal[[]string] it follows. When the
// log is empty it shows a muted placeholder inside the same frame. An
// optional key names the scroll element for automation.
func LogView[T []string | *ui.Signal[[]string]](logs T, key ...string) ui.Element {
	box := ui.ScrollView().Style(
		s.Width(s.Fill), s.Height(160), s.NoShrink(true), s.Padding(10, 12),
		s.Radius(8), s.Background(s.Palette.Background),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	)
	if len(key) > 0 && key[0] != "" {
		box.Key(key[0])
	}
	placeholder := func() {
		ui.Text("暂无日志").Style(SmallStyle)
	}
	switch v := any(logs).(type) {
	case []string:
		box.Children(func() {
			if len(v) == 0 {
				placeholder()
				return
			}
			ui.Text(strings.Join(v, "\n")).Style(MonoStyle).Selectable()
		})
	case *ui.Signal[[]string]:
		box.Children(func() {
			if v == nil {
				placeholder()
				return
			}
			ui.Show(func() bool { return len(v.Get()) == 0 }, placeholder, func() {
				ui.Text(func() string { return strings.Join(v.Get(), "\n") }).Style(MonoStyle).Selectable()
			})
		})
	}
	return box
}

// Badge is a small accent pill that follows a string signal or function.
func Badge[V ui.StringValue](text V) ui.Element {
	return ui.Badge(text).Style(
		s.Padding(1, 7), s.Radius(999), s.NoShrink(true),
		s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText),
		s.FontSize(13), s.FontWeight(s.Semibold),
	)
}

// Dot is a small status dot. Its optional tone is info (default), warn,
// error or success.
func Dot(tone ...string) ui.Element {
	t := ToneInfo
	if len(tone) > 0 {
		t = tone[0]
	}
	return ui.Box().Style(
		s.Width(8), s.Height(8), s.Radius(999), s.NoShrink(true),
		s.Background(toneColor(t)),
	)
}

// PrimaryButton wraps ui.PrimaryButton for the main action of a form.
func PrimaryButton[V ui.StringValue](label V) ui.Element { return ui.PrimaryButton(label) }

// SecondaryButton wraps ui.Button for secondary actions.
func SecondaryButton[V ui.StringValue](label V) ui.Element { return ui.Button(label) }
