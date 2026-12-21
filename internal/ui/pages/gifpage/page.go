// Package gifpage implements Sookit's X (Twitter) animated-GIF download page
// with MyGo Native UI.
//
// The page parses an X/Twitter status link into its animated GIFs and regular
// videos, lets the user pick entries, and enqueues one GIF task. Background
// work (parse, cover download, GIF conversion) runs in goroutines and writes
// UI signals only through the captured ui.Context.Post.
package gifpage

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/gifconv"
	"sookit/internal/queue"
	"sookit/internal/sniff"
	"sookit/internal/ui/kit"
)

const (
	labelLow      = "低质量"
	labelStandard = "标准"
	labelHigh     = "高质量"
	labelBest     = "最佳质量"
	labelCustom   = "自定义…"

	labelDitherNone  = "关闭（无抖动）"
	labelDitherBayer = "bayer（有序抖动）"
	labelDitherFS    = "floyd_steinberg（误差扩散）"
	labelDitherS2A   = "sierra2_4a（误差扩散）"

	defaultParseTimeout = 30 * time.Second
	defaultCoverTimeout = 15 * time.Second
	maxLogLines         = 400
	maxAlertRunes       = 600

	cardWidth   = 240.0
	coverHeight = 135.0
	coverCorner = 8.0
	checkSize   = 22.0
	checkInset  = 10.0
)

// qualityOptions are the labels of the quality Select, in display order.
var qualityOptions = []string{labelLow, labelStandard, labelHigh, labelBest, labelCustom}

// colorOptions are the palette-size choices of the custom-parameters dialog.
var colorOptions = []string{"256", "128", "64", "32", "24", "16"}

// ditherLabels maps the user-visible dither names to gifconv values.
var ditherLabels = []string{labelDitherNone, labelDitherBayer, labelDitherFS, labelDitherS2A}

var ditherValues = map[string]string{
	labelDitherNone:  gifconv.DitherNone,
	labelDitherBayer: "bayer",
	labelDitherFS:    "floyd_steinberg",
	labelDitherS2A:   "sierra2_4a",
}

// gifCard is one selectable result card. Its signals are created on the UI
// thread when a parse finishes and are updated from posted callbacks only.
type gifCard struct {
	item      sniff.GifItem
	checked   *ui.Signal[bool]
	cover     *ui.Signal[ui.ImageSource]
	coverText *ui.Signal[string]
}

// pendingDownload carries the validated selection while the video-to-GIF
// confirmation dialog is open.
type pendingDownload struct {
	url           string
	statusID      string
	quality       gifconv.Quality
	custom        *gifconv.CustomParams
	selected      []int
	selectedItems []sniff.GifItem
	title         string
	channel       string
	nGif          int
	nVideo        int
}

// Page is the X (Twitter) 动图下载 page. The exported function fields are
// optional test injection points; nil uses the real implementation.
type Page struct {
	app *app.App

	// Fetch lists the entries of a status link. nil uses gifconv.FetchItems.
	Fetch func(ctx context.Context, url string) (*sniff.GifItems, error)
	// CoverFunc downloads one cover image; nil uses a 15 second HTTP GET.
	CoverFunc func(ctx context.Context, url string) ([]byte, error)
	// Normalize cleans a media link before parsing and comparison; nil strips
	// a trailing /video/N or /photo/N suffix (the legacy rule).
	Normalize func(url string) string
	// ConvertFunc turns the selected entries of a link into GIF files; nil uses
	// gifconv.DownloadAndConvert.
	ConvertFunc func(ctx context.Context, req ConvertRequest) ([]string, error)
	// EnqueueFunc overrides app.Queue.AddTask.
	EnqueueFunc func(queue.TaskSpec) (queue.TaskSnapshot, error)
	// ParseTimeout bounds one parse; zero uses 30 seconds.
	ParseTimeout time.Duration
	// CoverTimeout bounds one cover download; zero uses 15 seconds.
	CoverTimeout time.Duration

	url           *ui.Signal[string]
	outDir        *ui.Signal[string]
	quality       *ui.Signal[string]
	customParams  *ui.Signal[*gifconv.CustomParams]
	customSummary *ui.Signal[string]
	customOpen    *ui.Signal[bool]
	customWidth   *ui.Signal[string]
	customFPS     *ui.Signal[string]
	customColors  *ui.Signal[string]
	customDither  *ui.Signal[string]
	customErr     *ui.Signal[string]
	confirmOpen   *ui.Signal[bool]

	parsing     *ui.Signal[bool]
	cards       *ui.Signal[[]*gifCard]
	selHint     *ui.Signal[string]
	toggleLabel *ui.Signal[string]
	canDownload *ui.Signal[bool]
	hasCards    *ui.Signal[bool]
	alertText   *ui.Signal[string]
	alertTone   *ui.Signal[string]
	status      *ui.Signal[string]
	submitting  *ui.Signal[bool]

	// UI-thread state.
	lastPreset  string
	parsedURL   string
	lastTitle   string
	lastChannel string
	coverBytes  map[int][]byte
	pending     *pendingDownload

	uiMu    sync.Mutex
	uiCtx   *ui.Context
	unsub   func()
	subOnce sync.Once

	gen         atomic.Uint64
	cancelMu    sync.Mutex
	parseCancel context.CancelFunc
	coverCancel context.CancelFunc
	stopOnce    sync.Once
	stopped     atomic.Bool

	ownedMu sync.Mutex
	owned   map[string]bool

	logMu sync.Mutex
	logs  []string
}

