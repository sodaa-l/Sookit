package toolspages

import (
	"errors"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/media"
	"sookit/internal/proc"
	"sookit/internal/queue"
	"sookit/internal/ui/kit"
)

// BurnPage is the 字幕烧录 page (shell page ID "subtitle").
type BurnPage struct {
	app *app.App

	// BurnFn overrides media.BurnSubtitles inside the queue executor. Tests
	// may capture the options or return an error without running ffmpeg; the
	// path preflight is skipped when it is set. Nil uses the real media call.
	BurnFn func(opt media.BurnOptions) error
	// Runner overrides app.Queue.AddTask. Nil submits to the real queue.
	Runner func(spec queue.TaskSpec) (queue.TaskSnapshot, error)
	// Pick overrides mygo.Dialog.Open for the 浏览… buttons.
	Pick func(opts mygo.OpenDialogOptions) ([]string, error)

	video       *ui.Signal[string]
	subtitle    *ui.Signal[string]
	out         *ui.Signal[string]
	encoder     *ui.Signal[int]
	running     *ui.Signal[bool]
	progress    *ui.Signal[float64]
	status      *ui.Signal[string]
	errMsg      *ui.Signal[string]
	depsMissing *ui.Signal[bool]
	runSeq      uint64
	// dropFocus tracks which path input currently has focus so a file
	// dropped elsewhere on the page fills the focused field (video default).
	dropFocus string
	// dropOver is the current native file-drag target: an input id or the
	// page-wide fallback. It drives only the visual highlight.
	dropOver *ui.Signal[string]
}

// NewBurn creates the subtitle burn-in page bound to a's queue.
func NewBurn(a *app.App) *BurnPage {
	return &BurnPage{
		app:         a,
		video:       ui.NewSignal(""),
		subtitle:    ui.NewSignal(""),
		out:         ui.NewSignal(""),
		encoder:     ui.NewSignal(0),
		running:     ui.NewSignal(false),
		progress:    ui.NewSignal(0.0),
		status:      ui.NewSignal("就绪"),
		errMsg:      ui.NewSignal(""),
		depsMissing: ui.NewSignal(false),
		dropOver:    ui.NewSignal(""),
	}
}

