// Package monitorpage implements Sookit's live / Premiere monitor page with
// MyGo Native UI. Each card owns one polling goroutine and every UI update is
// posted to the ui.Context captured by View. The page shows status, download
// progress, alerts and results only; logs are kept internally for diagnostics
// and are not rendered.
package monitorpage

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/queue"
	"sookit/internal/sniff"
	"sookit/internal/ui/kit"
)

const defaultPollSeconds = 30

// Page is Sookit's live / Premiere monitor page. Create it once with New and
// pass View to the shell. Exported function fields are optional test injection
// points; set them before the first View call.
type Page struct {
	a *app.App

	// CheckLive overrides sniff.CheckLiveStatus (which itself falls back to
	// YouTube metadata). nil uses sniff.CheckLiveStatus with a.SniffOpts.
	CheckLive func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error)
	// SniffChannel overrides sniff.SniffChannel; nil uses it with a.SniffOpts.
	SniffChannel func(ctx context.Context, rawURL string) (*sniff.Channel, error)
	// Enqueue overrides app.EnqueueYTDLP; nil uses the real queue.
	Enqueue func(app.DownloadRequest) (queue.TaskSnapshot, error)
	// FetchMetadata is an optional fallback used only when CheckLive is
	// overridden and fails for a YouTube URL. nil skips the extra fallback.
	FetchMetadata func(videoID string) (*sniff.LiveStatus, error)
	// Now overrides time.Now for scheduled countdowns; nil uses time.Now.
	Now func() time.Time
	// PollInterval, when positive, replaces the configured 30/60 second wait
	// between checks. Tests use a few milliseconds; production leaves it zero.
	PollInterval time.Duration
	// CountdownTick overrides the one second countdown refresh (tests).
	CountdownTick time.Duration
	// CheckTimeout bounds one CheckLive call; zero uses 60 seconds.
	CheckTimeout time.Duration
	// ChannelTimeout bounds one channel sniff; zero uses 30 seconds.
	ChannelTimeout time.Duration
	// FetchCover downloads one monitor card's thumbnail bytes; nil uses a
	// bounded HTTP GET with User-Agent Mozilla/5.0. Tests replace it to avoid
	// network access.
	FetchCover func(ctx context.Context, rawURL string) ([]byte, error)
	// CoverThumbs returns the thumbnail tiers for a card/completed video URL;
	// nil uses sniff.GetThumbnailsList.
	CoverThumbs func(rawURL string) []sniff.Thumbnail
	// DownloadCoverFile writes the best thumbnail to the automatic
	// "<safe_title>_cover.jpg" path after a monitor download completes; nil
	// uses the context-aware HTTP writer in cover.go. Tests replace it to
	// assert paths/cancellation without network access.
	DownloadCoverFile func(ctx context.Context, rawURL, dest string) error

	url      *ui.Signal[string]
	interval *ui.Signal[string]
	outDir   *ui.Signal[string]
	remote   *ui.Signal[bool]

	sniffing  *ui.Signal[bool]
	alertText *ui.Signal[string]
	alertTone *ui.Signal[string]
	cards     *ui.Signal[[]*CardModel]

	mu             sync.Mutex
	viewCtx        *ui.Context
	viewGen        uint64
	attached       bool
	pollSec        int
	settingsOutDir string
	settingsRemote bool
	workers        map[string]*cardWorker
	queueOwner     map[string]string
	unsubQueue     func()
	sniffCancel    context.CancelFunc
	sniffDone      chan struct{}

	coverBase   context.Context
	coverCancel context.CancelFunc
	coverWG     sync.WaitGroup
	coverJobs   map[string][]context.CancelFunc
	// terminalHandled deduplicates terminal queue events and the fast-path
	// reconciliation in finishEnqueueUI (key: "failed:"+taskID etc.).
	terminalHandled map[string]bool

	nextID int // UI goroutine only

	logMu    sync.Mutex
	logLines []string
}