// New creates the page. All signals are created here so callbacks posted from
// goroutines always find them ready.
func New(a *app.App) *Page {
	p := &Page{
		app:        a,
		lastPreset: labelHigh,
		coverBytes: map[int][]byte{},
		owned:      map[string]bool{},
	}
	p.url = ui.NewSignal("")
	p.outDir = ui.NewSignal("")
	p.quality = ui.NewSignal(labelHigh)
	p.customParams = ui.NewSignal[*gifconv.CustomParams](nil)
	p.customSummary = ui.NewSignal("尚未确认参数")
	p.customOpen = ui.NewSignal(false)
	p.customWidth = ui.NewSignal("")
	p.customFPS = ui.NewSignal("")
	p.customColors = ui.NewSignal("128")
	p.customDither = ui.NewSignal(labelDitherNone)
	p.customErr = ui.NewSignal("")
	p.confirmOpen = ui.NewSignal(false)
	p.parsing = ui.NewSignal(false)
	p.cards = ui.NewSignalFunc([]*gifCard(nil), nil)
	p.selHint = ui.NewSignal("")
	p.toggleLabel = ui.NewSignal("全选动图")
	p.canDownload = ui.NewSignal(false)
	p.hasCards = ui.NewSignal(false)
	p.alertText = ui.NewSignal("")
	p.alertTone = ui.NewSignal(kit.ToneInfo)
	p.status = ui.NewSignal("")
	p.submitting = ui.NewSignal(false)
	return p
}

// View builds the page. It is called once by the shell and kept mounted.
func (p *Page) View() {
	c := ui.Current()
	p.uiMu.Lock()
	p.uiCtx = c
	p.uiMu.Unlock()
	p.ensureSubscribed(c)

	ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0),
		s.PaddingTop(kit.PageTop(14)), s.PaddingX(20), s.PaddingBottom(14), s.Gap(10),
	).OnFileDrop(p.handleDroppedFiles).
		OnDataDrop(kit.TextDropOptions(), p.handleDroppedText).Children(func() {
		p.headerView()
		p.paramsView()
		p.alertView()
		p.actionsView()
		p.statusView()
		p.contentView()
		p.customDialogView()
		p.confirmDialogView()
		p.watchersView()
	})
}

// Stop cancels in-flight parse and cover goroutines and detaches the page from
// queue events. Safe to call more than once. Tests call it at cleanup.
func (p *Page) Stop() {
	p.stopOnce.Do(func() {
		p.stopped.Store(true)
		p.cancelMu.Lock()
		if p.parseCancel != nil {
			p.parseCancel()
			p.parseCancel = nil
		}
		if p.coverCancel != nil {
			p.coverCancel()
			p.coverCancel = nil
		}
		p.cancelMu.Unlock()
		if p.unsub != nil {
			p.unsub()
		}
	})
}

