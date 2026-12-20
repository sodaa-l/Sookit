package gifconv

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func touchFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("dummy"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func argAfter(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

func hasArg(args []string, want string) bool {
	for _, a := range args {
		if a == want {
			return true
		}
	}
	return false
}

func gifDownloadTempDirs(t *testing.T) map[string]bool {
	t.Helper()
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "sookit_gif_dl_") {
			out[e.Name()] = true
		}
	}
	return out
}

func TestLocateToolsBuildYTDLPAndOutputNames(t *testing.T) {
	root := t.TempDir()
	ffmpegDir := filepath.Join(root, "ffmpeg")
	ytdlpDir := filepath.Join(root, "yt-dlp")
	ariaDir := filepath.Join(root, "aria2c")
	ffmpegExe := filepath.Join(ffmpegDir, exeName("ffmpeg"))
	ffprobeExe := filepath.Join(ffmpegDir, exeName("ffprobe"))
	ytdlpExe := filepath.Join(ytdlpDir, exeName("yt-dlp"))
	denoExe := filepath.Join(ytdlpDir, exeName("deno"))
	ariaExe := filepath.Join(ariaDir, exeName("aria2c"))
	for _, p := range []string{ffmpegExe, ffprobeExe, ytdlpExe, denoExe, ariaExe} {
		touchFile(t, p)
	}
	t.Setenv("PATH", t.TempDir()) // no PATH fallbacks should be used here
	tools := LocateTools(&Options{ToolsDir: root})
	if tools.FFmpeg != ffmpegExe || tools.FFprobe != ffprobeExe || tools.YTDLP != ytdlpExe || tools.Aria2C != ariaExe {
		t.Fatalf("LocateTools bundled = %+v", tools)
	}
	argv, err := BuildYTDLPCmd(&Options{ToolsDir: root}, "-J", "https://example")
	if err != nil {
		t.Fatalf("BuildYTDLPCmd: %v", err)
	}
	want := []string{ytdlpExe, "--js-runtimes", "deno:" + denoExe, "--ffmpeg-location", ffmpegDir, "-J", "https://example"}
	if strings.Join(argv, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("bundled argv = %q, want %q", argv, want)
	}
	// Explicit yt-dlp override: no deno flag (not the bundled source), but the
	// complete bundled ffmpeg pair still gets --ffmpeg-location.
	customExe := filepath.Join(root, "custom-yt-dlp.exe")
	argv, err = BuildYTDLPCmd(&Options{ToolsDir: root, YTDLP: customExe}, "-J")
	if err != nil {
		t.Fatal(err)
	}
	want = []string{customExe, "--ffmpeg-location", ffmpegDir, "-J"}
	if strings.Join(argv, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("explicit yt-dlp argv = %q, want %q", argv, want)
	}
	// PATH fallback when the tools tree is absent.
	pathDir := t.TempDir()
	pathFFmpeg := filepath.Join(pathDir, exeName("ffmpeg"))
	pathFFprobe := filepath.Join(pathDir, exeName("ffprobe"))
	pathYTDLP := filepath.Join(pathDir, exeName("yt-dlp"))
	for _, p := range []string{pathFFmpeg, pathFFprobe, pathYTDLP} {
		touchFile(t, p)
	}
	t.Setenv("PATH", pathDir)
	emptyTools := filepath.Join(t.TempDir(), "missing")
	tools = LocateTools(&Options{ToolsDir: emptyTools})
	if tools.FFmpeg != pathFFmpeg || tools.FFprobe != pathFFprobe || tools.YTDLP != pathYTDLP || tools.Aria2C != "" {
		t.Errorf("LocateTools PATH fallback = %+v", tools)
	}
	if argv, err = BuildYTDLPCmd(&Options{ToolsDir: emptyTools}, "-J"); err != nil || len(argv) != 2 || argv[0] != pathYTDLP || argv[1] != "-J" {
		t.Errorf("PATH argv = %q, err = %v", argv, err)
	}
	// No yt-dlp anywhere -> ErrYTDLPNotFound.
	emptyPath := t.TempDir()
	t.Setenv("PATH", emptyPath)
	if _, err := BuildYTDLPCmd(&Options{ToolsDir: emptyTools}); !errors.Is(err, ErrYTDLPNotFound) {
		t.Errorf("missing yt-dlp err = %v", err)
	}

	// Output naming: sanitised stem, first conflict _2, then _3.
	outDir := t.TempDir()
	weird := "ignored" + string(os.PathSeparator) + "a:b*c?d\"e<f>g|h.mp4"
	if got := gifOutputPath(outDir, weird); got != filepath.Join(outDir, "abcdefgh.gif") {
		t.Errorf("sanitised output = %q", got)
	}
	blank := "ignored" + string(os.PathSeparator) + "::: .mp4"
	if got := gifOutputPath(outDir, blank); got != filepath.Join(outDir, "gif.gif") {
		t.Errorf("empty-stem output = %q", got)
	}
	touchFile(t, filepath.Join(outDir, "标题.gif"))
	if got := gifOutputPath(outDir, "x/标题.mp4"); got != filepath.Join(outDir, "标题_2.gif") {
		t.Errorf("first conflict output = %q, want _2", got)
	}
	touchFile(t, filepath.Join(outDir, "标题_2.gif"))
	if got := gifOutputPath(outDir, "x/标题.mp4"); got != filepath.Join(outDir, "标题_3.gif") {
		t.Errorf("second conflict output = %q, want _3", got)
	}
}