// New creates the monitor page. Signals are created here so callbacks posted
// from goroutines always find them ready.
func New(a *app.App) *Page {
	p := &Page{
		a:          a,
		url:        ui.NewSignal(""),
		interval:   ui.NewSignal(interval30),
		outDir:     ui.NewSignal(""),
		remote:     ui.NewSignal(false),
		sniffing:   ui.NewSignal(false),
		alertText:  ui.NewSignal(""),
		alertTone:  ui.NewSignal(kit.ToneInfo),
		cards:      ui.NewSignalFunc([]*CardModel(nil), nil),
		pollSec:    defaultPollSeconds,
		workers:    map[string]*cardWorker{},
		queueOwner: map[string]string{},
		coverJobs:  map[string][]context.CancelFunc{},
	}
	p.coverBase, p.coverCancel = context.WithCancel(context.Background())
	p.subscribeQueue()
	return p
}

// View builds the page. It is called once by the shell and kept mounted.
func (p *Page) View() {
	c := ui.Current()
	p.mu.Lock()
	p.viewGen++
	p.viewCtx = c
	p.attached = true
	p.mu.Unlock()
	p.subscribeQueue()

	ui.OnCleanup(func() {
		p.mu.Lock()
		if p.viewCtx == c {
			p.viewCtx = nil
			p.attached = false
		}
		p.mu.Unlock()
		p.unsubscribeQueue()
		p.StopAll()
	})

	// Mirror settings into mutex-protected fields that worker goroutines read.
	// An Effect may not write signals; it only updates these plain fields.
	ui.Effect(func() {
		sec := defaultPollSeconds
		if p.interval.Get() == interval60 {
			sec = 60
		}
		out := p.outDir.Get()
		rem := p.remote.Get()
		p.mu.Lock()
		p.pollSec = sec
		p.settingsOutDir = out
		p.settingsRemote = rem
		p.mu.Unlock()
	})

	ui.Column().Style(
		kit.PageStyle, s.Gap(12), s.PaddingTop(kit.PageTop(18)), s.PaddingX(24), s.PaddingBottom(20),
	).OnFileDrop(p.handleDroppedFiles).
		OnDataDrop(kit.TextDropOptions(), p.handleDroppedText).Children(func() {
		p.headerView()
		p.addPanelView()
		p.alertView()
		p.contentView()
	})
}

var (
	settingLabelStyle = s.Of(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))
	metaTextStyle     = s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
)

