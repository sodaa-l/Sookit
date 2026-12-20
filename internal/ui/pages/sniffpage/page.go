// Package sniffpage implements Sookit's video sniffing page with MyGo Native UI.
//
// The page owns every signal it shows. Background work (yt-dlp sniffing, cover
// download, queue submission and subtitle downloads) runs in goroutines and
// writes signals only through the ui.Context.Post captured on the UI thread.
package sniffpage

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/queue"
	"sookit/internal/sniff"
	"sookit/internal/subtitle"
	"sookit/internal/ui/kit"
)

const (
	// ViewDefault and ViewTable are the two sniff_view config values.
	ViewDefault = "default"
	ViewTable   = "table"

	defaultSniffTimeout = 60 * time.Second
	maxLogLines         = 400

	// Header started at 40 DIP; a follow-up asked to shrink the "选择/ID/..." header row by a quarter, leaving 40*3/4 = 30 DIP.
	tableHeaderHeight float32 = 40 * 3.0 / 4.0
	// Rows started at 44 DIP; a follow-up asked for the vertical row pitch
	// (and therefore the space above/below each row's cells) to shrink by a
	// third, leaving 44*2/3 = 29.33 DIP while the text and checkbox still fit.
	tableRowHeight float32 = 44 * 2.0 / 3.0
	tableInsetX    float32 = 14
)

// sniffTableTracks is the single responsive column template shared by the
// table header and every format row. Only the checkbox column is fixed; the
// data columns use fractional tracks so the table fills the available width
// at every window size instead of leaving a large empty area on the right.
var sniffTableTracks = s.Tracks(
	s.Fixed(42), // checkbox
	s.Fr(2.00),  // ID
	s.Fr(1.15),  // 类型
	s.Fr(1.15),  // 质量
	s.Fr(1.30),  // 编码
	s.Fr(0.65),  // 语言
	s.Fr(0.60),  // 扩展名
)

// optionCell is one default-view card: its group, index inside that group and
// the view option it shows.
type optionCell struct {
	Kind  string
	Index int
	Opt   sniff.ViewOption
}

// optionRow is one adaptive row of the default-view card grid. Cells holds
// the real cards; Cols is the grid width used by the whole group. A partial
// last row keeps the same column tracks (and therefore the same card width)
// as the rows above it, leaving trailing tracks empty instead of stretching.
type optionRow struct {
	Cells []optionCell
	Cols  int
}

