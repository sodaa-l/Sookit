package download

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"sookit/internal/proc"
)

func TestDownloadVideoCommandOrderAndConditions(t *testing.T) {
	t.Run("full_legacy_order", func(t *testing.T) {
		tools := setupFakeYTDLP(t)
		ytdlpDir := filepath.Join(tools, "yt-dlp")
		deno := writeTestFile(t, filepath.Join(ytdlpDir, exeName("deno")), "deno")
		ffmpegDir := filepath.Join(tools, "ffmpeg")
		writeTestFile(t, filepath.Join(ffmpegDir, exeName("ffmpeg")), "ffmpeg")
		writeTestFile(t, filepath.Join(ffmpegDir, exeName("ffprobe")), "ffprobe")
		aria2c := writeTestFile(t, filepath.Join(tools, "aria2c", exeName("aria2c")), "aria2c")
		exe := filepath.Join(ytdlpDir, exeName("yt-dlp"))

		base := t.TempDir()
		outDir := filepath.Join(base, "输出 目录", "视频")
		workspace := filepath.Join(base, "临时 工作区", "任务 1")
		if err := os.MkdirAll(workspace, 0o755); err != nil {
			t.Fatal(err)
		}
		argsFile := newArgsFile(t)
		setScenario(t, fakeScenario{ArgsFile: argsFile})
		var logs, lines []string
		procCalls, gotPID := 0, 0
		res, err := DownloadVideo(Options{
			URL:                 "https://example.test/watch?v=abc",
			FormatSpec:          "137+140",
			OutputDir:           outDir,
			Workspace:           workspace,
			RemoteComponents:    true,
			ConcurrentFragments: 8,
			UseAria2c:           true,
			Aria2cConnections:   16,
			ExtraArgs:           []string{"--playlist-items", "1,2"},
			Log:                 func(s string) { logs = append(logs, s) },
			OnLine:              func(s string) { lines = append(lines, s) },
			OnProcess: func(r *proc.Running) {
				procCalls++
				gotPID = r.PID()
			},
		})
		if err != nil {
			t.Fatalf("DownloadVideo: %v", err)
		}
		if res.Files == nil || len(res.Files) != 0 {
			t.Fatalf("Files = %#v, want empty non-nil", res.Files)
		}
		if procCalls != 1 || gotPID <= 0 {
			t.Fatalf("OnProcess calls=%d pid=%d", procCalls, gotPID)
		}
		if len(lines) != 0 {
			t.Fatalf("OnLine = %v, want none", lines)
		}
		got := readArgsFile(t, argsFile)
		wantPrefix := []string{
			"-v", "--encoding", "utf-8",
			"--js-runtimes", "deno:" + deno, "--ffmpeg-location", ffmpegDir,
			"-f", "137+140", "-o", filepath.Join(workspace, "%(title)s.%(ext)s"),
			"--newline", "--no-overwrites", "--no-check-formats",
			"-N", "8", "--playlist-items", "1,2", "https://example.test/watch?v=abc",
			"--downloader", aria2c, "--downloader-args", "aria2c:-x 16 -s 16",
			"--remote-components", "ejs:github",
			"--print-to-file", "after_move:filepath",
		}
		if len(got) != len(wantPrefix)+1 {
			t.Fatalf("argv length = %d, want %d\nargv: %q", len(got), len(wantPrefix)+1, got)
		}
		for i, w := range wantPrefix {
			if got[i] != w {
				t.Fatalf("argv[%d] = %q, want %q\nargv: %q", i, got[i], w, got)
			}
		}
		tmpList := got[len(wantPrefix)]
		if !strings.HasSuffix(tmpList, ".ytdlp_path") {
			t.Fatalf("print-to-file target = %q, want *.ytdlp_path", tmpList)
		}
		if _, err := os.Stat(tmpList); !os.IsNotExist(err) {
			t.Fatalf("temp print file %q still exists (err=%v)", tmpList, err)
		}

		wantDisplay := strings.Join([]string{
			exe, "--js-runtimes", "deno:" + deno, "--ffmpeg-location", ffmpegDir,
			"-f", "137+140", "-o", filepath.Join(workspace, "%(title)s.%(ext)s"),
			"--newline", "--no-overwrites", "--no-check-formats",
			"-N", "8", "--playlist-items", "1,2", "https://example.test/watch?v=abc",
			"--downloader", aria2c, "--downloader-args", "aria2c:-x 16 -s 16",
			"--remote-components", "ejs:github",
		}, " ")
		if len(logs) != 2 {
			t.Fatalf("logs = %q, want aria2c notice + 运行 line", logs)
		}
		if logs[0] != "使用 aria2c 下载（项目内置），连接数: 16" {
			t.Fatalf("logs[0] = %q", logs[0])
		}
		if logs[1] != "运行: "+wantDisplay {
			t.Fatalf("run log = %q\nwant    = %q", logs[1], "运行: "+wantDisplay)
		}
	})

	t.Run("minimal_no_aria2c_quiet", func(t *testing.T) {
		setupFakeYTDLP(t)
		outDir := filepath.Join(t.TempDir(), "plain out")
		argsFile := newArgsFile(t)
		setScenario(t, fakeScenario{ArgsFile: argsFile})
		res, err := DownloadVideo(Options{
			URL:                 "https://example.test/v",
			FormatSpec:          "best",
			OutputDir:           outDir,
			UseAria2c:           true,
			Aria2cConnections:   16,
			ConcurrentFragments: 1,
		})
		if err != nil {
			t.Fatalf("DownloadVideo: %v", err)
		}
		if len(res.Files) != 0 {
			t.Fatalf("Files = %v, want none", res.Files)
		}
		got := readArgsFile(t, argsFile)
		wantPrefix := []string{
			"-v", "--encoding", "utf-8",
			"-f", "best", "-o", filepath.Join(outDir, "%(title)s.%(ext)s"),
			"--newline", "--no-overwrites", "--no-check-formats",
			"https://example.test/v", "-q",
			"--print-to-file", "after_move:filepath",
		}
		if len(got) != len(wantPrefix)+1 {
			t.Fatalf("argv length = %d, want %d\nargv: %q", len(got), len(wantPrefix)+1, got)
		}
		for i, w := range wantPrefix {
			if got[i] != w {
				t.Fatalf("argv[%d] = %q, want %q\nargv: %q", i, got[i], w, got)
			}
		}
		for _, forbidden := range []string{"--downloader", "--downloader-args", "-N", "--remote-components", "--js-runtimes", "--ffmpeg-location"} {
			if hasLine(got, forbidden) || hasPrefixLine(got, forbidden+"=") {
				t.Fatalf("unexpected %q in argv %q", forbidden, got)
			}
		}
	})

	t.Run("aria2c_missing_warns_with_log", func(t *testing.T) {
		setupFakeYTDLP(t)
		outDir := filepath.Join(t.TempDir(), "out")
		argsFile := newArgsFile(t)
		setScenario(t, fakeScenario{ArgsFile: argsFile})
		var logs []string
		_, err := DownloadVideo(Options{
			URL:                 "https://example.test/v",
			FormatSpec:          "best",
			OutputDir:           outDir,
			UseAria2c:           true,
			Aria2cConnections:   16,
			ConcurrentFragments: 8,
			Log:                 func(s string) { logs = append(logs, s) },
		})
		if err != nil {
			t.Fatalf("DownloadVideo: %v", err)
		}
		got := readArgsFile(t, argsFile)
		wantPrefix := []string{
			"-v", "--encoding", "utf-8",
			"-f", "best", "-o", filepath.Join(outDir, "%(title)s.%(ext)s"),
			"--newline", "--no-overwrites", "--no-check-formats", "-N", "8",
			"https://example.test/v", "--print-to-file", "after_move:filepath",
		}
		if len(got) != len(wantPrefix)+1 {
			t.Fatalf("argv length = %d, want %d\nargv: %q", len(got), len(wantPrefix)+1, got)
		}
		for i, w := range wantPrefix {
			if got[i] != w {
				t.Fatalf("argv[%d] = %q, want %q\nargv: %q", i, got[i], w, got)
			}
		}
		if hasLine(got, "-q") {
			t.Fatalf("argv unexpectedly quiet with Log set: %q", got)
		}
		if len(logs) != 2 || logs[0] != "警告: aria2c.exe 不存在，使用默认下载器" {
			t.Fatalf("logs = %q", logs)
		}
		if !strings.HasPrefix(logs[1], "运行: ") || strings.Contains(logs[1], "--downloader") {
			t.Fatalf("run log = %q", logs[1])
		}
	})

	t.Run("disabled_aria2c_zero_fragments_oneline_only_not_quiet", func(t *testing.T) {
		tools := setupFakeYTDLP(t)
		if _, err := os.Stat(filepath.Join(tools, "aria2c", exeName("aria2c"))); err == nil {
			t.Fatal("test setup: aria2c must not exist yet")
		}
		writeTestFile(t, filepath.Join(tools, "aria2c", exeName("aria2c")), "aria2c")
		outDir := filepath.Join(t.TempDir(), "out")
		argsFile := newArgsFile(t)
		setScenario(t, fakeScenario{ArgsFile: argsFile})
		var lines []string
		_, err := DownloadVideo(Options{
			URL:                 "https://example.test/v",
			FormatSpec:          "best",
			OutputDir:           outDir,
			UseAria2c:           false,
			Aria2cConnections:   16,
			ConcurrentFragments: 0,
			OnLine:              func(s string) { lines = append(lines, s) },
		})
		if err != nil {
			t.Fatalf("DownloadVideo: %v", err)
		}
		got := readArgsFile(t, argsFile)
		wantPrefix := []string{
			"-v", "--encoding", "utf-8",
			"-f", "best", "-o", filepath.Join(outDir, "%(title)s.%(ext)s"),
			"--newline", "--no-overwrites", "--no-check-formats",
			"https://example.test/v", "--print-to-file", "after_move:filepath",
		}
		if len(got) != len(wantPrefix)+1 {
			t.Fatalf("argv length = %d, want %d\nargv: %q", len(got), len(wantPrefix)+1, got)
		}
		for i, w := range wantPrefix {
			if got[i] != w {
				t.Fatalf("argv[%d] = %q, want %q\nargv: %q", i, got[i], w, got)
			}
		}
		for _, forbidden := range []string{"--downloader", "--downloader-args", "-N", "-q", "--remote-components"} {
			if hasLine(got, forbidden) {
				t.Fatalf("unexpected %q in argv %q", forbidden, got)
			}
		}
	})
}

