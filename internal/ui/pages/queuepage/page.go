// Package queuepage is Sookit's task queue page. It renders the active and
// completed task lists from immutable queue snapshots and sends every user
// action through the real queue.Manager API.
package queuepage

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/media"
	"sookit/internal/queue"
	"sookit/internal/ui/kit"
)

const (
	tabActive    = 0
	tabCompleted = 1
)

// Page is the task queue page. Create it once with New and pass View to the
// shell; the view runs once when the window mounts it and stays attached
// until the window closes.
type Page struct {
	a *app.App

	tab      *ui.Signal[int]
	snap     *ui.Signal[queue.QueueSnapshot]
	thumbSig *ui.Signal[map[string]*ui.Bitmap]

	mu       sync.Mutex
	attached *ui.Context
	detached bool
	pending  bool
	unsub    func()

	// thumbState is only touched on the UI thread (Effect and c.Post
	// callbacks): "" (not tried), "loading", "loaded" or "failed".
	thumbState      map[string]string
	thumbURL        map[string]string
	bgCtx           context.Context
	bgCancel        context.CancelFunc
	extractFrameFn  func(videoPath string) ([]byte, error)
	downloadCoverFn func(ctx context.Context, rawURL string) ([]byte, error)

	// Completed-card interactions (UI thread only): per-card command-bar
	// popover signals and the legacy delete confirmation dialog.
	menu         map[string]*ui.Signal[bool]
	deleteOpen   *ui.Signal[bool]
	deleteDisk   *ui.Signal[bool]
	deleteTaskID string
}

// New makes the queue page and subscribes to queue events. The subscription
// only posts the newest snapshot to the UI context captured by View; no
// widget or signal is touched from the dispatcher goroutine.
func New(a *app.App) *Page {
	p := &Page{
		a:          a,
		tab:        ui.NewSignal(tabActive),
		snap:       ui.NewSignalFunc(queue.QueueSnapshot{}, nil),
		thumbSig:   ui.NewSignalFunc(map[string]*ui.Bitmap{}, nil),
		thumbState: map[string]string{},
		thumbURL:   map[string]string{},
		menu:       map[string]*ui.Signal[bool]{},
		deleteOpen: ui.NewSignal(false),
		deleteDisk: ui.NewSignal(false),
	}
	if a != nil && a.Queue != nil {
		p.mu.Lock()
		p.subscribeLocked()
		p.mu.Unlock()
	}
	return p
}

func (p *Page) subscribeLocked() {
	if p.unsub != nil || p.a == nil || p.a.Queue == nil {
		return
	}
	p.unsub = p.a.Queue.Subscribe(func(queue.Event) { p.onQueueEvent() })
}