func (p *Page) headerView() {
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Box().Style(
			s.Width(42), s.Height(42), s.Radius(11), s.NoShrink(true),
			s.Background(s.Palette.Accent.Alpha(0.14)), s.Align(s.Center), s.Justify(s.Center),
		).Children(func() {
			ui.Icon(kit.Get("gif")).Style(s.Width(22), s.Height(22), s.TextColor(s.Palette.Accent))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text("X (Twitter) 动图下载").Style(s.FontSize(21), s.FontWeight(s.Bold), s.SingleLine(true))
			ui.Text("粘贴推文链接，勾选动图或视频，一键下载并转为 GIF").Style(kit.SmallStyle, s.SingleLine(true))
		})
		ui.Badge("GIF").Style(
			s.Padding(2, 9), s.Radius(999), s.NoShrink(true),
			s.Background(s.Palette.Accent.Alpha(0.14)), s.TextColor(s.Palette.Accent),
			s.FontSize(13), s.FontWeight(s.Semibold),
		)
	})
}

func (p *Page) fieldLabelStyle() s.Attr {
	return s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
}

func (p *Page) paramsView() {
	kit.Card("", func() {
		kit.Field("动图链接", func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.TextInput(p.url).
					Placeholder("粘贴 X/Twitter 推文链接，如 https://x.com/xxx/status/123").
					OnSubmit(p.startParse).
					Label("动图链接输入").
					Style(s.Grow(1), s.MinWidth(0)).
					Key("gif-url")
				ui.PrimaryButton("解析").
					Disabled(func() bool { return p.parsing.Get() }).
					OnClick(p.startParse).
					Style(s.Width(88), s.NoShrink(true)).
					Key("gif-parse")
			})
		})
		kit.Field("输出目录", func() {
			ui.TextInput(p.outDir).
				Placeholder("默认: 下载").
				Label("输出目录输入").
				Style(s.Grow(1), s.MinWidth(0)).
				Key("gif-output-dir")
		})
		kit.Field("编码质量", func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Select(p.quality, qualityOptions).Key("gif-quality")
				ui.Show(func() bool { return p.quality.Get() == labelCustom }, func() {
					ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(p.customSummary).
							Key("gif-summary").
							Style(kit.SmallStyle, s.Grow(1), s.SingleLine(true), s.Ellipsis("…"))
						ui.Button("调整参数").
							Key("gif-custom-open").
							Tooltip("打开自定义编码参数").
							OnClick(p.openCustomDialog).
							Style(s.NoShrink(true))
					})
				})
			})
		})
	}).Style(s.Padding(14, 16), s.Gap(10)).Key("gif-params-card")
}

func (p *Page) alertView() {
	ui.Dynamic(func() {
		if p.alertText.Get() != "" {
			kit.Alert(p.alertText, p.alertTone.Get(), "gif-alert")
		}
	})
}

func (p *Page) actionsView() {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(p.selHint).
			Key("gif-selection-hint").
			Style(s.FontSize(15), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
		ui.Button(p.toggleLabel).
			Key("gif-select-toggle").
			Disabled(func() bool { return !p.hasCards.Get() }).
			OnClick(p.toggleAll).
			Style(s.Width(96), s.NoShrink(true))
		ui.PrimaryButton("").
			Key("gif-download").
			Label("下载并转 GIF").
			Disabled(func() bool { return p.submitting.Get() || !p.canDownload.Get() }).
			OnClick(p.startDownload).
			Style(s.Width(180), s.NoShrink(true), s.Gap(8)).Children(func() {
			ui.Icon(kit.Get("download")).Style(
				s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(s.Palette.AccentText),
			)
			ui.Text("下载并转 GIF").Style(
				s.FontSize(14), s.FontWeight(s.Medium), s.NoWrap(true), s.TextColor(s.Palette.AccentText),
			)
		})
	})
}

func (p *Page) statusView() {
	ui.Show(func() bool { return p.status.Get() != "" }, func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Icon(kit.Get("success")).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Success), s.NoShrink(true))
			ui.Text(p.status).
				Key("gif-status").
				Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		})
	})
}