// Page is the 嗅探 page. Export fields are optional test injection points and
// should be set before the first View call.
type Page struct {
	app *app.App

	// SniffFunc overrides sniff.Sniff; nil uses sniff.Sniff with app.SniffOpts.
	SniffFunc func(ctx context.Context, url string, opts *sniff.Options) (*sniff.Info, error)
	// ThumbFunc downloads one thumbnail URL; nil uses an HTTP GET with UA
	// Mozilla/5.0 and a 15 second timeout.
	ThumbFunc func(ctx context.Context, url string) ([]byte, error)
	// CoverFallbackDownload streams the best thumbnail to disk in the final
	// fallback; nil uses download.DownloadThumbnail. Test injection only.
	CoverFallbackDownload func(rawURL, dest string) error
	// CoverFallbackYTDLP runs yt-dlp's thumbnail extraction stage in the final
	// fallback; nil builds and runs the real command. Test injection only.
	CoverFallbackYTDLP func(ctx context.Context, args []string) error
	// EnqueueFunc overrides app.Queue.AddTask.
	EnqueueFunc func(queue.TaskSpec) (queue.TaskSnapshot, error)
	// SubtitleFunc and CommentFunc override subtitle.DownloadSubtitles and
	// subtitle.DownloadComments.
	SubtitleFunc func(subtitle.Options) ([]string, error)
	CommentFunc  func(subtitle.Options) ([]string, error)
	// SubtitleRunner is passed as subtitle.Options.Runner.
	SubtitleRunner subtitle.Runner
	// PickDirFunc overrides mygo.Dialog.Open for the browse button.
	PickDirFunc func(defaultDir string) (string, error)
	// OpenFolderFunc overrides opening the resolved save directory from the bottom bar.
	OpenFolderFunc func(path string)
	// SniffTimeout bounds one sniff; zero uses 60 seconds.
	SniffTimeout time.Duration

	url        *ui.Signal[string]
	sniffing   *ui.Signal[bool]
	info       *ui.Signal[*sniff.Info]
	sniffedURL *ui.Signal[string]
	failed     *ui.Signal[bool]
	sniffErr   *ui.Signal[string]
	alertText  *ui.Signal[string]
	alertTone  *ui.Signal[string]
	logs       *ui.Signal[[]string]

	viewMode   *ui.Signal[string]
	contentTab *ui.Signal[int]

	viewOpts  *ui.Signal[sniff.ViewOptions]
	videoRows *ui.Signal[[]optionRow]
	audioRows *ui.Signal[[]optionRow]
	selKind   *ui.Signal[string]
	selIndex  *ui.Signal[int]

	tableFormats *ui.Signal[[]sniff.Format]
	tableSel     *ui.Signal[[]string]
	tableSignals map[string]*ui.Signal[bool]
	customSpec   *ui.Signal[string]

	cover        *ui.Signal[*ui.Bitmap]
	coverLoading *ui.Signal[bool]
	coverFailed  *ui.Signal[bool]
	coverOptions *ui.Signal[[]string]
	coverChoice  *ui.Signal[string]
	coverSaving  *ui.Signal[bool]
	coverThumbs  []sniff.Thumbnail
	// coverData keeps the raw bytes of the currently displayed cover (regular
	// load or final fallback) so a download enqueued from this sniff can carry
	// metadata["cover_data"] to the completed-task thumbnail cache.
	coverData []byte

	outDir     *ui.Signal[string]
	browsing   *ui.Signal[bool]
	remote     *ui.Signal[bool]
	submitting *ui.Signal[bool]

	confirmOpen *ui.Signal[bool]
	pendingSpec string

	tracks         *ui.Signal[[]subtitle.Track]
	trackSel       *ui.Signal[[]string]
	trackSignals   map[string]*ui.Signal[bool]
	subQuery       *ui.Signal[string]
	showAuto       *ui.Signal[bool]
	fmtSRT         *ui.Signal[bool]
	fmtTXT         *ui.Signal[bool]
	fmtVTT         *ui.Signal[bool]
	commentOptions *ui.Signal[[]string]
	commentChoice  *ui.Signal[string]
	subRunning     *ui.Signal[bool]
	subProgress    *ui.Signal[float64]

	gen      atomic.Uint64
	cancelMu sync.Mutex
	cancel   context.CancelFunc

	lastKey, lastTaskID string // UI thread only

	coverMu    sync.Mutex
	coverPaths map[string]bool

	fallbackMu    sync.Mutex
	fallbackRun   *coverFallbackRun
	fallbackTried map[string]bool
}