// onQueueEvent runs on the Manager's dispatcher goroutine. It only schedules
// the snapshot write with Context.Post; it never touches UI state directly.
func (p *Page) onQueueEvent() {
	p.mu.Lock()
	c := p.attached
	if c == nil || p.detached {
		p.pending = true
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	p.postSnapshot(c)
}

func (p *Page) postSnapshot(c *ui.Context) {
	if p.a == nil || p.a.Queue == nil {
		return
	}
	snap := p.a.Queue.Snapshot()
	c.Post(func() {
		p.mu.Lock()
		live := p.attached == c && !p.detached
		p.mu.Unlock()
		if !live {
			return
		}
		p.snap.Set(snap)
		p.pruneThumbs(snap)
	})
}

// Refresh re-reads the queue snapshot and publishes it on the UI thread. It
// is safe to call from any goroutine.
func (p *Page) Refresh() {
	if p.a == nil || p.a.Queue == nil {
		return
	}
	p.mu.Lock()
	c := p.attached
	live := c != nil && !p.detached
	if !live {
		p.pending = true
	}
	p.mu.Unlock()
	if live {
		p.postSnapshot(c)
	}
}

// SelectTab requests the active (false) or completed (true) task list
// the next time the queue view is shown. It is safe to call from
// notification callbacks on other goroutines; the write is posted to the UI context.
func (p *Page) SelectTab(completed bool) {
	tab := tabActive
	if completed {
		tab = tabCompleted
	}
	p.mu.Lock()
	c := p.attached
	live := c != nil && !p.detached
	p.mu.Unlock()
	if !live {
		p.tab.Set(tab)
		return
	}
	c.Post(func() {
		p.mu.Lock()
		ok := p.attached == c && !p.detached
		p.mu.Unlock()
		if ok {
			p.tab.Set(tab)
		}
	})
}

// Entered is called by the shell when the queue page becomes current. When
// there are no active tasks but completed records exist, it shows the
// completed tab.
func (p *Page) Entered() {
	if p.a == nil || p.a.Queue == nil {
		return
	}
	snap := p.a.Queue.Snapshot()
	p.mu.Lock()
	c := p.attached
	live := c != nil && !p.detached
	p.mu.Unlock()
	if len(snap.Active) == 0 && len(snap.Completed) > 0 {
		if live {
			c.Post(func() {
				p.mu.Lock()
				ok := p.attached == c && !p.detached
				p.mu.Unlock()
				if ok {
					p.tab.Set(tabCompleted)
				}
			})
		} else {
			p.tab.Set(tabCompleted)
		}
	}
	if live {
		p.postSnapshot(c)
	} else {
		p.mu.Lock()
		p.pending = true
		p.mu.Unlock()
	}
}

// View builds the queue page. MyGo runs a view once when the window mounts
// it; signals drive every later update.
func (p *Page) View() {
	c := ui.Current()
	ctx, cancel := context.WithCancel(context.Background())
	p.mu.Lock()
	p.attached = c
	p.detached = false
	p.pending = false
	p.subscribeLocked()
	p.mu.Unlock()
	p.bgCtx, p.bgCancel = ctx, cancel

	ui.OnCleanup(func() {
		cancel()
		p.mu.Lock()
		if p.attached == c {
			p.attached = nil
			p.detached = true
			p.pending = false
		}
		unsub := p.unsub
		p.unsub = nil
		p.mu.Unlock()
		if unsub != nil {
			unsub()
		}
	})

	ui.Column().Style(pageStyle).Children(func() {
		kit.PageContent(18, true, func() {
			p.header()
			p.tabs()
			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Key("queue-scroll").Children(func() {
				ui.Show(func() bool { return p.tab.Get() == tabActive }, p.activePane, p.completedPane)
			})
			p.deleteDialog()
		})
	})

	// Thumbnail loads for both lists are triggered by snapshot changes;
	// decoding and signal writes happen in a c.Post callback on the UI thread.
	ui.Effect(func() {
		snap := p.snap.Get()
		for _, task := range snap.Active {
			p.ensureThumb(c, task)
		}
		for _, task := range snap.Completed {
			p.ensureThumb(c, task)
		}
	})

	if p.a != nil && p.a.Queue != nil {
		// Covers events missed before View captured the context (pending).
		p.postSnapshot(c)
	}
}

func (p *Page) header() {
	kit.PageHeader(kit.PageHeaderOptions{
		Icon:        "queue",
		Title:       "任务队列",
		Description: "查看下载与处理任务的进度",
		Action: func() {
			p.actionButton("刷新", "refresh", "queue-refresh", btnStyleNeutral, func() { p.Refresh() })
		},
	})
}

func (p *Page) tabs() {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
		seg := ui.Segmented(p.tab, "进行中", "已完成")
		seg.Label("任务视图")
		seg.Style(
			s.Direction(s.Horizontal), s.Align(s.Stretch), s.Padding(4), s.Gap(4),
			s.Radius(999), s.NoShrink(true),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		)
		keys := []string{"queue-tab-active", "queue-tab-completed"}
		for i := range keys {
			idx := i
			item := seg.Choice(idx)
			item.Key(keys[idx]).Style(
				s.Padding(7, 18), s.Radius(999), s.Gap(8), s.NoShrink(true),
				s.TextColor(s.Palette.TextMuted),
				s.Checked(
					s.Background(s.Palette.Accent),
					s.TextColor(s.Palette.AccentText),
					s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, 0.18)}),
				),
			)
			item.Children(func() {
				ui.Text(func() string {
					snap := p.snap.Get()
					if idx == tabActive {
						return strconv.Itoa(len(snap.Active))
					}
					return strconv.Itoa(len(snap.Completed))
				}).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.Opacity(0.82))
			})
		}
		ui.Text(func() string {
			snap := p.snap.Get()
			return fmt.Sprintf("共 %d 个任务", len(snap.Active)+len(snap.Completed))
		}).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.TextAlign(s.End))
	})
}

func (p *Page) activePane() {
	ui.Show(func() bool { return len(p.snap.Get().Active) == 0 }, func() {
		emptyState("暂无进行中的任务", "新任务加入队列后会显示在这里。")
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
			ui.For(func() []queue.TaskSnapshot {
				active := p.snap.Get().Active
				out := make([]queue.TaskSnapshot, 0, len(active))
				for i := len(active) - 1; i >= 0; i-- {
					out = append(out, active[i])
				}
				return out
			}, func(t queue.TaskSnapshot) string { return t.TaskID }, p.activeCard)
		})
	})
}

func (p *Page) completedPane() {
	ui.Show(func() bool { return len(p.snap.Get().Completed) == 0 }, func() {
		emptyState("暂无已完成的任务", "完成的任务记录会保存在这里。")
	}, func() {
		// Legacy completed page: a responsive thumbnail grid, newest first,
		// columns at least 250 DIP wide (up to 500), 16 DIP apart horizontally
		// and 24 DIP apart vertically, with 8 DIP outer margins.
		ui.Box().Style(
			s.Width(s.Fill), s.Padding(8),
			s.Columns(s.RepeatAutoFill(s.Fr(1).Min(250).Max(500))),
			s.GapX(16), s.GapY(24), s.AlignContent(s.Start),
		).Key("queue-completed-grid").Children(func() {
			ui.For(func() []queue.TaskSnapshot {
				completed := p.snap.Get().Completed
				out := make([]queue.TaskSnapshot, 0, len(completed))
				for i := len(completed) - 1; i >= 0; i-- {
					out = append(out, completed[i])
				}
				return out
			}, func(t queue.TaskSnapshot) string { return t.TaskID }, p.completedCard)
		})
	})
}

