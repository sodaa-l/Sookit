package toolspages

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sookit/internal/media"
	"sookit/internal/queue"
)

func TestReplaceInitialRender(t *testing.T) {
	p := NewReplace(nil)
	tt := newTestTester(t, p.View)
	for _, want := range []string{
		"音频覆盖",
		"用外部音频替换视频中的原始音轨",
		"视频文件", "音频文件", "输出目录", "模式",
		"直接覆盖(快速)", "转码为 FLAC 后覆盖(高质量)",
		"浏览视频", "浏览音频", "浏览输出目录",
		"▶ 覆盖音频",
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
	requireButtonDisabled(t, tt, "▶ 覆盖音频", false)
	if !tt.Checked("直接覆盖(快速)") {
		t.Errorf("direct mode should be the default")
	}
	checkClean(t, tt)
}

func TestReplaceValidation(t *testing.T) {
	p := NewReplace(nil)
	calls := 0
	p.Runner = func(spec queue.TaskSpec) (queue.TaskSnapshot, error) {
		calls++
		return queue.TaskSnapshot{TaskID: "fake", Status: queue.TaskStatusRunning}, nil
	}
	tt := newTestTester(t, p.View)
	click(t, tt, "▶ 覆盖音频")
	if !tt.HasText("请选择视频和音频文件") {
		t.Fatalf("missing validation alert; texts=%v", tt.Texts())
	}
	if calls != 0 {
		t.Fatalf("Runner calls = %d, want 0", calls)
	}
	requireButtonDisabled(t, tt, "▶ 覆盖音频", false)

	typeInto(t, tt, "视频文件路径", filepath.Join(t.TempDir(), "只有视频.mp4"))
	click(t, tt, "▶ 覆盖音频")
	if calls != 0 || !tt.HasText("请选择视频和音频文件") {
		t.Fatalf("video-only input should not queue; calls=%d", calls)
	}
	checkClean(t, tt)
}

func TestReplaceSpecAndReentry(t *testing.T) {
	p := NewReplace(nil)
	var specs []queue.TaskSpec
	p.Runner = func(spec queue.TaskSpec) (queue.TaskSnapshot, error) {
		specs = append(specs, spec)
		return queue.TaskSnapshot{TaskID: "fake-replace", Status: queue.TaskStatusRunning}, nil
	}
	tt := newTestTester(t, p.View)
	root := t.TempDir()
	video := filepath.Join(root, "素材 目录", "第 05 集 混音.mp4")
	audio := filepath.Join(root, "音频 目录", "配乐 最终版.flac")
	typeInto(t, tt, "视频文件路径", video)
	typeInto(t, tt, "音频文件路径", audio)
	wantOut := filepath.Join(filepath.Dir(video), "第 05 集 混音_newaudio.mkv")
	if !tt.HasText("输出文件：" + wantOut) {
		t.Fatalf("preview does not show %q; texts=%v", wantOut, tt.Texts())
	}

	click(t, tt, "▶ 覆盖音频")
	if len(specs) != 1 {
		t.Fatalf("Runner calls = %d, want 1", len(specs))
	}
	spec := specs[0]
	if spec.TaskType != queue.TaskTypeFFMPEG {
		t.Errorf("TaskType = %q, want ffmpeg", spec.TaskType)
	}
	if spec.Title != "音频覆盖 - 第 05 集 混音" {
		t.Errorf("Title = %q", spec.Title)
	}
	if spec.OutputPath != wantOut {
		t.Errorf("OutputPath = %q, want %q", spec.OutputPath, wantOut)
	}
	if spec.Executor == nil {
		t.Fatal("spec.Executor is nil")
	}
	wantMeta := map[string]any{
		"filename":    "第 05 集 混音",
		"video":       video,
		"audio":       audio,
		"out":         wantOut,
		"mode":        ModeDirect,
		"input_video": video,
	}
	for k, want := range wantMeta {
		if got := spec.Metadata[k]; got != want {
			t.Errorf("metadata[%q] = %#v, want %#v", k, got, want)
		}
	}
	if !tt.HasText("正在覆盖音频…") {
		t.Errorf("running status missing")
	}
	requireButtonDisabled(t, tt, "▶ 覆盖音频", true)
	_ = tt.Click("▶ 覆盖音频")
	if len(specs) != 1 {
		t.Fatalf("re-entered while running: Runner calls = %d", len(specs))
	}
	checkClean(t, tt)
}

func TestReplaceQueueSuccessAndMode(t *testing.T) {
	root := t.TempDir()
	video := filepath.Join(root, "素材 目录", "第 05 集 混音.mp4")
	audio := filepath.Join(root, "音频 目录", "配乐 最终版.flac")
	outDir := filepath.Join(root, "输出 目录")
	base := "第 05 集 混音"
	cases := []struct {
		name     string
		pickMode string
		outRaw   string
		wantMode string
		wantOut  string
	}{
		{"default direct", "", "", ModeDirect, filepath.Join(filepath.Dir(video), base+"_newaudio.mkv")},
		{"transcode to flac with output directory", "转码为 FLAC 后覆盖(高质量)", outDir, ModeTranscode, filepath.Join(outDir, base+"_newaudio.mkv")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp(t)
			p := NewReplace(a)
			var captured media.ReplaceAudioOptions
			p.ReplaceFn = func(opt media.ReplaceAudioOptions) error {
				captured = opt
				if opt.Callbacks.Log == nil || opt.Callbacks.OnProcess == nil {
					return errors.New("callbacks missing")
				}
				opt.Callbacks.OnProcess(nil)
				opt.Callbacks.Log("Input #0, mov,mp4,m4a,3gp,3g2,mj2, from '配乐 最终版.flac':")
				opt.Callbacks.Log("Output #0, matroska, to '第 05 集 混音_newaudio.mkv':")
				return nil
			}
			tt := newTestTester(t, p.View)
			if tc.pickMode != "" {
				click(t, tt, tc.pickMode)
				if !tt.Checked(tc.pickMode) {
					t.Errorf("mode %q not checked after click", tc.pickMode)
				}
			}
			typeInto(t, tt, "视频文件路径", video)
			typeInto(t, tt, "音频文件路径", audio)
			if tc.outRaw != "" {
				typeInto(t, tt, "输出目录路径", tc.outRaw)
			}
			tt.Frame()
			if !tt.HasText("输出文件：" + tc.wantOut) {
				t.Fatalf("preview missing %q; texts=%v", tc.wantOut, tt.Texts())
			}

			watch := watchQueue(a.Queue)
			t.Cleanup(watch.stop)
			click(t, tt, "▶ 覆盖音频")
			ev := watch.waitTerminal(t)
			tt.Frame()
			if ev.Type != queue.EventTaskCompleted {
				t.Fatalf("terminal event = %q, error=%q", ev.Type, ev.Task.Error)
			}
			if captured.Video != video || captured.Audio != audio || captured.Output != tc.wantOut {
				t.Errorf("ReplaceAudioOptions = {Video:%q Audio:%q Output:%q}", captured.Video, captured.Audio, captured.Output)
			}
			if captured.Mode != tc.wantMode {
				t.Errorf("Mode = %q, want %q", captured.Mode, tc.wantMode)
			}
			if ev.Task.TaskType != queue.TaskTypeFFMPEG || ev.Task.Title != "音频覆盖 - "+base {
				t.Errorf("task = {type:%q title:%q}", ev.Task.TaskType, ev.Task.Title)
			}
			if ev.Task.Status != queue.TaskStatusCompleted || ev.Task.Progress != 100 {
				t.Errorf("status=%q progress=%v", ev.Task.Status, ev.Task.Progress)
			}
			if ev.Task.OutputPath != tc.wantOut || len(ev.Task.OutputFiles) != 1 || ev.Task.OutputFiles[0] != tc.wantOut {
				t.Errorf("outputs = %q %v", ev.Task.OutputPath, ev.Task.OutputFiles)
			}
			for k, want := range map[string]any{"filename": base, "video": video, "audio": audio, "out": tc.wantOut, "mode": tc.wantMode, "input_video": video} {
				if got := ev.Task.Metadata[k]; got != want {
					t.Errorf("metadata[%q] = %#v, want %#v", k, got, want)
				}
			}
			if !tt.HasText("音频覆盖完成") || !tt.HasText("100%") {
				t.Errorf("success status/percent missing; texts=%v", tt.Texts())
			}
			if tt.HasText("音频覆盖失败") {
				t.Errorf("failure alert should not show on success")
			}
			requireButtonDisabled(t, tt, "▶ 覆盖音频", false)
			checkClean(t, tt)
		})
	}
}

