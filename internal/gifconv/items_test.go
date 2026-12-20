package gifconv

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLooksLikeAnimatedAndEntryKindVectors(t *testing.T) {
	gifEntries := []map[string]any{
		{},
		{"duration": nil},
		{"duration": 0},
		{"duration": 0.0, "width": 0, "height": 0, "resolution": ""},
		{"duration": 0, "width": 0.0, "resolution": ""},
		{"id": "pic", "ext": "jpg"},
		{"duration": false},
	}
	for i, e := range gifEntries {
		if !LooksLikeAnimated(e) {
			t.Errorf("gif vector %d %v: LooksLikeAnimated = false, want true", i, e)
		}
		if got := EntryKind(e); got != KindGIF {
			t.Errorf("gif vector %d %v: EntryKind = %q, want gif", i, e, got)
		}
	}
	nonGif := []map[string]any{
		{"duration": 3.5},
		{"duration": 3.5, "width": 640},
		{"duration": 1.0, "resolution": "1280x720"},
		{"duration": "0"}, // Python: non-empty string is not in (None, 0)
	}
	for i, e := range nonGif {
		if LooksLikeAnimated(e) {
			t.Errorf("non-gif vector %d %v: LooksLikeAnimated = true, want false", i, e)
		}
		if got := EntryKind(e); got != KindVideo {
			t.Errorf("video vector %d %v: EntryKind = %q, want video", i, e, got)
		}
	}
	noneEntries := []map[string]any{
		{"duration": 0, "width": 320},
		{"duration": nil, "height": 180},
		{"duration": 0.0, "resolution": "320x180"},
		{"duration": 0.0, "width": 0, "height": 240, "resolution": ""},
	}
	for i, e := range noneEntries {
		if LooksLikeAnimated(e) {
			t.Errorf("none vector %d %v: LooksLikeAnimated = true, want false", i, e)
		}
		if got := EntryKind(e); got != KindNone {
			t.Errorf("none vector %d %v: EntryKind = %q, want none", i, e, got)
		}
	}
}

func TestBuildItemsOrderingIndexAndVideoNo(t *testing.T) {
	info := map[string]any{
		"title":    "推文文本",
		"uploader": "作者A",
		"entries": []any{
			map[string]any{"title": "video one", "duration": 3.0, "width": 640.0, "height": 360.0, "url": "u1", "thumbnails": []any{map[string]any{"url": "cover-v1"}}},
			map[string]any{"title": "gif one", "duration": nil, "webpage_url": "wp2", "thumbnails": []any{map[string]any{"url": "cover-g2"}}},
			map[string]any{"title": "none", "duration": 0.0, "width": 100.0, "url": "u3"},
			map[string]any{"title": "gif two", "duration": 0.0, "thumbnail": "cover-g4-fallback", "url": "u4"},
			map[string]any{"title": "video two", "duration": 12.5, "width": 1280.0, "url": "u5", "thumbnail": "cover-v5"},
		},
	}
	got := buildItems(info)
	if got.Title != "推文文本" || got.Channel != "作者A" {
		t.Fatalf("title/channel = %q/%q", got.Title, got.Channel)
	}
	if len(got.Items) != 4 {
		t.Fatalf("items len = %d, want 4: %+v", len(got.Items), got.Items)
	}
	wantOrder := []struct {
		index   int
		kind    string
		title   string
		url     string
		cover   string
		videoNo int
		dur     float64
	}{
		{2, KindGIF, "gif one", "wp2", "cover-g2", 0, 0},
		{4, KindGIF, "gif two", "u4", "cover-g4-fallback", 0, 0},
		{1, KindVideo, "video one", "u1", "cover-v1", 1, 3.0},
		{5, KindVideo, "video two", "u5", "cover-v5", 2, 12.5},
	}
	for i, w := range wantOrder {
		it := got.Items[i]
		if it.Index != w.index || it.Kind != w.kind || it.Title != w.title || it.URL != w.url || it.CoverURL != w.cover || it.VideoNo != w.videoNo || it.Duration != w.dur {
			t.Errorf("item[%d] = %+v, want %+v", i, it, w)
		}
	}
}

func TestBuildItemsSingleFormFallbacksAndEmpty(t *testing.T) {
	// Single info-form video: entries empty -> entries or [info]; top fields read from info.
	single := map[string]any{"title": "single", "channel": "ch", "duration": 5.0, "width": 640.0, "url": "u", "thumbnail": "th"}
	got := buildItems(single)
	if len(got.Items) != 1 || got.Items[0].Kind != KindVideo || got.Items[0].Index != 1 || got.Items[0].VideoNo != 1 || got.Items[0].CoverURL != "th" {
		t.Fatalf("single info items = %+v", got.Items)
	}
	// Top-level title/channel missing: fall back to first filtered entry.
	topFallback := map[string]any{"entries": []any{map[string]any{"title": "entry title", "channel": "entry ch", "duration": nil}}}
	got = buildItems(topFallback)
	if got.Title != "entry title" || got.Channel != "entry ch" {
		t.Fatalf("entry fallback title/channel = %q/%q", got.Title, got.Channel)
	}
	// All entries have resolution but no duration -> none are listed; non-nil empty slice.
	empty := map[string]any{"title": "only pics", "entries": []any{map[string]any{"duration": 0.0, "width": 120.0}}}
	got = buildItems(empty)
	if got.Items == nil || len(got.Items) != 0 {
		t.Fatalf("empty items = %#v, want non-nil empty slice", got.Items)
	}
	if got.Title != "only pics" {
		t.Fatalf("empty-result title = %q", got.Title)
	}
	// Empty entries list with no duration/resolution behaves like a single gif entry.
	gifInfo := map[string]any{"entries": []any{}, "title": "t", "thumbnail": "x"}
	got = buildItems(gifInfo)
	if len(got.Items) != 1 || got.Items[0].Kind != KindGIF || got.Items[0].Index != 1 || got.Items[0].CoverURL != "x" {
		t.Fatalf("empty-entries info = %+v", got.Items)
	}
}