var (
	pageStyle = s.Of(kit.PageStyle, s.PaddingTop(kit.PageHeaderTopPadding), s.PaddingX(kit.PageHorizontalPadding), s.PaddingBottom(26), s.Gap(18))

	metaStyle  = s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	labelStyle = s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
	valueStyle = s.Of(s.FontSize(13), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0), s.BreakAll(true))

	cardStyle = s.Of(
		s.Width(s.Fill), s.Padding(16, 18), s.Gap(12),
		s.Radius(14), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 10, Color: s.RGBA(0, 0, 0, 0.05)}),
	)

	chipStyle = s.Of(
		s.Padding(3, 9), s.Radius(7), s.Background(s.Palette.Background),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.55)),
	)

	btnStyleBase = s.Of(
		s.Padding(6, 12), s.Radius(8), s.Gap(6), s.FontSize(13), s.FontWeight(s.Medium), s.NoShrink(true),
	)
	btnStyleNeutral = s.Of(btnStyleBase,
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.TextColor(s.Palette.Text),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)
	btnStyleAccent = s.Of(btnStyleBase,
		s.Background(s.Palette.Accent.Alpha(0.12)), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.30)),
		s.TextColor(s.Palette.Accent),
		s.Hover(s.Background(s.Palette.Accent.Alpha(0.20))),
		s.Pressed(s.Background(s.Palette.Accent.Alpha(0.28))),
	)
	btnStyleDanger = s.Of(btnStyleBase,
		s.Background(s.Palette.Danger.Alpha(0.08)), s.BorderWidth(1), s.BorderColor(s.Palette.Danger.Alpha(0.25)),
		s.TextColor(s.Palette.Danger),
		s.Hover(s.Background(s.Palette.Danger.Alpha(0.16))),
		s.Pressed(s.Background(s.Palette.Danger.Alpha(0.22))),
	)
	btnStyleGhost = s.Of(btnStyleBase,
		s.Background(s.Transparent), s.BorderWidth(0), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)
)

func emptyState(title, desc string) {
	ui.Column().Style(
		s.Width(s.Fill), s.Radius(14), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderStyle(s.Dashed), s.BorderColor(s.Palette.Border),
	).Children(func() {
		kit.EmptyState(title, desc)
	})
}

func (p *Page) activeCard(t queue.TaskSnapshot) {
	dir := activeDir(t)
	_, fg, _ := statusInfo(t)
	ui.Column().Style(cardStyle).Key("task-card-" + t.TaskID).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(18), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(10)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Text(t.Title).Style(s.FontSize(16), s.FontWeight(s.Semibold), s.Grow(1), s.MinWidth(0), s.BreakAll(true))
					statusBadge(t)
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
					ui.ProgressBar(clampProgress(t.Progress)).Style(
						s.Grow(1), s.Height(8), s.Radius(4), s.MinWidth(40),
						s.Background(s.Palette.Border.Alpha(0.55)), s.TextColor(fg),
					)
					ui.Text(fmt.Sprintf("%.0f%%", clampPercent(t.Progress))).Style(
						s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(fg),
						s.Width(42), s.TextAlign(s.End), s.NoShrink(true),
					)
				})
				if t.ProgressText != "" || t.Speed != "" || t.ETA != "" || t.Size != "" {
					ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
						if t.Speed != "" {
							chip("速度 " + t.Speed)
						}
						if t.ETA != "" {
							chip("ETA " + t.ETA)
						}
						if t.Size != "" {
							chip("大小 " + t.Size)
						}
						if t.ProgressText != "" {
							chip(t.ProgressText)
						}
					})
				}
				if t.Error != "" {
					p.errorBox(t.TaskID, t.Error)
				}
				if dir != "" {
					pathStrip("folder", "输出目录", dir)
				}
				ui.Divider().Style(s.Background(s.Palette.Border.Alpha(0.6)))
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
					switch t.Status {
					case queue.TaskStatusRunning:
						p.actionButton("暂停", "pause", "task-pause-"+t.TaskID, btnStyleAccent, func() { p.a.Queue.Pause(t.TaskID) })
						p.actionButton("取消", "cancel", "task-cancel-"+t.TaskID, btnStyleDanger, func() { p.cancelTaskAsync(t.TaskID) })
					case queue.TaskStatusPaused:
						p.actionButton("继续", "play", "task-resume-"+t.TaskID, btnStyleAccent, func() { p.a.Queue.Resume(t.TaskID) })
						p.actionButton("取消", "cancel", "task-cancel-"+t.TaskID, btnStyleDanger, func() { p.cancelTaskAsync(t.TaskID) })
					case queue.TaskStatusWaiting:
						p.actionButton("取消", "cancel", "task-cancel-"+t.TaskID, btnStyleDanger, func() { p.cancelTaskAsync(t.TaskID) })
					case queue.TaskStatusFailed:
						p.actionButton("移除", "delete", "task-remove-"+t.TaskID, btnStyleDanger, func() { p.a.Queue.Remove(t.TaskID) })
						p.actionButton("取消", "cancel", "task-cancel-"+t.TaskID, btnStyleDanger, func() { p.cancelTaskAsync(t.TaskID) })
					}
					ui.Spacer()
					if dir != "" {
						p.actionButton("打开文件夹", "folder", "task-open-"+t.TaskID, btnStyleGhost, func() { p.a.OpenFolder(dir) })
					}
				})
			})
			p.activeCover(t)
		})
	})
}

const (
	activeCoverWidth  = 270
	activeCoverHeight = 152
)