// New creates the sniff page. Signals are created here so callbacks posted
// from goroutines always find them ready.
func New(a *app.App) *Page {
	p := &Page{app: a}
	initialAlert := ""
	if a != nil && a.ToolStatus().Source == "" {
		initialAlert = "未找到 yt-dlp，嗅探功能不可用。请前往设置页下载安装"
	}
	view := ViewDefault
	if a != nil && a.Cfg != nil && a.Cfg.LoadSniffView() == ViewTable {
		view = ViewTable
	}
	p.url = ui.NewSignal("")
	p.sniffing = ui.NewSignal(false)
	p.info = ui.NewSignal[*sniff.Info](nil)
	p.sniffedURL = ui.NewSignal("")
	p.failed = ui.NewSignal(false)
	p.sniffErr = ui.NewSignal("")
	p.alertText = ui.NewSignal(initialAlert)
	if initialAlert != "" {
		p.alertTone = ui.NewSignal(kit.ToneWarn)
	} else {
		p.alertTone = ui.NewSignal(kit.ToneInfo)
	}
	p.logs = ui.NewSignalFunc([]string(nil), slicesEqual[string])
	p.viewMode = ui.NewSignal(view)
	p.contentTab = ui.NewSignal(0)
	p.viewOpts = ui.NewSignalFunc(sniff.ViewOptions{}, viewOptionsEqual)
	p.videoRows = ui.NewSignalFunc([]optionRow(nil), nil)
	p.audioRows = ui.NewSignalFunc([]optionRow(nil), nil)
	p.selKind = ui.NewSignal("")
	p.selIndex = ui.NewSignal(-1)
	p.tableFormats = ui.NewSignalFunc([]sniff.Format(nil), nil)
	p.tableSel = ui.NewSignalFunc([]string(nil), slicesEqual[string])
	p.customSpec = ui.NewSignal("")
	p.tableSignals = map[string]*ui.Signal[bool]{}
	p.cover = ui.NewSignal[*ui.Bitmap](nil)
	p.coverLoading = ui.NewSignal(false)
	p.coverFailed = ui.NewSignal(false)
	p.coverOptions = ui.NewSignalFunc([]string(nil), slicesEqual[string])
	p.coverChoice = ui.NewSignal("无可用封面")
	p.coverSaving = ui.NewSignal(false)
	p.outDir = ui.NewSignal("")
	p.browsing = ui.NewSignal(false)
	p.remote = ui.NewSignal(false)
	p.submitting = ui.NewSignal(false)
	p.confirmOpen = ui.NewSignal(false)
	p.tracks = ui.NewSignalFunc([]subtitle.Track(nil), nil)
	p.trackSel = ui.NewSignalFunc([]string(nil), slicesEqual[string])
	p.trackSignals = map[string]*ui.Signal[bool]{}
	p.subQuery = ui.NewSignal("")
	p.showAuto = ui.NewSignal(false)
	p.fmtSRT = ui.NewSignal(true)
	p.fmtTXT = ui.NewSignal(false)
	p.fmtVTT = ui.NewSignal(false)
	p.commentOptions = ui.NewSignalFunc([]string(nil), slicesEqual[string])
	p.commentChoice = ui.NewSignal("")
	p.subRunning = ui.NewSignal(false)
	p.subProgress = ui.NewSignal(0.0)
	p.coverPaths = map[string]bool{}
	p.fallbackTried = map[string]bool{}
	if a != nil {
		a.AddCleanup(p.Stop)
	}
	return p
}

// View builds the page. It is called once by the shell and kept mounted.
//
// Layout (top to bottom, matching the reference): page header, URL bar, one
// full-width white media surface (video info area joined to the media/subtitle
// panel, which takes the remaining height and scrolls internally), then a
// fixed bottom bar with the save directory and the primary download action.
func (p *Page) View() {
	ui.Column().Style(kit.PageStyle).Children(func() {
		p.headerView()
		p.urlBarView()
		p.mediaSurfaceView()
		p.bottomBarView()
		p.confirmDialog()
	})
}

// mediaSurfaceView is the shared white card behind the info block and the
// formats/subtitles panel. Neither inner block paints its own background,
// border or rounded corners, so their white areas are continuous instead of
// being two cards separated by the page background.
func (p *Page) mediaSurfaceView() {
	ui.Column().Style(
		s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Gap(0), s.Radius(14),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Overflow(s.Clip),
	).Children(func() {
		p.infoCardView()
		p.contentPanelView()
	})
}

func (p *Page) headerView() {
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Box().Style(
			s.Width(44), s.Height(44), s.Radius(12), s.Align(s.Center), s.Justify(s.Center),
			s.Background(s.Palette.Accent.Alpha(0.14)),
		).Children(func() {
			ui.Icon(kit.Get("sniff")).Style(s.Width(24), s.Height(24), s.TextColor(s.Palette.Accent))
		})
		ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("视频嗅探").Style(s.FontSize(22), s.FontWeight(s.Bold))
				ui.Badge(func() string { return p.statusText() }).
					Style(s.Padding(2, 9), s.Radius(999), s.FontSize(13), s.FontWeight(s.Semibold), s.NoShrink(true),
						s.Dynamic(func() s.Attr {
							switch p.statusTone() {
							case "success":
								return s.Of(s.Background(s.Palette.Success.Alpha(0.14)), s.TextColor(s.Palette.Success))
							case "danger":
								return s.Of(s.Background(s.Palette.Danger.Alpha(0.14)), s.TextColor(s.Palette.Danger))
							default:
								return s.Of(s.Background(s.Palette.Accent.Alpha(0.14)), s.TextColor(s.Palette.Accent))
							}
						})).Key("sniff-status")
			})
			ui.Text("粘贴视频链接，比较画质与编码，选择精确格式下载").Style(kit.SmallStyle, s.SingleLine(true))
		})
	})
}