func writeJSONFixture(t *testing.T, path string, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func readArgvLog(t *testing.T, path string) [][]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read argv log: %v", err)
	}
	var out [][]string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var args []string
		if err := json.Unmarshal([]byte(line), &args); err != nil {
			t.Fatalf("bad argv log line %q: %v", line, err)
		}
		out = append(out, args)
	}
	return out
}

func TestFetchItemsWithFakeYTDLP(t *testing.T) {
	dir := t.TempDir()
	infoPath := filepath.Join(dir, "info.json")
	argvLog := filepath.Join(dir, "argv.log")
	info := map[string]any{
		"title":   "推文 标题",
		"channel": "作者",
		"entries": []any{
			map[string]any{"duration": 7.0, "width": 640.0, "height": 360.0, "title": "视频 1", "url": "https://example/v1", "thumbnail": "https://img/v1.jpg"},
			map[string]any{"title": "动图 1", "url": "https://example/g1", "thumbnail": "https://img/g1.jpg", "thumbnails": []any{map[string]any{"url": "https://img/g1-first.jpg"}}},
			map[string]any{"duration": 0.0, "width": 100.0, "title": "skip me", "url": "https://example/x"},
			map[string]any{"title": "动图 2", "url": "https://example/g2", "thumbnail": "https://img/g2.jpg", "thumbnails": []any{}},
		},
	}
	writeJSONFixture(t, infoPath, info)
	t.Setenv("GIFCONV_HELPER", "ytdlp")
	t.Setenv("GIFCONV_FAKE_INFO", infoPath)
	t.Setenv("GIFCONV_FAKE_ARGV_LOG", argvLog)
	var logs []string
	opts := Options{YTDLP: selfExecutable(t), ToolsDir: filepath.Join(dir, "empty_tools"), Log: func(s string) { logs = append(logs, s) }}
	got, err := FetchItems("https://x.com/a/status/12345", opts)
	if err != nil {
		t.Fatalf("FetchItems: %v", err)
	}
	if got.Title != "推文 标题" || got.Channel != "作者" {
		t.Fatalf("title/channel = %q/%q", got.Title, got.Channel)
	}
	if len(got.Items) != 3 {
		t.Fatalf("items = %+v, want 3", got.Items)
	}
	want := []struct {
		index   int
		kind    string
		videoNo int
	}{
		{2, KindGIF, 0}, {4, KindGIF, 0}, {1, KindVideo, 1},
	}
	for i, w := range want {
		it := got.Items[i]
		if it.Index != w.index || it.Kind != w.kind || it.VideoNo != w.videoNo {
			t.Errorf("item[%d] = %+v, want %+v", i, it, w)
		}
	}
	if got.Items[0].CoverURL != "https://img/g1-first.jpg" || got.Items[1].CoverURL != "https://img/g2.jpg" || got.Items[2].CoverURL != "https://img/v1.jpg" {
		t.Errorf("covers = %q / %q / %q", got.Items[0].CoverURL, got.Items[1].CoverURL, got.Items[2].CoverURL)
	}
	calls := readArgvLog(t, argvLog)
	if len(calls) != 1 {
		t.Fatalf("yt-dlp calls = %d, want 1", len(calls))
	}
	wantArgs := []string{"-J", "--no-warnings", "--encoding", "utf-8", "https://x.com/a/status/12345"}
	if strings.Join(calls[0], "\x00") != strings.Join(wantArgs, "\x00") {
		t.Errorf("argv = %q, want %q", calls[0], wantArgs)
	}
	if len(logs) == 0 || logs[len(logs)-1] != "条目解析完成: 推文 标题, 共 2 个动图、1 个视频" {
		t.Errorf("logs = %q", logs)
	}

	// JSON failure surfaces yt-dlp's error output.
	t.Setenv("GIFCONV_FAKE_FAIL_JSON", "1")
	if _, err := FetchItems("https://x.com/a/status/12345", opts); err == nil || !strings.Contains(err.Error(), "ERROR: fake json failure") {
		t.Errorf("json failure error = %v", err)
	}
}

func TestFetchItemsMissingYTDLP(t *testing.T) {
	emptyPath := t.TempDir()
	t.Setenv("PATH", emptyPath)
	_, err := FetchItems("https://x.com/a/status/1", Options{ToolsDir: t.TempDir(), YTDLPDir: filepath.Join(t.TempDir(), "yt-dlp")})
	if !errors.Is(err, ErrYTDLPNotFound) {
		t.Fatalf("missing yt-dlp error = %v, want ErrYTDLPNotFound", err)
	}
}