// activeCover sizes the right-side cover like sniffpage: before a picture is
// available it keeps the 270x152 placeholder slot; once decoded, the wrapper
// tightens to the largest rectangle at the bitmap's own aspect ratio fitting
// inside that slot. Fit(ui.Contain) fills the matching wrapper without
// cropping, and rounding applies only to the drawn picture. A gray VIDEO/MUSIC
// placeholder stays visible while the shared thumbnail chain is loading or has
// no usable source.
func (p *Page) activeCover(t queue.TaskSnapshot) {
	id := t.TaskID
	ui.Box().Key("task-cover-"+id).Label("任务封面区域 "+t.Title).Style(
		s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		s.Width(func() float32 {
			w, _ := activeCoverGeometryFor(p.thumbnail(id))
			return w
		}),
		s.Height(func() float32 {
			_, h := activeCoverGeometryFor(p.thumbnail(id))
			return h
		}),
	).Children(func() {
		ui.Show(func() bool { return p.thumbnail(id) != nil }, func() {
			ui.Image(func() ui.ImageSource { return p.thumbnail(id) }).
				Fit(ui.Contain).
				Label("任务封面 "+t.Title).
				Key("task-cover-img-"+id).
				Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(8))
		}, func() {
			taskCoverPlaceholder(t)
		})
	})
}

// activeCoverGeometryFor mirrors sniffpage.coverGeometryFor inside the
// active card's 270x152 slot. Without a bitmap it returns the placeholder
// box. With a bitmap it returns the tightest rectangle at the picture's own
// aspect ratio, so the wrapper and the fully drawn picture coincide with no
// letterbox bars and no cropping.
func activeCoverGeometryFor(bmp *ui.Bitmap) (w, h float32) {
	if bmp == nil {
		return activeCoverWidth, activeCoverHeight
	}
	iw, ih := bmp.Size()
	if iw <= 0 || ih <= 0 {
		return activeCoverWidth, activeCoverHeight
	}
	r := float32(iw) / float32(ih)
	if r >= float32(activeCoverWidth)/float32(activeCoverHeight) {
		return activeCoverWidth, activeCoverWidth / r
	}
	return activeCoverHeight * r, activeCoverHeight
}

func (p *Page) completedCard(t queue.TaskSnapshot) {
	// Mirrors the legacy CompletedThumbnailCard: a flat tile with no surface,
	// border, shadow, status badge, type row, path strip or footer buttons.
	// Visuals are just the rounded cover, a bold two-line title, and the
	// single-line channel/duration metadata. Clicking the cover opens the
	// legacy command bar (open file / open folder / delete file).
	id := t.TaskID
	menu := p.menuSignal(id)
	var anchor ui.Element
	ui.Column().Style(s.Width(s.Fill), s.Padding(6), s.Gap(6)).Key("task-card-" + id).Children(func() {
		anchor = ui.Box().
			Key("task-cover-"+id).
			Label("任务操作 "+t.Title).
			OnClick(func() { menu.Set(!menu.Peek()) }).
			Style(
				s.Width(s.Fill), s.AspectRatio(16.0/9.0), s.MinHeight(140),
				s.Radius(8), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center),
			).Children(func() {
			ui.Show(func() bool { return p.thumbnail(id) != nil }, func() {
				ui.Image(func() ui.ImageSource { return p.thumbnail(id) }).
					Fit(ui.Contain).
					Label("任务封面 "+t.Title).
					Key("task-cover-img-"+id).
					Style(s.Width(s.Fill), s.Height(s.Fill))
			}, func() {
				taskCoverPlaceholder(t)
			})
			// Legacy CoverAreaWidget hover: a faint black veil over the cover.
			ui.Box().Style(
				s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
				s.Radius(8), s.Background(s.Transparent),
				s.Hover(s.Background(s.RGBA(0, 0, 0, 0.314))),
			)
		})
		ui.Text(t.Title).Style(
			s.Width(s.Fill), s.FontSize(16), s.FontWeight(s.Bold), s.LineHeight(1.3),
			s.MaxLines(2), s.Ellipsis("…"), s.TextColor(s.Palette.Text),
		).Tooltip(t.Title)
		if meta := completedMeta(t); meta != "" {
			ui.Text(meta).Style(
				s.Width(s.Fill), s.FontSize(13), s.TextColor(s.Palette.TextMuted),
				s.SingleLine(true), s.Ellipsis("…"),
			).Tooltip(meta)
		}
		ui.Popover(anchor, menu, func(panel ui.Element) {
			p.completedMenu(panel, t, menu)
		}, ui.Placement{Side: ui.SideBottom, Align: s.Center, Offset: 6})
	})
}

// taskCoverPlaceholder is the legacy gray fallback: #DDD (light) / #999
// (dark) with a centered VIDEO/MUSIC glyph while there is no decodable cover.
func taskCoverPlaceholder(t queue.TaskSnapshot) {
	ui.Box().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Radius(8),
		s.Align(s.Center), s.Justify(s.Center),
		s.Dynamic(func() s.Attr {
			if c := ui.Current(); c != nil && c.Theme() != nil && c.Theme().Dark {
				return s.Background(s.Hex("#999999"))
			}
			return s.Background(s.Hex("#DDDDDD"))
		}),
	).Key("task-cover-placeholder-" + t.TaskID).Children(func() {
		ui.Icon(kit.Get(completedPlaceholderIcon(t))).Style(
			s.Width(42), s.Height(42), s.TextColor(s.Palette.TextMuted),
		)
	})
}

