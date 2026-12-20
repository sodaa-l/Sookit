// Package queuepage is Sookit's task queue page. It renders the active and
// completed task lists from immutable queue snapshots and sends every user
// action through the real queue.Manager API.
package queuepage

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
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
	thumbState map[string]string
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
	p.mu.Lock()
	p.attached = c
	p.detached = false
	p.pending = false
	p.subscribeLocked()
	p.mu.Unlock()

	ui.OnCleanup(func() {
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
		p.header()
		p.tabs()
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Key("queue-scroll").Children(func() {
			ui.Show(func() bool { return p.tab.Get() == tabActive }, p.activePane, p.completedPane)
		})
	})

	// Thumbnail loads are triggered by snapshot changes; decoding and signal
	// writes happen in a c.Post callback on the UI thread.
	ui.Effect(func() {
		snap := p.snap.Get()
		for _, task := range snap.Completed {
			p.ensureThumb(c, task.TaskID)
		}
	})

	if p.a != nil && p.a.Queue != nil {
		// Covers events missed before View captured the context (pending).
		p.postSnapshot(c)
	}
}

func (p *Page) header() {
	ui.Row().Style(s.Width(s.Fill), s.Gap(14), s.Align(s.Center)).Children(func() {
		ui.Box().Style(
			s.Width(46), s.Height(46), s.NoShrink(true), s.Radius(13),
			s.Align(s.Center), s.Justify(s.Center),
			s.Background(s.Palette.Accent.Alpha(0.12)),
		).Children(func() {
			ui.Icon(kit.Get("queue")).Style(s.Width(24), s.Height(24), s.TextColor(s.Palette.Accent))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text("任务队列").Style(s.FontSize(26), s.FontWeight(s.Bold), s.LineHeight(1.1))
			ui.Text("查看下载与处理任务的进度").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		})
		p.actionButton("刷新", "refresh", "queue-refresh", btnStyleNeutral, func() { p.Refresh() })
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
				}).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.Opacity(0.82))
			})
		}
		ui.Text(func() string {
			snap := p.snap.Get()
			return fmt.Sprintf("共 %d 个任务", len(snap.Active)+len(snap.Completed))
		}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.TextAlign(s.End))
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
		ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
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
	pageStyle = s.Of(kit.PageStyle, s.Padding(20, 28, 26), s.Gap(18))

	metaStyle  = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	labelStyle = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
	valueStyle = s.Of(s.FontSize(12), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0), s.BreakAll(true))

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
		ui.Row().Style(s.Width(s.Fill), s.Gap(14), s.Align(s.Stretch)).Children(func() {
			ui.Box().Style(s.Width(4), s.MinHeight(48), s.Radius(2), s.Background(fg))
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
		})
	})
}

func (p *Page) completedCard(t queue.TaskSnapshot) {
	dir := completedDir(t)
	ui.Column().Style(cardStyle).Key("task-card-" + t.TaskID).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Start)).Children(func() {
			ui.Show(func() bool { return p.thumbnail(t.TaskID) != nil }, func() {
				ui.Image(func() ui.ImageSource { return p.thumbnail(t.TaskID) }).
					Fit(ui.Cover).
					Label("任务封面 "+t.Title).
					Key("task-cover-"+t.TaskID).
					Style(s.Width(168), s.Height(94), s.NoShrink(true), s.Radius(10), s.Background(s.Palette.Background))
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Text(t.Title).Style(s.FontSize(16), s.FontWeight(s.Semibold), s.Grow(1), s.MinWidth(0), s.BreakAll(true))
					statusBadge(t)
				})
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Icon(kit.Get(typeIcon(t.TaskType))).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					ui.Text("类型").Style(labelStyle)
					ui.Text(typeLabel(t.TaskType)).Style(metaStyle)
				})
				if t.OutputPath != "" {
					pathStrip("file", "输出路径", t.OutputPath)
				} else if t.OutputDir != "" {
					pathStrip("folder", "输出目录", t.OutputDir)
				}
			})
		})
		ui.Divider().Style(s.Background(s.Palette.Border.Alpha(0.6)))
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			if dir != "" {
				p.actionButton("打开文件夹", "folder", "task-open-"+t.TaskID, btnStyleNeutral, func() { p.a.OpenFolder(dir) })
			}
			ui.Spacer()
			p.actionButton("移除记录", "delete", "task-remove-"+t.TaskID, btnStyleDanger, func() { p.a.Queue.RemoveCompleted(t.TaskID) })
		})
	})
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
				s.TextColor(s.Palette.Danger), s.FontSize(12), s.LineHeight(1.45), s.BreakAll(true),
			).Selectable()
		})
	})
}

func chip(text string) {
	ui.Box().Style(chipStyle).Children(func() {
		ui.Text(text).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
	})
}

func pathStrip(iconName, label, value string) {
	ui.Row().Style(
		s.Width(s.Fill), s.Gap(7), s.Align(s.Center), s.Padding(6, 10),
		s.Radius(8), s.Background(s.Palette.Background),
	).Children(func() {
		ui.Icon(kit.Get(iconName)).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Text(value).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0), s.BreakAll(true)).Selectable()
	})
}

func statusBadge(t queue.TaskSnapshot) ui.Element {
	label, fg, _ := statusInfo(t)
	return ui.Row().Style(
		s.Padding(3, 10), s.Radius(999), s.Gap(6), s.Align(s.Center), s.NoShrink(true),
		s.Background(fg.Alpha(0.12)), s.BorderWidth(1), s.BorderColor(fg.Alpha(0.28)),
	).Children(func() {
		ui.Box().Style(s.Width(6), s.Height(6), s.Radius(999), s.Background(fg))
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(fg))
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

// ensureThumb starts a background read of <data dir>/covers/<id>.jpg. The
// bytes are decoded and published from a c.Post callback on the UI thread;
// missing files or undecodable images are simply not shown.
func (p *Page) ensureThumb(c *ui.Context, id string) {
	if id == "" || p.thumbState[id] != "" {
		return
	}
	path := p.coverPath(id)
	if path == "" {
		return
	}
	p.thumbState[id] = "loading"
	go func() {
		data, err := os.ReadFile(path)
		if err != nil {
			c.Post(func() {
				p.mu.Lock()
				live := p.attached == c && !p.detached
				p.mu.Unlock()
				if !live {
					return
				}
				// Not present (yet): allow a later Refresh/snapshot to retry.
				if p.thumbState[id] == "loading" {
					delete(p.thumbState, id)
				}
			})
			return
		}
		c.Post(func() {
			p.mu.Lock()
			live := p.attached == c && !p.detached
			p.mu.Unlock()
			if !live || p.thumbState[id] != "loading" {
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
