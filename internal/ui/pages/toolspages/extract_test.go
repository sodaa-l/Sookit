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

func TestExtractInitialRender(t *testing.T) {
	p := NewExtract(nil)
	tt := newTestTester(t, p.View)
	for _, want := range []string{
		"音频提取",
		"从视频文件中提取原始音频流",
		"视频文件", "输出目录", "浏览视频", "浏览输出目录",
		"▶ 提取音频",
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
	requireButtonDisabled(t, tt, "▶ 提取音频", false)
	if tt.HasText("请选择视频文件") {
		t.Errorf("validation alert should not show initially")
	}
	checkClean(t, tt)
}

func TestExtractValidation(t *testing.T) {
	p := NewExtract(nil)
	calls := 0
	p.Runner = func(spec queue.TaskSpec) (queue.TaskSnapshot, error) {
		calls++
		return queue.TaskSnapshot{TaskID: "fake", Status: queue.TaskStatusRunning}, nil
	}
	tt := newTestTester(t, p.View)
	click(t, tt, "▶ 提取音频")
	if !tt.HasText("请选择视频文件") {
		t.Fatalf("missing validation alert; texts=%v", tt.Texts())
	}
	if calls != 0 {
		t.Fatalf("Runner calls = %d, want 0", calls)
	}
	if !tt.HasText("请检查输入") {
		t.Errorf("status should say 请检查输入")
	}
	requireButtonDisabled(t, tt, "▶ 提取音频", false)
	checkClean(t, tt)
}

func TestExtractSpecAndReentry(t *testing.T) {
	root := t.TempDir()
	vDie := filepath.Join(root, "素材 目录")
	video := filepath.Join(vDie, "第 08 集 原声.mkv")
	outDir := filepath.Join(root, "输出 目录")
	base := "第 08 集 原声"
	cases := []struct {
		name, outRaw, wantOut string
	}{
		{"default same directory", "", filepath.Join(vDie, base+".m4a")},
		{"explicit output directory", outDir, filepath.Join(outDir, base+".m4a")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := NewExtract(nil)
			var specs []queue.TaskSpec
			p.Runner = func(spec queue.TaskSpec) (queue.TaskSnapshot, error) {
				specs = append(specs, spec)
				return queue.TaskSnapshot{TaskID: "fake-extract", Status: queue.TaskStatusRunning}, nil
			}
			tt := newTestTester(t, p.View)
			typeInto(t, tt, "视频文件路径", video)
			if tc.outRaw != "" {
				typeInto(t, tt, "输出目录路径", tc.outRaw)
			}
			tt.Frame()
			if !tt.HasText("输出文件：" + tc.wantOut) {
				t.Fatalf("preview does not show %q; texts=%v", tc.wantOut, tt.Texts())
			}

			click(t, tt, "▶ 提取音频")
			if len(specs) != 1 {
				t.Fatalf("Runner calls = %d, want 1", len(specs))
			}
			spec := specs[0]
			if spec.TaskType != queue.TaskTypeFFMPEG {
				t.Errorf("TaskType = %q, want ffmpeg", spec.TaskType)
			}
			if spec.Title != "音频提取 - "+base {
				t.Errorf("Title = %q", spec.Title)
			}
			if spec.OutputPath != tc.wantOut {
				t.Errorf("OutputPath = %q, want %q", spec.OutputPath, tc.wantOut)
			}
			if spec.Executor == nil {
				t.Fatal("spec.Executor is nil")
			}
			if len(spec.Metadata) != 3 {
				t.Errorf("metadata size = %d, want 3: %#v", len(spec.Metadata), spec.Metadata)
			}
			for k, want := range map[string]any{"filename": base, "video": video, "out": tc.wantOut} {
				if got := spec.Metadata[k]; got != want {
					t.Errorf("metadata[%q] = %#v, want %#v", k, got, want)
				}
			}
			if !tt.HasText("正在提取音频…") {
				t.Errorf("running status missing")
			}
			requireButtonDisabled(t, tt, "▶ 提取音频", true)
			_ = tt.Click("▶ 提取音频")
			if len(specs) != 1 {
				t.Fatalf("re-entered while running: Runner calls = %d", len(specs))
			}
			checkClean(t, tt)
		})
	}
}