func (p *Page) statusText() string {
	if p.sniffing.Get() {
		return "嗅探中"
	}
	if info := p.info.Get(); info != nil {
		return fmt.Sprintf("已嗅探 · %d 个格式", len(info.Formats))
	}
	if p.failed.Get() {
		return "嗅探失败"
	}
	return "待命"
}

func (p *Page) statusTone() string {
	if p.sniffing.Get() {
		return "accent"
	}
	if p.info.Get() != nil {
		return "success"
	}
	if p.failed.Get() {
		return "danger"
	}
	return "accent"
}

func (p *Page) urlBarView() {
	ui.Column().Style(
		s.Width(s.Fill), s.Padding(10, 12), s.Gap(8), s.Radius(14), s.NoShrink(true),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.TextInput(p.url).
				Placeholder("粘贴视频链接...").
				OnSubmit(p.startSniff).
				Label("视频链接").
				Style(s.Grow(1)).
				Key("sniff-url")
			ui.PrimaryButton(func() string {
				if p.sniffing.Get() {
					return "嗅探中…"
				}
				return "嗅探"
			}).Disabled(func() bool { return p.sniffing.Get() }).Style(s.MinWidth(88)).
				Key("sniff-button").OnClick(p.startSniff)
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Checkbox(p.remote, "增强嗅探 (使用 ejs)").Key("sniff-remote").
				Tooltip("下载与字幕任务使用 remote-components ejs:github")
			ui.Spacer()
			ui.Text("支持 YouTube 视频、X 状态及 yt-dlp 支持的站点").
				Style(kit.SmallStyle, s.SingleLine(true))
		})
		ui.Show(func() bool { return p.sniffing.Get() }, func() {
			ui.ProgressBar(func() float64 { return -1 }).Style(s.Width(s.Fill)).Key("sniff-progress")
		})
		ui.Dynamic(func() {
			if txt := p.alertText.Get(); txt != "" {
				kit.Alert(p.alertText, p.alertTone.Get(), "sniff-alert")
			}
		})
	})
}

func (p *Page) infoCardView() {
	ui.Column().Style(
		s.Width(s.Fill), s.Padding(12, 14), s.Gap(10), s.NoShrink(true),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(14), s.Align(s.Center)).Children(func() {
			// Cover stays on the left of the info card; the title, metadata and
			// cover controls sit to its right, all above the formats panel.
			// Like the legacy CoverImageWidget, the region scales with the window.
			// With no picture it keeps the 176:104 placeholder proportions and a
			// border; once a picture arrives its box tightens to the picture's own
			// aspect ratio, drops the border, and only the picture is rounded.
			winSize := ui.Current().Size()
			coverLayout := func() coverGeometry {
				return coverGeometryFor(winSize.Get(), p.cover.Get())
			}
			ui.Box().Style(
				s.Width(func() float32 { return coverLayout().W }),
				s.Height(func() float32 { return coverLayout().H }),
				s.Align(s.Center), s.Justify(s.Center),
				s.Dynamic(func() s.Attr {
					if p.cover.Get() != nil {
						// No border, background or clipping on the wrapper: the picture
						// itself is rounded where it is drawn.
						return s.Of(s.Background(s.Transparent), s.BorderWidth(0), s.Radius(0))
					}
					return s.Of(s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(coverCornerRadius))
				}),
			).Label("视频封面").Key("sniff-cover").Children(func() {
				ui.Show(func() bool { return p.cover.Get() != nil }, func() {
					ui.Image(func() ui.ImageSource { return p.cover.Get() }).Fit(ui.Contain).
						Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(coverCornerRadius)).
						Label("封面图片").Key("sniff-cover-image")
				})
				ui.Show(func() bool { return p.cover.Get() == nil }, func() {
					ui.Column().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
						ui.Icon(kit.Get("sniff")).Style(s.Width(26), s.Height(26), s.TextColor(s.Palette.TextMuted))
						ui.Text(func() string { return p.coverHint() }).Style(kit.SmallStyle)
					})
				})
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
				ui.Text(func() string { return p.titleText() }).
					Style(s.FontSize(17), s.FontWeight(s.Bold), s.MaxLines(2), s.LineHeight(1.25)).
					Tooltip(func() string { return p.titleText() }).
					Label(func() string { return p.titleText() }).Key("sniff-title")
				ui.Text(func() string { return p.metaText() }).
					Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Select(p.coverChoice, p.coverOptions).Label("封面分辨率").Key("sniff-cover-select").
						Disabled(func() bool {
							opts := p.coverOptions.Get()
							return len(opts) == 0 || (len(opts) == 1 && opts[0] == "无可用封面")
						}).Style(s.Width(220), s.MinWidth(0)).Tooltip(func() string { return p.coverChoice.Get() })
					ui.Button("下载封面").Disabled(func() bool {
						opts := p.coverOptions.Get()
						return p.coverSaving.Get() || len(opts) == 0 || (len(opts) == 1 && opts[0] == "无可用封面")
					}).Key("sniff-cover-download").OnClick(p.startCoverSave)
				})
			})
		})
	})
}

