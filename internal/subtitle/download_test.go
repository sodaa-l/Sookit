package subtitle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const testURL = "https://example.test/watch/123"

type fakeRunner struct {
	mu      sync.Mutex
	calls   [][]string
	runFunc func(cmd []string, onLine func(string) error, onStart func(int)) (int, string, error)
}

func (f *fakeRunner) Run(ctx context.Context, cmd []string, onLine func(string) error, onStart func(int)) (int, string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, append([]string(nil), cmd...))
	f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return -1, "", err
	}
	if f.runFunc != nil {
		return f.runFunc(cmd, onLine, onStart)
	}
	return 0, "", nil
}

func (f *fakeRunner) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeRunner) commands() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([][]string, len(f.calls))
	for i, cmd := range f.calls {
		out[i] = append([]string(nil), cmd...)
	}
	return out
}

func indexOf(items []string, target string) int {
	for i, item := range items {
		if item == target {
			return i
		}
	}
	return -1
}

func hasArg(cmd []string, target string) bool {
	return indexOf(cmd, target) >= 0
}

func argAfter(cmd []string, flag string) string {
	index := indexOf(cmd, flag)
	if index < 0 || index+1 >= len(cmd) {
		return ""
	}
	return cmd[index+1]
}

func makeTrack(language, source string, formats []string, bucket string) Track {
	if bucket == "" {
		if source == SourceAutomatic {
			bucket = BucketAutomaticCaptions
		} else {
			bucket = BucketSubtitles
		}
	}
	if len(formats) == 0 {
		formats = []string{"vtt"}
	}
	return Track{Key: bucket + ":" + language, Language: language, Name: language, Source: source, Formats: formats, Bucket: bucket, Title: "Video title"}
}

func dirEntries(t *testing.T, dir string) []string {
	t.Helper()
	// DownloadSubtitles returns paths under EvalSymlinks(workspace). Resolve
	// the directory here as well so comparisons also hold when TEMP is a
	// junction/symlink path (as on GitHub-hosted Windows runners).
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(entries))
	for i, entry := range entries {
		out[i] = filepath.Join(dir, entry.Name())
	}
	return out
}