func (p *Page) headerView() {
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Box().Style(
			s.Width(42), s.Height(42), s.NoShrink(true), s.Radius(12),
			s.Background(s.Palette.Accent.Alpha(0.12)),
			s.Align(s.Center), s.Justify(s.Center),
		).Children(func() {
			ui.Icon(kit.Get("monitor")).Style(s.Width(22), s.Height(22), s.TextColor(s.Palette.Accent))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text("直播 / Premiere 自动监控").Style(s.FontSize(22), s.FontWeight(s.Bold))
			ui.Text("输入 YouTube 视频或频道链接，自动轮询；开播或 Premiere 结束后自动下载最高画质").
				Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		ui.Row().Style(
			s.Gap(6), s.Padding(5, 11), s.NoShrink(true), s.Radius(999),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Align(s.Center),
		).Children(func() {
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(999), s.Background(s.Palette.Accent))
			ui.Text(func() string { return fmt.Sprintf("%d 个监控任务", len(p.cards.Get())) }).
				Key("monitor-count").Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func (p *Page) addPanelView() {
	ui.Column().Style(
		s.Width(s.Fill), s.NoShrink(true), s.Padding(14), s.Gap(12), s.Radius(12),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Key("monitor-add-panel").Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.TextInput(p.url).
				Placeholder("粘贴 YouTube 视频/频道链接或 @频道名...").
				OnSubmit(p.handleAdd).
				Label("视频或频道链接").
				Style(s.Grow(1), s.MinWidth(0)).
				Key("monitor-url")
			ui.PrimaryButton(func() string {
				if p.sniffing.Get() {
					return "嗅探频道中…"
				}
				return "+ 添加监控"
			}).Disabled(func() bool { return p.sniffing.Get() }).
				Key("monitor-add").OnClick(p.handleAdd).
				Tooltip("添加单个视频或整个频道，自动监控直播 / Premiere")
		})
		ui.Divider()
		ui.Row().Style(s.Width(s.Fill), s.Gap(14), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Column().Style(s.Gap(4), s.NoShrink(true)).Children(func() {
				ui.Text("轮询间隔:").Style(settingLabelStyle)
				ui.Select(p.interval, []string{interval30, interval60}).Label("轮询间隔").
					Key("monitor-interval").Style(s.Width(116))
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(200), s.Gap(4)).Children(func() {
				ui.Text("保存到:").Style(settingLabelStyle)
				ui.TextInput(p.outDir).Placeholder("默认: /下载").Label("保存目录").
					Key("monitor-outdir").Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(4), s.NoShrink(true)).Children(func() {
				ui.Text("下载选项").Style(settingLabelStyle)
				ui.Checkbox(p.remote, "增强嗅探 (使用 ejs)").Key("monitor-remote").
					Tooltip("下载任务使用 remote-components ejs:github")
			})
		})
	})
}

func (p *Page) alertView() {
	ui.Show(func() bool { return p.alertText.Get() != "" }, func() {
		ui.Box().Style(s.Width(s.Fill), s.NoShrink(true)).Children(func() {
			ui.Dynamic(func() {
				text := p.alertText.Get()
				if text == "" {
					return
				}
				kit.Alert(text, p.alertTone.Get(), "monitor-alert")
			})
		})
	})
}

func (p *Page) contentView() {
	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Key("monitor-scroll").Children(func() {
		ui.Show(func() bool { return len(p.cards.Get()) == 0 }, p.emptyView, p.cardsView)
	})
}

func emptyChip(text string) {
	ui.Row().Style(
		s.Padding(3, 10), s.Radius(999), s.Background(s.Palette.Background),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Text(text).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	})
}

func (p *Page) emptyView() {
	ui.Column().Style(
		s.Width(s.Fill), s.Padding(24), s.Gap(12), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(14), s.Background(s.Palette.Surface), s.BorderWidth(1),
		s.BorderColor(s.Palette.Border), s.BorderStyle(s.Dashed),
	).Key("monitor-empty").Children(func() {
		kit.EmptyState("还没有监控任务", "添加 YouTube 视频或频道链接，开始自动监控").
			Style(s.Padding(8, 12))
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			emptyChip("YouTube 视频")
			emptyChip("频道主页")
			emptyChip("@频道名")
		})
	})
}

func (p *Page) cardsView() {
	// Same responsive thumbnail grid as queuepage.completedPane so the cover
	// width matches the 已完成 page. Each card then adds its own 12 DIP padding
	// and 12 DIP section gap for breathing room around the smaller cover.
	ui.Box().Style(
		s.Width(s.Fill), s.Padding(8),
		s.Columns(s.RepeatAutoFill(s.Fr(1).Min(250).Max(500))),
		s.GapX(16), s.GapY(24), s.AlignContent(s.Start),
	).Key("monitor-grid").Children(func() {
		ui.For(p.cards, func(c *CardModel) string { return c.ID }, p.cardView)
	})
}