func (p *Page) outDirHint() string {
	if strings.TrimSpace(p.outDir.Get()) != "" {
		return "保存到指定目录"
	}
	if p.app != nil {
		return "默认保存到 " + p.app.DownloadsDir()
	}
	return "留空时保存到系统下载目录"
}

func (p *Page) contentPanelView() {
	// The panel has no right padding: its scroll areas reach the shared white
	// card's right edge so MyGo paints their vertical scrollbar there. Right
	// padding lives on the tabs row and each scroll body instead; content keeps
	// its 14 DIP inset from the scrollbar and white-card edge.
	ui.Column().Style(
		s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(12, 0, 12, 14), s.Gap(10),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.PaddingRight(tableInsetX), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Segmented(p.contentTab, "音视频", "字幕").Label("内容").Key("sniff-tabs")
			ui.Spacer()
			ui.Show(func() bool { return p.contentTab.Get() == 0 }, func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					p.viewButton("默认视图", ViewDefault, "sniff-view-default")
					p.viewButton("表格视图", ViewTable, "sniff-view-table")
				})
			})
		})
		ui.Show(func() bool { return p.contentTab.Get() == 0 && p.viewMode.Get() == ViewDefault }, func() {
			p.scrollBody(p.defaultViewBody)
		})
		ui.Show(func() bool { return p.contentTab.Get() == 0 && p.viewMode.Get() == ViewTable }, func() {
			p.tableViewBody()
		})
		ui.Show(func() bool { return p.contentTab.Get() == 1 }, func() {
			p.scrollBody(p.subtitleBody)
		})
	})
}

// scrollBody is the shared scroll area for the default and subtitle views.
// The ScrollView itself is flush with the white card right edge, while its
// content column keeps the 14 DIP right inset. A -3 DIP right scrollbar inset
// compensates for MyGo's default 3 DIP thumb inset within the 12 DIP track.
func (p *Page) scrollBody(body func()) {
	ui.ScrollView().Key("sniff-scroll").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).
		ScrollbarInsets(s.Pad(0, -3, 0, 0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.PaddingRight(tableInsetX)).Children(body)
	})
}