func TestExtractQueueSuccess(t *testing.T) {
	a := newTestApp(t)
	dir := filepath.Join(t.TempDir(), "素材 目录")
	video := filepath.Join(dir, "第 08 集 原声.mkv")
	wantOut := filepath.Join(dir, "第 08 集 原声.m4a")
	p := NewExtract(a)
	var captured media.ExtractAudioOptions
	p.ExtractFn = func(opt media.ExtractAudioOptions) error {
		captured = opt
		if opt.Callbacks.Log == nil || opt.Callbacks.OnProcess == nil {
			return errors.New("callbacks missing")
		}
		opt.Callbacks.OnProcess(nil)
		opt.Callbacks.Log("Input #0, matroska,webm, from '第 08 集 原声.mkv':")
		opt.Callbacks.Log("Output #0, ipod, to '第 08 集 原声.m4a':")
		return nil
	}
	tt := newTestTester(t, p.View)
	typeInto(t, tt, "视频文件路径", video)
	watch := watchQueue(a.Queue)
	t.Cleanup(watch.stop)
	click(t, tt, "▶ 提取音频")
	ev := watch.waitTerminal(t)
	tt.Frame()
	if ev.Type != queue.EventTaskCompleted {
		t.Fatalf("terminal event = %q, error=%q", ev.Type, ev.Task.Error)
	}
	if captured.Video != video || captured.Output != wantOut {
		t.Errorf("ExtractAudioOptions = {Video:%q Output:%q}", captured.Video, captured.Output)
	}
	if ev.Task.TaskType != queue.TaskTypeFFMPEG || ev.Task.Title != "音频提取 - 第 08 集 原声" {
		t.Errorf("task = {type:%q title:%q}", ev.Task.TaskType, ev.Task.Title)
	}
	if ev.Task.Status != queue.TaskStatusCompleted || ev.Task.Progress != 100 {
		t.Errorf("status=%q progress=%v", ev.Task.Status, ev.Task.Progress)
	}
	if ev.Task.OutputPath != wantOut || len(ev.Task.OutputFiles) != 1 || ev.Task.OutputFiles[0] != wantOut {
		t.Errorf("outputs = %q %v", ev.Task.OutputPath, ev.Task.OutputFiles)
	}
	for k, want := range map[string]any{"filename": "第 08 集 原声", "video": video, "out": wantOut} {
		if got := ev.Task.Metadata[k]; got != want {
			t.Errorf("metadata[%q] = %#v, want %#v", k, got, want)
		}
	}
	if !tt.HasText("音频提取完成") || !tt.HasText("100%") {
		t.Errorf("success status/percent missing; texts=%v", tt.Texts())
	}
	if tt.HasText("音频提取失败") {
		t.Errorf("failure alert should not show on success")
	}
	requireButtonDisabled(t, tt, "▶ 提取音频", false)
	checkClean(t, tt)
}

func TestExtractQueueFailureKeepsAlert(t *testing.T) {
	a := newTestApp(t)
	dir := filepath.Join(t.TempDir(), "素材 目录")
	video := filepath.Join(dir, "第 09 集.mp4")
	p := NewExtract(a)
	p.ExtractFn = func(opt media.ExtractAudioOptions) error {
		opt.Callbacks.Log("流拷贝开始")
		return errors.New("未找到音频流")
	}
	tt := newTestTester(t, p.View)
	typeInto(t, tt, "视频文件路径", video)
	watch := watchQueue(a.Queue)
	t.Cleanup(watch.stop)
	click(t, tt, "▶ 提取音频")
	ev := watch.waitTerminal(t)
	tt.Frame()
	if ev.Type != queue.EventTaskFailed {
		t.Fatalf("terminal event = %q, want failed", ev.Type)
	}
	if !strings.Contains(ev.Task.Error, "未找到音频流") {
		t.Errorf("task error = %q", ev.Task.Error)
	}
	if !tt.HasText("音频提取失败：未找到音频流") {
		t.Errorf("error alert missing; texts=%v", tt.Texts())
	}
	if !tt.HasText("音频提取失败") {
		t.Errorf("failure status missing; texts=%v", tt.Texts())
	}
	requireButtonDisabled(t, tt, "▶ 提取音频", false)
	tt.Advance(2 * time.Second)
	if !tt.HasText("音频提取失败：未找到音频流") {
		t.Errorf("error alert should stay visible until retry")
	}
	checkClean(t, tt)
}

func TestExtractPreflightReadableErrors(t *testing.T) {
	t.Run("missing input", func(t *testing.T) {
		a := newTestApp(t)
		p := NewExtract(a)
		tt := newTestTester(t, p.View)
		video := filepath.Join(t.TempDir(), "不存在 视频.mkv")
		typeInto(t, tt, "视频文件路径", video)
		watch := watchQueue(a.Queue)
		t.Cleanup(watch.stop)
		click(t, tt, "▶ 提取音频")
		ev := watch.waitTerminal(t)
		tt.Frame()
		if ev.Type != queue.EventTaskFailed {
			t.Fatalf("terminal event = %q, want failed", ev.Type)
		}
		if !strings.Contains(ev.Task.Error, "视频文件不存在") {
			t.Errorf("error = %q", ev.Task.Error)
		}
		if !tt.HasText("音频提取失败：视频文件不存在") {
			t.Errorf("readable alert missing; texts=%v", tt.Texts())
		}
		requireButtonDisabled(t, tt, "▶ 提取音频", false)
	})

	t.Run("missing output directory", func(t *testing.T) {
		a := newTestApp(t)
		p := NewExtract(a)
		tt := newTestTester(t, p.View)
		dir := t.TempDir()
		video := filepath.Join(dir, "素材 目录", "第 10 集.mkv")
		writeEmptyFile(t, video)
		missingDir := filepath.Join(dir, "不存在的 输出 目录")
		typeInto(t, tt, "视频文件路径", video)
		typeInto(t, tt, "输出目录路径", missingDir)
		watch := watchQueue(a.Queue)
		t.Cleanup(watch.stop)
		click(t, tt, "▶ 提取音频")
		ev := watch.waitTerminal(t)
		tt.Frame()
		if ev.Type != queue.EventTaskFailed {
			t.Fatalf("terminal event = %q, want failed", ev.Type)
		}
		if !strings.Contains(ev.Task.Error, "输出目录不存在") || !strings.Contains(ev.Task.Error, missingDir) {
			t.Errorf("error = %q", ev.Task.Error)
		}
		if !tt.HasText("音频提取失败：输出目录不存在") {
			t.Errorf("readable alert missing; texts=%v", tt.Texts())
		}
	})
}
