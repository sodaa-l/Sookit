package toolspages

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"sookit/internal/media"
	"sookit/internal/queue"
)

func TestBurnInitialRender(t *testing.T) {
	p := NewBurn(nil)
	tt := newTestTester(t, p.View)
	for _, want := range []string{
		"字幕烧录",
		"将 ASS/SRT 字幕永久烧录到视频画面中",
		"视频文件", "字幕文件", "编码器", "输出目录",
		"软编码 (x265)", "NVIDIA NVENC (硬编码)",
		"▶ 开始烧录",
		"输出文件：选择视频文件后显示默认路径",
		"就绪", "0%", "自动命名",
	} {
		if !tt.HasText(want) {
			t.Errorf("initial render missing %q; texts=%v", want, tt.Texts())
		}
	}
	if tt.HasText("FFmpeg") && !tt.HasText(missingFFmpegMsg) {
		t.Errorf("removed FFmpeg header badge must not render; texts=%v", tt.Texts())
	}
	requireButtonDisabled(t, tt, "▶ 开始烧录", false)
	if tt.HasText("请选择视频和字幕文件") {
		t.Errorf("validation alert should not show initially")
	}
	checkClean(t, tt)
}

func TestBurnValidation(t *testing.T) {
	p := NewBurn(nil)
	calls := 0
	p.Runner = func(spec queue.TaskSpec) (queue.TaskSnapshot, error) {
		calls++
		return queue.TaskSnapshot{TaskID: "fake", Status: queue.TaskStatusRunning}, nil
	}
	tt := newTestTester(t, p.View)

	click(t, tt, "▶ 开始烧录")
	if !tt.HasText("请选择视频和字幕文件") {
		t.Fatalf("missing validation alert; texts=%v", tt.Texts())
	}
	if calls != 0 {
		t.Fatalf("Runner called %d times on empty input", calls)
	}
	if !tt.HasText("请检查输入") {
		t.Errorf("status should say 请检查输入")
	}
	requireButtonDisabled(t, tt, "▶ 开始烧录", false)

	typeInto(t, tt, "视频文件路径", filepath.Join(t.TempDir(), "只有视频.mp4"))
	click(t, tt, "▶ 开始烧录")
	if calls != 0 {
		t.Fatalf("Runner called %d times without subtitle", calls)
	}
	if !tt.HasText("请选择视频和字幕文件") {
		t.Errorf("alert should remain until both inputs are set")
	}
	checkClean(t, tt)
}

func TestBurnSpecAndReentry(t *testing.T) {
	p := NewBurn(nil)
	var specs []queue.TaskSpec
	p.Runner = func(spec queue.TaskSpec) (queue.TaskSnapshot, error) {
		specs = append(specs, spec)
		return queue.TaskSnapshot{TaskID: "fake-burn", Status: queue.TaskStatusRunning}, nil
	}
	tt := newTestTester(t, p.View)
	root := t.TempDir()
	video := filepath.Join(root, "素材 目录", "第 01 集.final.mp4")
	sub := filepath.Join(root, "字幕 目录", "第 01 集 字幕.ass")
	typeInto(t, tt, "视频文件路径", video)
	typeInto(t, tt, "字幕文件路径", sub)
	wantOut := filepath.Join(filepath.Dir(video), "第 01 集.final_sub.mkv")
	if !tt.HasText("输出文件：" + wantOut) {
		t.Fatalf("preview does not show %q; texts=%v", wantOut, tt.Texts())
	}

	click(t, tt, "▶ 开始烧录")
	if len(specs) != 1 {
		t.Fatalf("Runner calls = %d, want 1", len(specs))
	}
	spec := specs[0]
	if spec.TaskType != queue.TaskTypeFFMPEG {
		t.Errorf("TaskType = %q, want ffmpeg", spec.TaskType)
	}
	if spec.Title != "字幕烧录 - 第 01 集.final" {
		t.Errorf("Title = %q", spec.Title)
	}
	if spec.OutputPath != wantOut {
		t.Errorf("OutputPath = %q, want %q", spec.OutputPath, wantOut)
	}
	if spec.Executor == nil {
		t.Fatal("spec.Executor is nil")
	}
	wantMeta := map[string]any{
		"filename":    "第 01 集.final",
		"video":       video,
		"sub":         sub,
		"out":         wantOut,
		"input_video": video,
	}
	for k, want := range wantMeta {
		if got := spec.Metadata[k]; got != want {
			t.Errorf("metadata[%q] = %#v, want %#v", k, got, want)
		}
	}
	if !tt.HasText("正在烧录…") {
		t.Errorf("running status missing")
	}
	requireButtonDisabled(t, tt, "▶ 开始烧录", true)
	if !tt.Checked("软编码 (x265)") {
		t.Errorf("software encoder should be the default")
	}

	_ = tt.Click("▶ 开始烧录") // disabled: must not submit again
	if len(specs) != 1 {
		t.Fatalf("re-entered while running: Runner calls = %d", len(specs))
	}
	checkClean(t, tt)
}