// completedMeta is the legacy CompletedThumbnailCard metadata line:
// "频道: <channel>    时长: HH:MM:SS", containing only the fields present.
func completedMeta(t queue.TaskSnapshot) string {
	parts := make([]string, 0, 2)
	if ch := strings.TrimSpace(t.Channel); ch != "" {
		parts = append(parts, "频道: "+ch)
	}
	if t.Duration > 0 {
		total := int(t.Duration)
		if total < 0 {
			total = 0
		}
		parts = append(parts, fmt.Sprintf("时长: %02d:%02d:%02d", total/3600, (total%3600)/60, total%60))
	}
	return strings.Join(parts, "    ")
}

// completedPlaceholderIcon follows the legacy CoverAreaWidget fallback: a
// video coming from an input video or a yt-dlp download shows VIDEO; other
// outputs (e.g. extracted audio) show MUSIC.
func completedPlaceholderIcon(t queue.TaskSnapshot) string {
	if metadataString(t.Metadata, "input_video") != "" || t.TaskType == queue.TaskTypeYTDLP {
		return "video"
	}
	return "music"
}

func (p *Page) menuSignal(id string) *ui.Signal[bool] {
	if sig := p.menu[id]; sig != nil {
		return sig
	}
	sig := ui.NewSignal(false)
	p.menu[id] = sig
	return sig
}

// completedTaskPath mirrors the legacy _get_output_path: prefer the task's
// output path while it exists; otherwise use the first existing metadata
// fallback out / output / out_dir; finally return the original output path.
func completedTaskPath(t queue.TaskSnapshot) string {
	path := strings.TrimSpace(t.OutputPath)
	if path != "" {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	for _, key := range []string{"out", "output", "out_dir"} {
		if v := metadataString(t.Metadata, key); v != "" {
			if _, err := os.Stat(v); err == nil {
				return v
			}
		}
	}
	return path
}

func pathIsDirectory(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func (p *Page) completedByID(id string) (queue.TaskSnapshot, bool) {
	snap := p.snap.Peek()
	for _, t := range snap.Completed {
		if t.TaskID == id {
			return t, true
		}
	}
	return queue.TaskSnapshot{}, false
}

// completedMenuBackground is the command bar's panel fill: pure white in the
// light theme, and the window background (unchanged) in the dark theme.
var completedMenuBackground = s.LightDark(s.Hex("#FFFFFF"), s.Palette.Background)

// completedMenu draws the legacy Flyout command bar inside a MyGo popover.
func (p *Page) completedMenu(panel ui.Element, t queue.TaskSnapshot, menu *ui.Signal[bool]) {
	panel.Label("任务操作")
	panel.Style(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(2), s.Padding(4), s.Radius(10),
		s.Background(completedMenuBackground),
	)
	path := completedTaskPath(t)
	batch := path == "" || pathIsDirectory(path)
	if !batch {
		p.menuAction("打开文件", "play", "task-menu-open-file-"+t.TaskID, false, func() {
			menu.Set(false)
			p.openCompletedFile(path)
		})
	}
	p.menuAction("打开文件夹", "folder", "task-menu-open-folder-"+t.TaskID, false, func() {
		menu.Set(false)
		p.openCompletedFolder(path)
	})
	ui.Box().Style(s.Width(1), s.Height(20), s.Margin(0, 4), s.NoShrink(true), s.Background(s.Palette.Border))
	p.menuAction("删除文件", "delete", "task-menu-delete-"+t.TaskID, true, func() {
		p.deleteCompletedFromMenu(t, menu, path, batch)
	})
}

func (p *Page) menuAction(label, iconName, key string, danger bool, fn func()) {
	st := s.Of(
		s.Padding(6, 10), s.Radius(8), s.Gap(6), s.NoShrink(true),
		s.FontSize(13), s.FontWeight(s.Medium), s.NoWrap(true),
		s.Background(s.Transparent), s.BorderWidth(0),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)
	if danger {
		st = s.Of(st, s.TextColor(s.Palette.Danger), s.Hover(s.Background(s.Palette.Danger.Alpha(0.10))))
	}
	ui.Button("").Key(key).Label(label).OnClick(fn).Style(st).Children(func() {
		if icon := kit.Get(iconName); icon != nil {
			ui.Icon(icon).Style(s.Width(15), s.Height(15), s.NoShrink(true))
		}
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium), s.NoWrap(true))
	})
}

func (p *Page) openCompletedFile(path string) {
	if path == "" || p.a == nil {
		return
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return
	}
	if hook := p.a.Hooks.OpenFile; hook != nil {
		if err := hook(path); err != nil && p.a.Log != nil {
			p.a.Log.Warnf("[queue] 打开文件失败: %v", err)
		}
	}
}