func TestDownloadAndConvertFullFlowWithFakeYTDLP(t *testing.T) {
	video := baseVideo(t)
	root := t.TempDir()
	outDir := filepath.Join(root, "输出 目录")
	infoPath := filepath.Join(root, "info.json")
	argvLog := filepath.Join(root, "argv.log")
	info := map[string]any{
		"title":   "推文标题",
		"channel": "作者",
		"entries": []any{
			map[string]any{"title": "第一条 动图", "url": "https://e/1", "thumbnail": "c1"},
			map[string]any{"title": "第二条 视频", "duration": 2.5, "width": 640.0, "url": "https://e/2", "thumbnail": "c2"},
			map[string]any{"title": "第三 跳过", "duration": 0.0, "width": 120.0, "url": "https://e/3"},
			map[string]any{"title": "第三条 动图", "url": "https://e/4", "thumbnail": "c4"},
		},
	}
	writeJSONFixture(t, infoPath, info)

	// Dummy bundled tools exercise --ffmpeg-location and --downloader args; the
	// real ffmpeg/ffprobe paths are passed explicitly for conversion.
	toolsDir := filepath.Join(root, "tools")
	touchFile(t, filepath.Join(toolsDir, "ffmpeg", exeName("ffmpeg")))
	touchFile(t, filepath.Join(toolsDir, "ffmpeg", exeName("ffprobe")))
	ariaExe := filepath.Join(toolsDir, "aria2c", exeName("aria2c"))
	touchFile(t, ariaExe)
	realTools := LocateTools(nil)

	t.Setenv("GIFCONV_HELPER", "ytdlp")
	t.Setenv("GIFCONV_FAKE_INFO", infoPath)
	t.Setenv("GIFCONV_FAKE_ARGV_LOG", argvLog)
	t.Setenv("GIFCONV_FAKE_SOURCE", video)
	t.Setenv("GIFCONV_FAKE_TITLES", "第一条 动图|第二条 视频")

	cp := CustomParams{Width: 160, FpsCap: 10, Colors: 16, Dither: "none"}
	logs := &logCollector{}
	var progress []float64
	beforeTmp := gifDownloadTempDirs(t)
	opts := Options{
		Custom:              &cp,
		ToolsDir:            toolsDir,
		YTDLP:               selfExecutable(t),
		FFmpeg:              realTools.FFmpeg,
		FFprobe:             realTools.FFprobe,
		Aria2CConnections:   7,
		ConcurrentFragments: 3,
		SelectedIndexes:     []int{1, 2},
		Log:                 logs.add,
		OnProgress:          func(p float64) { progress = append(progress, p) },
	}
	rawURL := "https://x.com/someone/status/12345/video/2"
	res, err := DownloadAndConvert(rawURL, outDir, opts)
	if err != nil {
		t.Fatalf("DownloadAndConvert: %v", err)
	}
	if len(res) != 2 {
		t.Fatalf("results = %d, want 2: %+v", len(res), res)
	}
	wantPaths := []string{filepath.Join(outDir, "第一条 动图.gif"), filepath.Join(outDir, "第二条 视频.gif")}
	for i, r := range res {
		if r.Path != wantPaths[i] {
			t.Errorf("result[%d].Path = %q, want %q", i, r.Path, wantPaths[i])
		}
		assertGIFHeader(t, r.Path)
		if r.Width != 160 || r.Height != 90 || r.FPS != 10 || r.Colors != 16 || r.Quality != QualityCustom {
			t.Errorf("result[%d] = %+v", i, r)
		}
	}
	assertMonotonicProgress(t, progress)
	if progress[0] < 30 {
		t.Errorf("first progress = %v, want >= 30 (conversion mapped to 30..100)", progress[0])
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("output dir should contain only the 2 GIFs, got %v", entries)
	}
	text := logs.joined()
	for _, want := range []string{
		"链接含媒体序号后缀，已剥离: https://x.com/someone/status/12345",
		"[GIF] ① 正在识别动图/视频条目（yt-dlp）...",
		"[GIF] 共 4 个条目，将下载 2 个（动图 1 个、视频 1 个）",
		"[GIF] 已按选择过滤：跳过 1 个未选中的条目",
		"[GIF] 注意：其中 1 个为普通视频，转 GIF 可能体积较大、耗时较长",
		"[GIF] ② 开始下载动图（yt-dlp）...",
		"使用 aria2c 下载（项目内置），连接数: 7",
		"[GIF] ③ 下载完成，共 2 个动图，开始转码",
		"[GIF] 转码第 1/2 个: 第一条 动图.mp4",
		"[GIF] 转码第 2/2 个: 第二条 视频.mp4",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("logs missing %q\nlogs:\n%s", want, text)
		}
	}
	afterTmp := gifDownloadTempDirs(t)
	for name := range afterTmp {
		if !beforeTmp[name] {
			t.Errorf("download temp dir leaked: %s", name)
		}
	}

	calls := readArgvLog(t, argvLog)
	if len(calls) != 2 {
		t.Fatalf("yt-dlp calls = %d, want 2 (JSON then download)", len(calls))
	}
	cleanURL := "https://x.com/someone/status/12345"
	if calls[0][len(calls[0])-1] != cleanURL || !hasArg(calls[0], "-J") || argAfter(calls[0], "--encoding") != "utf-8" {
		t.Errorf("JSON argv = %q", calls[0])
	}
	dl := calls[1]
	if argAfter(dl, "-f") != "b[ext=mp4]/b" {
		t.Errorf("download format = %q, want b[ext=mp4]/b (argv=%q)", argAfter(dl, "-f"), dl)
	}
	if !hasArg(dl, "--newline") || !hasArg(dl, "--no-overwrites") || !hasArg(dl, "--no-check-formats") || hasArg(dl, "-q") {
		t.Errorf("download flags missing or unexpected -q: %q", dl)
	}
	if argAfter(dl, "-N") != "3" {
		t.Errorf("-N = %q, want 3", argAfter(dl, "-N"))
	}
	if argAfter(dl, "--playlist-items") != "1,2" {
		t.Errorf("--playlist-items = %q, want 1,2", argAfter(dl, "--playlist-items"))
	}
	if argAfter(dl, "--ffmpeg-location") != filepath.Join(toolsDir, "ffmpeg") {
		t.Errorf("--ffmpeg-location = %q", argAfter(dl, "--ffmpeg-location"))
	}
	if argAfter(dl, "--downloader") != ariaExe || argAfter(dl, "--downloader-args") != "aria2c:-x 7 -s 7" {
		t.Errorf("aria2 args: downloader=%q args=%q", argAfter(dl, "--downloader"), argAfter(dl, "--downloader-args"))
	}
	if !hasArg(dl, cleanURL) || hasArg(dl, rawURL) || hasArg(dl, rawURL+"/") {
		t.Errorf("download URL not cleaned: %q", dl)
	}
	if !hasArg(dl, "-v") || !hasArg(dl, "--print-to-file") || !hasArg(dl, "after_move:filepath") {
		t.Errorf("run_ytdlp instrumentation missing: %q", dl)
	}
	outTemplate := argAfter(dl, "-o")
	if !strings.HasSuffix(outTemplate, "%(title)s.%(ext)s") || !strings.Contains(outTemplate, "sookit_gif_dl_") {
		t.Errorf("output template = %q", outTemplate)
	}

	// Single-file run with the same title must collide to _2 and the legacy
	// helper returns one plain path string.
	t.Setenv("GIFCONV_FAKE_TITLES", "第一条 动图")
	cp2 := CustomParams{Width: 80, FpsCap: 8, Colors: 8, Dither: "none"}
	singleOpts := opts
	singleOpts.Custom = &cp2
	singleOpts.SelectedIndexes = []int{1}
	singleOpts.Log = nil
	singleOpts.OnProgress = nil
	paths, err := DownloadAndConvertPaths(rawURL, outDir, singleOpts)
	if err != nil {
		t.Fatalf("DownloadAndConvertPaths: %v", err)
	}
	one, ok := paths.(string)
	if !ok {
		t.Fatalf("single result type = %T, want string", paths)
	}
	wantDup := filepath.Join(outDir, "第一条 动图_2.gif")
	if one != wantDup {
		t.Errorf("single path = %q, want %q", one, wantDup)
	}
	assertGIFHeader(t, one)
}