func (p *Page) contentView() {
	ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Show(func() bool { return len(p.cards.Get()) == 0 }, func() {
			p.emptyView()
		}, func() {
			ui.ScrollView().Style(
				s.Grow(1), s.Width(s.Fill), s.MinHeight(0),
				s.Padding(0), s.Overflow(s.Scroll),
			).Key("gif-cards").Children(func() {
				// Legacy AdaptiveFlowLayout with min = max = 240 and 16 DIP
				// gutters: fixed-width thumbnail cards flow left to right.
				ui.Box().Style(
					s.Width(s.Fill), s.Padding(4),
					s.Columns(s.RepeatAutoFill(s.Fixed(cardWidth))),
					s.GapX(16), s.GapY(16), s.AlignContent(s.Start),
				).Children(func() {
					ui.For(p.cards, func(c *gifCard) int { return c.item.Index }, p.cardView)
				})
			})
		})
	})
}

func (p *Page) emptyView() {
	ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Gap(8), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(12), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Key("gif-empty").Children(func() {
		ui.Box().Style(
			s.Width(56), s.Height(56), s.Radius(16),
			s.Background(s.Palette.Accent.Alpha(0.12)), s.Align(s.Center), s.Justify(s.Center),
		).Children(func() {
			ui.Icon(kit.Get("download")).Style(s.Width(26), s.Height(26), s.TextColor(s.Palette.Accent))
		})
		ui.Text("还没有解析条目").Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextAlign(s.Center))
		ui.Text("请粘贴 X 链接并解析").Style(kit.SmallStyle, s.TextAlign(s.Center))
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Justify(s.Center), s.Wrap(true), s.Padding(14, 0, 0, 0)).Children(func() {
			for _, step := range []string{"① 粘贴链接", "② 勾选条目", "③ 自动转 GIF"} {
				ui.Text(step).Style(
					s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true),
					s.Padding(3, 9), s.Radius(999),
					s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				)
			}
		})
	})
}

func (p *Page) cardView(c *gifCard) {
	// Mirrors the legacy GifItemCard: a flat, borderless 240 DIP tile with
	// only the rounded 16:9-ish cover and a plain caption underneath. Selection
	// is shown by the accent circular check badge on the cover (no tinted
	// card, border, "已选" caption or duration meta line).
	ui.Column().Style(
		s.Width(cardWidth), s.NoShrink(true), s.Padding(6), s.Gap(6),
	).Key(fmt.Sprintf("gif-card-%d", c.item.Index)).OnClick(func() { p.toggleCard(c) }).Children(func() {
		ui.Box().Style(
			s.Width(s.Fill), s.Height(coverHeight), s.Radius(coverCorner), s.Overflow(s.Clip),
			s.Background(s.Palette.Background), s.Align(s.Center), s.Justify(s.Center),
		).Key(fmt.Sprintf("gif-cover-%d", c.item.Index)).Label("动图封面 " + c.title()).Children(func() {
			ui.Show(func() bool { return c.cover.Get() != nil }, func() {
				ui.Image(c.cover).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
			}, func() {
				ui.Text(c.coverText).Style(
					s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center),
					s.Padding(0, 8), s.SingleLine(true),
				)
			})
			// Legacy hover feedback: the cover dims slightly under the pointer
			// without tinting selected cards.
			ui.Box().Style(
				s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
				s.Radius(coverCorner), s.Background(s.Transparent),
				s.Hover(s.Background(s.RGBA(0, 0, 0, 0.157))),
			)
			// Selected marker: theme-colored circle, upper-right, 10 DIP inset.
			// Check and hairline ring follow AccentText so the contrast holds in
			// both light and dark themes.
			ui.Show(func() bool { return c.checked.Get() }, func() {
				ui.Box().Style(
					s.Position(s.Absolute), s.Top(checkInset), s.Right(checkInset),
					s.Width(checkSize), s.Height(checkSize), s.Radius(999), s.NoShrink(true),
					s.Background(s.Palette.Accent),
					s.BorderWidth(1), s.BorderColor(s.Palette.AccentText.Alpha(0.55)),
					s.Align(s.Center), s.Justify(s.Center),
				).Key(fmt.Sprintf("gif-card-check-%d", c.item.Index)).
					Label("已选: " + c.title()).Children(func() {
					ui.Icon(kit.Get("check")).Style(
						s.Width(14), s.Height(14), s.TextColor(s.Palette.AccentText), s.NoShrink(true),
					)
				})
			})
		})
		ui.Text(c.title()).Style(
			s.FontSize(15), s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"),
			s.Dynamic(func() s.Attr {
				if c.checked.Get() {
					return s.TextColor(s.Palette.Accent)
				}
				return s.TextColor(s.Palette.Text)
			}),
		)
	})
}

