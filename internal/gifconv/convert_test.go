package gifconv

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"sookit/internal/proc"
)

type logCollector struct {
	mu    sync.Mutex
	lines []string
}

func (l *logCollector) add(s string) {
	l.mu.Lock()
	l.lines = append(l.lines, s)
	l.mu.Unlock()
}

func (l *logCollector) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.lines...)
}

func (l *logCollector) joined() string {
	return strings.Join(l.all(), "\n")
}

func TestBestQualityOutput(t *testing.T) {
	video := baseVideo(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "best.gif")
	// Pre-existing output must be atomically replaced.
	if err := os.WriteFile(out, []byte("old content"), 0o644); err != nil {
		t.Fatal(err)
	}
	logs := &logCollector{}
	var progress []float64
	res, err := ConvertToGIF(video, out, Options{
		Quality:    QualityBest,
		Log:        logs.add,
		OnProgress: func(p float64) { progress = append(progress, p) },
	})
	if err != nil {
		t.Fatalf("ConvertToGIF BEST: %v", err)
	}
	if res.Width != 320 || res.Height != 180 {
		t.Errorf("BEST size = %d×%d, want source 320×180", res.Width, res.Height)
	}
	if res.Colors != 256 || res.FPS != 25 || res.Quality != QualityBest || res.Dither != "none" {
		t.Errorf("BEST result = %+v", res)
	}
	if res.Budget != 0 || !res.WithinBudget || res.Fallback {
		t.Errorf("BEST budget fields = budget:%d within:%v fallback:%v", res.Budget, res.WithinBudget, res.Fallback)
	}
	if res.Path != out {
		t.Errorf("Result.Path = %q, want %q", res.Path, out)
	}
	st, err := os.Stat(out)
	if err != nil {
		t.Fatalf("stat output: %v", err)
	}
	if st.Size() != res.Size || res.Size <= 0 {
		t.Errorf("Result.Size = %d, file size = %d", res.Size, st.Size())
	}
	assertGIFHeader(t, out)
	if fmt.Sprint(progress) != "[8 30 95 100]" {
		t.Errorf("BEST progress = %v, want [8 30 95 100]", progress)
	}
	text := logs.joined()
	for _, want := range []string{
		"[GIF] 源: h264 320×180 · 25.00fps · 20 帧 · 0.80s",
		"[GIF] ① 帧率锁定: 源 25.00fps → 25fps（≤上限，保持源帧率）",
		"[GIF] 质量档位: 最佳质量",
		"[GIF] 最佳质量: 源分辨率 320×180 · 256 色 · 不限制体积",
		"[GIF] 编码完成: 320×180 · 256 色",
		"[GIF] 完成: best.gif  ",
		"· 320×180 · 25fps · 256 色",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("logs missing %q\nlogs:\n%s", want, text)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "best.gif" {
		t.Errorf("output dir leftovers: %v", entries)
	}
}

func TestCustomConvergenceFPSDitherAndUnicodePath(t *testing.T) {
	video := baseVideo(t)
	dir := filepath.Join(t.TempDir(), "中文 输出 目录", "子 目录")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "我的 动图 输出.gif")
	if err := os.WriteFile(out, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	cp := CustomParams{Width: 640, FpsCap: 20, Colors: 16, Dither: "bayer"}
	logs := &logCollector{}
	var progress []float64
	res, err := ConvertToGIF(video, out, Options{
		Quality:    QualityBest, // Custom must take precedence.
		Custom:     &cp,
		Log:        logs.add,
		OnProgress: func(p float64) { progress = append(progress, p) },
	})
	if err != nil {
		t.Fatalf("ConvertToGIF custom: %v", err)
	}
	if res.Path != out {
		t.Errorf("Result.Path = %q, want unicode path %q", res.Path, out)
	}
	if res.Width != 320 || res.Height != 180 {
		t.Errorf("custom size = %d×%d, want converged source 320×180", res.Width, res.Height)
	}
	if res.FPS != 20 {
		t.Errorf("custom fps = %v, want locked 20 (source 25)", res.FPS)
	}
	if res.Colors != 16 || res.Dither != "bayer" || res.Quality != QualityCustom {
		t.Errorf("custom result = %+v", res)
	}
	if res.Budget != 0 || !res.WithinBudget || res.Fallback {
		t.Errorf("custom budget fields = %+v", res)
	}
	assertGIFHeader(t, out)
	if fmt.Sprint(progress) != "[8 30 95 100]" {
		t.Errorf("custom progress = %v, want [8 30 95 100]", progress)
	}
	text := logs.joined()
	for _, want := range []string{
		"超过上限，锁在 20fps",
		"[GIF] 自定义宽度 640 超过源宽度，收敛到源宽度 320",
		"[GIF] 自定义: 320×180 · 16 色 · dither=bayer · 不限制体积",
		"[GIF] 质量档位: 自定义",
		"[GIF] 完成: 我的 动图 输出.gif",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("logs missing %q\nlogs:\n%s", want, text)
		}
	}
	// Real ffprobe confirms the written GIF geometry and the fps lock (16 frames).
	tools := LocateTools(nil)
	info, err := probeVideo(context.Background(), &Options{}, tools, out)
	if err != nil {
		t.Fatalf("probe output GIF: %v", err)
	}
	if info.W != 320 || info.H != 180 {
		t.Errorf("output GIF geometry = %d×%d, want 320×180", info.W, info.H)
	}
	n := gifFrameCount(context.Background(), &Options{}, tools, out)
	if n < 12 || n > 18 {
		t.Errorf("output GIF frame count = %d, want about 16 (0.8s × 20fps, source 20 frames)", n)
	}
}