func TestBuildArgs(t *testing.T) {
	tools := setupFakeYTDLP(t)
	a2 := writeTestFile(t, filepath.Join(tools, "aria2c", exeName("aria2c")), "x")
	got := BuildArgs(Options{
		URL: "u", FormatSpec: "f", OutputDir: "out",
		ConcurrentFragments: 4, UseAria2c: true, Aria2cConnections: 6,
		Log: func(string) {}, ExtraArgs: []string{"--x"}, RemoteComponents: true,
	})
	want := []string{
		"-f", "f", "-o", filepath.Join("out", "%(title)s.%(ext)s"),
		"--newline", "--no-overwrites", "--no-check-formats", "-N", "4", "--x", "u",
		"--downloader", a2, "--downloader-args", "aria2c:-x 6 -s 6",
		"--remote-components", "ejs:github",
	}
	expectArgsEqual(t, got, want)

	got = BuildArgs(Options{URL: "u", FormatSpec: "f", OutputDir: "out"})
	want = []string{
		"-f", "f", "-o", filepath.Join("out", "%(title)s.%(ext)s"),
		"--newline", "--no-overwrites", "--no-check-formats", "u", "-q",
	}
	expectArgsEqual(t, got, want)

	got = BuildArgs(Options{URL: "u", FormatSpec: "f", OutputDir: "out", Workspace: "ws", Log: func(string) {}})
	if got[3] != filepath.Join("ws", "%(title)s.%(ext)s") {
		t.Fatalf("-o = %q, want workspace template", got[3])
	}
	if hasLine(got, "-q") {
		t.Fatalf("argv unexpectedly quiet with Log set: %q", got)
	}
}

