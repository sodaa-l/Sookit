package media

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"sookit/internal/proc"
)

// requireFFmpeg returns the real ffmpeg/ffprobe on PATH, or skips when the
// host has none (the integration assertions need real media binaries).
func requireFFmpeg(t *testing.T) (ffmpeg, ffprobe string) {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not found on PATH")
	}
	ffprobe, err = exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not found on PATH")
	}
	return ffmpeg, ffprobe
}

func mustRun(t *testing.T, bin string, args ...string) string {
	t.Helper()
	stdout, stderr, ex := proc.CaptureBytes(proc.Command{Path: bin, Args: args})
	if !ex.OK() {
		t.Fatalf("%s %v failed: code=%d err=%v stderr=%s", bin, args, ex.Code, ex.Err, stderr)
	}
	return string(stdout)
}

// synthAV generates a short H.264 + AAC MP4 from lavfi sources.
func synthAV(t *testing.T, ffmpeg, path string, seconds float64) {
	t.Helper()
	mustRun(t, ffmpeg,
		"-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", fmt.Sprintf("testsrc=duration=%g:size=160x120:rate=10", seconds),
		"-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=440:duration=%g", seconds),
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-preset", "ultrafast",
		"-c:a", "aac", "-b:a", "64k", "-shortest", path)
}

// ffprobeField reads one stream field, e.g. ffprobeField(..., "v:0", "stream=codec_name").
func ffprobeField(t *testing.T, ffprobe, file, stream, entry string) string {
	t.Helper()
	out := mustRun(t, ffprobe, "-v", "error", "-select_streams", stream,
		"-show_entries", entry, "-of", "default=noprint_wrappers=1:nokey=1", file)
	return strings.TrimSpace(out)
}

