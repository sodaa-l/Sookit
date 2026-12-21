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

// ExtractPage is the 音频提取 page (shell page ID "extract").
type ExtractPage struct {
	app *app.App

	// ExtractFn overrides media.ExtractAudio inside the queue executor. Tests
	// may capture the options or return an error without running ffmpeg; the
	// path preflight is skipped when it is set. Nil uses the real media call.
	ExtractFn func(opt media.ExtractAudioOptions) error
	// Runner overrides app.Queue.AddTask. Nil submits to the real queue.
	Runner func(spec queue.TaskSpec) (queue.TaskSnapshot, error)
	// Pick overrides mygo.Dialog.Open for the 浏览… buttons.
	Pick func(opts mygo.OpenDialogOptions) ([]string, error)

	video       *ui.Signal[string]
	out         *ui.Signal[string]
	running     *ui.Signal[bool]
	progress    *ui.Signal[float64]
	status      *ui.Signal[string]
	errMsg      *ui.Signal[string]
	depsMissing *ui.Signal[bool]
	runSeq      uint64
	// dropOver is the page-wide native file-drag target; only the video input
	// takes dropped files on this page, so any active drag highlights it.
	dropOver *ui.Signal[string]
}

// NewExtract creates the audio extraction page bound to a's queue.
func NewExtract(a *app.App) *ExtractPage {
	return &ExtractPage{
		app:         a,
		video:       ui.NewSignal(""),
		out:         ui.NewSignal(""),
		running:     ui.NewSignal(false),
		progress:    ui.NewSignal(0.0),
		status:      ui.NewSignal("就绪"),
		errMsg:      ui.NewSignal(""),
		depsMissing: ui.NewSignal(false),
		dropOver:    ui.NewSignal(""),
	}
}

// View renders the page. It must run inside a MyGo view.
func (p *ExtractPage) View() {
	c := ui.Current()
	startFFmpegCheck(c, p.depsMissing)
	ui.ScrollView().Style(kit.PageStyle, s.PaddingTop(kit.PageHeaderTopPadding)).Key("extract-page").
		OnFileDrop(func(files []string) { p.handleDropFiles(files) }).
		OnFileDragOver(func(over bool) { recordDropOver(p.dropOver, dropTargetPage, over) }).Children(func() {
		kit.PageContent(16, false, func() {
			kit.PageHeader(kit.PageHeaderOptions{
				Icon:        "extract",
				Title:       "音频提取",
				Description: "从视频文件中提取原始音频流",
			})
			ui.Show(p.depsMissing, func() {
				kit.Alert(missingFFmpegMsg, kit.ToneWarn, "extract-deps-alert")
			})
			kit.Card("提取设置", func() {
				ui.Text("选择含音频的视频文件；留空输出目录时写入视频所在目录。").Style(kit.SmallStyle, s.BreakAll(true))
				kit.Field("视频文件", func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.TextInput(p.video).
							Placeholder("选择或输入视频文件路径（mp4 / mkv / avi / mov）").
							Label("视频文件路径").
							Key("extract-video").
							Style(s.Grow(1), s.MinWidth(0), dropTargetHighlight(func() bool {
								return dropHighlighted(p.dropOver, dropTargetVideo, dropTargetVideo)
							}))
						browseButton(c, "extract-browse-video", "浏览视频", "浏览…", false, videoFilters(), p.Pick, p.video)
					})
				})
				kit.Field("输出目录", func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.TextInput(p.out).
							Placeholder("默认与视频文件同目录").
							Label("输出目录路径").
							Key("extract-output").
							Style(s.Grow(1), s.MinWidth(0))
						browseButton(c, "extract-browse-out", "浏览输出目录", "浏览…", true, nil, p.Pick, p.out)
					})
				})
				outputStrip(func() string {
					video := strings.TrimSpace(p.video.Get())
					if video == "" {
						return "输出文件：选择视频文件后显示默认路径"
					}
					out, err := ExtractOutputPath(video, p.out.Get())
					if err != nil {
						return "输出文件：请检查输入"
					}
					return "输出文件：" + out
				}, func() string {
					if strings.TrimSpace(p.out.Get()) == "" {
						return "自动命名"
					}
					return "指定位置"
				}, "extract-output-preview", "extract-output-mode")
				ui.Show(func() bool { return p.errMsg.Get() != "" }, func() {
					kit.Alert(p.errMsg, kit.ToneError, "extract-alert")
				})
				ui.Divider()
				ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
						statusBlock(p.running, p.status, p.progress, "extract-status", "extract-percent", "extract-progress")
					})
					ui.PrimaryButton("▶ 提取音频").Key("extract-start").Disabled(p.running).Tooltip("加入队列并提取音频").OnClick(func() {
						p.start(c)
					}).Style(s.Width(190), s.NoShrink(true))
				})
			})
			infoNote("直接复制原始音频流，不重新编码；输出为 M4A 容器。")
		})
	})
}