func TestArtifactCollectionAndTolerance(t *testing.T) {
	t.Run("after_move_products_unicode_and_nonzero_tolerance", func(t *testing.T) {
		setupFakeYTDLP(t)
		outDir := filepath.Join(t.TempDir(), "输出 目录")
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			t.Fatal(err)
		}
		a := filepath.Join(outDir, "视频 一.mp4")
		b := filepath.Join(outDir, "音频 二.m4a")
		missing := filepath.Join(outDir, "不存在.mp4")
		argsFile := newArgsFile(t)
		setScenario(t, fakeScenario{
			ArgsFile: argsFile,
			Lines:    []string{"WARNING: merge hiccup"},
			Artifacts: []fakeArtifact{
				{Path: a, Content: "video-data"},
				{Path: b, Content: "audio-data"},
			},
			PrintToFile: []string{a, "", "  " + b + "  ", missing},
			ExitCode:    1,
		})
		var logs, lines []string
		res, err := DownloadVideo(Options{
			URL: "https://example.test/v", FormatSpec: "137,140", OutputDir: outDir,
			Log:    func(s string) { logs = append(logs, s) },
			OnLine: func(s string) { lines = append(lines, s) },
		})
		if err != nil {
			t.Fatalf("DownloadVideo: %v", err)
		}
		expectArgsEqual(t, res.Files, []string{a, b})
		if !hasLine(logs, "⚠ yt-dlp 退出码: 1（但目标文件存在，视为成功）") {
			t.Fatalf("missing tolerant-exit notice: %q", logs)
		}
		if hasLine(logs, "↓ yt-dlp 详细输出尾部（诊断）：") {
			t.Fatalf("diagnostics replayed although tolerated exit succeeded: %q", logs)
		}
		if !hasLine(logs, "WARNING: merge hiccup") {
			t.Fatalf("live log lost warning: %q", logs)
		}
		expectArgsEqual(t, lines, []string{"WARNING: merge hiccup"})
	})

	t.Run("nonzero_empty_product_fails_with_diagnostics", func(t *testing.T) {
		setupFakeYTDLP(t)
		outDir := t.TempDir()
		a := filepath.Join(outDir, "empty.mp4")
		setScenario(t, fakeScenario{
			Lines:       []string{"ERROR: Postprocessing: Conversion failed!"},
			Artifacts:   []fakeArtifact{{Path: a, Content: ""}},
			PrintToFile: []string{a},
			ExitCode:    2,
		})
		var logs []string
		res, err := DownloadVideo(Options{
			URL: "u", FormatSpec: "best", OutputDir: outDir,
			Log: func(s string) { logs = append(logs, s) },
		})
		if err == nil {
			t.Fatal("expected failure for empty artifact on nonzero exit")
		}
		wantMsg := "yt-dlp 执行失败: yt-dlp 退出码: 2，目标文件不存在或不完整 错误: ERROR: Postprocessing: Conversion failed!"
		if err.Error() != wantMsg {
			t.Fatalf("err = %q\nwant  %q", err.Error(), wantMsg)
		}
		if len(res.Files) != 0 {
			t.Fatalf("Files = %v, want none on failure", res.Files)
		}
		hdr := indexOfLine(logs, "↓ yt-dlp 详细输出尾部（诊断）：")
		if hdr < 0 {
			t.Fatalf("missing diagnostics replay header: %q", logs)
		}
		if !hasLine(logs[hdr+1:], "  ERROR: Postprocessing: Conversion failed!") {
			t.Fatalf("diagnostics replay missing error line: %q", logs[hdr:])
		}
	})

	t.Run("nonzero_missing_product_fails", func(t *testing.T) {
		setupFakeYTDLP(t)
		outDir := t.TempDir()
		missing := filepath.Join(outDir, "missing.mp4")
		setScenario(t, fakeScenario{
			Lines:       []string{"ERROR: [youtube] abc: Video unavailable"},
			PrintToFile: []string{missing},
			ExitCode:    1,
		})
		_, err := DownloadVideo(Options{URL: "u", FormatSpec: "best", OutputDir: outDir})
		if err == nil {
			t.Fatal("expected failure")
		}
		if !strings.Contains(err.Error(), "错误: ERROR: [youtube] abc: Video unavailable") {
			t.Fatalf("error detail missing: %q", err.Error())
		}
	})

	t.Run("log_destination_fallback", func(t *testing.T) {
		setupFakeYTDLP(t)
		outDir := t.TempDir()
		a := filepath.Join(outDir, "dest 视频.mp4")
		setScenario(t, fakeScenario{
			Lines:     []string{"[download] Destination: " + a},
			Artifacts: []fakeArtifact{{Path: a, Content: "data"}},
			ExitCode:  0,
		})
		var paths []string
		res, err := DownloadVideo(Options{
			URL: "u", FormatSpec: "best", OutputDir: outDir,
			OnPath: func(p string) { paths = append(paths, p) },
		})
		if err != nil {
			t.Fatalf("DownloadVideo: %v", err)
		}
		expectArgsEqual(t, res.Files, []string{a})
		expectArgsEqual(t, paths, []string{a})
	})

	t.Run("merger_and_extract_paths_with_quotes", func(t *testing.T) {
		setupFakeYTDLP(t)
		outDir := t.TempDir()
		videoPart := filepath.Join(outDir, "title.f137.mp4")
		merged := filepath.Join(outDir, "title.mp4")
		audio := writeTestFile(t, filepath.Join(outDir, "title.m4a"), "audio-data")
		setScenario(t, fakeScenario{
			Lines: []string{
				"[download] Destination: " + videoPart,
				"[Merger] Merging formats into \"" + merged + "\"",
				"[ExtractAudio] Destination: " + audio,
			},
			ExitCode: 0,
		})
		var paths []string
		res, err := DownloadVideo(Options{
			URL: "u", FormatSpec: "best", OutputDir: outDir,
			OnPath: func(p string) { paths = append(paths, p) },
		})
		if err != nil {
			t.Fatalf("DownloadVideo: %v", err)
		}
		expectArgsEqual(t, paths, []string{videoPart, merged, audio})
		// Last destination seen in the log is the only fallback file; it exists.
		expectArgsEqual(t, res.Files, []string{audio})
	})

	t.Run("expected_files_fallback", func(t *testing.T) {
		setupFakeYTDLP(t)
		outDir := t.TempDir()
		expected := writeTestFile(t, filepath.Join(t.TempDir(), "预计 输出.mp4"), "predicted")
		missing := filepath.Join(t.TempDir(), "nope.mp4")
		setScenario(t, fakeScenario{
			Lines:    []string{"[download]  50.0% of 10.00MiB at 2.00MiB/s ETA 00:05"},
			ExitCode: 0,
		})
		res, err := DownloadVideo(Options{
			URL: "u", FormatSpec: "best", OutputDir: outDir,
			ExpectedFiles: []string{missing, expected},
		})
		if err != nil {
			t.Fatalf("DownloadVideo: %v", err)
		}
		expectArgsEqual(t, res.Files, []string{expected})
	})

	t.Run("after_move_wins_over_expected_files", func(t *testing.T) {
		setupFakeYTDLP(t)
		outDir := t.TempDir()
		a := filepath.Join(outDir, "real.mp4")
		expected := writeTestFile(t, filepath.Join(t.TempDir(), "expected.mp4"), "expected")
		setScenario(t, fakeScenario{
			Artifacts:   []fakeArtifact{{Path: a, Content: "a"}},
			PrintToFile: []string{a},
			ExitCode:    0,
		})
		res, err := DownloadVideo(Options{
			URL: "u", FormatSpec: "best", OutputDir: outDir,
			ExpectedFiles: []string{expected},
		})
		if err != nil {
			t.Fatalf("DownloadVideo: %v", err)
		}
		expectArgsEqual(t, res.Files, []string{a})
	})

	t.Run("snapshot_new_changed_and_temp_filtered", func(t *testing.T) {
		setupFakeYTDLP(t)
		outDir := t.TempDir()
		past := time.Now().Add(-2 * time.Hour)
		old1 := writeTestFile(t, filepath.Join(outDir, "既存 1.mp4"), "old")
		old2 := writeTestFile(t, filepath.Join(outDir, "既存 2.mp4"), "unchanged")
		for _, p := range []string{old1, old2} {
			if err := os.Chtimes(p, past, past); err != nil {
				t.Fatal(err)
			}
		}
		newFile := filepath.Join(outDir, "新 文件.mp4")
		part := filepath.Join(outDir, "新 文件.mp4.part")
		hidden := filepath.Join(outDir, ".hidden.mp4")
		ytdl := filepath.Join(outDir, "x.m4a.ytdl")
		tempFile := filepath.Join(outDir, "merged.temp.mp4")
		aria := filepath.Join(outDir, "x.aria2")
		setScenario(t, fakeScenario{
			ExitCode: 0,
			Artifacts: []fakeArtifact{
				{Path: newFile, Content: "new-data"},
				{Path: old1, Content: "changed content"},
				{Path: part, Content: "partial"},
				{Path: hidden, Content: "hidden"},
				{Path: ytdl, Content: "ytdl"},
				{Path: tempFile, Content: "tmp"},
				{Path: aria, Content: "aria"},
			},
		})
		res, err := DownloadVideo(Options{URL: "u", FormatSpec: "best", OutputDir: outDir})
		if err != nil {
			t.Fatalf("DownloadVideo: %v", err)
		}
		want := []string{old1, newFile}
		sort.Strings(want)
		expectArgsEqual(t, res.Files, want)
	})

	t.Run("snapshot_fallback_on_nonzero_exit", func(t *testing.T) {
		setupFakeYTDLP(t)
		outDir := t.TempDir()
		done := filepath.Join(outDir, "完成.mp4")
		setScenario(t, fakeScenario{
			ExitCode:  1,
			Lines:     []string{"ERROR: postprocess warning"},
			Artifacts: []fakeArtifact{{Path: done, Content: "done"}},
		})
		var logs []string
		res, err := DownloadVideo(Options{
			URL: "u", FormatSpec: "best", OutputDir: outDir,
			Log: func(s string) { logs = append(logs, s) },
		})
		if err != nil {
			t.Fatalf("expected tolerant success via snapshot fallback, got %v", err)
		}
		expectArgsEqual(t, res.Files, []string{done})
		if !hasLine(logs, "⚠ yt-dlp 退出码: 1（但目标文件存在，视为成功）") {
			t.Fatalf("missing tolerance notice: %q", logs)
		}
	})
}