func (p *Page) openCompletedFolder(path string) {
	if path == "" || p.a == nil {
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	dir := path
	if !info.IsDir() {
		dir = filepath.Dir(path)
	}
	if hook := p.a.Hooks.OpenFolder; hook != nil {
		if err := hook(dir); err != nil && p.a.Log != nil {
			p.a.Log.Warnf("[queue] 打开文件夹失败: %v", err)
		}
	}
}

// deleteCompletedFromMenu follows the legacy workflow: a batch result (empty
// path or a directory) is only a record and is cleaned immediately; a regular
// result asks for confirmation with an unchecked "also delete local file"
// checkbox.
func (p *Page) deleteCompletedFromMenu(t queue.TaskSnapshot, menu *ui.Signal[bool], path string, batch bool) {
	menu.Set(false)
	if batch {
		p.removeCompleted(t.TaskID)
		return
	}
	p.deleteTaskID = t.TaskID
	p.deleteDisk.Set(false)
	p.deleteOpen.Set(true)
}

func (p *Page) deleteDialog() {
	ui.Dialog(p.deleteOpen, func(panel ui.Element) {
		panel.Label("确定要删除吗？")
		panel.Style(s.Width(340), s.MaxWidth(s.Fill), s.Padding(20), s.Gap(12), s.Radius(14))
		ui.Text("确定要删除吗？").Style(s.FontSize(18), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
		ui.Checkbox(p.deleteDisk, "同时删除本地文件").Key("queue-delete-disk")
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.Center), s.Padding(8, 0, 0, 0)).Children(func() {
			ui.Button("取消").Key("queue-delete-cancel").OnClick(func() {
				p.deleteOpen.Set(false)
			}).Style(s.Width(110))
			ui.PrimaryButton("确定删除").Key("queue-delete-confirm").OnClick(p.confirmDeleteCompleted).Style(s.Width(110))
		})
	})
}

func (p *Page) confirmDeleteCompleted() {
	id := p.deleteTaskID
	p.deleteTaskID = ""
	disk := p.deleteDisk.Peek()
	p.deleteOpen.Set(false)
	if id == "" {
		return
	}
	t, ok := p.completedByID(id)
	if !ok {
		return
	}
	if disk {
		path := completedTaskPath(t)
		if path != "" {
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				if err := os.Remove(path); err != nil && p.a != nil && p.a.Log != nil {
					p.a.Log.Warnf("[queue] 删除本地文件失败: %s: %v", path, err)
				}
			}
		}
	}
	p.removeCompleted(id)
}

// removeCompleted removes the record (persisted by the manager), its cached
// cover (<task_id>.jpg) and any in-memory thumbnail, like the legacy
// _cleanup_completed_task. An output file is never touched here; only the
// explicit "同时删除本地文件" confirmation deletes it.
func (p *Page) removeCompleted(id string) {
	if id == "" || p.a == nil || p.a.Queue == nil {
		return
	}
	if p.menu[id] != nil {
		p.menu[id].Set(false)
	}
	delete(p.menu, id)
	if !p.a.Queue.RemoveCompleted(id) {
		return
	}
	if cache := p.coverPath(id); cache != "" {
		if err := os.Remove(cache); err != nil && !os.IsNotExist(err) && p.a.Log != nil {
			p.a.Log.Warnf("[queue] 清理封面缓存失败: %s: %v", cache, err)
		}
	}
	p.forgetThumb(id)
}

func (p *Page) forgetThumb(id string) {
	delete(p.thumbState, id)
	delete(p.thumbURL, id)
	cur := p.thumbSig.Peek()
	if _, ok := cur[id]; !ok {
		return
	}
	next := make(map[string]*ui.Bitmap, len(cur))
	for k, v := range cur {
		if k != id {
			next[k] = v
		}
	}
	p.thumbSig.Set(next)
}

// pruneThumbs drops thumbnail state for tasks that left both lists (for
// example a cancelled active download or a removed completed record).
// Removing the loading state prevents its late c.Post callback from
// publishing a bitmap that no card can release. It runs on the UI thread.
func (p *Page) pruneThumbs(snap queue.QueueSnapshot) {
	live := make(map[string]struct{}, len(snap.Active)+len(snap.Completed))
	for _, task := range snap.Active {
		live[task.TaskID] = struct{}{}
	}
	for _, task := range snap.Completed {
		live[task.TaskID] = struct{}{}
	}
	for id := range p.thumbState {
		if _, ok := live[id]; !ok {
			delete(p.thumbState, id)
			delete(p.thumbURL, id)
		}
	}
	cur := p.thumbSig.Peek()
	if len(cur) == 0 {
		return
	}
	next := make(map[string]*ui.Bitmap, len(cur))
	for id, bmp := range cur {
		if _, ok := live[id]; ok {
			next[id] = bmp
		}
	}
	if len(next) != len(cur) {
		p.thumbSig.Set(next)
	}
}

// actionButton draws a button with a leading icon and its label as visible
// text. Label names it for assistive technology and the Tester, which looks
// elements up by label or text, not by Key.
func (p *Page) actionButton(label, iconName, key string, style s.Attr, fn func()) {
	el := ui.Button("").Key(key).Label(label).OnClick(func() {
		if fn != nil {
			fn()
		}
	})
	el.Style(style).Children(func() {
		if icon := kit.Get(iconName); icon != nil {
			ui.Icon(icon).Style(s.Width(14), s.Height(14), s.NoShrink(true))
		}
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium), s.NoWrap(true))
	})
}