// bottomBarView is the fixed action bar below the formats panel. The save
// directory and open-folder controls stay on the left; the selected-format
// summary and primary download button sit on the right (media tab only).
func (p *Page) bottomBarView() {
	ui.Column().Style(
		s.Width(s.Fill), s.Padding(8, 12), s.Gap(4), s.Radius(12), s.NoShrink(true),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text("保存目录").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.NoShrink(true))
			ui.TextInput(p.outDir).Placeholder("默认下载目录").Label("保存目录输入").
				Style(s.Grow(1), s.MinWidth(110)).Key("sniff-output-dir")
			ui.Button(func() string {
				if p.browsing.Get() {
					return "…"
				}
				return "浏览…"
			}).Disabled(func() bool { return p.browsing.Get() }).Key("sniff-browse").OnClick(p.browseOutDir)
			ui.Button("打开目录").Key("sniff-open-dir").OnClick(p.openOutDir)
			ui.Show(func() bool { return p.contentTab.Get() == 0 }, func() {
				ui.Text(func() string { return p.mediaSummary() }).
					Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0),
						s.MaxWidth(260), s.SingleLine(true), s.Ellipsis("…")).
					Tooltip(func() string { return p.mediaSummary() }).Key("sniff-selection")
				ui.PrimaryButton(func() string {
					if p.submitting.Get() {
						return "加入队列中…"
					}
					return "立即下载"
				}).Disabled(func() bool { return p.info.Get() == nil || p.submitting.Get() }).
					Style(s.MinWidth(104), s.NoShrink(true)).Key("sniff-download").OnClick(p.onDownloadClick)
			})
		})
		ui.Text(func() string { return p.outDirHint() }).
			Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).
			Tooltip(func() string { return p.outDirHint() }).Key("sniff-outdir-hint")
	})
}

func (p *Page) viewButton(label, mode, key string) {
	ui.Button(label).Style(s.BorderWidth(1), s.Radius(8), s.Dynamic(func() s.Attr {
		if p.viewMode.Get() == mode {
			return s.Of(s.Background(s.Palette.Accent.Alpha(0.14)), s.TextColor(s.Palette.Accent),
				s.FontWeight(s.Semibold), s.BorderColor(s.Palette.Accent.Alpha(0.45)))
		}
		return s.Of(s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted), s.BorderColor(s.Palette.Border))
	})).Key(key).OnClick(func() { p.setViewMode(mode) })
}

func (p *Page) defaultViewBody() {
	ui.Dynamic(func() {
		info := p.info.Get()
		video := p.videoRows.Get()
		audio := p.audioRows.Get()
		if info == nil {
			kit.EmptyState("等待嗅探", "粘贴视频链接并点击「嗅探」，这里会列出可选画质")
			return
		}
		if len(video) == 0 && len(audio) == 0 {
			kit.EmptyState("该视频暂无可用下载格式", "该视频暂无可用下载格式，但仍可下载封面")
			return
		}
		if len(video) > 0 {
			ui.Text("视频画质").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			for _, row := range video {
				p.optionRowView(row)
			}
		}
		if len(audio) > 0 {
			ui.Text("音频").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			for _, row := range audio {
				p.optionRowView(row)
			}
		}
	})
}

func (p *Page) optionRowView(row optionRow) {
	if len(row.Cells) == 0 {
		return
	}
	slots := row.Cols
	if slots < len(row.Cells) {
		slots = len(row.Cells)
	}
	// A one-row CSS grid with fixed track count every row. A partial last row
	// only populates the first tracks, so each card keeps exactly the width
	// of the same column in a full row above it instead of growing to fill.
	ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(slots, s.Fr(1))), s.Gap(8)).Children(func() {
		for i := range row.Cells {
			p.optionCard(row.Cells[i])
		}
	})
}

func (p *Page) optionCard(cell optionCell) {
	opt := cell.Opt
	selected := func() bool {
		return p.selKind.Get() == cell.Kind && p.selIndex.Get() == cell.Index
	}
	// Keep the border width and the selection indicator's box constant across
	// selection states. MyGo draws borders inside the element, so switching
	// 1px -> 2px changed the card's outer width/height on every click. Like the
	// legacy OptionRow, the right side holds an 18 DIP radio-style circle: a
	// hollow ring when unselected, a filled accent circle with a white check
	// when selected. The circle's size never changes, so its box stays stable.
	ui.Row().Style(
		s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(10, 12), s.Gap(10), s.Align(s.Center), s.Radius(10),
		s.Cursor(s.CursorPointer), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Background(s.Palette.Surface),
		s.Dynamic(func() s.Attr {
			if selected() {
				return s.Of(s.BorderColor(s.Palette.Accent), s.Background(s.Palette.Accent.Alpha(0.10)))
			}
			return s.Of(s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface))
		}),
	).Key("opt-" + opt.ID).Label(opt.Title + " · " + opt.Subtitle).
		OnClick(func() { p.selectOption(cell.Kind, cell.Index) }).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(opt.Title).Style(
				s.FontSize(14), s.FontWeight(s.Semibold), s.SingleLine(true), s.Ellipsis("…"),
				s.Dynamic(func() s.Attr {
					if selected() {
						return s.Of(s.TextColor(s.Palette.Accent))
					}
					return s.Of(s.TextColor(s.Palette.Text))
				}),
			).Tooltip(opt.Title)
			ui.Text(opt.Subtitle).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…")).
				Tooltip(opt.Subtitle)
			// Raw yt-dlp/HLS format specs (hls-1131+hls-audio-...) stay in the
			// table view and download metadata; the default view intentionally
			// shows only the human-facing title and subtitle like OptionRow.
		})
		p.optionSelectionMark(selected)
	})
}