// View renders the page. It must run inside a MyGo view; handlers capture
// the current Context so background callbacks only write signals via Post.
func (p *BurnPage) View() {
	c := ui.Current()
	startFFmpegCheck(c, p.depsMissing)
	ui.ScrollView().Style(kit.PageStyle, s.PaddingTop(kit.PageHeaderTopPadding)).Key("burn-page").
		OnFileDrop(func(files []string) { p.handleDropFiles("", files) }).
		OnFileDragOver(func(over bool) { recordDropOver(p.dropOver, dropTargetPage, over) }).Children(func() {
		kit.PageContent(16, false, func() {
			kit.PageHeader(kit.PageHeaderOptions{
				Icon:        "subtitle",
				Title:       "字幕烧录",
				Description: "将 ASS/SRT 字幕永久烧录到视频画面中",
			})
			ui.Show(p.depsMissing, func() {
				kit.Alert(missingFFmpegMsg, kit.ToneWarn, "burn-deps-alert")
			})
			kit.Card("烧录设置", func() {
				ui.Text("选择视频与字幕，按需切换编码器；留空输出目录时写入视频所在目录。").Style(kit.SmallStyle, s.BreakAll(true))
				kit.Field("视频文件", func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.TextInput(p.video).
							Placeholder("选择或输入视频文件路径（mp4 / mkv / avi / mov）").
							Label("视频文件路径").
							Key("burn-video").
							Style(s.Grow(1), s.MinWidth(0), dropTargetHighlight(func() bool {
								return dropHighlighted(p.dropOver, dropTargetVideo, p.pageDropTarget())
							})).
							OnFocus(func(in bool) { p.setDropFocus("video", in) }).
							OnFileDragOver(func(over bool) { recordDropOver(p.dropOver, dropTargetVideo, over) }).
							OnFileDrop(func(files []string) { p.handleDropFiles("video", files) })
						browseButton(c, "burn-browse-video", "浏览视频", "浏览…", false, videoFilters(), p.Pick, p.video)
					})
				})
				kit.Field("字幕文件", func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.TextInput(p.subtitle).
							Placeholder("选择或输入字幕文件路径（ass / srt）").
							Label("字幕文件路径").
							Key("burn-subtitle").
							Style(s.Grow(1), s.MinWidth(0), dropTargetHighlight(func() bool {
								return dropHighlighted(p.dropOver, dropTargetSubtitle, p.pageDropTarget())
							})).
							OnFocus(func(in bool) { p.setDropFocus("subtitle", in) }).
							OnFileDragOver(func(over bool) { recordDropOver(p.dropOver, dropTargetSubtitle, over) }).
							OnFileDrop(func(files []string) { p.handleDropFiles("subtitle", files) })
						browseButton(c, "burn-browse-subtitle", "浏览字幕", "浏览…", false, subtitleFilters(), p.Pick, p.subtitle)
					})
				})
				kit.Field("编码器", func() {
					ui.Segmented(p.encoder, "软编码 (x265)", "NVIDIA NVENC (硬编码)").
						Key("burn-encoder").
						Label("编码器")
				})
				kit.Field("输出目录", func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.TextInput(p.out).
							Placeholder("默认与视频文件同目录").
							Label("输出目录路径").
							Key("burn-output").
							Style(s.Grow(1), s.MinWidth(0))
						browseButton(c, "burn-browse-out", "浏览输出目录", "浏览…", true, nil, p.Pick, p.out)
					})
				})
				outputStrip(func() string {
					video := strings.TrimSpace(p.video.Get())
					if video == "" {
						return "输出文件：选择视频文件后显示默认路径"
					}
					out, err := BurnOutputPath(video, p.out.Get())
					if err != nil {
						return "输出文件：请检查输入"
					}
					return "输出文件：" + out
				}, func() string {
					if strings.TrimSpace(p.out.Get()) == "" {
						return "自动命名"
					}
					return "指定位置"
				}, "burn-output-preview", "burn-output-mode")
				ui.Show(func() bool { return p.errMsg.Get() != "" }, func() {
					kit.Alert(p.errMsg, kit.ToneError, "burn-alert")
				})
				ui.Divider()
				ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
						statusBlock(p.running, p.status, p.progress, "burn-status", "burn-percent", "burn-progress")
					})
					ui.PrimaryButton("▶ 开始烧录").Key("burn-start").Disabled(p.running).Tooltip("加入队列并开始烧录字幕").OnClick(func() {
						p.start(c)
					}).Style(s.Width(190), s.NoShrink(true))
				})
			})
			infoNote("软编码使用 libx265（CRF 18），画质优先；NVIDIA NVENC 使用硬件编码，速度更快。")
		})
	})
}