func (p *Page) errorBox(id, msg string) {
	ui.Row().Style(
		s.Width(s.Fill), s.Gap(8), s.Align(s.Start),
		s.Padding(10, 12), s.Radius(10),
		s.Background(s.Palette.Danger.Alpha(0.08)),
		s.BorderWidth(1), s.BorderColor(s.Palette.Danger.Alpha(0.30)),
	).Key("task-error-" + id).Children(func() {
		ui.Icon(kit.Get("error")).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.Danger), s.NoShrink(true))
		ui.ScrollView().Style(s.Grow(1), s.Height(62), s.MinWidth(0)).Children(func() {
			ui.Text(msg).Style(
				s.TextColor(s.Palette.Danger), s.FontSize(13), s.LineHeight(1.45), s.BreakAll(true),
			).Selectable()
		})
	})
}

func chip(text string) {
	ui.Box().Style(chipStyle).Children(func() {
		ui.Text(text).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
	})
}

func pathStrip(iconName, label, value string) {
	ui.Row().Style(
		s.Width(s.Fill), s.Gap(7), s.Align(s.Center), s.Padding(6, 10),
		s.Radius(8), s.Background(s.Palette.Background),
	).Children(func() {
		ui.Icon(kit.Get(iconName)).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Text(label).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Text(value).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0), s.BreakAll(true)).Selectable()
	})
}

func statusBadge(t queue.TaskSnapshot) ui.Element {
	label, fg, _ := statusInfo(t)
	return ui.Row().Style(
		s.Padding(3, 10), s.Radius(999), s.Gap(6), s.Align(s.Center), s.NoShrink(true),
		s.Background(fg.Alpha(0.12)), s.BorderWidth(1), s.BorderColor(fg.Alpha(0.28)),
	).Children(func() {
		ui.Box().Style(s.Width(6), s.Height(6), s.Radius(999), s.Background(fg))
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(fg))
	})
}

func statusInfo(t queue.TaskSnapshot) (label string, fg, bg s.Color) {
	switch t.Status {
	case queue.TaskStatusWaiting:
		return "等待中", s.Palette.TextMuted, s.Palette.Border.Alpha(0.6)
	case queue.TaskStatusRunning:
		if t.TaskType == queue.TaskTypeYTDLP {
			return "下载中", s.Palette.Accent, s.Palette.Accent.Alpha(0.14)
		}
		return "运行中", s.Palette.Accent, s.Palette.Accent.Alpha(0.14)
	case queue.TaskStatusPaused:
		return "已暂停", s.Palette.Warning, s.Palette.Warning.Alpha(0.14)
	case queue.TaskStatusFailed:
		return "失败", s.Palette.Danger, s.Palette.Danger.Alpha(0.14)
	case queue.TaskStatusCompleted:
		return "已完成", s.Palette.Success, s.Palette.Success.Alpha(0.14)
	case queue.TaskStatusCancelled:
		return "已取消", s.Palette.TextMuted, s.Palette.Border.Alpha(0.6)
	}
	return string(t.Status), s.Palette.TextMuted, s.Palette.Border.Alpha(0.6)
}

func typeLabel(t queue.TaskType) string {
	switch t {
	case queue.TaskTypeYTDLP:
		return "ytdlp"
	case queue.TaskTypeFFMPEG:
		return "ffmpeg"
	case queue.TaskTypeGIF:
		return "gif"
	}
	return string(t)
}

func typeIcon(t queue.TaskType) string {
	switch t {
	case queue.TaskTypeYTDLP:
		return "download"
	case queue.TaskTypeFFMPEG:
		return "video"
	case queue.TaskTypeGIF:
		return "gif"
	}
	return "file"
}

func clampPercent(v float64) float64 {
	if v != v || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func clampProgress(v float64) float64 {
	return clampPercent(v) / 100
}

func metadataString(meta map[string]any, key string) string {
	if meta == nil {
		return ""
	}
	if v, ok := meta[key]; ok {
		if str, ok := v.(string); ok {
			return strings.TrimSpace(str)
		}
	}
	return ""
}

// activeDir is the directory an active card offers to open: output_dir first,
// then a task's out_dir metadata, then the parent of output_path.
func activeDir(t queue.TaskSnapshot) string {
	if d := strings.TrimSpace(t.OutputDir); d != "" {
		return d
	}
	if d := metadataString(t.Metadata, "out_dir"); d != "" {
		return d
	}
	if p := strings.TrimSpace(t.OutputPath); p != "" {
		return filepath.Dir(p)
	}
	return ""
}

// completedDir is the folder that contains a completed task's output file.
func completedDir(t queue.TaskSnapshot) string {
	if p := strings.TrimSpace(t.OutputPath); p != "" {
		return filepath.Dir(p)
	}
	return activeDir(t)
}

func (p *Page) dataDir() string {
	if p.a == nil {
		return ""
	}
	if strings.TrimSpace(p.a.DataDir) != "" {
		return p.a.DataDir
	}
	if p.a.Cfg != nil {
		if dir := filepath.Dir(p.a.Cfg.Path()); dir != "." && dir != "" {
			return dir
		}
	}
	return ""
}

func (p *Page) coverPath(id string) string {
	if id == "" {
		return ""
	}
	// The queue manager writes covers to CoverDir (%LOCALAPPDATA% by
	// default), which is not DataDir's covers folder. Prefer the app's
	// actual cover directory; tests constructing a bare App fall back to the
	// legacy DataDir/covers layout.
	if p.a != nil && strings.TrimSpace(p.a.CoverDir) != "" {
		return filepath.Join(p.a.CoverDir, id+".jpg")
	}
	dir := p.dataDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "covers", id+".jpg")
}