func TestBurnQueueSuccessAndEncoder(t *testing.T) {
	root := t.TempDir()
	video := filepath.Join(root, "素材 目录", "第 01 集.final.mp4")
	sub := filepath.Join(root, "字幕 目录", "第 01 集.ass")
	outDir := filepath.Join(root, "输出 目录")
	base := "第 01 集.final"
	cases := []struct {
		name        string
		pickEncoder string
		outRaw      string
		wantEncoder string
		wantOut     string
	}{
		{"default software", "", "", EncoderSoftware, filepath.Join(filepath.Dir(video), base+"_sub.mkv")},
		{"nvenc with output directory", "NVIDIA NVENC (硬编码)", outDir, EncoderNVENC, filepath.Join(outDir, base+"_sub.mkv")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp(t)
			p := NewBurn(a)
			var captured media.BurnOptions
			p.BurnFn = func(opt media.BurnOptions) error {
				captured = opt
				if opt.Callbacks.Log == nil || opt.Callbacks.OnProcess == nil {
					return errors.New("callbacks missing")
				}
				opt.Callbacks.OnProcess(nil)
				opt.Callbacks.Log("frame= 10 fps=25 q=-1.0 size=1kB time=00:00:01.00 speed=1.0x")
				opt.Callbacks.Log("frame= 20 fps=25 q=-1.0 size=2kB time=00:00:02.00 speed=1.0x")
				return nil
			}
			tt := newTestTester(t, p.View)
			if tc.pickEncoder != "" {
				click(t, tt, tc.pickEncoder)
				if !tt.Checked(tc.pickEncoder) {
					t.Errorf("encoder %q not checked after click", tc.pickEncoder)
				}
			}
			typeInto(t, tt, "视频文件路径", video)
			typeInto(t, tt, "字幕文件路径", sub)
			if tc.outRaw != "" {
				typeInto(t, tt, "输出目录路径", tc.outRaw)
			}
			tt.Frame()
			if !tt.HasText("输出文件：" + tc.wantOut) {
				t.Fatalf("preview missing %q; texts=%v", tc.wantOut, tt.Texts())
			}

			watch := watchQueue(a.Queue)
			t.Cleanup(watch.stop)
			click(t, tt, "▶ 开始烧录")
			ev := watch.waitTerminal(t)
			tt.Frame()
			if ev.Type != queue.EventTaskCompleted {
				t.Fatalf("terminal event = %q, error=%q", ev.Type, ev.Task.Error)
			}
			if captured.Video != video || captured.Subtitle != sub || captured.Output != tc.wantOut {
				t.Errorf("BurnOptions = {Video:%q Subtitle:%q Output:%q}", captured.Video, captured.Subtitle, captured.Output)
			}
			if captured.Encoder != tc.wantEncoder {
				t.Errorf("Encoder = %q, want %q", captured.Encoder, tc.wantEncoder)
			}
			if ev.Task.TaskType != queue.TaskTypeFFMPEG || ev.Task.Title != "字幕烧录 - "+base {
				t.Errorf("task = {type:%q title:%q}", ev.Task.TaskType, ev.Task.Title)
			}
			if ev.Task.Status != queue.TaskStatusCompleted || ev.Task.Progress != 100 {
				t.Errorf("status=%q progress=%v", ev.Task.Status, ev.Task.Progress)
			}
			if ev.Task.OutputPath != tc.wantOut || len(ev.Task.OutputFiles) != 1 || ev.Task.OutputFiles[0] != tc.wantOut {
				t.Errorf("outputs = %q %v", ev.Task.OutputPath, ev.Task.OutputFiles)
			}
			if ev.Task.Metadata["out"] != tc.wantOut || ev.Task.Metadata["video"] != video || ev.Task.Metadata["sub"] != sub {
				t.Errorf("metadata = %#v", ev.Task.Metadata)
			}
			if !tt.HasText("烧录完成") || !tt.HasText("100%") {
				t.Errorf("success status/percent missing; texts=%v", tt.Texts())
			}
			if tt.HasText("烧录失败") {
				t.Errorf("failure alert should not show on success")
			}
			requireButtonDisabled(t, tt, "▶ 开始烧录", false)
			checkClean(t, tt)
		})
	}
}