func (p *Page) cardView(c *CardModel) {
	ui.Column().Style(
		s.Width(s.Fill), s.Padding(12), s.Gap(12), s.Radius(12),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Key("monitor-card-" + c.ID).Children(func() {
		p.cardCover(c)
		p.cardDetails(c)
		p.cardProgress(c)
		p.cardError(c)
		p.cardActions(c)
	})
}

func (p *Page) cardHeader(c *CardModel) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Start)).Children(func() {
		ui.Box().Style(
			s.Width(36), s.Height(36), s.NoShrink(true), s.Radius(10),
			s.Align(s.Center), s.Justify(s.Center),
			s.Background(s.Palette.Accent.Alpha(0.10)),
		).Children(func() {
			ui.Icon(kit.Get("video")).Style(s.Width(18), s.Height(18), s.TextColor(s.Palette.Accent))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
			ui.Text(c.binding(func(st CardState) string { return st.Title })).
				Key("monitor-title-"+c.ID).
				Style(s.FontSize(15), s.FontWeight(s.Bold), s.LineHeight(1.3), s.BreakAll(true), s.MaxLines(2))
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
				ui.Badge(func() string { return c.track().Status }).
					Key("monitor-status-"+c.ID).
					Style(
						s.Padding(2, 8), s.Radius(999), s.NoShrink(true), s.FontSize(13), s.FontWeight(s.Medium),
						s.Dynamic(func() s.Attr {
							fg, bg := statusColors(c.track().Status)
							return s.Of(s.TextColor(fg), s.Background(bg))
						}),
					)
				ui.Show(func() bool { return c.track().Status == statusChecking }, func() {
					ui.Spinner().Style(s.Width(14), s.Height(14))
				})
				ui.Show(func() bool {
					st := c.track()
					return st.StatusText != "" && st.StatusText != st.Status
				}, func() {
					ui.Text(c.binding(func(st CardState) string { return st.StatusText })).
						Style(
							s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.3),
							s.BreakAll(true), s.Grow(1), s.MinWidth(0),
						)
				})
			})
		})
	})
}

func (p *Page) cardMeta(c *CardModel) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.GapY(4), s.Wrap(true), s.Align(s.Center)).Children(func() {
		ui.Text(c.binding(func(st CardState) string {
			if strings.TrimSpace(st.Channel) == "" {
				return "频道：待获取"
			}
			return "频道：" + st.Channel
		})).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.MaxWidth(240))
		ui.Show(func() bool { return c.track().Duration > 0 }, func() {
			ui.Text(c.binding(func(st CardState) string { return "时长：" + formatDuration(st.Duration) })).
				Style(metaTextStyle)
		})
		ui.Show(func() bool {
			st := c.track()
			return st.Scheduled > 0 || st.Status == statusWaiting
		}, func() {
			ui.Text(c.binding(func(st CardState) string {
				if st.Scheduled > 0 {
					return "预计开播：" + formatScheduled(st.Scheduled)
				}
				return "开播时间待定"
			})).Style(metaTextStyle)
		})
	})
}

func (p *Page) cardProgress(c *CardModel) {
	ui.Show(func() bool {
		st := c.track()
		return st.QueueTaskID != "" || st.Downloading
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.ProgressBar(func() float64 {
					return clampPercent(c.track().Progress) / 100
				}).Style(s.Grow(1), s.MinWidth(0)).Key("monitor-progress-" + c.ID)
				ui.Text(c.binding(func(st CardState) string {
					return fmt.Sprintf("%.0f%%", clampPercent(st.Progress))
				})).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			})
			ui.Show(func() bool {
				st := c.track()
				return st.Speed != "" || st.ETA != "" || st.ProgressText != ""
			}, func() {
				ui.Text(c.binding(func(st CardState) string {
					var parts []string
					if st.Speed != "" {
						parts = append(parts, "速度 "+st.Speed)
					}
					if st.ETA != "" {
						parts = append(parts, "ETA "+st.ETA)
					}
					if st.ProgressText != "" {
						parts = append(parts, st.ProgressText)
					}
					return strings.Join(parts, "  ·  ")
				})).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
		})
	})
}

func (p *Page) cardError(c *CardModel) {
	ui.Show(func() bool { return c.track().Error != "" }, func() {
		ui.Row().Style(
			s.Width(s.Fill), s.Gap(6), s.Padding(8, 10), s.Radius(8), s.Align(s.Start),
			s.Background(s.Palette.Danger.Alpha(0.10)),
			s.BorderWidth(1), s.BorderColor(s.Palette.Danger.Alpha(0.30)),
		).Key("monitor-error-" + c.ID).Children(func() {
			ui.Icon(kit.Get("error")).Style(
				s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(s.Palette.Danger),
			)
			ui.Text(c.binding(func(st CardState) string { return st.Error })).
				Style(
					s.FontSize(13), s.TextColor(s.Palette.Danger), s.LineHeight(1.35),
					s.BreakAll(true), s.Grow(1), s.MinWidth(0),
				).Selectable()
		})
	})
}