func (p *BurnPage) start(c *ui.Context) {
	if p.running.Peek() {
		return
	}
	p.errMsg.Set("")
	video := strings.TrimSpace(p.video.Peek())
	subtitle := strings.TrimSpace(p.subtitle.Peek())
	outRaw := strings.TrimSpace(p.out.Peek())
	if video == "" || subtitle == "" {
		p.progress.Set(0)
		p.status.Set("请检查输入")
		p.errMsg.Set("请选择视频和字幕文件")
		return
	}
	output, err := BurnOutputPath(video, outRaw)
	if err != nil {
		p.progress.Set(0)
		p.status.Set("请检查输入")
		p.errMsg.Set(err.Error())
		return
	}
	encoder := EncoderSoftware
	if p.encoder.Peek() == 1 {
		encoder = EncoderNVENC
	}
	filename := mediaBaseName(video)
	metadata := map[string]any{
		"filename":    filename,
		"video":       video,
		"sub":         subtitle,
		"out":         output,
		"input_video": video,
	}
	p.runSeq++
	token := p.runSeq
	p.progress.Set(0)
	p.status.Set("正在烧录…")
	p.running.Set(true)

	exec := func(ctx *queue.TaskContext) error {
		callbacks := media.Callbacks{
			Log: func(line string) {
				if ctx != nil {
					ctx.Log(line)
				}
			},
			OnProcess: func(r *proc.Running) {
				if ctx != nil {
					ctx.SetProcess(r)
				}
			},
		}
		opts := media.BurnOptions{
			Video:     video,
			Subtitle:  subtitle,
			Output:    output,
			Encoder:   encoder,
			Callbacks: callbacks,
		}
		if p.BurnFn != nil {
			if err := p.BurnFn(opts); err != nil {
				return p.fail(c, ctx, token, err)
			}
		} else {
			if err := preflightOutput(output,
				inputSpec{"视频文件", video},
				inputSpec{"字幕文件", subtitle},
			); err != nil {
				return p.fail(c, ctx, token, err)
			}
			if err := media.BurnSubtitles(opts); err != nil {
				return p.fail(c, ctx, token, err)
			}
		}
		if ctx != nil {
			ctx.SetOutputs([]string{output})
		}
		p.postSuccess(c, token)
		return nil
	}

	spec := queue.TaskSpec{
		TaskType:   queue.TaskTypeFFMPEG,
		Title:      "字幕烧录 - " + filename,
		Metadata:   metadata,
		OutputPath: output,
		Executor:   exec,
	}
	if _, err := p.submit(spec); err != nil {
		p.running.Set(false)
		p.status.Set("加入队列失败")
		p.errMsg.Set("加入队列失败: " + err.Error())
	}
}

func (p *BurnPage) submit(spec queue.TaskSpec) (queue.TaskSnapshot, error) {
	if p.Runner != nil {
		return p.Runner(spec)
	}
	if p.app == nil || p.app.Queue == nil {
		return queue.TaskSnapshot{}, errors.New("任务队列未初始化")
	}
	return p.app.Queue.AddTask(spec)
}

func (p *BurnPage) fail(c *ui.Context, ctx *queue.TaskContext, token uint64, err error) error {
	if ctx != nil {
		ctx.Log("错误: " + err.Error())
	}
	p.postFailure(c, token, err.Error())
	return err
}

func (p *BurnPage) postSuccess(c *ui.Context, token uint64) {
	c.Post(func() {
		if p.runSeq != token {
			return
		}
		p.progress.Set(1)
		p.running.Set(false)
		p.status.Set("烧录完成")
	})
}

func (p *BurnPage) postFailure(c *ui.Context, token uint64, msg string) {
	c.Post(func() {
		if p.runSeq != token {
			return
		}
		p.running.Set(false)
		p.status.Set("烧录失败")
		if strings.TrimSpace(msg) == "" {
			msg = "未知错误"
		}
		p.errMsg.Set("烧录失败：" + msg)
	})
}

// setDropFocus remembers which path input owns keyboard focus; clearing only
// touches our own target so blur cannot erase a newer focus value.
func (p *BurnPage) setDropFocus(target string, focused bool) {
	if focused {
		p.dropFocus = target
	} else if p.dropFocus == target {
		p.dropFocus = ""
	}
}

// pageDropTarget returns the path input a page-wide file drop fills: the
// focused subtitle input, otherwise the primary video input.
func (p *BurnPage) pageDropTarget() string {
	if p.dropFocus == dropTargetSubtitle {
		return dropTargetSubtitle
	}
	return dropTargetVideo
}

// handleDropFiles fills the dropped local file into the explicit target, the
// focused input when target is empty, or the video field by default. Only the
// first path is used, matching the legacy single-file drop handler.
func (p *BurnPage) handleDropFiles(target string, files []string) {
	path := kit.FirstDroppedPath(files)
	if path == "" {
		p.errMsg.Set("拖入的路径无效，请拖入本地视频或字幕文件")
		return
	}
	if target == "" {
		target = p.pageDropTarget()
	}
	p.errMsg.Set("")
	if target == dropTargetSubtitle {
		p.subtitle.Set(path)
	} else {
		p.video.Set(path)
	}
}