func TestDiagnosticsFilteringReplayAndErrorSummary(t *testing.T) {
	t.Run("filters_noise_and_replays_all_on_failure", func(t *testing.T) {
		setupFakeYTDLP(t)
		noise := []string{
			"[debug] command line: fake",
			"[https @ 0000020874d31040] Opening 'https://x' for reading",
			"frame=  100 fps=25 q=28.0 size= 256kB time=00:00:10.00 bitrate= 209.7kbits/s speed=1.00x",
			"size=  512kB",
			"video:1234kB audio:100kB subtitle:0kB other streams:0kB global headers:0kB muxing overhead: 1.5%",
		}
		visible := []string{
			"[info] Extracting URL: https://example.test/watch?v=abc",
			"[download]  50.0% of 10.00MiB at 2.50MiB/s ETA 00:05",
			"ERROR: something broke",
			"WARNING: a warning",
			"plain line",
		}
		setScenario(t, fakeScenario{
			Lines:    append(append([]string{}, noise...), visible...),
			ExitCode: 1,
		})
		var logs, onLines []string
		_, err := RunArgs(RunConfig{
			Args:        []string{"--skip-download", "https://example.test/v"},
			Diagnostics: true,
			Log:         func(s string) { logs = append(logs, s) },
			OnLine:      func(s string) { onLines = append(onLines, s) },
		})
		if err == nil {
			t.Fatal("expected failure")
		}
		wantMsg := "yt-dlp 执行失败: yt-dlp 退出码: 1，目标文件不存在或不完整 错误: ERROR: something broke"
		if err.Error() != wantMsg {
			t.Fatalf("err = %q\nwant  %q", err.Error(), wantMsg)
		}
		expectArgsEqual(t, onLines, visible)
		hdr := indexOfLine(logs, "↓ yt-dlp 详细输出尾部（诊断）：")
		if hdr < 0 {
			t.Fatalf("missing diagnostics replay header: %q", logs)
		}
		expectArgsEqual(t, logs[:hdr], visible)
		all := append(append([]string{}, noise...), visible...)
		if len(logs)-hdr-1 != len(all) {
			t.Fatalf("replay lines = %d, want %d: %q", len(logs)-hdr-1, len(all), logs[hdr+1:])
		}
		for i, ln := range all {
			if logs[hdr+1+i] != "  "+ln {
				t.Fatalf("replay[%d] = %q, want %q", i, logs[hdr+1+i], "  "+ln)
			}
		}
	})

	t.Run("success_filters_noise_without_replay", func(t *testing.T) {
		setupFakeYTDLP(t)
		visible := []string{"[download]  10.0% of 1.00MiB at 1.00MiB/s ETA 00:01"}
		setScenario(t, fakeScenario{
			Lines:    []string{"[debug] dbg", "frame= 1 fps=1", visible[0]},
			ExitCode: 0,
		})
		var logs, onLines []string
		_, err := RunArgs(RunConfig{
			Args:        []string{"u"},
			Diagnostics: true,
			Log:         func(s string) { logs = append(logs, s) },
			OnLine:      func(s string) { onLines = append(onLines, s) },
		})
		if err != nil {
			t.Fatalf("RunArgs: %v", err)
		}
		expectArgsEqual(t, logs, visible)
		expectArgsEqual(t, onLines, visible)
	})

	t.Run("non_diagnostics_keeps_noise_and_no_v_flag", func(t *testing.T) {
		setupFakeYTDLP(t)
		argsFile := newArgsFile(t)
		lines := []string{
			"[debug] dbg",
			"[download]  10.0% of 1.00MiB at 1.00MiB/s ETA 00:01",
			"ERROR: nope",
		}
		setScenario(t, fakeScenario{ArgsFile: argsFile, Lines: lines, ExitCode: 1})
		var logs, onLines []string
		_, err := RunArgs(RunConfig{
			Args:        []string{"-J", "u"},
			Diagnostics: false,
			Log:         func(s string) { logs = append(logs, s) },
			OnLine:      func(s string) { onLines = append(onLines, s) },
		})
		if err == nil {
			t.Fatal("expected failure")
		}
		expectArgsEqual(t, logs, lines)
		expectArgsEqual(t, onLines, lines)
		got := readArgsFile(t, argsFile)
		if len(got) != 7 {
			t.Fatalf("argv length = %d, want 7: %q", len(got), got)
		}
		if got[0] != "--encoding" || got[1] != "utf-8" || got[2] != "-J" || got[3] != "u" {
			t.Fatalf("argv prefix = %q", got[:4])
		}
		if got[4] != "--print-to-file" || got[5] != "after_move:filepath" {
			t.Fatalf("print-to-file args = %q", got[4:])
		}
		if hasLine(got, "-v") {
			t.Fatalf("non-diagnostics argv must not contain -v: %q", got)
		}
	})

	t.Run("buffer_ring_300_replay_tail_40", func(t *testing.T) {
		setupFakeYTDLP(t)
		lines := make([]string, 0, 320)
		for i := 0; i < 320; i++ {
			lines = append(lines, fmt.Sprintf("[debug] dbg %03d", i))
		}
		setScenario(t, fakeScenario{Lines: lines, ExitCode: 1})
		var logs []string
		_, err := RunArgs(RunConfig{
			Args:        []string{"u"},
			Diagnostics: true,
			Log:         func(s string) { logs = append(logs, s) },
		})
		if err == nil {
			t.Fatal("expected failure")
		}
		if err.Error() != "yt-dlp 执行失败: yt-dlp 退出码: 1，目标文件不存在或不完整" {
			t.Fatalf("err = %q", err.Error())
		}
		if len(logs) != 41 {
			t.Fatalf("logs = %d lines, want header + 40 replay lines: %q", len(logs), logs)
		}
		if logs[0] != "↓ yt-dlp 详细输出尾部（诊断）：" {
			t.Fatalf("logs[0] = %q", logs[0])
		}
		if logs[1] != "  [debug] dbg 280" || logs[40] != "  [debug] dbg 319" {
			t.Fatalf("replay tail = %q ... %q", logs[1], logs[40])
		}
	})

	t.Run("error_line_cap_and_dedupe", func(t *testing.T) {
		setupFakeYTDLP(t)
		lines := []string{"ERROR: first error"}
		for i := 1; i <= 20; i++ {
			lines = append(lines, fmt.Sprintf("WARNING: w%02d", i))
		}
		setScenario(t, fakeScenario{Lines: lines, ExitCode: 1})
		_, err := RunArgs(RunConfig{Args: []string{"u"}})
		if err == nil {
			t.Fatal("expected failure")
		}
		// 1 error + 20 warnings: appending the 21st line drops the first ERROR.
		if err.Error() != "yt-dlp 执行失败: yt-dlp 退出码: 1，目标文件不存在或不完整" {
			t.Fatalf("err = %q", err.Error())
		}

		setScenario(t, fakeScenario{
			Lines:    []string{"ERROR: dup", "ERROR: dup", "ERROR: second"},
			ExitCode: 1,
		})
		_, err = RunArgs(RunConfig{Args: []string{"u"}})
		if err == nil || !strings.Contains(err.Error(), "错误: ERROR: dup") {
			t.Fatalf("err = %v, want first deduped ERROR line", err)
		}

		setScenario(t, fakeScenario{Lines: []string{"ffmpeg: error bad things"}, ExitCode: 1})
		_, err = RunArgs(RunConfig{Args: []string{"u"}})
		if err == nil {
			t.Fatal("expected failure")
		}
		if strings.Contains(err.Error(), "ffmpeg: error bad things") {
			t.Fatalf("non-prefix ': error' line must not be used as detail: %q", err.Error())
		}
	})

	t.Run("sign_in_hint_and_replay", func(t *testing.T) {
		setupFakeYTDLP(t)
		setScenario(t, fakeScenario{
			Lines:    []string{"ERROR: Sign in to confirm you're not a bot"},
			ExitCode: 1,
		})
		var logs []string
		_, err := RunArgs(RunConfig{
			Args:        []string{"u"},
			Diagnostics: true,
			Log:         func(s string) { logs = append(logs, s) },
		})
		if !errors.Is(err, ErrSignInRequired) {
			t.Fatalf("err = %v, want ErrSignInRequired", err)
		}
		want := "YouTube 要求登录确认（未登录/被反爬拦截）：建议导入 Cookies 后重试"
		if err.Error() != want {
			t.Fatalf("err = %q, want %q", err.Error(), want)
		}
		if !hasLine(logs, "↓ yt-dlp 详细输出尾部（诊断）：") {
			t.Fatalf("missing diagnostics replay on sign-in failure: %q", logs)
		}
		if !hasLine(logs, "  ERROR: Sign in to confirm you're not a bot") {
			t.Fatalf("replay missing sign-in line: %q", logs)
		}

		setScenario(t, fakeScenario{Lines: []string{"WARNING: Sign in to confirm"}, ExitCode: 1})
		_, err = RunArgs(RunConfig{Args: []string{"u"}})
		if !errors.Is(err, ErrSignInRequired) {
			t.Fatalf("WARNING-only sign-in err = %v, want ErrSignInRequired", err)
		}

		inner := buildYTDLPErrorMessage(7, []string{"ERROR: Sign in to confirm"})
		innerWant := "YouTube 要求登录确认（未登录/被反爬拦截）：建议导入 Cookies 后重试。yt-dlp 退出码: 7"
		if inner != innerWant {
			t.Fatalf("inner message = %q, want %q", inner, innerWant)
		}

		longLine := "ERROR: " + strings.Repeat("长", 300)
		msg := buildYTDLPErrorMessage(2, []string{longLine})
		wantDetail := " 错误: " + string([]rune(longLine)[:200])
		if !strings.HasSuffix(msg, wantDetail) {
			t.Fatalf("long error should be truncated to 200 runes: %q", msg)
		}
	})
}