// optionSelectionMark mirrors the legacy OptionRow check: an 18 DIP circle
// on the card's right edge, hollow when unselected and filled with the
// accent color plus a white check when selected. The circle keeps the same
// box in both states; only its colors and the check icon visibility change.
func (p *Page) optionSelectionMark(selected func() bool) {
	ui.Box().Style(
		s.Width(18), s.Height(18), s.Radius(999), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center), s.BorderWidth(1),
		s.Dynamic(func() s.Attr {
			if selected() {
				return s.Of(s.Background(s.Palette.Accent), s.BorderColor(s.Palette.Accent))
			}
			return s.Of(s.Background(s.Transparent), s.BorderColor(s.Palette.TextMuted))
		}),
	).Label(func() string {
		if selected() {
			return "已选"
		}
		return "未选中"
	}).Children(func() {
		ui.Show(selected, func() {
			ui.Icon(kit.Get("check")).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.AccentText), s.NoShrink(true))
		})
	})
}

// tableViewBody has a fixed custom-format row and a fixed header above its own
// scroll area, so only the format rows scroll. The header and all rows share
// sniffTableTracks: fractional data columns fill the card width, and zebra
// rows + an accent-tinted header keep the list legible without gridline noise.
func (p *Page) tableViewBody() {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.PaddingRight(tableInsetX), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text("自定义格式").Style(kit.SmallStyle, s.NoShrink(true))
			ui.TextInput(p.customSpec).Placeholder("可选：输入 yt-dlp 格式，如 137+140").Label("自定义格式输入").
				Key("sniff-custom-spec").Style(s.Grow(1))
		})
		ui.Dynamic(func() {
			if p.info.Get() == nil || len(p.tableFormats.Get()) == 0 {
				return
			}
			p.tableHeader()
		})
		ui.ScrollView().Key("sniff-table-scroll").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).
			ScrollbarInsets(s.Pad(0, -3, 0, 0)).Children(func() {
			ui.Dynamic(func() {
				info := p.info.Get()
				formats := p.tableFormats.Get()
				if info == nil {
					ui.Column().Style(s.Width(s.Fill), s.PaddingRight(tableInsetX)).Children(func() {
						kit.EmptyState("等待嗅探", "粘贴视频链接并点击「嗅探」，这里会列出可选画质")
					})
					return
				}
				if len(formats) == 0 {
					ui.Column().Style(s.Width(s.Fill), s.PaddingRight(tableInsetX)).Children(func() {
						kit.EmptyState("该视频暂无可用下载格式", "该视频暂无可用下载格式，但仍可下载封面")
					})
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.PaddingRight(tableInsetX)).Children(func() {
					for i, f := range formats {
						p.tableRow(f, i)
					}
				})
			})
		})
	})
}

