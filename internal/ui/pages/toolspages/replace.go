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

// ReplacePage is the 音频覆盖 page (shell page ID "replace").
type ReplacePage struct {
	app *app.App

	// ReplaceFn overrides media.ReplaceAudio inside the queue executor. Tests
	// may capture the options or return an error without running ffmpeg; the
	// path preflight is skipped when it is set. Nil uses the real media call.
	ReplaceFn func(opt media.ReplaceAudioOptions) error
	// Runner overrides app.Queue.AddTask. Nil submits to the real queue.
	Runner func(spec queue.TaskSpec) (queue.TaskSnapshot, error)
	// Pick overrides mygo.Dialog.Open for the 浏览… buttons.
	Pick func(opts mygo.OpenDialogOptions) ([]string, error)

	video       *ui.Signal[string]
	audio       *ui.Signal[string]
	out         *ui.Signal[string]
	mode        *ui.Signal[int]
	running     *ui.Signal[bool]
	progress    *ui.Signal[float64]
	status      *ui.Signal[string]
	errMsg      *ui.Signal[string]
	depsMissing *ui.Signal[bool]
	runSeq      uint64
	dropFocus   string
	// dropOver is the current native file-drag target: an input id or the
	// page-wide fallback. It drives only the visual highlight.
	dropOver *ui.Signal[string]
}

// NewReplace creates the audio replacement page bound to a's queue.
func NewReplace(a *app.App) *ReplacePage {
	return &ReplacePage{
		app:         a,
		video:       ui.NewSignal(""),
		audio:       ui.NewSignal(""),
		out:         ui.NewSignal(""),
		mode:        ui.NewSignal(0),
		running:     ui.NewSignal(false),
		progress:    ui.NewSignal(0.0),
		status:      ui.NewSignal("就绪"),
		errMsg:      ui.NewSignal(""),
		depsMissing: ui.NewSignal(false),
		dropOver:    ui.NewSignal(""),
	}
}

// View renders the page. It must run inside a MyGo view.
func (p *ReplacePage) View() {
	c := ui.Current()
	startFFmpegCheck(c, p.depsMissing)
	ui.ScrollView().Style(kit.PageStyle, s.PaddingTop(kit.PageHeaderTopPadding)).Key("replace-page").
		OnFileDrop(func(files []string) { p.handleDropFiles("", files) }).
		OnFileDragOver(func(over bool) { recordDropOver(p.dropOver, dropTargetPage, over) }).Children(func() {
		kit.PageContent(16, false, func() {
			kit.PageHeader(kit.PageHeaderOptions{
				Icon:        "replace",
				Title:       "音频覆盖",
				Description: "用外部音频替换视频中的原始音轨",
			})
			ui.Show(p.depsMissing, func() {
				kit.Alert(missingFFmpegMsg, kit.ToneWarn, "replace-deps-alert")
			})
			kit.Card("覆盖设置", func() {
				ui.Text("选择视频与新音频，设定覆盖模式；留空输出目录时写入视频所在目录。").Style(kit.SmallStyle, s.BreakAll(true))
				kit.Field("视频文件", func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.TextInput(p.video).
							Placeholder("选择或输入视频文件路径（mp4 / mkv / avi / mov）").
							Label("视频文件路径").
							Key("replace-video").
							Style(s.Grow(1), s.MinWidth(0), dropTargetHighlight(func() bool {
								return dropHighlighted(p.dropOver, dropTargetVideo, p.pageDropTarget())
							})).
							OnFocus(func(in bool) { p.setDropFocus("video", in) }).
							OnFileDragOver(func(over bool) { recordDropOver(p.dropOver, dropTargetVideo, over) }).
							OnFileDrop(func(files []string) { p.handleDropFiles("video", files) })
						browseButton(c, "replace-browse-video", "浏览视频", "浏览…", false, videoFilters(), p.Pick, p.video)
					})
				})
				kit.Field("音频文件", func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.TextInput(p.audio).
							Placeholder("选择或输入音频文件路径（mp3 / wav / flac / aac）").
							Label("音频文件路径").
							Key("replace-audio").
							Style(s.Grow(1), s.MinWidth(0), dropTargetHighlight(func() bool {
								return dropHighlighted(p.dropOver, dropTargetAudio, p.pageDropTarget())
							})).
							OnFocus(func(in bool) { p.setDropFocus("audio", in) }).
							OnFileDragOver(func(over bool) { recordDropOver(p.dropOver, dropTargetAudio, over) }).
							OnFileDrop(func(files []string) { p.handleDropFiles("audio", files) })
						browseButton(c, "replace-browse-audio", "浏览音频", "浏览…", false, audioFilters(), p.Pick, p.audio)
					})
				})
				kit.Field("输出目录", func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.TextInput(p.out).
							Placeholder("默认与视频文件同目录").
							Label("输出目录路径").
							Key("replace-output").
							Style(s.Grow(1), s.MinWidth(0))
						browseButton(c, "replace-browse-out", "浏览输出目录", "浏览…", true, nil, p.Pick, p.out)
					})
				})
				kit.Field("模式", func() {
					ui.Segmented(p.mode, "直接覆盖(快速)", "转码为 FLAC 后覆盖(高质量)").
						Key("replace-mode").
						Label("模式")
				})
				outputStrip(func() string {
					video := strings.TrimSpace(p.video.Get())
					if video == "" {
						return "输出文件：选择视频文件后显示默认路径"
					}
					out, err := ReplaceOutputPath(video, p.out.Get())
					if err != nil {
						return "输出文件：请检查输入"
					}
					return "输出文件：" + out
				}, func() string {
					if strings.TrimSpace(p.out.Get()) == "" {
						return "自动命名"
					}
					return "指定位置"
				}, "replace-output-preview", "replace-output-mode")
				ui.Show(func() bool { return p.errMsg.Get() != "" }, func() {
					kit.Alert(p.errMsg, kit.ToneError, "replace-alert")
				})
				ui.Divider()
				ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
						statusBlock(p.running, p.status, p.progress, "replace-status", "replace-percent", "replace-progress")
					})
					ui.PrimaryButton("▶ 覆盖音频").Key("replace-start").Disabled(p.running).Tooltip("加入队列并替换视频音轨").OnClick(func() {
						p.start(c)
					}).Style(s.Width(190), s.NoShrink(true))
				})
			})
			infoNote("直接覆盖仅复制音频流，速度最快；FLAC 模式先转为 48 kHz / s32，再封装进 MKV。")
		})
	})
}