func TestBurnQueueFailureAlertRetainedUntilRetry(t *testing.T) {
	a := newTestApp(t)
	dir := t.TempDir()
	video := filepath.Join(dir, "素材 目录", "第 02 集.mp4")
	sub := filepath.Join(dir, "字幕 目录", "第 02 集.srt")
	p := NewBurn(a)
	calls := 0
	p.BurnFn = func(opt media.BurnOptions) error {
		calls++
		if calls == 1 {
			if opt.Encoder != EncoderSoftware {
				return errors.New("unexpected encoder: " + opt.Encoder)
			}
			opt.Callbacks.Log("第一次尝试")
			return errors.New("字幕滤镜加载失败")
		}
		opt.Callbacks.Log("第二次尝试")
		return nil
	}
	tt := newTestTester(t, p.View)
	typeInto(t, tt, "视频文件路径", video)
	typeInto(t, tt, "字幕文件路径", sub)
	watch := watchQueue(a.Queue)
	t.Cleanup(watch.stop)

	click(t, tt, "▶ 开始烧录")
	ev := watch.waitTerminal(t)
	tt.Frame()
	if ev.Type != queue.EventTaskFailed {
		t.Fatalf("first terminal event = %q, want failed", ev.Type)
	}
	if !strings.Contains(ev.Task.Error, "字幕滤镜加载失败") {
		t.Errorf("task error = %q", ev.Task.Error)
	}
	if !tt.HasText("烧录失败：字幕滤镜加载失败") {
		t.Errorf("error alert missing; texts=%v", tt.Texts())
	}
	if !tt.HasText("烧录失败") {
		t.Errorf("failure status missing; texts=%v", tt.Texts())
	}
	requireButtonDisabled(t, tt, "▶ 开始烧录", false)
	tt.Advance(2 * time.Second)
	if !tt.HasText("字幕滤镜加载失败") {
		t.Errorf("error alert should stay visible until retry")
	}

	click(t, tt, "▶ 开始烧录")
	ev = watch.waitTerminal(t)
	tt.Frame()
	if ev.Type != queue.EventTaskCompleted {
		t.Fatalf("retry terminal event = %q, error=%q", ev.Type, ev.Task.Error)
	}
	if calls != 2 {
		t.Errorf("executor calls = %d, want 2", calls)
	}
	if !tt.HasText("烧录完成") || !tt.HasText("100%") {
		t.Errorf("retry success missing; texts=%v", tt.Texts())
	}
	if tt.HasText("字幕滤镜加载失败") {
		t.Errorf("previous failure alert/log should be cleared on retry")
	}
	requireButtonDisabled(t, tt, "▶ 开始烧录", false)
	checkClean(t, tt)
}