func TestPresetQualitiesStayWithinBudgets(t *testing.T) {
	video := baseVideo(t)
	cases := []struct {
		q        Quality
		budgetMB float64
	}{
		{QualityLow, 2}, {QualityStandard, 4}, {QualityHigh, 10},
	}
	for _, c := range cases {
		t.Run(string(c.q), func(t *testing.T) {
			logs := &logCollector{}
			var progress []float64
			out := filepath.Join(t.TempDir(), "preset.gif")
			// MinColors 256 pins the starting palette so this budget test does not
			// spend extra encodes on colour upgrades; the decision path is still
			// exercised (analysis frames, table, trial, width search).
			res, err := ConvertToGIF(video, out, Options{
				Quality:    c.q,
				MinColors:  FinalColors,
				Log:        logs.add,
				OnProgress: func(p float64) { progress = append(progress, p) },
			})
			if err != nil {
				t.Fatalf("ConvertToGIF %s: %v", c.q, err)
			}
			wantBudget := int64(c.budgetMB * 1024 * 1024)
			if res.Budget != wantBudget {
				t.Errorf("%s Budget = %d, want %d", c.q, res.Budget, wantBudget)
			}
			if res.Size > wantBudget || !res.WithinBudget || res.Fallback {
				t.Errorf("%s size=%d budget=%d within=%v fallback=%v, want within budget", c.q, res.Size, wantBudget, res.WithinBudget, res.Fallback)
			}
			if res.Quality != c.q || res.Width != 320 || res.Height != 180 || res.FPS != 25 || res.Colors != 256 {
				t.Errorf("%s result = %+v", c.q, res)
			}
			assertGIFHeader(t, out)
			assertMonotonicProgress(t, progress)
			text := logs.joined()
			for _, want := range []string{
				"[GIF] 质量档位: " + string(c.q),
				"[GIF] 分析帧:",
				"[GIF] ② 色数决策",
				"256色  MAE",
				"[GIF] ② 起点 256 色",
				"[GIF] ③ 试编码: 320×180 ·",
				"→ BPP ",
				"[GIF] ④ 宽度搜索（预算 " + fmt.Sprintf("%.2f", c.budgetMB) + "MB 为上界",
				"第1次 320×180",
				"预算占用",
				"[GIF] 完成: preset.gif",
			} {
				if !strings.Contains(text, want) {
					t.Errorf("%s logs missing %q\nlogs:\n%s", c.q, want, text)
				}
			}
			// Expected stage landmarks for a first-round full-width hit.
			if len(progress) == 0 || progress[0] != 8 || progress[len(progress)-1] != 100 {
				t.Errorf("%s progress landmarks = %v", c.q, progress)
			}
		})
	}
}