func (p *ReplacePage) start(c *ui.Context) {
	if p.running.Peek() {
		return
	}
	p.errMsg.Set("")
	video := strings.TrimSpace(p.video.Peek())
	audio := strings.TrimSpace(p.audio.Peek())
	outRaw := strings.TrimSpace(p.out.Peek())
	if video == "" || audio == "" {
		p.progress.Set(0)
		p.status.Set("请检查输入")
		p.errMsg.Set("请选择视频和音频文件")
		return
	}
	output, err := ReplaceOutputPath(video, outRaw)
	if err != nil {
		p.progress.Set(0)
		p.status.Set("请检查输入")
		p.errMsg.Set(err.Error())
		return
	}
	mode := ModeDirect
	if p.mode.Peek() != 0 {
		mode = ModeTranscode
	}
	filename := mediaBaseName(video)
	metadata := map[string]any{
		"filename":    filename,
		"video":       video,
		"audio":       audio,
		"out":         output,
		"mode":        mode,
		"input_video": video,
	}
	p.runSeq++
	token := p.runSeq
	p.progress.Set(0)
	p.status.Set("正在覆盖音频…")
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
		opts := media.ReplaceAudioOptions{
			Video:     video,
			Audio:     audio,
			Output:    output,
			Mode:      mode,
			Callbacks: callbacks,
		}
		if p.ReplaceFn != nil {
			if err := p.ReplaceFn(opts); err != nil {
				return p.fail(c, ctx, token, err)
			}
		} else {
			if err := preflightOutput(output,
				inputSpec{"视频文件", video},
				inputSpec{"音频文件", audio},
			); err != nil {
				return p.fail(c, ctx, token, err)
			}
			if err := media.ReplaceAudio(opts); err != nil {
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
		Title:      "音频覆盖 - " + filename,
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

func (p *ReplacePage) submit(spec queue.TaskSpec) (queue.TaskSnapshot, error) {
	if p.Runner != nil {
		return p.Runner(spec)
	}
	if p.app == nil || p.app.Queue == nil {
		return queue.TaskSnapshot{}, errors.New("任务队列未初始化")
	}
	return p.app.Queue.AddTask(spec)
}

func (p *ReplacePage) fail(c *ui.Context, ctx *queue.TaskContext, token uint64, err error) error {
	if ctx != nil {
		ctx.Log("错误: " + err.Error())
	}
	p.postFailure(c, token, err.Error())
	return err
}

func (p *ReplacePage) postSuccess(c *ui.Context, token uint64) {
	c.Post(func() {
		if p.runSeq != token {
			return
		}
		p.progress.Set(1)
		p.running.Set(false)
		p.status.Set("音频覆盖完成")
	})
}

func (p *ReplacePage) postFailure(c *ui.Context, token uint64, msg string) {
	c.Post(func() {
		if p.runSeq != token {
			return
		}
		p.running.Set(false)
		p.status.Set("音频覆盖失败")
		if strings.TrimSpace(msg) == "" {
			msg = "未知错误"
		}
		p.errMsg.Set("音频覆盖失败：" + msg)
	})
}

// setDropFocus tracks the focused path input for page-wide file drops.
func (p *ReplacePage) setDropFocus(target string, focused bool) {
	if focused {
		p.dropFocus = target
	} else if p.dropFocus == target {
		p.dropFocus = ""
	}
}

// pageDropTarget returns the path input a page-wide file drop fills: the
// focused audio input, otherwise the primary video input.
func (p *ReplacePage) pageDropTarget() string {
	if p.dropFocus == dropTargetAudio {
		return dropTargetAudio
	}
	return dropTargetVideo
}

// handleDropFiles fills the dropped local file into the explicit target, the
// focused input when target is empty, or the video field by default.
func (p *ReplacePage) handleDropFiles(target string, files []string) {
	path := kit.FirstDroppedPath(files)
	if path == "" {
		p.errMsg.Set("拖入的路径无效，请拖入本地视频或音频文件")
		return
	}
	if target == "" {
		target = p.pageDropTarget()
	}
	p.errMsg.Set("")
	if target == dropTargetAudio {
		p.audio.Set(path)
	} else {
		p.video.Set(path)
	}
}
