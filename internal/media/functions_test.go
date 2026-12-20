package media

import (
	"bytes"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"sookit/internal/proc"
)

func tempFilesWithSuffix(t *testing.T, dir, suffix string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", dir, err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasSuffix(strings.ToLower(e.Name()), suffix) {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func makeMediaFixtures(t *testing.T) (dir, video, subtitle, audio string) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "媒体 目录 with space")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	video = filepath.Join(dir, "测试 视频.mp4")
	subtitle = filepath.Join(dir, "字幕 文件.srt")
	audio = filepath.Join(dir, "新 音轨.wav")
	for _, f := range []string{video, subtitle, audio} {
		if err := os.WriteFile(f, []byte("placeholder"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir, video, subtitle, audio
}

func TestBurnSubtitlesCommandArgs(t *testing.T) {
	_, video, subtitle, _ := makeMediaFixtures(t)
	cases := []struct {
		name    string
		encoder string
		codec   []string
	}{
		{"default software", "", []string{"-c:v", "libx265", "-preset", "slow", "-crf", "18"}},
		{"explicit software", "software", []string{"-c:v", "libx265", "-preset", "slow", "-crf", "18"}},
		{"nvenc branch", "hardware", []string{"-c:v", "h264_nvenc", "-preset", "p6", "-tune", "ll", "-cq", "23"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin, reports := useHelper(t)
			tmpDir := t.TempDir()
			t.Setenv("TMP", tmpDir)
			t.Setenv("TEMP", tmpDir)
			output := filepath.Join(filepath.Dir(video), tc.name+" 输出.mkv")
			onProc := 0
			err := BurnSubtitles(BurnOptions{
				Video: video, Subtitle: subtitle, Output: output, Encoder: tc.encoder, FFmpeg: bin,
				Callbacks: Callbacks{OnProcess: func(*proc.Running) { onProc++ }},
			})
			if err != nil {
				t.Fatalf("BurnSubtitles: %v", err)
			}
			if onProc != 1 {
				t.Fatalf("OnProcess calls = %d, want 1", onProc)
			}
			rs := reports()
			if len(rs) != 1 {
				t.Fatalf("helper invocations = %d, want 1", len(rs))
			}
			rec := rs[0]
			if len(rec.Args) < 5 || rec.Args[0] != "-i" || rec.Args[1] != video || rec.Args[2] != "-filter_script:v" {
				t.Fatalf("unexpected argv prefix: %#v", rec.Args)
			}
			filterPath := rec.Args[3]
			if !strings.HasSuffix(strings.ToLower(filterPath), ".ff") || !filepath.IsAbs(filterPath) {
				t.Fatalf("filter script path = %q, want absolute .ff", filterPath)
			}
			wantArgs := append([]string{"-i", video, "-filter_script:v", filterPath}, tc.codec...)
			wantArgs = append(wantArgs, "-c:a", "copy", output)
			if !reflect.DeepEqual(rec.Args, wantArgs) {
				t.Fatalf("argv = %#v\nwant   %#v", rec.Args, wantArgs)
			}
			if !strings.EqualFold(filepath.Clean(rec.Dir), filepath.Clean(filepath.Dir(subtitle))) {
				t.Fatalf("ffmpeg cwd = %q, want subtitle dir %q", rec.Dir, filepath.Dir(subtitle))
			}
			if want := "subtitles=" + filepath.Base(subtitle); rec.FilterContent != want {
				t.Fatalf("filter script content = %q, want %q", rec.FilterContent, want)
			}
			if _, err := os.Stat(filterPath); !os.IsNotExist(err) {
				t.Fatalf("filter script %s was not removed (err=%v)", filterPath, err)
			}
			if leftover := tempFilesWithSuffix(t, tmpDir, ".ff"); len(leftover) != 0 {
				t.Fatalf("leftover .ff files: %v", leftover)
			}
		})
	}
}

func TestBurnSubtitlesIntegration(t *testing.T) {
	ffmpeg, ffprobe := requireFFmpeg(t)
	t.Setenv("VIDEOTOOLBOX_TOOLS_DIR", t.TempDir())
	dir := filepath.Join(t.TempDir(), "媒体 目录 with space")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(dir, "测试 视频.mp4")
	synthAV(t, ffmpeg, video, 1.0)
	sub := filepath.Join(dir, "字幕 文件.srt")
	srt := "1\n00:00:00,000 --> 00:00:00,900\n你好 字幕 test\n"
	if err := os.WriteFile(sub, []byte(srt), 0o644); err != nil {
		t.Fatal(err)
	}
	tmpDir := filepath.Join(t.TempDir(), "滤镜 临时")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMP", tmpDir)
	t.Setenv("TEMP", tmpDir)
	out := filepath.Join(dir, "烧录 输出.mkv")
	var logs []string
	procSeen := false
	err := BurnSubtitles(BurnOptions{
		Video: video, Subtitle: sub, Output: out, Encoder: "software",
		Callbacks: Callbacks{
			Log:       func(s string) { logs = append(logs, s) },
			OnProcess: func(r *proc.Running) { procSeen = r != nil && r.PID() > 0 },
		},
	})
	if err != nil {
		t.Fatalf("BurnSubtitles: %v", err)
	}
	if !procSeen {
		t.Fatal("OnProcess did not receive a started process")
	}
	if len(logs) == 0 {
		t.Fatal("no ffmpeg output forwarded to Log")
	}
	st, err := os.Stat(out)
	if err != nil || st.Size() == 0 {
		t.Fatalf("output %s missing/empty: %v", out, err)
	}
	if got := ffprobeField(t, ffprobe, out, "v:0", "stream=codec_name"); got != "hevc" {
		t.Fatalf("video codec = %q, want hevc (libx265)", got)
	}
	if got := ffprobeField(t, ffprobe, out, "a:0", "stream=codec_name"); got != "aac" {
		t.Fatalf("audio codec = %q, want copied aac", got)
	}
	d, err := ProbeDuration(ffprobe, out)
	if err != nil || math.Abs(d-1.0) > 0.4 {
		t.Fatalf("output duration = %v, %v; want about 1.0", d, err)
	}
	if leftover := tempFilesWithSuffix(t, tmpDir, ".ff"); len(leftover) != 0 {
		t.Fatalf("leftover filter scripts: %v", leftover)
	}

	// Failure path: ffmpeg exits non-zero; error text must be wrapped and the
	// temporary filter script must still be cleaned up.
	var failLogs []string
	err = BurnSubtitles(BurnOptions{
		Video: filepath.Join(dir, "不存在 视频.mp4"), Subtitle: sub, Output: filepath.Join(dir, "失败.mkv"),
		Callbacks: Callbacks{Log: func(s string) { failLogs = append(failLogs, s) }},
	})
	if err == nil || !strings.Contains(err.Error(), "ffmpeg 执行失败") {
		t.Fatalf("BurnSubtitles(missing input) err = %v", err)
	}
	if len(failLogs) == 0 {
		t.Fatal("failing ffmpeg output was not forwarded to Log")
	}
	if leftover := tempFilesWithSuffix(t, tmpDir, ".ff"); len(leftover) != 0 {
		t.Fatalf("leftover filter scripts after failure: %v", leftover)
	}
}

func TestReplaceAudioCommandArgs(t *testing.T) {
	t.Run("direct mode", func(t *testing.T) {
		_, video, _, audio := makeMediaFixtures(t)
		bin, reports := useHelper(t)
		output := filepath.Join(filepath.Dir(video), "替换 输出.mkv")
		onProc := 0
		err := ReplaceAudio(ReplaceAudioOptions{
			Video: video, Audio: audio, Output: output, Mode: "direct", FFmpeg: bin,
			Callbacks: Callbacks{OnProcess: func(*proc.Running) { onProc++ }},
		})
		if err != nil {
			t.Fatalf("ReplaceAudio(direct): %v", err)
		}
		rs := reports()
		want := []string{
			"-y", "-i", video, "-i", audio,
			"-c:v", "copy", "-c:a", "copy",
			"-map", "0:v:0", "-map", "1:a:0", "-shortest", output,
		}
		if len(rs) != 1 || !reflect.DeepEqual(rs[0].Args, want) {
			t.Fatalf("helper reports = %+v, want args %#v", rs, want)
		}
		if onProc != 1 {
			t.Fatalf("OnProcess calls = %d, want 1", onProc)
		}
	})

	t.Run("empty mode defaults to direct", func(t *testing.T) {
		_, video, _, audio := makeMediaFixtures(t)
		bin, reports := useHelper(t)
		output := filepath.Join(filepath.Dir(video), "默认 输出.mkv")
		err := ReplaceAudio(ReplaceAudioOptions{Video: video, Audio: audio, Output: output, FFmpeg: bin})
		if err != nil {
			t.Fatalf("ReplaceAudio(default): %v", err)
		}
		rs := reports()
		if len(rs) != 1 {
			t.Fatalf("helper invocations = %d, want 1 (no transcode pass)", len(rs))
		}
		if len(rs[0].Args) != 15 || rs[0].Args[2] != video || rs[0].Args[4] != audio || rs[0].Args[5] != "-c:v" {
			t.Fatalf("unexpected args: %#v", rs[0].Args)
		}
	})

	t.Run("transcode mode two passes and cleanup", func(t *testing.T) {
		_, video, _, audio := makeMediaFixtures(t)
		bin, reports := useHelper(t)
		tmpDir := t.TempDir()
		t.Setenv("TMP", tmpDir)
		t.Setenv("TEMP", tmpDir)
		output := filepath.Join(filepath.Dir(video), "转码 输出.mkv")
		onProc := 0
		err := ReplaceAudio(ReplaceAudioOptions{
			Video: video, Audio: audio, Output: output, Mode: "transcode", FFmpeg: bin,
			Callbacks: Callbacks{OnProcess: func(*proc.Running) { onProc++ }},
		})
		if err != nil {
			t.Fatalf("ReplaceAudio(transcode): %v", err)
		}
		rs := reports()
		if len(rs) != 2 {
			t.Fatalf("helper invocations = %d, want 2", len(rs))
		}
		first := rs[0].Args
		if len(first) != 10 {
			t.Fatalf("first pass args = %#v", first)
		}
		temp := first[9]
		wantFirst := []string{
			"-i", audio, "-c:a", "flac", "-ar", "48000", "-sample_fmt", "s32", "-y", temp,
		}
		if !reflect.DeepEqual(first, wantFirst) {
			t.Fatalf("first pass = %#v\nwant        %#v", first, wantFirst)
		}
		if !strings.HasSuffix(strings.ToLower(temp), ".flac") || !filepath.IsAbs(temp) {
			t.Fatalf("temp flac path = %q", temp)
		}
		if !strings.EqualFold(filepath.Clean(filepath.Dir(temp)), filepath.Clean(tmpDir)) {
			t.Fatalf("temp flac dir = %q, want %q", filepath.Dir(temp), tmpDir)
		}
		wantSecond := []string{
			"-y", "-i", video, "-i", temp,
			"-c:v", "copy", "-c:a", "copy",
			"-map", "0:v:0", "-map", "1:a:0", "-shortest", output,
		}
		if !reflect.DeepEqual(rs[1].Args, wantSecond) {
			t.Fatalf("second pass = %#v\nwant         %#v", rs[1].Args, wantSecond)
		}
		if _, err := os.Stat(temp); !os.IsNotExist(err) {
			t.Fatalf("temp flac %s was not removed (err=%v)", temp, err)
		}
		if leftover := tempFilesWithSuffix(t, tmpDir, ".flac"); len(leftover) != 0 {
			t.Fatalf("leftover .flac files: %v", leftover)
		}
		if onProc != 2 {
			t.Fatalf("OnProcess calls = %d, want 2", onProc)
		}
	})

	t.Run("transcode failure cleans temp file", func(t *testing.T) {
		_, video, _, audio := makeMediaFixtures(t)
		bin, reports := useHelper(t)
		t.Setenv("SOOKIT_MEDIA_TEST_EXIT", "1")
		tmpDir := t.TempDir()
		t.Setenv("TMP", tmpDir)
		t.Setenv("TEMP", tmpDir)
		output := filepath.Join(filepath.Dir(video), "失败 输出.mkv")
		err := ReplaceAudio(ReplaceAudioOptions{Video: video, Audio: audio, Output: output, Mode: "transcode", FFmpeg: bin})
		if err == nil || !strings.Contains(err.Error(), "ffmpeg 执行失败") || !strings.Contains(err.Error(), "退出码 1") {
			t.Fatalf("ReplaceAudio(failing transcode) err = %v", err)
		}
		rs := reports()
		if len(rs) != 1 {
			t.Fatalf("helper invocations = %d, want 1 (second pass must not run)", len(rs))
		}
		temp := rs[0].Args[len(rs[0].Args)-1]
		if _, err := os.Stat(temp); !os.IsNotExist(err) {
			t.Fatalf("temp flac %s leaked after failure (err=%v)", temp, err)
		}
		if leftover := tempFilesWithSuffix(t, tmpDir, ".flac"); len(leftover) != 0 {
			t.Fatalf("leftover .flac files after failure: %v", leftover)
		}
	})
}

func TestReplaceAudioIntegration(t *testing.T) {
	ffmpeg, ffprobe := requireFFmpeg(t)
	t.Setenv("VIDEOTOOLBOX_TOOLS_DIR", t.TempDir())
	base := filepath.Join(t.TempDir(), "媒体 目录 with space")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(base, "测试 视频.mp4")
	synthAV(t, ffmpeg, video, 2.0)
	wav := filepath.Join(base, "新 音轨.wav")
	mustRun(t, ffmpeg,
		"-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "sine=frequency=880:duration=2",
		"-c:a", "pcm_s16le", wav)
	tmpDir := filepath.Join(t.TempDir(), "转码 临时")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMP", tmpDir)
	t.Setenv("TEMP", tmpDir)

	directOut := filepath.Join(base, "直接 替换.mkv")
	onProc := 0
	err := ReplaceAudio(ReplaceAudioOptions{
		Video: video, Audio: wav, Output: directOut, Mode: "direct",
		Callbacks: Callbacks{OnProcess: func(*proc.Running) { onProc++ }},
	})
	if err != nil {
		t.Fatalf("ReplaceAudio(direct): %v", err)
	}
	if onProc != 1 {
		t.Fatalf("direct OnProcess calls = %d, want 1", onProc)
	}
	if got := ffprobeField(t, ffprobe, directOut, "v:0", "stream=codec_name"); got != "h264" {
		t.Fatalf("direct output video codec = %q, want h264", got)
	}
	if got := ffprobeField(t, ffprobe, directOut, "a:0", "stream=codec_name"); got != "pcm_s16le" {
		t.Fatalf("direct output audio codec = %q, want pcm_s16le", got)
	}
	if d, err := ProbeDuration(ffprobe, directOut); err != nil || math.Abs(d-2.0) > 0.4 {
		t.Fatalf("direct output duration = %v, %v; want about 2.0", d, err)
	}

	transOut := filepath.Join(base, "转码 替换.mkv")
	onProc = 0
	err = ReplaceAudio(ReplaceAudioOptions{
		Video: video, Audio: wav, Output: transOut, Mode: "transcode",
		Callbacks: Callbacks{OnProcess: func(*proc.Running) { onProc++ }},
	})
	if err != nil {
		t.Fatalf("ReplaceAudio(transcode): %v", err)
	}
	if onProc != 2 {
		t.Fatalf("transcode OnProcess calls = %d, want 2", onProc)
	}
	if got := ffprobeField(t, ffprobe, transOut, "v:0", "stream=codec_name"); got != "h264" {
		t.Fatalf("transcoded output video codec = %q, want h264", got)
	}
	if got := ffprobeField(t, ffprobe, transOut, "a:0", "stream=codec_name"); got != "flac" {
		t.Fatalf("transcoded output audio codec = %q, want flac", got)
	}
	if got := ffprobeField(t, ffprobe, transOut, "a:0", "stream=sample_rate"); got != "48000" {
		t.Fatalf("transcoded output sample rate = %q, want 48000", got)
	}
	if got := ffprobeField(t, ffprobe, transOut, "a:0", "stream=sample_fmt"); got != "s32" {
		t.Fatalf("transcoded output sample fmt = %q, want s32", got)
	}
	if d, err := ProbeDuration(ffprobe, transOut); err != nil || math.Abs(d-2.0) > 0.4 {
		t.Fatalf("transcoded output duration = %v, %v; want about 2.0", d, err)
	}
	if leftover := tempFilesWithSuffix(t, tmpDir, ".flac"); len(leftover) != 0 {
		t.Fatalf("leftover .flac files: %v", leftover)
	}

	// Failure paths: missing input fails, and a failing transcode pass leaves
	// no temporary FLAC behind.
	err = ReplaceAudio(ReplaceAudioOptions{
		Video: filepath.Join(base, "不存在 视频.mp4"), Audio: wav, Output: filepath.Join(base, "失败直接.mkv"), Mode: "direct",
	})
	if err == nil || !strings.Contains(err.Error(), "ffmpeg 执行失败") {
		t.Fatalf("ReplaceAudio(direct missing video) err = %v", err)
	}
	err = ReplaceAudio(ReplaceAudioOptions{
		Video: video, Audio: filepath.Join(base, "不存在 音频.wav"), Output: filepath.Join(base, "失败转码.mkv"), Mode: "transcode",
	})
	if err == nil || !strings.Contains(err.Error(), "ffmpeg 执行失败") {
		t.Fatalf("ReplaceAudio(transcode missing audio) err = %v", err)
	}
	if leftover := tempFilesWithSuffix(t, tmpDir, ".flac"); len(leftover) != 0 {
		t.Fatalf("leftover .flac files after failure: %v", leftover)
	}
}

func TestExtractAudioCommandArgs(t *testing.T) {
	_, video, _, _ := makeMediaFixtures(t)
	bin, reports := useHelper(t)
	output := filepath.Join(filepath.Dir(video), "提取 音频.m4a")
	onProc := 0
	err := ExtractAudio(ExtractAudioOptions{
		Video: video, Output: output, FFmpeg: bin,
		Callbacks: Callbacks{OnProcess: func(*proc.Running) { onProc++ }},
	})
	if err != nil {
		t.Fatalf("ExtractAudio: %v", err)
	}
	rs := reports()
	want := []string{"-y", "-i", video, "-vn", "-acodec", "copy", output}
	if len(rs) != 1 || !reflect.DeepEqual(rs[0].Args, want) {
		t.Fatalf("helper reports = %+v, want args %#v", rs, want)
	}
	if onProc != 1 {
		t.Fatalf("OnProcess calls = %d, want 1", onProc)
	}
}

func TestExtractAudioIntegration(t *testing.T) {
	ffmpeg, ffprobe := requireFFmpeg(t)
	t.Setenv("VIDEOTOOLBOX_TOOLS_DIR", t.TempDir())
	base := filepath.Join(t.TempDir(), "媒体 目录 with space")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(base, "测试 视频.mp4")
	synthAV(t, ffmpeg, video, 2.0)
	out := filepath.Join(base, "提取 音频.m4a")
	var logs []string
	procSeen := false
	err := ExtractAudio(ExtractAudioOptions{
		Video: video, Output: out,
		Callbacks: Callbacks{
			Log:       func(s string) { logs = append(logs, s) },
			OnProcess: func(r *proc.Running) { procSeen = r != nil && r.PID() > 0 },
		},
	})
	if err != nil {
		t.Fatalf("ExtractAudio: %v", err)
	}
	if !procSeen || len(logs) == 0 {
		t.Fatalf("callbacks not invoked: procSeen=%v logs=%d", procSeen, len(logs))
	}
	if got := ffprobeField(t, ffprobe, out, "a:0", "stream=codec_name"); got != "aac" {
		t.Fatalf("extracted audio codec = %q, want aac (stream copy)", got)
	}
	if got := ffprobeField(t, ffprobe, out, "v:0", "stream=codec_name"); got != "" {
		t.Fatalf("extracted audio unexpectedly has video stream: %q", got)
	}
	if d, err := ProbeDuration(ffprobe, out); err != nil || math.Abs(d-2.0) > 0.4 {
		t.Fatalf("extracted duration = %v, %v; want about 2.0", d, err)
	}

	err = ExtractAudio(ExtractAudioOptions{Video: filepath.Join(base, "不存在 视频.mp4"), Output: filepath.Join(base, "失败.m4a")})
	if err == nil || !strings.Contains(err.Error(), "ffmpeg 执行失败") {
		t.Fatalf("ExtractAudio(missing input) err = %v", err)
	}
}

func TestExtractFrameIntegration(t *testing.T) {
	ffmpeg, ffprobe := requireFFmpeg(t)
	t.Setenv("VIDEOTOOLBOX_TOOLS_DIR", t.TempDir())
	base := filepath.Join(t.TempDir(), "媒体 目录 with space")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(base, "测试 视频.mp4")
	synthAV(t, ffmpeg, video, 2.0)

	data, err := ExtractVideoFrame(video)
	if err != nil {
		t.Fatalf("ExtractVideoFrame: %v", err)
	}
	if len(data) < 500 || !bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) || !bytes.HasSuffix(data, []byte{0xFF, 0xD9}) {
		t.Fatalf("frame is not a complete JPEG (%d bytes, prefix=%x suffix=%x)", len(data), data[:min(3, len(data))], data[max(0, len(data)-2):])
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("jpeg.DecodeConfig: %v", err)
	}
	if cfg.Width != 160 || cfg.Height != 120 {
		t.Fatalf("frame is %dx%d, want 160x120", cfg.Width, cfg.Height)
	}

	data2, err := ExtractFrame(FrameOptions{Video: video, FFmpeg: ffmpeg, FFprobe: ffprobe})
	if err != nil {
		t.Fatalf("ExtractFrame(explicit bins): %v", err)
	}
	if cfg2, err := jpeg.DecodeConfig(bytes.NewReader(data2)); err != nil || cfg2.Width != 160 || cfg2.Height != 120 {
		t.Fatalf("explicit-bin frame invalid: cfg=%+v err=%v", cfg2, err)
	}

	// Seek selection: 30% of a positive probed duration, otherwise 5.0.
	if got := seekForFrame(ffprobe, filepath.Join(base, "不存在.mp4")); got != 5.0 {
		t.Fatalf("seekForFrame(missing) = %v, want 5.0", got)
	}
	if got := seekForFrame(ffprobe, video); math.Abs(got-0.6) > 0.15 {
		t.Fatalf("seekForFrame(2s video) = %v, want about 0.6", got)
	}

	// Failure paths return nil bytes plus an error.
	if d, err := ExtractVideoFrame(filepath.Join(base, "不存在.mp4")); err == nil || d != nil || !strings.Contains(err.Error(), "ffmpeg 执行失败") {
		t.Fatalf("ExtractVideoFrame(missing) = %v, %v", d, err)
	}
	if d, err := ExtractFrame(FrameOptions{Video: video, FFmpeg: "sookit-no-such-ffmpeg", FFprobe: ffprobe}); err == nil || d != nil || !strings.Contains(err.Error(), "ffmpeg 执行失败") {
		t.Fatalf("ExtractFrame(bad bin) = %v, %v", d, err)
	}
}

func TestExtractFrameCommandArgs(t *testing.T) {
	ffmpeg, ffprobe := requireFFmpeg(t)
	base := t.TempDir()
	video := filepath.Join(base, "媒体 视频.mp4")
	synthAV(t, ffmpeg, video, 2.0)
	bin, reports := useHelper(t)
	data, err := ExtractFrame(FrameOptions{Video: video, FFmpeg: bin, FFprobe: ffprobe})
	if err == nil || data != nil || !strings.Contains(err.Error(), "未输出画面数据") {
		t.Fatalf("ExtractFrame(helper with empty stdout) = %v, %v; want 未输出画面数据", data, err)
	}
	rs := reports()
	if len(rs) != 1 {
		t.Fatalf("helper invocations = %d, want 1", len(rs))
	}
	seek := seekForFrame(ffprobe, video)
	want := []string{
		"-ss", pythonFloatString(seek),
		"-i", video,
		"-vframes", "1",
		"-q:v", "2",
		"-f", "image2pipe",
		"-v", "error",
		"-",
	}
	if !reflect.DeepEqual(rs[0].Args, want) {
		t.Fatalf("frame argv = %#v\nwant         %#v", rs[0].Args, want)
	}
}