func TestReplaceQueueFailureKeepsAlert(t *testing.T) {
	a := newTestApp(t)
	dir := t.TempDir()
	video := filepath.Join(dir, "素材 目录", "第 06 集.mp4")
	audio := filepath.Join(dir, "音频 目录", "旁白.wav")
	p := NewReplace(a)
	p.ReplaceFn = func(opt media.ReplaceAudioOptions) error {
		if opt.Mode != ModeTranscode {
			return errors.New("unexpected mode: " + opt.Mode)
		}
		opt.Callbacks.Log("转码阶段开始")
		return errors.New("转码为 FLAC 失败")
	}
	tt := newTestTester(t, p.View)
	click(t, tt, "转码为 FLAC 后覆盖(高质量)")
	typeInto(t, tt, "视频文件路径", video)
	typeInto(t, tt, "音频文件路径", audio)
	watch := watchQueue(a.Queue)
	t.Cleanup(watch.stop)
	click(t, tt, "▶ 覆盖音频")
	ev := watch.waitTerminal(t)
	tt.Frame()
	if ev.Type != queue.EventTaskFailed {
		t.Fatalf("terminal event = %q, want failed", ev.Type)
	}
	if !strings.Contains(ev.Task.Error, "转码为 FLAC 失败") {
		t.Errorf("task error = %q", ev.Task.Error)
	}
	if !tt.HasText("音频覆盖失败：转码为 FLAC 失败") {
		t.Errorf("error alert missing; texts=%v", tt.Texts())
	}
	if !tt.HasText("音频覆盖失败") {
		t.Errorf("failure status missing; texts=%v", tt.Texts())
	}
	requireButtonDisabled(t, tt, "▶ 覆盖音频", false)
	tt.Advance(2 * time.Second)
	if !tt.HasText("音频覆盖失败：转码为 FLAC 失败") {
		t.Errorf("error alert should stay visible until retry")
	}
	checkClean(t, tt)
}