// tableHeader is a tinted rounded band that stays above the row scroll area.
func (p *Page) tableHeader() {
	ui.Box().Style(s.Width(s.Fill), s.PaddingRight(tableInsetX), s.NoShrink(true)).Children(func() {
		ui.Box().Style(
			s.Width(s.Fill), s.Height(tableHeaderHeight), s.Padding(0, tableInsetX), s.Radius(10),
			s.Columns(sniffTableTracks), s.Align(s.Center),
			s.Background(s.Palette.Accent.Alpha(0.07)),
		).Children(func() {
			cell := func(text string) {
				ui.Box().Style(s.MinWidth(0), s.PaddingRight(8)).Children(func() {
					ui.Text(text).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			}
			cell("选择")
			cell("ID")
			cell("类型")
			cell("质量")
			cell("编码")
			cell("语言")
			cell("扩展名")
		})
	})
}

// tableRow is one grid row. Its checkbox + text cells are aligned by the same
// tracks as the header; even rows get a subtle tint, and a checked row uses an
// accent wash. Every text cell is single-line with ellipsis and a full tooltip.
func (p *Page) tableRow(f sniff.Format, index int) {
	sig := p.tableSignals[f.FormatID]
	ui.Box().Style(
		s.Width(s.Fill), s.Height(tableRowHeight), s.Padding(0, tableInsetX),
		s.Columns(sniffTableTracks), s.Align(s.Center),
		s.Dynamic(func() s.Attr {
			if sig != nil && sig.Get() {
				return s.Background(s.Palette.Accent.Alpha(0.12))
			}
			if index%2 == 1 {
				return s.Background(s.Palette.Background.Alpha(0.55))
			}
			return s.Background(s.Transparent)
		}),
	).Children(func() {
		cell := func(text string, mono, muted, emphasize bool) {
			ui.Box().Style(s.MinWidth(0), s.PaddingRight(8)).Children(func() {
				color := s.Palette.Text
				if muted {
					color = s.Palette.TextMuted
				}
				attrs := []s.Attr{s.FontSize(13), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(color)}
				if mono {
					attrs = append(attrs, s.Font("monospace"))
				}
				if emphasize {
					attrs = append(attrs, s.FontWeight(s.Semibold))
				}
				ui.Text(text).Style(attrs...).Tooltip(text)
			})
		}
		ui.Box().Style(s.MinWidth(0)).Children(func() {
			if sig == nil {
				return
			}
			ui.Checkbox(sig, "").Label("选择 " + f.FormatID).Key("fmt-" + f.FormatID).
				OnChange(func() { p.onFormatToggle(f.FormatID) })
		})
		cell(f.FormatID, true, false, false)
		cell(string(f.Type), false, false, false)
		cell(f.Quality, false, false, true)
		cell(codecDisplay(f), false, true, false)
		lang := f.Language
		langMuted := false
		if lang == "" {
			lang = "—"
			langMuted = true
		}
		cell(lang, false, langMuted, false)
		cell(f.Ext, false, true, false)
	})
}

func (p *Page) confirmDialog() {
	ui.AlertDialog(
		p.confirmOpen,
		"非标准编码组合",
		"当前勾选的「视频流 + 音频流」编码没有共同的标准容器\n可能导致下载失败\n\n"+
			"建议改选：avc1/hevc/av01 + mp4a（合并为 MP4）\n或 vp9/av01 + opus（合并为 WEBM）\n\n"+
			"仍要下载，还是返回修改勾选？",
		ui.AlertButton{Label: "返回修改"},
		ui.AlertButton{Label: "仍要下载", Destructive: true, OnClick: func() {
			spec := p.pendingSpec
			p.pendingSpec = ""
			if spec != "" {
				p.enqueueDownload(spec)
			}
		}},
	)
}

func (p *Page) titleText() string {
	if info := p.info.Get(); info != nil {
		if strings.TrimSpace(info.Title) != "" {
			return info.Title
		}
		return "(无标题)"
	}
	if p.failed.Get() {
		return "封面下载（嗅探失败）"
	}
	if p.sniffing.Get() {
		return "正在嗅探…"
	}
	return "等待嗅探"
}

func (p *Page) metaText() string {
	if info := p.info.Get(); info != nil {
		return fmt.Sprintf("频道: %s    时长: %s", displayChannel(info), formatDuration(info.Duration))
	}
	if p.failed.Get() {
		return "视频信息获取失败，但仍可尝试下载封面"
	}
	if p.sniffing.Get() {
		return "正在获取视频信息，请稍候…"
	}
	return "粘贴视频链接后点击「嗅探」"
}

func (p *Page) coverHint() string {
	if p.coverLoading.Get() || p.sniffing.Get() {
		return "正在加载封面…"
	}
	if p.coverFailed.Get() || p.failed.Get() {
		return "无法加载封面"
	}
	return "封面预览"
}