// TestPresetColorUpgradesAtSourceWidth exercises the leftover-budget colour
// upgrade loop: at source width with a large 10MB soft budget, the preset
// starts from the MAE decision and upgrades colours at full width until 256.
func TestPresetColorUpgradesAtSourceWidth(t *testing.T) {
	video := barsVideo(t)
	out := filepath.Join(t.TempDir(), "upgrade.gif")
	logs := &logCollector{}
	var progress []float64
	res, err := ConvertToGIF(video, out, Options{
		Quality:    QualityHigh,
		Log:        logs.add,
		OnProgress: func(p float64) { progress = append(progress, p) },
	})
	if err != nil {
		t.Fatalf("ConvertToGIF HIGH default: %v", err)
	}
	if res.Budget != 10*1024*1024 || !res.WithinBudget || res.Fallback {
		t.Errorf("HIGH budget flags = %+v", res)
	}
	if res.Width != 320 || res.Height != 180 || res.Colors != 256 || res.Quality != QualityHigh {
		t.Errorf("HIGH default result = %+v, want source width and 256 colours after upgrades", res)
	}
	text := logs.joined()
	for _, want := range []string{
		"[GIF] ② 色数决策（量化 MAE ≤ 1.3，下限 24 色）:",
		"[GIF] ② 起点 ",
		"[GIF] ④ 宽度搜索（预算 10.00MB 为上界",
		"色数升级 ",
		"  预算占用 ",
		"  采用",
		"[GIF] 完成: upgrade.gif",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("default HIGH logs missing %q\nlogs:\n%s", want, text)
		}
	}
	assertGIFHeader(t, out)
	assertMonotonicProgress(t, progress)
}

func TestPresetWidthSearchWithinBudget(t *testing.T) {
	video := noisyVideo(t)
	out := filepath.Join(t.TempDir(), "search.gif")
	maxMB := 0.2
	logs := &logCollector{}
	var progress []float64
	res, err := ConvertToGIF(video, out, Options{
		Quality:        QualityLow,
		MaxMB:          &maxMB,
		QuantThreshold: 100, // every candidate passes, so the start is 24 colours
		Log:            logs.add,
		OnProgress:     func(p float64) { progress = append(progress, p) },
	})
	if err != nil {
		t.Fatalf("ConvertToGIF width search: %v", err)
	}
	if res.Budget != 209715 {
		t.Errorf("Budget = %d, want int(0.2*1048576)=209715", res.Budget)
	}
	if !res.WithinBudget || res.Fallback {
		t.Errorf("width search ended in fallback: %+v", res)
	}
	if res.Size > res.Budget {
		t.Errorf("Size %d exceeds Budget %d", res.Size, res.Budget)
	}
	if res.Colors != 24 {
		t.Errorf("starting colours = %d, want 24 with QuantThreshold 100", res.Colors)
	}
	if res.Width < MinWidth || res.Width > 320 || res.Width%2 != 0 || res.Height%2 != 0 {
		t.Errorf("chosen size = %dx%d, want even width within [200,320]", res.Width, res.Height)
	}
	assertMonotonicProgress(t, progress)
	text := logs.joined()
	for _, want := range []string{
		"[GIF] ② 起点 24 色",
		"[GIF] ④ 宽度搜索（预算 0.20MB 为上界",
		"→ BPP ",
		"帧 ·",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("logs missing %q\nlogs:\n%s", want, text)
		}
	}
	if !strings.Contains(text, "[GIF]      第1次 ") {
		t.Errorf("expected a width-search round line, logs:\n%s", text)
	}
	if res.Width >= 320 {
		t.Errorf("budget-bound width = %d, want a reduced width below the 320 source width", res.Width)
	}
	if !strings.Contains(text, "可用") {
		t.Errorf("expected a within-budget round logged as 可用\nlogs:\n%s", text)
	}
	assertGIFHeader(t, out)
	tools := LocateTools(nil)
	info, err := probeVideo(context.Background(), &Options{}, tools, out)
	if err != nil {
		t.Fatalf("probe output: %v", err)
	}
	if info.W != res.Width || info.H != res.Height {
		t.Errorf("output GIF is %dx%d, Result says %dx%d", info.W, info.H, res.Width, res.Height)
	}
}