func TestDumpDiagnosticsTailAndTruncation(t *testing.T) {
	diag := make([]string, 0, 45)
	for i := 0; i < 45; i++ {
		diag = append(diag, fmt.Sprintf("d%d", i))
	}
	var logs []string
	dumpDiagnostics(func(s string) { logs = append(logs, s) }, diag)
	if len(logs) != 41 {
		t.Fatalf("logs = %d lines, want header + 40: %q", len(logs), logs)
	}
	if logs[0] != "↓ yt-dlp 详细输出尾部（诊断）：" || logs[1] != "  d5" || logs[40] != "  d44" {
		t.Fatalf("tail selection wrong: first=%q last=%q", logs[1], logs[40])
	}

	long := "[debug] " + strings.Repeat("错", 300)
	logs = nil
	dumpDiagnostics(func(s string) { logs = append(logs, s) }, []string{long})
	if len(logs) != 2 {
		t.Fatalf("logs = %q", logs)
	}
	if logs[1] != "  "+string([]rune(long)[:280]) {
		t.Fatalf("diagnostic line not truncated to 280 runes: len=%d", len([]rune(logs[1])))
	}

	// Callback panics during the best-effort replay must be swallowed.
	dumpDiagnostics(func(string) { panic("log boom") }, []string{"x"})
	// Empty diagnostics produce nothing; nil log is a no-op.
	logs = nil
	dumpDiagnostics(func(s string) { logs = append(logs, s) }, nil)
	dumpDiagnostics(nil, []string{"x"})
	if len(logs) != 0 {
		t.Fatalf("empty diagnostics logged %q", logs)
	}
}