func (p *Page) cardActions(c *CardModel) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Button("观看").Key("monitor-watch-" + c.ID).
			Tooltip("在浏览器中打开该链接").
			Style(monitorActionButtonStyle).
			OnClick(func() { p.openURL(c.URL) })
		ui.Show(func() bool {
			st := c.track()
			return st.Waiting && !st.Downloading
		}, func() {
			ui.PrimaryButton("立即开始").Key("monitor-start-" + c.ID).
				Tooltip("跳过等待，立即检测直播状态").
				Style(monitorActionButtonStyle).
				OnClick(func() { p.startNow(c) })
		})
		ui.Button(func() string {
			if c.track().Downloading {
				return "取消"
			}
			return "删除"
		}).Key("monitor-remove-" + c.ID).
			Tooltip("停止监控并从列表移除；下载中会同时取消队列任务").
			Style(monitorActionButtonStyle).
			OnClick(func() { p.removeCard(c.ID) })
	})
}

// monitorActionButtonStyle keeps the three action buttons equal-width inside
// the smaller card: a 34 DIP touch height with the full 13 DIP label and an
// 8 DIP horizontal pad that still fits the narrowest grid column.
var monitorActionButtonStyle = s.Of(
	s.Grow(1), s.MinWidth(0), s.Height(34), s.Padding(6, 8), s.Radius(8),
	s.FontSize(13), s.FontWeight(s.Medium),
)

// cardCover is the legacy MonitorCard top cover slot: a 16:9 rounded image,
// with "封面加载中…" / "暂无封面" placeholder text while no bitmap exists.
func (p *Page) cardCover(c *CardModel) {
	ui.Box().Style(
		s.Width(s.Fill), s.AspectRatio(16.0/9.0), s.MinHeight(140), s.Radius(8), s.Overflow(s.Clip),
		s.Background(s.Palette.Background), s.Align(s.Center), s.Justify(s.Center),
	).Key("monitor-cover-" + c.ID).Children(func() {
		ui.Show(func() bool { return c.cover != nil && c.cover.Get() != nil }, func() {
			ui.Image(func() ui.ImageSource { return c.cover.Get() }).
				Fit(ui.Contain).
				Label("监控封面").
				Key("monitor-cover-img-"+c.ID).
				Style(s.Width(s.Fill), s.Height(s.Fill))
		}, func() {
			ui.Text(func() string {
				if c.coverState == nil {
					return ""
				}
				return c.coverState.Get()
			}).Key("monitor-cover-placeholder-"+c.ID).
				Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		})
	})
}

// cardDetails is the legacy MonitorCard information block: two-line bold
// title, channel line, live/waiting status text and the scheduled time line.
func (p *Page) cardDetails(c *CardModel) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Text(c.binding(func(st CardState) string {
			if strings.TrimSpace(st.Title) == "" {
				return c.URL
			}
			return st.Title
		})).Key("monitor-title-"+c.ID).
			Style(
				s.Width(s.Fill), s.FontSize(16), s.FontWeight(s.Bold),
				s.LineHeight(1.3), s.BreakAll(true), s.MaxLines(2),
			)
		ui.Text(c.binding(func(st CardState) string {
			if strings.TrimSpace(st.Channel) == "" {
				return "频道：待获取"
			}
			return "频道：" + st.Channel
		})).Key("monitor-channel-"+c.ID).
			Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"))
		ui.Text(c.binding(func(st CardState) string {
			if strings.TrimSpace(st.StatusText) != "" {
				return st.StatusText
			}
			return st.Status
		})).Key("monitor-status-"+c.ID).
			Style(s.FontSize(13), s.TextColor(s.Palette.Text), s.LineHeight(1.35), s.BreakAll(true), s.MaxLines(2))
		ui.Text(c.binding(func(st CardState) string {
			if st.Scheduled > 0 {
				return "预计开播：" + formatScheduled(st.Scheduled)
			}
			return "开播时间待定"
		})).Key("monitor-scheduled-"+c.ID).
			Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"))
	})
}