func TestPresetFallbackOverBudget(t *testing.T) {
	video := noisyVideo(t)
	out := filepath.Join(t.TempDir(), "fallback.gif")
	maxMB := 0.05
	logs := &logCollector{}
	var progress []float64
	res, err := ConvertToGIF(video, out, Options{
		Quality:    QualityLow,
		MaxMB:      &maxMB,
		Log:        logs.add,
		OnProgress: func(p float64) { progress = append(progress, p) },
	})
	if err != nil {
		t.Fatalf("ConvertToGIF fallback: %v", err)
	}
	if res.Budget != 52428 {
		t.Errorf("Budget = %d, want 52428", res.Budget)
	}
	if !res.Fallback || res.WithinBudget {
		t.Errorf("fallback flags = Fallback:%v WithinBudget:%v, want true/false", res.Fallback, res.WithinBudget)
	}
	if res.Width != MinWidth || res.Size <= res.Budget {
		t.Errorf("fallback result = width:%d size:%d budget:%d, want MIN_WIDTH and over budget", res.Width, res.Size, res.Budget)
	}
	assertGIFHeader(t, out)
	assertMonotonicProgress(t, progress)
	text := logs.joined()
	for _, want := range []string{
		"[GIF] ！无法压到上界 0.05 MB 以内，按最小宽度交付",
		"（超出上界 ",
		"[GIF] 完成: fallback.gif",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("fallback logs missing %q\nlogs:\n%s", want, text)
		}
	}
}

func TestCancelKillsFFmpegProcess(t *testing.T) {
	video := baseVideo(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "canceled.gif")
	marker := filepath.Join(dir, "helper-finished.marker")
	t.Setenv("GIFCONV_HELPER", "ffmpeg-sleep")
	t.Setenv("GIFCONV_HELPER_SLEEP_MS", "15000")
	t.Setenv("GIFCONV_HELPER_MARKER", marker)
	exe := selfExecutable(t)
	realTools := LocateTools(nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	starts := make(chan int, 8)
	startsCount := 0
	opts := Options{
		Quality: QualityBest,
		FFmpeg:  exe,
		FFprobe: realTools.FFprobe,
		Context: ctx,
		OnProcess: func(r *proc.Running) {
			startsCount++
			starts <- startsCount
		},
	}
	done := make(chan error, 1)
	go func() {
		_, err := ConvertToGIF(video, out, opts)
		done <- err
	}()
	// 1st OnProcess is the real ffprobe, 2nd is the fake sleeping ffmpeg.
	deadline := time.After(10 * time.Second)
	for {
		select {
		case n := <-starts:
			if n >= 2 {
				goto started
			}
		case <-deadline:
			cancel()
			t.Fatal("timed out waiting for the fake ffmpeg process to start")
		}
	}
started:
	cancel()
	select {
	case err := <-done:
		if err == nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("ConvertToGIF after cancel = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ConvertToGIF did not return promptly after cancellation")
	}
	if exists(out) {
		t.Error("canceled conversion must not publish output")
	}
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Error("fake ffmpeg ran to completion: process tree was not killed")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("output dir should be empty after cancel, got %v", entries)
	}
}

func TestCancelKillsYTDLPProcess(t *testing.T) {
	video := baseVideo(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "out.gif")
	t.Setenv("GIFCONV_HELPER", "ytdlp")
	t.Setenv("GIFCONV_FAKE_SOURCE", video)
	t.Setenv("GIFCONV_FAKE_SLEEP_MS", "15000")
	t.Setenv("GIFCONV_FAKE_TITLES", "never")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{}, 1)
	opts := Options{
		YTDLP:   selfExecutable(t),
		Context: ctx,
		OnProcess: func(r *proc.Running) {
			select {
			case started <- struct{}{}:
			default:
			}
		},
	}
	done := make(chan error, 1)
	go func() {
		_, err := RunYTDLP(opts, "-f", "b[ext=mp4]/b", "-o", filepath.Join(dir, "%(title)s.%(ext)s"), "https://example.invalid/x")
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		cancel()
		t.Fatal("timed out waiting for fake yt-dlp to start")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("RunYTDLP after cancel = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunYTDLP did not return promptly after cancellation")
	}
	time.Sleep(200 * time.Millisecond)
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("fake yt-dlp produced files despite cancel: %v", entries)
	}
	_ = out
}