type fixture struct {
	t               *testing.T
	root            string
	output          string
	workspace       string
	runner          *fakeRunner
	ext             string
	content         string
	currentLanguage string
	manifestEdit    func(data map[string]any, source string) any
	omitManifest    bool
	emptySource     bool
	convert         func(cmd []string) error
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	output := filepath.Join(root, "output")
	workspace := filepath.Join(output, "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	tools := filepath.Join(root, "tools")
	ytdlpDir := filepath.Join(tools, "yt-dlp")
	if err := os.MkdirAll(ytdlpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ytdlpDir, "yt-dlp.exe"), []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VIDEOTOOLBOX_TOOLS_DIR", tools)
	f := &fixture{
		t:               t,
		root:            root,
		output:          output,
		workspace:       workspace,
		runner:          &fakeRunner{},
		ext:             "vtt",
		content:         sampleVTT,
		currentLanguage: "en",
	}
	f.runner.runFunc = f.fakeDownload
	return f
}

func (f *fixture) fakeDownload(cmd []string, onLine func(string) error, onStart func(int)) (int, string, error) {
	if hasArg(cmd, "-nostdin") {
		if f.convert != nil {
			if err := f.convert(cmd); err != nil {
				return 1, "", err
			}
		}
		if onStart != nil {
			onStart(4242)
		}
		return 0, "", nil
	}
	outIndex := indexOf(cmd, "-o")
	if outIndex < 0 || outIndex+1 >= len(cmd) {
		return -1, "", errors.New("missing -o")
	}
	sourceRoot := filepath.Dir(cmd[outIndex+1])
	source := filepath.Join(sourceRoot, "source."+f.ext)
	data := []byte(f.content)
	if f.emptySource {
		data = nil
	}
	if err := os.WriteFile(source, data, 0o644); err != nil {
		return -1, "", err
	}
	language := f.currentLanguage
	if language == "" {
		language = "en"
	}
	manifest := any(map[string]any{
		language: map[string]any{"filepath": source, "ext": f.ext},
	})
	if f.manifestEdit != nil {
		manifest = f.manifestEdit(map[string]any{
			language: map[string]any{"filepath": source, "ext": f.ext},
		}, source)
	}
	if !f.omitManifest {
		manifestIndex := indexOf(cmd, "--print-to-file")
		if manifestIndex < 0 || manifestIndex+2 >= len(cmd) {
			return -1, "", errors.New("missing --print-to-file")
		}
		encoded, err := json.Marshal(manifest)
		if err != nil {
			return -1, "", err
		}
		if err := os.WriteFile(cmd[manifestIndex+2], append(encoded, '\n'), 0o644); err != nil {
			return -1, "", err
		}
	}
	if onStart != nil {
		onStart(1234)
	}
	return 0, "", nil
}

func (f *fixture) download(selected []Track, formats []string, mutate func(*Options)) ([]string, error) {
	if selected == nil {
		selected = []Track{makeTrack("en", "platform", nil, "")}
	}
	f.currentLanguage = selected[0].Language
	if formats == nil {
		formats = []string{"srt", "txt", "vtt"}
	}
	opts := Options{URL: testURL, OutputDir: f.output, Workspace: f.workspace, Tracks: selected, Formats: formats, Runner: f.runner}
	if mutate != nil {
		mutate(&opts)
	}
	return DownloadSubtitles(opts)
}

func findFileBySuffix(t *testing.T, files []string, suffix string) string {
	t.Helper()
	for _, file := range files {
		if strings.HasSuffix(file, suffix) {
			return file
		}
	}
	t.Fatalf("no file with suffix %q in %v", suffix, files)
	return ""
}

func assertWorkspaceEmpty(t *testing.T, f *fixture) {
	t.Helper()
	if entries := dirEntries(t, f.workspace); len(entries) != 0 {
		t.Fatalf("workspace should be empty, found %v", entries)
	}
}

func TestOneFetchExportsThreeFormatsAndOnlyOutputsRemain(t *testing.T) {
	f := newFixture(t)
	var callbacks []int
	var progress []float64
	files, err := f.download(nil, nil, func(o *Options) {
		o.OnProcessStarted = func(pid int) { callbacks = append(callbacks, pid) }
		o.OnProgress = func(p float64) { progress = append(progress, p) }
	})
	if err != nil {
		t.Fatal(err)
	}
	if f.runner.callCount() != 1 {
		t.Fatalf("expected one yt-dlp fetch, got %d", f.runner.callCount())
	}
	suffixes := map[string]bool{}
	for _, file := range files {
		suffixes[filepath.Ext(file)] = true
	}
	if len(files) != 3 || !suffixes[".srt"] || !suffixes[".txt"] || !suffixes[".vtt"] {
		t.Fatalf("unexpected outputs: %v", files)
	}
	if got, want := dirEntries(t, f.workspace), files; !reflect.DeepEqual(got, want) {
		t.Fatalf("workspace entries = %v, want outputs %v", got, want)
	}
	txt := readTextFile(t, findFileBySuffix(t, files, ".txt"))
	if want := "Hello & world\nline two\n\nHello & world\nline two\n"; txt != want {
		t.Fatalf("TXT = %q, want %q", txt, want)
	}
	srt := readTextFile(t, findFileBySuffix(t, files, ".srt"))
	if !strings.Contains(srt, "1\n00:00:01,000 --> 00:00:02,500\nHello &amp; world") {
		t.Fatalf("SRT missing expected timing/body: %q", srt)
	}
	if !reflect.DeepEqual(callbacks, []int{1234}) {
		t.Fatalf("callbacks = %v", callbacks)
	}
	if !reflect.DeepEqual(progress, []float64{100}) {
		t.Fatalf("progress = %v", progress)
	}
}

func TestCommandUsesExactEscapedTagAndSniffedURL(t *testing.T) {
	f := newFixture(t)
	language := "zh-Hans.test+[original]"
	files, err := f.download([]Track{makeTrack(language, "platform", nil, "")}, nil, func(o *Options) { o.Remote = true })
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 {
		t.Fatalf("expected three exports, got %v", files)
	}
	cmd := f.runner.commands()[0]
	for _, arg := range []string{"--ignore-config", "--no-playlist", "--skip-download", "--no-simulate", "--write-subs", "--no-write-auto-subs"} {
		if !hasArg(cmd, arg) {
			t.Fatalf("command missing %q: %v", arg, cmd)
		}
	}
	if hasArg(cmd, "--write-auto-subs") {
		t.Fatalf("platform track must disable auto subs: %v", cmd)
	}
	regex := argAfter(cmd, "--sub-langs")
	if want := "^zh\\-Hans\\.test\\+\\[original\\]$"; regex != want {
		t.Fatalf("--sub-langs = %q, want %q", regex, want)
	}
	compiled, err := regexp.Compile(regex)
	if err != nil {
		t.Fatalf("sub-langs regex does not compile: %v", err)
	}
	if !compiled.MatchString(language) || compiled.MatchString(language+"extra") {
		t.Fatalf("sub-langs regex %q does not anchor exactly", regex)
	}
	urlIndex := indexOf(cmd, testURL)
	if urlIndex < 0 || cmd[urlIndex+1] != "--print-to-file" {
		t.Fatalf("sniffed URL must be the last user argument before --print-to-file: %v", cmd)
	}
	if hasArg(cmd, "--") {
		t.Fatalf("command must not contain standalone --: %v", cmd)
	}
	if argAfter(cmd, "--remote-components") != "ejs:github" {
		t.Fatalf("remote components missing: %v", cmd)
	}
	if len(cmd) < 4 || cmd[1] != "-v" || cmd[2] != "--encoding" || cmd[3] != "utf-8" {
		t.Fatalf("diagnostics/encoding flags misplaced: %v", cmd)
	}
	printIndex := indexOf(cmd, "--print-to-file")
	if printIndex < 0 || printIndex+2 >= len(cmd) {
		t.Fatalf("--print-to-file missing: %v", cmd)
	}
	if cmd[printIndex+1] != "after_video:%(requested_subtitles)j" {
		t.Fatalf("manifest template = %q", cmd[printIndex+1])
	}
	ws, err := filepath.EvalSymlinks(f.workspace)
	if err != nil {
		t.Fatal(err)
	}
	manifest := cmd[printIndex+2]
	if !pathWithin(ws, manifest) {
		t.Fatalf("manifest %q is not inside workspace %q", manifest, ws)
	}
	if !strings.Contains(argAfter(cmd, "-o"), "source.%(ext)s") {
		t.Fatalf("unexpected output template: %q", argAfter(cmd, "-o"))
	}
}

func TestSameLanguageTwoSourcesHaveSeparateCommandsAndNames(t *testing.T) {
	f := newFixture(t)
	files, err := f.download([]Track{makeTrack("en", "platform", nil, ""), makeTrack("en", "automatic", nil, "")}, []string{"txt"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if f.runner.callCount() != 2 || len(files) != 2 || files[0] == files[1] {
		t.Fatalf("expected two separate outputs, files=%v calls=%d", files, f.runner.callCount())
	}
	commands := f.runner.commands()
	platformCmd, automaticCmd := commands[0], commands[1]
	if !hasArg(platformCmd, "--write-subs") || !hasArg(platformCmd, "--no-write-auto-subs") || hasArg(platformCmd, "--write-auto-subs") {
		t.Fatalf("platform switches wrong: %v", platformCmd)
	}
	if !hasArg(automaticCmd, "--write-auto-subs") || !hasArg(automaticCmd, "--no-write-subs") || hasArg(automaticCmd, "--write-subs") {
		t.Fatalf("automatic switches wrong: %v", automaticCmd)
	}
	if !strings.Contains(files[0], "_platform_") || !strings.Contains(files[1], "_automatic_") {
		t.Fatalf("source labels missing from names: %v", files)
	}
}

func TestBilibiliAIUsesOrdinaryBucket(t *testing.T) {
	f := newFixture(t)
	if _, err := f.download([]Track{makeTrack("en", "automatic", []string{"vtt"}, "subtitles")}, []string{"txt"}, nil); err != nil {
		t.Fatal(err)
	}
	cmd := f.runner.commands()[0]
	if !hasArg(cmd, "--write-subs") || !hasArg(cmd, "--no-write-auto-subs") || hasArg(cmd, "--write-auto-subs") {
		t.Fatalf("ordinary bucket switches wrong: %v", cmd)
	}
}

func TestMissingEmptyNullOrWrongLanguageManifestFail(t *testing.T) {
	cases := []struct {
		name string
		edit func(data map[string]any, source string) any
	}{
		{"empty", func(data map[string]any, source string) any { return map[string]any{} }},
		{"null", func(data map[string]any, source string) any { return nil }},
		{"other language", func(data map[string]any, source string) any {
			return map[string]any{"fr": data["en"]}
		}},
		{"extra language", func(data map[string]any, source string) any {
			out := map[string]any{}
			for key, value := range data {
				out[key] = value
			}
			out["fr"] = data["en"]
			return out
		}},
		{"empty entry", func(data map[string]any, source string) any {
			return map[string]any{"en": map[string]any{}}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.manifestEdit = tc.edit
			_, err := f.download(nil, nil, nil)
			if err == nil || !strings.Contains(err.Error(), "字幕清单无效") {
				t.Fatalf("expected invalid manifest error, got %v", err)
			}
			assertWorkspaceEmpty(t, f)
		})
	}
}

func TestExitZeroWithoutManifestFails(t *testing.T) {
	f := newFixture(t)
	f.omitManifest = true
	_, err := f.download(nil, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "未返回字幕清单") {
		t.Fatalf("expected missing manifest error, got %v", err)
	}
	assertWorkspaceEmpty(t, f)
}

func TestMissingEmptyExternalAndWrongExtensionSourcesFail(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(f *fixture, outside string) func(data map[string]any, source string) any
		want   string
	}{
		{"missing", func(f *fixture, outside string) func(map[string]any, string) any {
			return func(data map[string]any, source string) any {
				_ = os.Remove(source)
				return data
			}
		}, containmentError},
		{"empty", func(f *fixture, outside string) func(map[string]any, string) any {
			f.emptySource = true
			return nil
		}, containmentError},
		{"external", func(f *fixture, outside string) func(map[string]any, string) any {
			return func(data map[string]any, source string) any {
				data["en"].(map[string]any)["filepath"] = outside
				return data
			}
		}, containmentError},
		{"wrong ext metadata", func(f *fixture, outside string) func(map[string]any, string) any {
			return func(data map[string]any, source string) any {
				data["en"].(map[string]any)["ext"] = "srt"
				return data
			}
		}, "实际格式与嗅探结果不匹配"},
		{"wrong file suffix", func(f *fixture, outside string) func(map[string]any, string) any {
			return func(data map[string]any, source string) any {
				renamed := strings.TrimSuffix(source, ".vtt") + ".srt"
				_ = os.WriteFile(renamed, []byte(sampleVTT), 0o644)
				data["en"].(map[string]any)["filepath"] = renamed
				return data
			}
		}, "扩展名与实际格式不匹配"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			outside := filepath.Join(f.root, "outside.vtt")
			if err := os.WriteFile(outside, []byte(sampleVTT), 0o644); err != nil {
				t.Fatal(err)
			}
			f.manifestEdit = tc.mutate(f, outside)
			_, err := f.download(nil, nil, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
			assertWorkspaceEmpty(t, f)
		})
	}
}

func TestActualExtensionIsCheckedAfterPreferenceFallback(t *testing.T) {
	f := newFixture(t)
	f.ext = "srt"
	f.content = "1\n00:00:01,000 --> 00:00:02,000\nFallback subtitle\n"
	files, err := f.download([]Track{makeTrack("en", "platform", []string{"vtt", "srt"}, "")}, []string{"txt"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := readTextFile(t, files[0]); got != "Fallback subtitle\n" {
		t.Fatalf("TXT = %q", got)
	}
	if got := argAfter(f.runner.commands()[0], "--sub-format"); got != "vtt/srt" {
		t.Fatalf("--sub-format = %q, want vtt/srt", got)
	}
}

func TestExportFailureLeavesNoPublishedFiles(t *testing.T) {
	f := newFixture(t)
	f.content = "WEBVTT\n\ninvalid data\n"
	if _, err := f.download(nil, nil, nil); err == nil {
		t.Fatal("expected parse failure")
	}
	assertWorkspaceEmpty(t, f)
}

func TestLaterTrackFailureDoesNotPublishFirstTrack(t *testing.T) {
	f := newFixture(t)
	original := f.runner.runFunc
	calls := 0
	f.runner.runFunc = func(cmd []string, onLine func(string) error, onStart func(int)) (int, string, error) {
		calls++
		if calls == 2 {
			return -1, "", errors.New("second download failed")
		}
		return original(cmd, onLine, onStart)
	}
	_, err := f.download([]Track{makeTrack("en", "platform", nil, ""), makeTrack("en", "automatic", nil, "")}, []string{"txt"}, nil)
	if err == nil || !strings.Contains(err.Error(), "second download failed") {
		t.Fatalf("expected second download failure, got %v", err)
	}
	assertWorkspaceEmpty(t, f)
}

func TestNonNativeFormatUsesManagedFFmpegAndChecksOutput(t *testing.T) {
	f := newFixture(t)
	f.ext = "ass"
	f.content = "ASS input"
	var convertCalls [][]string
	f.convert = func(cmd []string) error {
		convertCalls = append(convertCalls, append([]string(nil), cmd...))
		return os.WriteFile(cmd[len(cmd)-1], []byte(sampleVTT), 0o644)
	}
	var pids []int
	files, err := f.download([]Track{makeTrack("en", "platform", []string{"ass"}, "")}, []string{"txt"}, func(o *Options) {
		o.OnProcessStarted = func(pid int) { pids = append(pids, pid) }
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(convertCalls) != 1 || f.runner.callCount() != 2 {
		t.Fatalf("expected one yt-dlp and one ffmpeg call, converts=%d calls=%d", len(convertCalls), f.runner.callCount())
	}
	convertCmd := convertCalls[0]
	if len(convertCmd) != 6 || convertCmd[0] != "ffmpeg" || !reflect.DeepEqual(convertCmd[1:4], []string{"-nostdin", "-y", "-i"}) ||
		!strings.HasSuffix(convertCmd[4], "source.ass") || !strings.HasSuffix(convertCmd[5], "normalized.vtt") {
		t.Fatalf("unexpected ffmpeg command: %v", convertCmd)
	}
	if len(files) != 1 || readTextFile(t, files[0]) != "Hello & world\nline two\n\nHello & world\nline two\n" {
		t.Fatalf("unexpected converted output: %v", files)
	}
	if !reflect.DeepEqual(pids, []int{1234, 4242}) {
		t.Fatalf("process callbacks = %v", pids)
	}

	t.Run("conversion error", func(t *testing.T) {
		f := newFixture(t)
		f.ext = "ass"
		f.content = "ASS input"
		f.convert = func(cmd []string) error { return errors.New("conversion failed") }
		_, err := f.download([]Track{makeTrack("en", "platform", []string{"ass"}, "")}, []string{"txt"}, nil)
		if err == nil || !strings.Contains(err.Error(), "conversion failed") {
			t.Fatalf("expected conversion failure, got %v", err)
		}
		assertWorkspaceEmpty(t, f)
	})
	t.Run("conversion output missing", func(t *testing.T) {
		f := newFixture(t)
		f.ext = "ass"
		f.content = "ASS input"
		f.convert = func(cmd []string) error { return nil }
		_, err := f.download([]Track{makeTrack("en", "platform", []string{"ass"}, "")}, []string{"txt"}, nil)
		if err == nil || !strings.Contains(err.Error(), containmentError) {
			t.Fatalf("expected missing normalized output error, got %v", err)
		}
		assertWorkspaceEmpty(t, f)
	})
}

func TestRawCommentsPreserveBytesAndUseNoConverter(t *testing.T) {
	f := newFixture(t)
	f.ext = "json"
	f.content = "{\"raw\":\"chat\", \"duplicates\":[1,1]}\n"
	f.currentLanguage = "live_chat"
	comment := makeTrack("live_chat", "comment", []string{"json"}, "")
	files, err := DownloadComments(Options{URL: testURL, OutputDir: f.output, Workspace: f.workspace, Tracks: []Track{comment}, Runner: f.runner})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || f.runner.callCount() != 1 {
		t.Fatalf("unexpected comment result files=%v calls=%d", files, f.runner.callCount())
	}
	cmd := f.runner.commands()[0]
	if hasArg(cmd, "-nostdin") {
		t.Fatalf("comments must not invoke a converter: %v", cmd)
	}
	if got := argAfter(cmd, "--sub-format"); got != "json" {
		t.Fatalf("--sub-format = %q, want json", got)
	}
	if got := readTextFile(t, files[0]); got != f.content {
		t.Fatalf("raw comment bytes changed: %q", got)
	}
	if !strings.Contains(files[0], "_comment_") || !strings.HasSuffix(files[0], ".json") {
		t.Fatalf("unexpected comment filename: %q", files[0])
	}
	if got, want := dirEntries(t, f.workspace), files; !reflect.DeepEqual(got, want) {
		t.Fatalf("workspace entries = %v, want %v", got, want)
	}
}

func TestXMLDanmakuPreservesRawFile(t *testing.T) {
	f := newFixture(t)
	f.ext = "xml"
	f.content = "<i><d p=\"1\">hi</d></i>"
	f.currentLanguage = "danmaku"
	comment := makeTrack("danmaku", "comment", []string{"xml"}, "")
	files, err := DownloadComments(Options{URL: testURL, OutputDir: f.output, Workspace: f.workspace, Tracks: []Track{comment}, Runner: f.runner})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || readTextFile(t, files[0]) != f.content || !strings.HasSuffix(files[0], ".xml") {
		t.Fatalf("unexpected XML comment result: %v", files)
	}
}

func TestCommentCannotEnterSubtitleConversion(t *testing.T) {
	f := newFixture(t)
	_, err := f.download([]Track{makeTrack("live_chat", "comment", []string{"json"}, "")}, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "字幕与评论轨道不能混用") {
		t.Fatalf("expected mixed-source error, got %v", err)
	}
	if f.runner.callCount() != 0 {
		t.Fatal("mixed comment track must not start yt-dlp")
	}
	_, err = DownloadComments(Options{URL: testURL, OutputDir: f.output, Workspace: f.workspace, Tracks: []Track{makeTrack("en", "platform", nil, "")}, Runner: f.runner})
	if err == nil || !strings.Contains(err.Error(), "字幕与评论轨道不能混用") {
		t.Fatalf("expected mixed-source error for comments, got %v", err)
	}
	if f.runner.callCount() != 0 {
		t.Fatal("non-comment track must not start a comment download")
	}
}

func TestInvalidFormatAndDuplicateTracksFail(t *testing.T) {
	f := newFixture(t)
	if _, err := f.download(nil, []string{"pdf"}, nil); err == nil || !strings.Contains(err.Error(), "字幕导出仅支持 srt/txt/vtt") {
		t.Fatalf("unexpected invalid format error: %v", err)
	}
	if f.runner.callCount() != 0 {
		t.Fatal("invalid format must not start yt-dlp")
	}
	if _, err := DownloadSubtitles(Options{URL: testURL, OutputDir: f.output, Workspace: f.workspace, Tracks: []Track{makeTrack("en", "platform", nil, "")}, Runner: f.runner}); err == nil || !strings.Contains(err.Error(), "请选择字幕导出格式") {
		t.Fatalf("unexpected empty format error: %v", err)
	}
	if _, err := f.download([]Track{makeTrack("en", "platform", nil, ""), makeTrack("en", "platform", nil, "")}, []string{"txt"}, nil); err == nil || !strings.Contains(err.Error(), "不能重复选择同一字幕轨道") {
		t.Fatalf("unexpected duplicate track error: %v", err)
	}
	assertWorkspaceEmpty(t, f)
}

func TestDirectDownloadIsolatedAndDoesNotOverwriteExisting(t *testing.T) {
	f := newFixture(t)
	track := []Track{makeTrack("en", "platform", nil, "")}
	first, err := DownloadSubtitles(Options{URL: testURL, OutputDir: f.output, Tracks: track, Formats: []string{"txt"}, Runner: f.runner})
	if err != nil {
		t.Fatal(err)
	}
	second, err := DownloadSubtitles(Options{URL: testURL, OutputDir: f.output, Tracks: track, Formats: []string{"txt"}, Runner: f.runner})
	if err != nil {
		t.Fatal(err)
	}
	if first[0] == second[0] || len(first) != 1 || len(second) != 1 {
		t.Fatalf("direct downloads collided: %v vs %v", first, second)
	}
	entries := dirEntries(t, f.output)
	fileCount := 0
	for _, entry := range entries {
		name := filepath.Base(entry)
		if strings.HasPrefix(name, "._subtitle_") {
			t.Fatalf("temporary directory left behind: %s", name)
		}
		if info, err := os.Stat(entry); err == nil && !info.IsDir() {
			fileCount++
		}
	}
	if fileCount != 2 {
		t.Fatalf("expected two output files, found %d in %v", fileCount, entries)
	}
}

func TestEmptyQueueWorkspaceUsesOutputDir(t *testing.T) {
	f := newFixture(t)
	files, err := DownloadSubtitles(Options{URL: testURL, OutputDir: f.output, Workspace: "", Tracks: []Track{makeTrack("en", "platform", nil, "")}, Formats: []string{"txt"}, Runner: f.runner})
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.Abs(f.output)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || filepath.Clean(filepath.Dir(files[0])) != filepath.Clean(resolved) {
		t.Fatalf("empty workspace fallback put output in wrong place: %v", files)
	}
	if got := readTextFile(t, files[0]); got != "Hello & world\nline two\n\nHello & world\nline two\n" {
		t.Fatalf("TXT = %q", got)
	}
	assertWorkspaceEmpty(t, f)
	for _, entry := range dirEntries(t, f.output) {
		if strings.HasPrefix(filepath.Base(entry), "._subtitle_") {
			t.Fatalf("temporary directory left behind in output: %s", entry)
		}
	}
}

func TestCancellationCheckpointsStopLaterWorkAndPublication(t *testing.T) {
	stages := []struct {
		name        string
		runnerCalls int
	}{
		{"正在准备字幕下载", 0},
		{"正在下载字幕轨道", 0},
		{"正在解析字幕文本", 1},
		{"正在导出字幕: txt", 1},
		{"正在保存字幕产物", 1},
	}
	for _, tc := range stages {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			sentinel := errors.New("任务已取消")
			logFn := func(message string) error {
				if strings.HasPrefix(message, tc.name) {
					return sentinel
				}
				return nil
			}
			_, err := f.download(nil, []string{"srt", "txt", "vtt"}, func(o *Options) { o.Log = logFn })
			if !errors.Is(err, sentinel) {
				t.Fatalf("expected original cancellation error, got %v", err)
			}
			if f.runner.callCount() != tc.runnerCalls {
				t.Fatalf("runner calls = %d, want %d", f.runner.callCount(), tc.runnerCalls)
			}
			assertWorkspaceEmpty(t, f)
		})
	}
}

func TestCancellationBeforeConversionDoesNotLaunchFFmpeg(t *testing.T) {
	f := newFixture(t)
	f.ext = "ass"
	f.content = "ASS input"
	sentinel := errors.New("任务已取消")
	_, err := f.download([]Track{makeTrack("en", "platform", []string{"ass"}, "")}, []string{"txt"}, func(o *Options) {
		o.Log = func(message string) error {
			if strings.HasPrefix(message, "正在本地转换字幕源格式") {
				return sentinel
			}
			return nil
		}
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected original cancellation error, got %v", err)
	}
	for _, cmd := range f.runner.commands() {
		if hasArg(cmd, "-nostdin") {
			t.Fatalf("ffmpeg must not launch: %v", cmd)
		}
	}
	if f.runner.callCount() != 1 {
		t.Fatalf("only the yt-dlp fetch should have run, runner calls = %d", f.runner.callCount())
	}
	assertWorkspaceEmpty(t, f)
}

func TestCancellationBetweenTracksDoesNotStartSecondDownload(t *testing.T) {
	f := newFixture(t)
	sentinel := errors.New("任务已取消")
	_, err := f.download([]Track{makeTrack("en", "platform", nil, ""), makeTrack("en", "automatic", nil, "")}, []string{"txt"}, func(o *Options) {
		o.Log = func(message string) error {
			if strings.HasPrefix(message, "正在下载字幕轨道 (2/2)") {
				return sentinel
			}
			return nil
		}
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected original cancellation error, got %v", err)
	}
	if f.runner.callCount() != 1 {
		t.Fatalf("runner calls = %d, want 1", f.runner.callCount())
	}
	assertWorkspaceEmpty(t, f)
}

func TestCancellationBeforeCommentCopyDoesNotExport(t *testing.T) {
	f := newFixture(t)
	f.ext = "json"
	f.content = "{\"raw\":\"chat\"}"
	f.currentLanguage = "live_chat"
	sentinel := errors.New("任务已取消")
	comment := makeTrack("live_chat", "comment", []string{"json"}, "")
	_, err := DownloadComments(Options{
		URL:       testURL,
		OutputDir: f.output,
		Workspace: f.workspace,
		Tracks:    []Track{comment},
		Runner:    f.runner,
		Log: func(message string) error {
			if strings.HasPrefix(message, "正在导出原始评论") {
				return sentinel
			}
			return nil
		},
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected original cancellation error, got %v", err)
	}
	if f.runner.callCount() != 1 {
		t.Fatalf("runner calls = %d, want 1", f.runner.callCount())
	}
	assertWorkspaceEmpty(t, f)
}

func TestCancelledWorkspaceIsNotRecreated(t *testing.T) {
	f := newFixture(t)
	if err := os.Remove(f.workspace); err != nil {
		t.Fatal(err)
	}
	_, err := f.download(nil, []string{"txt"}, nil)
	if err == nil {
		t.Fatal("expected missing workspace error")
	}
	if _, statErr := os.Stat(f.workspace); !os.IsNotExist(statErr) {
		t.Fatalf("cancelled workspace was recreated: %v", statErr)
	}
	if f.runner.callCount() != 0 {
		t.Fatal("missing workspace must not start yt-dlp")
	}
}

func TestContextCancellationStopsBeforeRunner(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := DownloadSubtitles(Options{URL: testURL, OutputDir: f.output, Workspace: f.workspace, Tracks: []Track{makeTrack("en", "platform", nil, "")}, Formats: []string{"txt"}, Context: ctx, Runner: f.runner})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if f.runner.callCount() != 0 {
		t.Fatal("cancelled context must not start yt-dlp")
	}
	assertWorkspaceEmpty(t, f)
}

func TestLogCancellationFromYtDlpOutputPreservesError(t *testing.T) {
	f := newFixture(t)
	sentinel := errors.New("任务已取消")
	f.runner.runFunc = func(cmd []string, onLine func(string) error, onStart func(int)) (int, string, error) {
		if err := onLine("[download] Destination: something"); err != nil {
			return -1, "", err
		}
		return 0, "", nil
	}
	_, err := f.download(nil, []string{"txt"}, func(o *Options) {
		o.Log = func(message string) error {
			if strings.HasPrefix(message, "[download]") {
				return sentinel
			}
			return nil
		}
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected original callback cancellation error, got %v", err)
	}
	assertWorkspaceEmpty(t, f)
}

func TestFormatDedupePreservingOrder(t *testing.T) {
	f := newFixture(t)
	files, err := f.download(nil, []string{"txt", "txt", "srt"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || filepath.Ext(files[0]) != ".txt" || filepath.Ext(files[1]) != ".srt" {
		t.Fatalf("format dedupe/order wrong: %v", files)
	}
}

func TestYtDlpLookupPriorityAndExtras(t *testing.T) {
	tools := t.TempDir()
	t.Setenv("VIDEOTOOLBOX_TOOLS_DIR", tools)
	ytdlpDir := filepath.Join(tools, "yt-dlp")
	if err := os.MkdirAll(ytdlpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"yt-dlp.exe", "deno.exe"} {
		if err := os.WriteFile(filepath.Join(ytdlpDir, name), []byte("fake"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ffmpegDir := filepath.Join(tools, "ffmpeg")
	if err := os.MkdirAll(ffmpegDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ffmpeg.exe", "ffprobe.exe"} {
		if err := os.WriteFile(filepath.Join(ffmpegDir, name), []byte("fake"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	exe, bundled := FindYtDlp()
	wantExe := filepath.Join(ytdlpDir, "yt-dlp.exe")
	if !bundled || exe != wantExe {
		t.Fatalf("FindYtDlp = %q bundled=%v, want %q bundled", exe, bundled, wantExe)
	}
	cmd, err := buildYtDlpCmd([]string{"--foo", "https://example.test"})
	if err != nil {
		t.Fatal(err)
	}
	wantCmd := []string{
		wantExe,
		"--js-runtimes", "deno:" + filepath.Join(ytdlpDir, "deno.exe"),
		"--ffmpeg-location", ffmpegDir,
		"--foo", "https://example.test",
	}
	if !reflect.DeepEqual(cmd, wantCmd) {
		t.Fatalf("buildYtDlpCmd = %v, want %v", cmd, wantCmd)
	}

	tools2 := t.TempDir()
	t.Setenv("VIDEOTOOLBOX_TOOLS_DIR", tools2)
	bin := t.TempDir()
	name := "yt-dlp"
	if runtime.GOOS == "windows" {
		name = "yt-dlp.exe"
	}
	if err := os.WriteFile(filepath.Join(bin, name), []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	exe2, bundled2 := FindYtDlp()
	if bundled2 || exe2 == "" || filepath.Base(exe2) != name {
		t.Fatalf("PATH fallback FindYtDlp = %q bundled=%v", exe2, bundled2)
	}
	cmd2, err := buildYtDlpCmd([]string{"u"})
	if err != nil {
		t.Fatal(err)
	}
	if len(cmd2) != 2 || cmd2[0] != exe2 || cmd2[1] != "u" {
		t.Fatalf("PATH fallback command = %v", cmd2)
	}

	t.Setenv("PATH", t.TempDir())
	if exe3, bundled3 := FindYtDlp(); exe3 != "" || bundled3 {
		t.Fatalf("expected no yt-dlp, got %q bundled=%v", exe3, bundled3)
	}
	if _, err := buildYtDlpCmd(nil); err == nil || !strings.Contains(err.Error(), "未找到 yt-dlp") {
		t.Fatalf("expected missing yt-dlp error, got %v", err)
	}
}

func TestYtDlpErrorFormattingAndNoise(t *testing.T) {
	signIn := buildYtDlpError(7, []string{"ERROR: Sign in to confirm you are not a bot"})
	if !strings.Contains(signIn, "YouTube 要求登录确认") || !strings.Contains(signIn, "yt-dlp 退出码: 7") {
		t.Fatalf("sign-in message = %q", signIn)
	}
	detail := buildYtDlpError(3, []string{"WARNING: x", "ERROR: " + strings.Repeat("a", 250)})
	if !strings.Contains(detail, "yt-dlp 退出码: 3，目标文件不存在或不完整") || !strings.Contains(detail, "错误: ERROR: ") {
		t.Fatalf("generic error = %q", detail)
	}
	if !strings.Contains(detail, strings.Repeat("a", 193)) || strings.Contains(detail, strings.Repeat("a", 194)) {
		t.Fatalf("error line was not truncated to 200 runes: %q", detail)
	}
	noiseLines := []string{"[debug] noise", "[https @ 0x1aF] Opening", "frame= 1 fps=0", "size= 1kB", "video:0", "muxing overhead: 1kB"}
	nonNoise := []string{"[download] Destination: x", "ERROR: boom", "hello"}
	for _, line := range noiseLines {
		if !isYtDlpNoise(line) {
			t.Errorf("%q should be noise", line)
		}
	}
	for _, line := range nonNoise {
		if isYtDlpNoise(line) {
			t.Errorf("%q should not be noise", line)
		}
	}
}

func TestRunYtDlpErrorReporting(t *testing.T) {
	t.Run("generic failure dumps diagnostics", func(t *testing.T) {
		f := newFixture(t)
		f.runner.runFunc = func(cmd []string, onLine func(string) error, onStart func(int)) (int, string, error) {
			for _, line := range []string{"[debug] noise", "[https @ 0x1] Opening", "frame= 1 fps=0", "WARNING: warn", "ERROR: boom"} {
				if err := onLine(line); err != nil {
					return -1, "", err
				}
			}
			return 4, "", nil
		}
		var logs []string
		_, err := f.download(nil, []string{"txt"}, func(o *Options) {
			o.Log = func(message string) error { logs = append(logs, message); return nil }
		})
		if err == nil || !strings.Contains(err.Error(), "yt-dlp 执行失败: yt-dlp 退出码: 4") || !strings.Contains(err.Error(), "错误: ERROR: boom") {
			t.Fatalf("unexpected error: %v", err)
		}
		diagIndex := -1
		for i, message := range logs {
			if strings.Contains(message, "yt-dlp 详细输出尾部（诊断）") {
				diagIndex = i
				break
			}
		}
		if diagIndex < 0 {
			t.Fatalf("missing diagnostic replay header in %q", logs)
		}
		beforeDump := strings.Join(logs[:diagIndex], "\n")
		if strings.Contains(beforeDump, "[debug] noise") || strings.Contains(beforeDump, "frame=") {
			t.Fatalf("noise lines must not be logged before failure: %q", beforeDump)
		}
		afterDump := strings.Join(logs[diagIndex:], "\n")
		if !strings.Contains(afterDump, "  [debug] noise") || !strings.Contains(afterDump, "  frame= 1 fps=0") {
			t.Fatalf("diagnostic tail should replay buffered noise: %q", afterDump)
		}
		if !strings.Contains(beforeDump, "WARNING: warn") || !strings.Contains(beforeDump, "ERROR: boom") {
			t.Fatalf("missing log lines: %q", beforeDump)
		}
	})
	t.Run("sign in gets dedicated message", func(t *testing.T) {
		f := newFixture(t)
		f.runner.runFunc = func(cmd []string, onLine func(string) error, onStart func(int)) (int, string, error) {
			_ = onLine("ERROR: Sign in to confirm you are not a bot")
			return 1, "", nil
		}
		_, err := f.download(nil, []string{"txt"}, nil)
		if err == nil || !strings.Contains(err.Error(), "YouTube 要求登录确认") || strings.Contains(err.Error(), "退出码") {
			t.Fatalf("unexpected sign-in error: %v", err)
		}
	})
}

func TestProcRunnerStreamsAndReturnsExitCode(t *testing.T) {
	t.Setenv("GO_WANT_SUBTITLE_HELPER", "1")
	cmd := []string{os.Args[0], "-test.run=TestSubtitleHelperProcess", "--", "3"}
	var lines []string
	var mu sync.Mutex
	var started bool
	code, tail, err := procRunner{}.Run(context.Background(), cmd, func(s string) error {
		mu.Lock()
		lines = append(lines, s)
		mu.Unlock()
		return nil
	}, func(pid int) { started = pid > 0 })
	if err != nil {
		t.Fatal(err)
	}
	if code != 3 || !started {
		t.Fatalf("code=%d started=%v", code, started)
	}
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "subtitle-helper-line") || !strings.Contains(tail, "subtitle-helper-line") || !strings.Contains(joined, "subtitle-helper-stderr") {
		t.Fatalf("missing streamed lines: lines=%q tail=%q", joined, tail)
	}
}

func TestProcRunnerCancellationKillsProcess(t *testing.T) {
	t.Setenv("GO_WANT_SUBTITLE_HELPER", "1")
	cmd := []string{os.Args[0], "-test.run=TestSubtitleHelperProcess", "--", "sleep"}
	sentinel := errors.New("取消")
	start := time.Now()
	_, _, err := procRunner{}.Run(context.Background(), cmd, func(s string) error {
		if strings.Contains(s, "subtitle-helper-ready") {
			return sentinel
		}
		return nil
	}, nil)
	if !errors.Is(err, sentinel) {
		t.Fatalf("err = %v, want sentinel", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("cancellation took %v", elapsed)
	}
}

func TestSubtitleHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_SUBTITLE_HELPER") != "1" {
		return
	}
	args := os.Args
	for i, arg := range args {
		if arg == "--" {
			args = args[i+1:]
			break
		}
	}
	mode := ""
	if len(args) > 0 {
		mode = args[0]
	}
	if mode == "sleep" {
		fmt.Println("subtitle-helper-ready")
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
	fmt.Println("subtitle-helper-line")
	fmt.Fprintln(os.Stderr, "subtitle-helper-stderr")
	code := 0
	if parsed, err := strconv.Atoi(mode); err == nil {
		code = parsed
	}
	os.Exit(code)
}