func TestDownloadAndConvertErrors(t *testing.T) {
	video := baseVideo(t)
	root := t.TempDir()
	outDir := filepath.Join(root, "out")
	infoPath := filepath.Join(root, "info.json")
	t.Setenv("GIFCONV_HELPER", "ytdlp")
	t.Setenv("GIFCONV_FAKE_INFO", infoPath)
	t.Setenv("GIFCONV_FAKE_SOURCE", video)
	t.Setenv("GIFCONV_FAKE_FAIL_JSON", "1")
	baseOpts := Options{YTDLP: selfExecutable(t), ToolsDir: filepath.Join(root, "empty_tools"), FFmpeg: LocateTools(nil).FFmpeg, FFprobe: LocateTools(nil).FFprobe}
	if _, err := DownloadAndConvert("https://x.com/a/status/1", outDir, baseOpts); err == nil || !strings.Contains(err.Error(), "识别动图条目失败: ") {
		t.Errorf("JSON failure error = %v", err)
	}
	if _, err := DownloadAndConvert("   ", outDir, baseOpts); err == nil || err.Error() != "链接为空" {
		t.Errorf("empty URL error = %v", err)
	}
	if _, err := DownloadAndConvert("https://x.com/a/status/1", "", baseOpts); err == nil || err.Error() != "未指定输出目录" {
		t.Errorf("empty output dir error = %v", err)
	}
	// Valid JSON now, no more JSON failure.
	os.Unsetenv("GIFCONV_FAKE_FAIL_JSON")
	writeJSONFixture(t, infoPath, map[string]any{
		"title": "t",
		"entries": []any{
			map[string]any{"title": "g1", "url": "u1"},
			map[string]any{"title": "not convertible", "duration": 0.0, "width": 100.0, "url": "u2"},
			map[string]any{"title": "v1", "duration": 3.0, "width": 640.0, "url": "u3"},
		},
	})
	selOpts := baseOpts
	selOpts.SelectedIndexes = []int{2, 99}
	if _, err := DownloadAndConvert("https://x.com/a/status/1", outDir, selOpts); err == nil || err.Error() != "选中的条目无法转换（可能链接已更换），请重新解析" {
		t.Errorf("bad selection error = %v", err)
	}
	writeJSONFixture(t, infoPath, map[string]any{
		"title": "only pics",
		"entries": []any{
			map[string]any{"duration": 0.0, "width": 100.0, "url": "u1"},
			map[string]any{"duration": nil, "resolution": "100x100", "url": "u2"},
		},
	})
	if _, err := DownloadAndConvert("https://x.com/a/status/1", outDir, baseOpts); err == nil || err.Error() != "该链接没有动图或视频（推文只含图片），已跳过" {
		t.Errorf("no convertible error = %v", err)
	}
	// Download failure: no valid selection filter; yt-dlp emits ERROR and exits 1.
	writeJSONFixture(t, infoPath, map[string]any{"title": "t", "url": "u1"})
	t.Setenv("GIFCONV_FAKE_FAIL_DOWNLOAD", "1")
	logs := &logCollector{}
	failOpts := baseOpts
	failOpts.Log = logs.add
	_, err := DownloadAndConvert("https://x.com/a/status/1/photo/3", outDir, failOpts)
	if err == nil || !strings.Contains(err.Error(), "yt-dlp 执行失败") || !strings.Contains(err.Error(), "ERROR: fake download failure") {
		t.Errorf("download failure error = %v", err)
	}
	if msg := logs.joined(); !strings.Contains(msg, "↓ yt-dlp 详细输出尾部（诊断）：") || !strings.Contains(msg, "链接含媒体序号后缀，已剥离: https://x.com/a/status/1") {
		t.Errorf("download failure logs = %q", msg)
	}
	if entries, _ := os.ReadDir(outDir); len(entries) != 0 {
		t.Errorf("failed download left files in output dir: %v", entries)
	}
}