func TestBurnPreflightReadableErrors(t *testing.T) {
	t.Run("missing input", func(t *testing.T) {
		a := newTestApp(t)
		p := NewBurn(a)
		tt := newTestTester(t, p.View)
		dir := t.TempDir()
		video := filepath.Join(dir, "不存在 视频.mp4")
		typeInto(t, tt, "视频文件路径", video)
		typeInto(t, tt, "字幕文件路径", filepath.Join(dir, "字幕.ass"))
		watch := watchQueue(a.Queue)
		t.Cleanup(watch.stop)
		click(t, tt, "▶ 开始烧录")
		ev := watch.waitTerminal(t)
		tt.Frame()
		if ev.Type != queue.EventTaskFailed {
			t.Fatalf("terminal event = %q, want failed", ev.Type)
		}
		if !strings.Contains(ev.Task.Error, "视频文件不存在") {
			t.Errorf("error = %q", ev.Task.Error)
		}
		if !tt.HasText("烧录失败：视频文件不存在") {
			t.Errorf("readable alert missing; texts=%v", tt.Texts())
		}
		requireButtonDisabled(t, tt, "▶ 开始烧录", false)
	})

	t.Run("missing output directory", func(t *testing.T) {
		a := newTestApp(t)
		p := NewBurn(a)
		tt := newTestTester(t, p.View)
		dir := t.TempDir()
		video := filepath.Join(dir, "素材 目录", "第 03 集.mp4")
		sub := filepath.Join(dir, "字幕 目录", "第 03 集.ass")
		writeEmptyFile(t, video)
		writeEmptyFile(t, sub)
		missingDir := filepath.Join(dir, "不存在的 输出 目录")
		typeInto(t, tt, "视频文件路径", video)
		typeInto(t, tt, "字幕文件路径", sub)
		typeInto(t, tt, "输出目录路径", missingDir)
		watch := watchQueue(a.Queue)
		t.Cleanup(watch.stop)
		click(t, tt, "▶ 开始烧录")
		ev := watch.waitTerminal(t)
		tt.Frame()
		if ev.Type != queue.EventTaskFailed {
			t.Fatalf("terminal event = %q, want failed", ev.Type)
		}
		if !strings.Contains(ev.Task.Error, "输出目录不存在") || !strings.Contains(ev.Task.Error, missingDir) {
			t.Errorf("error = %q", ev.Task.Error)
		}
		if !tt.HasText("烧录失败：输出目录不存在") {
			t.Errorf("readable alert missing; texts=%v", tt.Texts())
		}
	})

	t.Run("invalid characters in path", func(t *testing.T) {
		dir := t.TempDir()
		if err := preflightOutput(filepath.Join(dir, "out.mkv"), inputSpec{"视频文件", "bad\x00video.mp4"}); err == nil || !strings.Contains(err.Error(), "无法访问视频文件") {
			t.Errorf("invalid path error = %v", err)
		}
	})
}

func TestBurnBrowseWritesBackAndUpdatesPreview(t *testing.T) {
	p := NewBurn(nil)
	dir := t.TempDir()
	video := filepath.Join(dir, "素材 目录", "第 04 集 测试.mp4")
	outDir := filepath.Join(dir, "输出 目录")
	var calls []mygo.OpenDialogOptions
	p.Pick = func(opts mygo.OpenDialogOptions) ([]string, error) {
		calls = append(calls, opts)
		if opts.Directory {
			return []string{outDir}, nil
		}
		return []string{video}, nil
	}
	tt := newTestTester(t, p.View)
	click(t, tt, "浏览视频")
	defaultOut := filepath.Join(filepath.Dir(video), "第 04 集 测试_sub.mkv")
	waitFor(t, tt, func() bool { return tt.HasText("输出文件：" + defaultOut) })
	click(t, tt, "浏览输出目录")
	wantOut := filepath.Join(outDir, "第 04 集 测试_sub.mkv")
	waitFor(t, tt, func() bool { return tt.HasText("输出文件：" + wantOut) })
	if !tt.HasText("指定位置") {
		t.Errorf("output mode badge should switch to 指定位置")
	}
	if len(calls) != 2 {
		t.Fatalf("picker calls = %d, want 2", len(calls))
	}
	if calls[0].Directory || len(calls[0].Filters) == 0 {
		t.Errorf("video picker options = %#v", calls[0])
	}
	if !calls[1].Directory {
		t.Errorf("output picker should select directories")
	}
	checkClean(t, tt)
}