func TestFindBinsAndCheck(t *testing.T) {
	t.Run("no bundled and empty PATH", func(t *testing.T) {
		t.Setenv("VIDEOTOOLBOX_TOOLS_DIR", t.TempDir())
		t.Setenv("PATH", t.TempDir())
		if Check() {
			t.Fatal("Check() = true with no bundled tools and empty PATH")
		}
		bins := FindBins()
		if bins.FFmpeg != "ffmpeg" || bins.FFprobe != "ffprobe" {
			t.Fatalf("FindBins() = %+v, want bare names", bins)
		}
		if FFmpegPath() != "ffmpeg" || FFprobePath() != "ffprobe" {
			t.Fatalf("FFmpegPath/FFprobePath = %q/%q, want bare names", FFmpegPath(), FFprobePath())
		}
	})

	t.Run("PATH fallback", func(t *testing.T) {
		t.Setenv("VIDEOTOOLBOX_TOOLS_DIR", t.TempDir())
		pathDir := t.TempDir()
		for _, name := range []string{"ffmpeg.exe", "ffprobe.exe"} {
			if err := os.WriteFile(filepath.Join(pathDir, name), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("PATH", pathDir)
		if !Check() {
			t.Fatal("Check() = false with ffmpeg.exe/ffprobe.exe on PATH")
		}
		bins := FindBins()
		if filepath.Clean(bins.FFmpeg) != filepath.Clean(filepath.Join(pathDir, "ffmpeg.exe")) ||
			filepath.Clean(bins.FFprobe) != filepath.Clean(filepath.Join(pathDir, "ffprobe.exe")) {
			t.Fatalf("FindBins() = %+v, want PATH entries in %s", bins, pathDir)
		}
	})

	t.Run("bundled preferred over PATH", func(t *testing.T) {
		toolsDir := t.TempDir()
		t.Setenv("VIDEOTOOLBOX_TOOLS_DIR", toolsDir)
		bundledDir := filepath.Join(toolsDir, "ffmpeg")
		if err := os.MkdirAll(bundledDir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"ffmpeg.exe", "ffprobe.exe"} {
			if err := os.WriteFile(filepath.Join(bundledDir, name), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		pathDir := t.TempDir()
		for _, name := range []string{"ffmpeg.exe", "ffprobe.exe"} {
			if err := os.WriteFile(filepath.Join(pathDir, name), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("PATH", pathDir)
		if !Check() {
			t.Fatal("Check() = false with both bundled tools")
		}
		bins := FindBins()
		wantF := filepath.Join(bundledDir, "ffmpeg.exe")
		wantP := filepath.Join(bundledDir, "ffprobe.exe")
		if bins.FFmpeg != wantF || bins.FFprobe != wantP {
			t.Fatalf("FindBins() = %+v, want %s/%s", bins, wantF, wantP)
		}
	})

	t.Run("partial bundled", func(t *testing.T) {
		toolsDir := t.TempDir()
		t.Setenv("VIDEOTOOLBOX_TOOLS_DIR", toolsDir)
		bundledDir := filepath.Join(toolsDir, "ffmpeg")
		if err := os.MkdirAll(bundledDir, 0o755); err != nil {
			t.Fatal(err)
		}
		bundledF := filepath.Join(bundledDir, "ffmpeg.exe")
		if err := os.WriteFile(bundledF, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", t.TempDir())
		if Check() {
			t.Fatal("Check() = true when only ffmpeg.exe is bundled and PATH is empty")
		}
		bins := FindBins()
		if bins.FFmpeg != bundledF || bins.FFprobe != "ffprobe" {
			t.Fatalf("FindBins() = %+v, want bundled ffmpeg and bare ffprobe", bins)
		}
	})
}

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		seconds float64
		want    string
	}{
		{0, "00:00:00"},
		{1.9, "00:00:01"},
		{59.99, "00:00:59"},
		{60, "00:01:00"},
		{3599.5, "00:59:59"},
		{3600, "01:00:00"},
		{3661.9, "01:01:01"},
		{90061, "25:01:01"},
		{360000, "100:00:00"},
	}
	for _, tc := range cases {
		if got := FormatDuration(tc.seconds); got != tc.want {
			t.Errorf("FormatDuration(%v) = %q, want %q", tc.seconds, got, tc.want)
		}
	}
}

func TestFormatFilesize(t *testing.T) {
	cases := []struct {
		bytes int64
		want  string
	}{
		{0, ""},
		{1, "1.0B"},
		{512, "512.0B"},
		{1023, "1023.0B"},
		{1024, "1.0KB"},
		{1536, "1.5KB"},
		{1024*1024 - 1, "1024.0KB"},
		{1024 * 1024, "1.0MB"},
		{1024 * 1024 * 1024, "1.0GB"},
		{1024 * 1024 * 1024 * 1024, "1.0TB"},
		{1024 * 1024 * 1024 * 1024 * 1024, "1024.0TB"},
	}
	for _, tc := range cases {
		if got := FormatFilesize(tc.bytes); got != tc.want {
			t.Errorf("FormatFilesize(%d) = %q, want %q", tc.bytes, got, tc.want)
		}
	}
}

func TestParseFFmpegVersion(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"gyan build", "ffmpeg version 8.1.1-full_build-www.gyan.dev Copyright (c) 2000-2026 the FFmpeg developers", "8.1.1-full_build-www.gyan.dev"},
		{"case insensitive multiline", "noise\nFFMPEG Version 7.0.2 Copyright\nbuilt with gcc", "7.0.2"},
		{"stderr merged", "WARNING: something\nffmpeg version 6.1.1 Copyright\n", "6.1.1"},
		{"missing", "ffprobe version 6.1.1", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseFFmpegVersion(tc.text); got != tc.want {
				t.Errorf("ParseFFmpegVersion(%q) = %q, want %q", tc.text, got, tc.want)
			}
		})
	}
}

func TestFFmpegVersion(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	ver, err := FFmpegVersion(ffmpeg)
	if err != nil {
		t.Fatalf("FFmpegVersion(real): %v", err)
	}
	if ver == "" || regexp.MustCompile(`\s`).MatchString(ver) {
		t.Fatalf("FFmpegVersion(real) = %q, want single token", ver)
	}
	if _, err := FFmpegVersion("sookit-no-such-ffmpeg"); err == nil || !strings.Contains(err.Error(), "ffmpeg 执行失败") {
		t.Fatalf("FFmpegVersion(missing) err = %v, want ffmpeg 执行失败", err)
	}
}

func TestPythonFloatString(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{5.0, "5.0"},
		{3.0, "3.0"},
		{0.6, "0.6"},
		{0.30000000000000004, "0.30000000000000004"},
		{1.25, "1.25"},
		{math.NaN(), "nan"},
		{math.Inf(1), "inf"},
	}
	for _, tc := range cases {
		if got := pythonFloatString(tc.in); got != tc.want {
			t.Errorf("pythonFloatString(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestProbeDurationAndVideoDuration(t *testing.T) {
	ffmpeg, ffprobe := requireFFmpeg(t)
	t.Setenv("VIDEOTOOLBOX_TOOLS_DIR", t.TempDir())
	dir := filepath.Join(t.TempDir(), "媒体 目录 with space")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(dir, "测试 视频.mp4")
	synthAV(t, ffmpeg, video, 2)

	d, err := ProbeDuration(ffprobe, video)
	if err != nil {
		t.Fatalf("ProbeDuration: %v", err)
	}
	if math.Abs(d-2.0) > 0.3 {
		t.Fatalf("ProbeDuration = %v, want about 2.0", d)
	}
	dDefault, err := ProbeDuration("", video)
	if err != nil || math.Abs(dDefault-d) > 1e-6 {
		t.Fatalf("ProbeDuration(empty bin) = %v, %v; want %v", dDefault, err, d)
	}
	called := false
	vd, ok := VideoDuration(video, func(string) { called = true })
	if !ok || math.Abs(vd-2.0) > 0.3 {
		t.Fatalf("VideoDuration = %v, %v", vd, ok)
	}
	if called {
		t.Fatal("VideoDuration logged on success")
	}
	if vd, ok := VideoDuration(video, nil); !ok || math.Abs(vd-2.0) > 0.3 {
		t.Fatalf("VideoDuration(nil log) = %v, %v", vd, ok)
	}

	missing := filepath.Join(dir, "不存在.mp4")
	if _, err := ProbeDuration(ffprobe, missing); err == nil || !strings.Contains(err.Error(), "ffprobe 执行失败") {
		t.Fatalf("ProbeDuration(missing) err = %v", err)
	}
	var logged string
	vd, ok = VideoDuration(missing, func(s string) { logged = s })
	if ok || vd != 0 {
		t.Fatalf("VideoDuration(missing) = %v, %v; want 0, false", vd, ok)
	}
	if !strings.HasPrefix(logged, "获取视频时长失败: ") {
		t.Fatalf("VideoDuration(missing) log = %q", logged)
	}
	if _, err := ProbeDuration(filepath.Join(dir, "no-ffprobe.exe"), video); err == nil || !strings.Contains(err.Error(), "ffprobe 执行失败") {
		t.Fatalf("ProbeDuration(bad binary) err = %v", err)
	}
}