func TestDownloadAndConvertFailureKeepsMP4(t *testing.T) {
	root := t.TempDir()
	infoPath := filepath.Join(root, "info.json")
	outDir := filepath.Join(root, "out")
	payloadPath := filepath.Join(root, "bad.mp4")
	payload := []byte("this is not a real mp4")
	if err := os.WriteFile(payloadPath, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	writeJSONFixture(t, infoPath, map[string]any{
		"title": "t",
		"entries": []any{
			map[string]any{"title": "保留 的 视频", "url": "u1", "thumbnail": "c1"},
		},
	})
	t.Setenv("GIFCONV_HELPER", "ytdlp")
	t.Setenv("GIFCONV_FAKE_INFO", infoPath)
	t.Setenv("GIFCONV_FAKE_SOURCE", payloadPath)
	t.Setenv("GIFCONV_FAKE_TITLES", "保留 的 视频")
	logs := &logCollector{}
	beforeTmp := gifDownloadTempDirs(t)
	opts := Options{
		YTDLP:     selfExecutable(t),
		ToolsDir:  filepath.Join(root, "empty_tools"),
		Quality:   QualityBest,
		UseAria2C: boolPtr(false),
		Log:       logs.add,
	}
	_, err := DownloadAndConvert("https://x.com/a/status/1", outDir, opts)
	if err == nil || !strings.Contains(err.Error(), "ffprobe 解析失败") {
		t.Fatalf("invalid downloaded mp4 error = %v, want ffprobe failure", err)
	}
	kept := filepath.Join(outDir, "保留 的 视频.mp4")
	data, rerr := os.ReadFile(kept)
	if rerr != nil {
		t.Fatalf("downloaded MP4 was not retained at %s: %v", kept, rerr)
	}
	if string(data) != string(payload) {
		t.Errorf("retained MP4 content = %q, want original payload", data)
	}
	entries, _ := os.ReadDir(outDir)
	if len(entries) != 1 || entries[0].Name() != "保留 的 视频.mp4" {
		t.Errorf("output dir after failure = %v, want only the retained MP4", entries)
	}
	text := logs.joined()
	if !strings.Contains(text, "[GIF] 任务失败，源 MP4 已保留在输出目录: 保留 的 视频.mp4") {
		t.Errorf("retention log missing\nlogs:\n%s", text)
	}
	if strings.Contains(text, "使用 aria2c 下载") {
		t.Errorf("UseAria2C=false should not choose aria2c\nlogs:\n%s", text)
	}
	afterTmp := gifDownloadTempDirs(t)
	for name := range afterTmp {
		if !beforeTmp[name] {
			t.Errorf("download temp dir leaked after failure: %s", name)
		}
	}
}

func boolPtr(v bool) *bool { return &v }