func (p *Page) customDialogView() {
	ui.Dialog(p.customOpen, func(panel ui.Element) {
		panel.Style(s.Width(440), s.MaxWidth(s.Fill), s.Padding(20), s.Gap(12), s.Radius(14)).
			Label("自定义编码参数").Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
				ui.Text("自定义编码参数").Style(s.FontSize(17), s.FontWeight(s.Bold))
				ui.Text("不约束体积；宽度超过源宽度时会自动收敛到源宽度。").Style(kit.SmallStyle)
			})
			kit.Labeled("宽度 (px)", func() {
				ui.TextInput(p.customWidth).
					Placeholder("必填，如 480（高度按源宽高比自动计算）").
					Label("自定义宽度").
					Key("gif-custom-width")
			})
			kit.Labeled("帧率上限 (fps)", func() {
				ui.TextInput(p.customFPS).
					Placeholder("必填，如 30（0.1~240，最多两位小数）").
					Label("自定义帧率上限").
					Key("gif-custom-fps")
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Start)).Children(func() {
				ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					kit.Labeled("色数", func() {
						ui.Select(p.customColors, colorOptions).Key("gif-custom-colors")
					})
				})
				ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					kit.Labeled("dither 算法", func() {
						ui.Select(p.customDither, ditherLabels).Key("gif-custom-dither")
					})
				})
			})
			ui.Show(func() bool { return p.customErr.Get() != "" }, func() {
				kit.Alert(p.customErr, kit.ToneError, "gif-custom-error")
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("取消").Key("gif-custom-cancel").OnClick(p.cancelCustom)
				ui.PrimaryButton("确定").Key("gif-custom-apply").OnClick(p.applyCustom)
			})
		})
	})
}

func (p *Page) confirmDialogView() {
	ui.AlertDialog(p.confirmOpen, "视频将转为 GIF", func() string {
		if p.pending == nil {
			return ""
		}
		return videoConfirmMessage(len(p.pending.selected), p.pending.nGif, p.pending.nVideo)
	},
		ui.AlertButton{Label: "返回修改", OnClick: p.cancelPending},
		ui.AlertButton{Label: "仍要转 GIF", OnClick: p.confirmPending},
	)
}

func (p *Page) watchersView() {
	ui.Watch(p.quality.Get, p.onQualityChanged)
	ui.Watch(p.customOpen.Get, func(open, _ bool) {
		if !open {
			p.handleCustomDismissed()
		}
	})
}

// --- small pure helpers ---

func (c *gifCard) title() string {
	if c.item.Kind == "video" {
		n := c.item.VideoNo
		if n <= 0 {
			n = c.item.Index
		}
		return fmt.Sprintf("视频 %d", n)
	}
	return fmt.Sprintf("动图 %d", c.item.Index)
}

func (c *gifCard) meta() string {
	kind := "GIF"
	if c.item.Kind == "video" {
		kind = "视频"
	}
	if c.item.Duration > 0 {
		return kind + " · " + formatDuration(c.item.Duration)
	}
	return kind
}

func formatDuration(seconds float64) string {
	if seconds <= 0 {
		return ""
	}
	total := int(seconds + 0.5)
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

func formatFPS(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func summaryFor(params *gifconv.CustomParams) string {
	if params == nil {
		return "尚未确认参数"
	}
	return fmt.Sprintf("%dpx · %sfps · %d 色 · %s", params.Width, formatFPS(params.FpsCap), params.Colors, params.DitherOrDefault())
}

func ditherLabelFor(value string) string {
	for label, v := range ditherValues {
		if v == value {
			return label
		}
	}
	return labelDitherNone
}

func formatTime(t time.Time) string { return t.Format("15:04:05") }

func truncateRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