func (p *Page) thumbnail(id string) *ui.Bitmap {
	return p.thumbSig.Get()[id]
}

const completedCoverTimeout = 10 * time.Second

// decodableCover reports whether bytes are a non-empty PNG, JPEG or GIF that
// ui.DecodeBitmap can decode. It runs off the UI thread to choose the first
// usable source; the final decode still happens on the UI thread.
func decodableCover(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	return err == nil && cfg.Width > 0 && cfg.Height > 0
}

// downloadCompletedCover fetches a completed task's cover URL directly into
// memory (legacy CoverAreaWidget: User-Agent Mozilla/5.0, 10 second timeout).
func downloadCompletedCover(ctx context.Context, rawURL string) ([]byte, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil, fmt.Errorf("封面地址为空")
	}
	ctx, cancel := context.WithTimeout(ctx, completedCoverTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("封面数据为空")
	}
	return data, nil
}

// ensureThumb loads an active card's or completed tile's thumbnail in the
// background using the legacy CoverAreaWidget source order:
//
//  1. covers/<task_id>.jpg
//  2. metadata.cover_data
//  3. metadata.input_img
//  4. metadata.input_video (one frame, cached back to covers/<task_id>.jpg)
//  5. a late cover_url download
//
// When every source fails the tile shows the legacy gray VIDEO/MUSIC glyph;
// a later snapshot carrying a new cover_url retries the download. Bytes are
// decoded and published only from a c.Post callback on the UI thread.
func (p *Page) ensureThumb(c *ui.Context, t queue.TaskSnapshot) {
	id := t.TaskID
	if id == "" {
		return
	}
	if p.thumbState == nil {
		p.thumbState = map[string]string{}
	}
	if p.thumbURL == nil {
		p.thumbURL = map[string]string{}
	}
	coverURL := strings.TrimSpace(t.CoverURL)
	switch p.thumbState[id] {
	case "loading", "loaded":
		return
	case "failed":
		// Only a newly arrived cover_url can revive a failed tile (legacy
		// set_cover_url when there is still no pixmap).
		if coverURL == "" || p.thumbURL[id] == coverURL {
			return
		}
	}
	if coverURL != "" {
		p.thumbURL[id] = coverURL
	}
	p.thumbState[id] = "loading"
	cachePath := p.coverPath(id)
	meta := t.Metadata
	extract := p.extractFrameFn
	if extract == nil {
		extract = media.ExtractVideoFrame
	}
	download := p.downloadCoverFn
	if download == nil {
		download = downloadCompletedCover
	}
	baseCtx := p.bgCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	go func() {
		var data []byte
		saveCache := false

		// 1. Cached cover file.
		if cachePath != "" {
			if b, err := os.ReadFile(cachePath); err == nil && decodableCover(b) {
				data = b
			}
		}
		// 2. Inline cover_data.
		if data == nil {
			if b, ok := meta["cover_data"].([]byte); ok && decodableCover(b) {
				data = append([]byte(nil), b...)
			}
		}
		// 3. input_img file.
		if data == nil {
			if imgPath := metadataString(meta, "input_img"); imgPath != "" {
				if b, err := os.ReadFile(imgPath); err == nil && decodableCover(b) {
					data = b
				}
			}
		}
		// 4. Extract one frame from input_video (ffmpeg middle frame).
		if data == nil && baseCtx.Err() == nil {
			if video := metadataString(meta, "input_video"); video != "" {
				if info, err := os.Stat(video); err == nil && !info.IsDir() {
					if b, err := extract(video); err == nil && decodableCover(b) {
						data = b
						saveCache = true
					}
				}
			}
		}
		// 5. Download a late cover_url.
		if data == nil && coverURL != "" && baseCtx.Err() == nil {
			if b, err := download(baseCtx, coverURL); err == nil && decodableCover(b) {
				data = b
			}
		}
		if baseCtx.Err() != nil {
			return
		}
		if saveCache && data != nil && cachePath != "" {
			if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err == nil {
				if err := os.WriteFile(cachePath, data, 0o644); err != nil && p.a != nil && p.a.Log != nil {
					p.a.Log.Warnf("[queue] 缓存抽帧封面失败: %s: %v", cachePath, err)
				}
			}
		}
		c.Post(func() {
			p.mu.Lock()
			live := p.attached == c && !p.detached
			p.mu.Unlock()
			if !live || p.thumbState[id] != "loading" {
				return
			}
			if len(data) == 0 {
				p.thumbState[id] = "failed"
				return
			}
			bmp, derr := ui.DecodeBitmap(data)
			if derr != nil || bmp == nil {
				p.thumbState[id] = "failed"
				return
			}
			p.thumbState[id] = "loaded"
			cur := p.thumbSig.Peek()
			next := make(map[string]*ui.Bitmap, len(cur)+1)
			for k, v := range cur {
				next[k] = v
			}
			next[id] = bmp
			p.thumbSig.Set(next)
		})
	}()
}

// cancelTaskAsync keeps child-process tree termination and workspace
// cleanup off the UI goroutine; queue events repaint the card when done.
func (p *Page) cancelTaskAsync(id string) {
	if p.a == nil || p.a.Queue == nil {
		return
	}
	go func() { _ = p.a.Queue.Cancel(id, true) }()
}