func (p *ExtractPage) start(c *ui.Context) {
	if p.running.Peek() {
		return
	}
	p.errMsg.Set("")
	video := strings.TrimSpace(p.video.Peek())
	outRaw := strings.TrimSpace(p.out.Peek())
	if video == "" {
		p.progress.Set(0)
		p.status.Set("请检查输入")
		p.errMsg.Set("请选择视频文件")
		return
	}
	output, err := ExtractOutputPath(video, outRaw)
	if err != nil {
		p.progress.Set(0)
		p.status.Set("请检查输入")
		p.errMsg.Set(err.Error())
		return
	}
	filename := mediaBaseName(video)
	metadata := map[string]any{
		"filename": filename,
		"video":    video,
		"out":      output,
	}
	p.runSeq++
	token := p.runSeq
	p.progress.Set(0)
	p.status.Set("正在提取音频…")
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
		opts := media.ExtractAudioOptions{
			Video:     video,
			Output:    output,
			Callbacks: callbacks,
		}
		if p.ExtractFn != nil {
			if err := p.ExtractFn(opts); err != nil {
				return p.fail(c, ctx, token, err)
			}
		} else {
			if err := preflightOutput(output, inputSpec{"视频文件", video}); err != nil {
				return p.fail(c, ctx, token, err)
			}
			if err := media.ExtractAudio(opts); err != nil {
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
		Title:      "音频提取 - " + filename,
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

func (p *ExtractPage) submit(spec queue.TaskSpec) (queue.TaskSnapshot, error) {
	if p.Runner != nil {
		return p.Runner(spec)
	}
	if p.app == nil || p.app.Queue == nil {
		return queue.TaskSnapshot{}, errors.New("任务队列未初始化")
	}
	return p.app.Queue.AddTask(spec)
}

func (p *ExtractPage) fail(c *ui.Context, ctx *queue.TaskContext, token uint64, err error) error {
	if ctx != nil {
		ctx.Log("错误: " + err.Error())
	}
	p.postFailure(c, token, err.Error())
	return err
}

func (p *ExtractPage) postSuccess(c *ui.Context, token uint64) {
	c.Post(func() {
		if p.runSeq != token {
			return
		}
		p.progress.Set(1)
		p.running.Set(false)
		p.status.Set("音频提取完成")
	})
}

func (p *ExtractPage) postFailure(c *ui.Context, token uint64, msg string) {
	c.Post(func() {
		if p.runSeq != token {
			return
		}
		p.running.Set(false)
		p.status.Set("音频提取失败")
		if strings.TrimSpace(msg) == "" {
			msg = "未知错误"
		}
		p.errMsg.Set("音频提取失败：" + msg)
	})
}

// handleDropFiles fills the extract page's declared drop target (the video
// input) regardless of which other input such as the output directory has
// focus. This mirrors the legacy _drop_target priority of the extract page.
func (p *ExtractPage) handleDropFiles(files []string) {
	path := kit.FirstDroppedPath(files)
	if path == "" {
		p.errMsg.Set("拖入的路径无效，请拖入本地视频文件")
		return
	}
	p.errMsg.Set("")
	p.video.Set(path)
}