func TestReplacePreflightReadableErrors(t *testing.T) {
	t.Run("missing audio", func(t *testing.T) {
		a := newTestApp(t)
		p := NewReplace(a)
		tt := newTestTester(t, p.View)
		dir := t.TempDir()
		video := filepath.Join(dir, "视频.mp4")
		writeEmptyFile(t, video)
		typeInto(t, tt, "视频文件路径", video)
		typeInto(t, tt, "音频文件路径", filepath.Join(dir, "不存在 音频.mp3"))
		watch := watchQueue(a.Queue)
		t.Cleanup(watch.stop)
		click(t, tt, "▶ 覆盖音频")
		ev := watch.waitTerminal(t)
		tt.Frame()
		if ev.Type != queue.EventTaskFailed {
			t.Fatalf("terminal event = %q, want failed", ev.Type)
		}
		if !strings.Contains(ev.Task.Error, "音频文件不存在") {
			t.Errorf("error = %q", ev.Task.Error)
		}
		if !tt.HasText("音频覆盖失败：音频文件不存在") {
			t.Errorf("readable alert missing; texts=%v", tt.Texts())
		}
		requireButtonDisabled(t, tt, "▶ 覆盖音频", false)
	})

	t.Run("missing output directory", func(t *testing.T) {
		a := newTestApp(t)
		p := NewReplace(a)
		tt := newTestTester(t, p.View)
		dir := t.TempDir()
		video := filepath.Join(dir, "素材 目录", "第 07 集.mp4")
		audio := filepath.Join(dir, "音频 目录", "旁白.wav")
		writeEmptyFile(t, video)
		writeEmptyFile(t, audio)
		missingDir := filepath.Join(dir, "不存在的 输出 目录")
		typeInto(t, tt, "视频文件路径", video)
		typeInto(t, tt, "音频文件路径", audio)
		typeInto(t, tt, "输出目录路径", missingDir)
		watch := watchQueue(a.Queue)
		t.Cleanup(watch.stop)
		click(t, tt, "▶ 覆盖音频")
		ev := watch.waitTerminal(t)
		tt.Frame()
		if ev.Type != queue.EventTaskFailed {
			t.Fatalf("terminal event = %q, want failed", ev.Type)
		}
		if !strings.Contains(ev.Task.Error, "输出目录不存在") || !strings.Contains(ev.Task.Error, missingDir) {
			t.Errorf("error = %q", ev.Task.Error)
		}
		if !tt.HasText("音频覆盖失败：输出目录不存在") {
			t.Errorf("readable alert missing; texts=%v", tt.Texts())
		}
	})
}
