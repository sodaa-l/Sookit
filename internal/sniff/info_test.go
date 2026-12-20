package sniff

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const xMissingCodecJSON = `{
  "title": "X test", "id": "2112548568364192083", "extractor": "twitter", "duration": 83,
  "channel": "author", "thumbnail": "https://pbs.twimg.com/ext_tw_video_thumb/1/pu/img/a.jpg",
  "formats": [
    {"format_id":"hls-audio-32000-Audio","ext":"mp4","vcodec":"none","tbr":32},
    {"format_id":"hls-audio-64000-Audio","ext":"mp4","vcodec":"none","tbr":64},
    {"format_id":"hls-audio-128000-Audio","ext":"mp4","vcodec":"none","tbr":128},
    {"format_id":"hls-269","ext":"mp4","vcodec":"avc1.64001F","acodec":"none","height":270,"tbr":100},
    {"format_id":"hls-740","ext":"mp4","vcodec":"avc1.64001F","acodec":"none","height":708,"tbr":300},
    {"format_id":"http-2176","ext":"mp4","height":708,"filesize":1000000},
    {"format_id":"hls-740","ext":"mp4","vcodec":"avc1.000000","acodec":"none","height":999}
  ]
}`

func TestParseInfoXMissingCodecDecision57(t *testing.T) {
	info, err := ParseInfo([]byte(xMissingCodecJSON))
	if err != nil {
		t.Fatalf("ParseInfo: %v", err)
	}
	if info.Title != "X test" || info.ID != "2112548568364192083" || info.Extractor != "twitter" || info.Duration != 83 {
		t.Errorf("top fields = %+v", info)
	}
	if info.Channel != "author" {
		t.Errorf("channel = %q", info.Channel)
	}
	if len(info.Formats) != 6 {
		t.Fatalf("duplicate format_id must be dropped, got %d formats", len(info.Formats))
	}
	byID := map[string]Format{}
	for _, f := range info.Formats {
		byID[f.FormatID] = f
	}
	a32 := byID["hls-audio-32000-Audio"]
	if a32.Type != TypeAudioOnly || a32.Height != 0 || a32.Abr != 32 || a32.Quality != "32kbps" {
		t.Errorf("audio entry = %+v", a32)
	}
	if a32.ACodec != "" || a32.VCodec != "" {
		t.Errorf("missing acodec must display empty, got %q/%q", a32.VCodec, a32.ACodec)
	}
	if a32.Ext != "mp4" {
		t.Errorf("ext = %q", a32.Ext)
	}
	v740 := byID["hls-740"]
	if v740.Type != TypeVideoOnly || v740.VCodec != "avc1" || v740.ACodec != "" || v740.Height != 708 || v740.Quality != "708p" {
		t.Errorf("video entry = %+v", v740)
	}
	mux := byID["http-2176"]
	if mux.Type != TypeVideoAudio {
		t.Errorf("both codecs missing must mean muxed (unknown=present), got %q", mux.Type)
	}
	if mux.VCodec != "" || mux.ACodec != "" || mux.Height != 708 || mux.Quality != "708p" || mux.Filesize != 1000000 {
		t.Errorf("muxed entry = %+v", mux)
	}
	if mux.SizeStr != "976.6KB" {
		t.Errorf("size_str = %q, want 976.6KB", mux.SizeStr)
	}
	if mux.Raw["format_id"] != "http-2176" || info.Raw["title"] != "X test" {
		t.Errorf("raw maps were not kept")
	}

	v := BuildViewOptions(info)
	if len(v.Video) != 2 {
		t.Fatalf("video options = %+v", v.Video)
	}
	o := v.Video[0]
	if o.Title != "708p" || o.Spec != "hls-740+hls-audio-128000-Audio" {
		t.Errorf("708p card = %+v", o)
	}
	if o.Subtitle != "avc1+音频 · mp4" {
		t.Errorf("X 708p subtitle = %q, want decision-57 form", o.Subtitle)
	}
	if o.ShortSubtitle != "mp4" {
		t.Errorf("X 708p short = %q", o.ShortSubtitle)
	}
	if v.Video[1].Title != "270p" || v.Video[1].Spec != "hls-269+hls-audio-128000-Audio" {
		t.Errorf("270p card = %+v", v.Video[1])
	}
	for _, o := range v.Video {
		if strings.Contains(o.Subtitle, "无音频流") || strings.Contains(o.ShortSubtitle, "无音频流") {
			t.Errorf("must not report missing audio: %+v", o)
		}
	}
	if got := audioTitles(v.Audio); len(got) != 3 || got[0] != "128kbps" || got[1] != "64kbps" || got[2] != "32kbps" {
		t.Errorf("audio titles = %v", got)
	}
	for i, want := range []string{"hls-audio-128000-Audio", "hls-audio-64000-Audio", "hls-audio-32000-Audio"} {
		if v.Audio[i].Spec != want || v.Audio[i].ID != "a_"+want {
			t.Errorf("audio[%d] = %+v", i, v.Audio[i])
		}
		if v.Audio[i].Subtitle != "mp4" {
			t.Errorf("audio[%d] subtitle = %q", i, v.Audio[i].Subtitle)
		}
	}
}

func TestParseInfo233And234UnknownBitrateQuality(t *testing.T) {
	raw := `{
  "title": "YouTube", "extractor": "youtube", "id": "c7REvlMKFro", "uploader": "Uploader",
  "formats": [
    {"format_id":"137","ext":"mp4","vcodec":"avc1.640028","acodec":"none","height":1080,"fps":30,"filesize":1048576},
    {"format_id":"233","ext":"mp4","vcodec":"none","acodec":null,"format_note":"Default, low","language":"ko"},
    {"format_id":"234","ext":"mp4","vcodec":"none","acodec":null,"format_note":"Default, high","language":"ko"}
  ]
}`
	info, err := ParseInfo([]byte(raw))
	if err != nil {
		t.Fatalf("ParseInfo: %v", err)
	}
	if info.Channel != "Uploader" || info.Uploader != "Uploader" {
		t.Errorf("channel fallback to uploader failed: %q / %q", info.Channel, info.Uploader)
	}
	if len(info.Thumbnails) != 5 {
		t.Fatalf("youtube thumbnails = %d, want 5", len(info.Thumbnails))
	}
	if info.Thumbnails[0].URL != "https://i.ytimg.com/vi/c7REvlMKFro/maxresdefault.jpg" {
		t.Errorf("maxres URL = %q", info.Thumbnails[0].URL)
	}
	byID := map[string]Format{}
	for _, f := range info.Formats {
		byID[f.FormatID] = f
	}
	if f := byID["233"]; f.Type != TypeAudioOnly || f.Quality != "Default, low" || f.FormatNote != "Default, low" || f.Abr != 0 || f.Height != 0 {
		t.Errorf("233 = %+v", f)
	}
	if f := byID["234"]; f.Type != TypeAudioOnly || f.Quality != "Default, high" || f.Abr != 0 {
		t.Errorf("234 = %+v", f)
	}
	if f := byID["137"]; f.Type != TypeVideoOnly || f.VCodec != "avc1" || f.Quality != "1080p 30fps" || f.FPS != 30 {
		t.Errorf("137 = %+v", f)
	}
	v := BuildViewOptions(info)
	if len(v.Video) != 1 || v.Video[0].Spec != "137+233" {
		t.Fatalf("video = %+v", v.Video)
	}
	if v.Video[0].Subtitle != "avc1+音频 · mp4 · 约 1.0MB" {
		t.Errorf("video subtitle = %q", v.Video[0].Subtitle)
	}
	if got := audioTitles(v.Audio); len(got) != 2 || got[0] != "Default, low" || got[1] != "Default, high" {
		t.Errorf("audio titles = %v", got)
	}
	if got := audioTitles(v.Audio); strings.Contains(got[0], "kbps") {
		t.Errorf("unknown bitrate must not display kbps: %q", got[0])
	}
	if v.Audio[0].ID != "a_233" || v.Audio[1].ID != "a_234" {
		t.Errorf("audio ids = %q/%q", v.Audio[0].ID, v.Audio[1].ID)
	}
}

func TestParseInfoRowKindsAndRawFields(t *testing.T) {
	raw := `{
  "title": "T", "duration": 12.5, "channel": "", "uploader": "U", "id": "vid", "extractor": "generic",
  "webpage_url": "https://example.test/v", "description": "desc",
  "thumbnail": "https://example.test/best.jpg",
  "thumbnails": [{"id":"a","url":"https://example.test/a.jpg","preference":1,"width":100,"height":50},
                 {"id":"b","url":"https://example.test/best.jpg","preference":2}],
  "subtitles": {"en": [{"ext":"vtt","name":"English","url":"https://example.test/en.vtt"}]},
  "automatic_captions": {"en": [{"ext":"json3","name":"English (auto)","url":"https://example.test/en.json3"}], "ko": []},
  "live_status": "was_live", "is_live": false,
  "formats": [
    {"format_id":"hls-1","ext":"mp4","vcodec":"none","acodec":"mp4a.40.2","tbr":128.6,"filesize_approx":1234567,"language":"en","language_preference":10},
    {"format_id":"hls-2","ext":"mp4","vcodec":"avc1.4d401f","acodec":"mp4a.40.2","height":720,"tbr":1500.5,"fps":29.97,"language_code":"ja"},
    {"format_id":"sb0","ext":"mhtml","vcodec":"none","acodec":"none"},
    {"format_id":"v","ext":"webm","vcodec":"vp9","acodec":"none","height":480,"fps":59.94}
  ]
}`
	info, err := ParseInfo([]byte(raw))
	if err != nil {
		t.Fatalf("ParseInfo: %v", err)
	}
	if info.Duration != 12.5 || info.Channel != "U" || info.Uploader != "U" || info.WebpageURL != "https://example.test/v" || info.Description != "desc" {
		t.Errorf("top fields = %+v", info)
	}
	if info.LiveStatus != "was_live" || info.IsLive {
		t.Errorf("live fields = %q/%v", info.LiveStatus, info.IsLive)
	}
	if len(info.Formats) != 4 {
		t.Fatalf("formats = %d", len(info.Formats))
	}
	a := info.Formats[0]
	if a.Type != TypeAudioOnly || a.Abr != 128 || a.Quality != "128kbps" || a.ACodec != "mp4a" || a.VCodec != "" {
		t.Errorf("hls-1 = %+v", a)
	}
	if a.Filesize != 1234567 || a.SizeStr == "" {
		t.Errorf("filesize_approx fallback: %+v", a)
	}
	if a.Language != "en" || a.LanguagePreference != 10 {
		t.Errorf("language fields = %q/%v", a.Language, a.LanguagePreference)
	}
	b := info.Formats[1]
	if b.Type != TypeVideoAudio || b.Quality != "720p" || b.FPS != 29 || b.Abr != 0 || b.Language != "ja" {
		t.Errorf("hls-2 = %+v", b)
	}
	if b.SizeStr != "" || b.Filesize != 0 {
		t.Errorf("hls-2 size = %+v", b)
	}
	sb := info.Formats[2]
	if sb.Type != TypeOther || sb.Quality != "" || sb.VCodec != "" || sb.ACodec != "" {
		t.Errorf("sb0 = %+v", sb)
	}
	v := info.Formats[3]
	if v.Type != TypeVideoOnly || v.Quality != "480p 59fps" || v.FPS != 59 {
		t.Errorf("59.94fps truncation = %+v", v)
	}
	if len(info.Subtitles["en"]) != 1 || info.Subtitles["en"][0].Ext != "vtt" || info.Subtitles["en"][0].Name != "English" || info.Subtitles["en"][0].URL != "https://example.test/en.vtt" {
		t.Errorf("subtitles = %+v", info.Subtitles)
	}
	if len(info.AutomaticCaptions["en"]) != 1 || info.AutomaticCaptions["en"][0].Ext != "json3" {
		t.Errorf("automatic captions = %+v", info.AutomaticCaptions)
	}
	if arr, ok := info.AutomaticCaptions["ko"]; !ok || len(arr) != 0 {
		t.Errorf("empty automatic caption language should be kept: %+v", info.AutomaticCaptions)
	}
	if len(info.Thumbnails) != 2 || info.Thumbnails[0].URL != "https://example.test/best.jpg" || info.Thumbnails[0].Width != 0 || info.Thumbnails[0].ID != "b" {
		t.Errorf("generic thumbnails = %+v", info.Thumbnails)
	}
}

func TestParseInfoErrorsAndScalars(t *testing.T) {
	if _, err := ParseInfo([]byte("not json")); err == nil {
		t.Errorf("garbage must fail")
	}
	if _, err := ParseInfo([]byte("null")); err == nil {
		t.Errorf("null must fail")
	}
	if _, err := ParseInfo([]byte(`{"title":"a"} trailing`)); err == nil {
		t.Errorf("trailing garbage must fail")
	}
	info, err := ParseInfo([]byte(`{"title":"only title"}`))
	if err != nil {
		t.Fatalf("minimal JSON: %v", err)
	}
	if info.Title != "only title" || info.Formats == nil || len(info.Formats) != 0 || len(info.Thumbnails) != 0 {
		t.Errorf("minimal info = %+v", info)
	}
	// No subtitle maps present -> non-nil empty maps so callers can range them.
	if info.Subtitles == nil || info.AutomaticCaptions == nil {
		t.Errorf("subtitle maps should be non-nil")
	}
}

// fakeBundledOpts points discovery at a temporary bundled yt-dlp dummy file.
func fakeBundledOpts(t *testing.T) *Options {
	t.Helper()
	toolsDir := t.TempDir()
	ytdlpDir := filepath.Join(toolsDir, "yt-dlp")
	if err := os.MkdirAll(ytdlpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ytdlpDir, exeName("yt-dlp")), []byte("dummy"), 0o644); err != nil {
		t.Fatal(err)
	}
	return &Options{ToolsDir: toolsDir, YTDLPDir: ytdlpDir, LookPath: func(string) (string, error) {
		return "", errors.New("not on PATH")
	}}
}

func withFakeRun(t *testing.T, fn func(ctx context.Context, argv []string) processResult) {
	t.Helper()
	old := runCommand
	runCommand = fn
	t.Cleanup(func() { runCommand = old })
}

func TestSniffUsesExpectedArgsAndWrapsErrors(t *testing.T) {
	opts := fakeBundledOpts(t)
	var gotArgv []string
	withFakeRun(t, func(ctx context.Context, argv []string) processResult {
		gotArgv = append([]string{}, argv...)
		return processResult{Output: `{"title":"Sniffed","id":"abc","extractor":"generic","formats":[{"format_id":"18","ext":"mp4","height":360,"vcodec":"avc1","acodec":"mp4a","filesize":1024}]}`, Code: 0}
	})
	info, err := Sniff(context.Background(), "https://example.test/watch?v=abc", opts)
	if err != nil {
		t.Fatalf("Sniff: %v", err)
	}
	if info.Title != "Sniffed" || len(info.Formats) != 1 || info.Formats[0].Type != TypeVideoAudio {
		t.Errorf("info = %+v", info)
	}
	wantPrefix := []string{filepath.Join(opts.YTDLPDir, exeName("yt-dlp")), "-J", "--no-warnings", "--encoding", "utf-8", "--no-playlist", "--write-auto-subs", "https://example.test/watch?v=abc"}
	if len(gotArgv) != len(wantPrefix) {
		t.Fatalf("argv = %v, want %v", gotArgv, wantPrefix)
	}
	for i := range wantPrefix {
		if gotArgv[i] != wantPrefix[i] {
			t.Errorf("argv[%d] = %q, want %q", i, gotArgv[i], wantPrefix[i])
		}
	}

	// Non-zero exit: stderr/stdout text becomes the error; Sniff wraps it.
	runCommand = func(ctx context.Context, argv []string) processResult {
		return processResult{Output: "ERROR: boom\n", Code: 1}
	}
	_, err = Sniff(context.Background(), "u", opts)
	if err == nil || err.Error() != "嗅探失败: ERROR: boom" {
		t.Errorf("exit error = %v", err)
	}
	runCommand = func(ctx context.Context, argv []string) processResult { return processResult{Output: "  \n", Code: 2} }
	_, err = Sniff(context.Background(), "u", opts)
	if err == nil || err.Error() != "嗅探失败: yt-dlp 退出码: 2" {
		t.Errorf("empty exit error = %v", err)
	}
	// Bad JSON is a sniff failure.
	runCommand = func(ctx context.Context, argv []string) processResult {
		return processResult{Output: "not json", Code: 0}
	}
	_, err = Sniff(context.Background(), "u", opts)
	if err == nil || !strings.HasPrefix(err.Error(), "嗅探失败: ") {
		t.Errorf("bad JSON error = %v", err)
	}
	// Missing yt-dlp is the exact old message before any call.
	notFound := &Options{ToolsDir: t.TempDir(), YTDLPDir: t.TempDir(), LookPath: func(string) (string, error) { return "", errors.New("x") }}
	_, err = Sniff(context.Background(), "u", notFound)
	if !errors.Is(err, ErrYTDLPNotFound) || err.Error() != "未找到 yt-dlp，请在设置页下载安装" {
		t.Errorf("missing yt-dlp error = %v", err)
	}
}

func TestSniffTimeoutAndCancellation(t *testing.T) {
	opts := fakeBundledOpts(t)
	called := false
	withFakeRun(t, func(ctx context.Context, argv []string) processResult {
		called = true
		<-ctx.Done()
		return processResult{Code: -1}
	})
	short := *opts
	short.Timeout = 30 * time.Millisecond
	_, err := callJSON(context.Background(), &short, nil, "u")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("timeout error = %v, want DeadlineExceeded", err)
	}
	if !called {
		t.Errorf("fake runner was not invoked")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	called = false
	_, err = callJSON(canceled, opts, nil, "u")
	if !errors.Is(err, context.Canceled) || called {
		t.Errorf("pre-canceled call error = %v, called=%v", err, called)
	}
	// A start error that is os.ErrNotExist maps to the not-found sentinel.
	runCommand = func(ctx context.Context, argv []string) processResult {
		return processResult{StartErr: &os.PathError{Op: "start", Path: "yt-dlp", Err: os.ErrNotExist}}
	}
	_, err = callJSON(context.Background(), opts, nil, "u")
	if !errors.Is(err, ErrYTDLPNotFound) {
		t.Errorf("start ENOENT error = %v", err)
	}
}

func TestSniffChannel(t *testing.T) {
	opts := fakeBundledOpts(t)
	var gotArgv []string
	withFakeRun(t, func(ctx context.Context, argv []string) processResult {
		gotArgv = append([]string{}, argv...)
		return processResult{Output: `{"title":"Channel","entries":[
			{"id":"id1","title":"One","url":"https://www.youtube.com/watch?v=id1"},
			{"id":"id2","title":"Two","webpage_url":"https://www.youtube.com/watch?v=id2"},
			{"id":"id3"}, null, {}
		]}`, Code: 0}
	})
	ch, err := SniffChannel(context.Background(), "https://www.youtube.com/@chan/videos", opts)
	if err != nil {
		t.Fatalf("SniffChannel: %v", err)
	}
	if ch.Title != "Channel" || len(ch.Videos) != 3 {
		t.Fatalf("channel = %+v", ch)
	}
	if ch.Videos[0].URL != "https://www.youtube.com/watch?v=id1" || ch.Videos[0].Title != "One" || ch.Videos[0].ID != "id1" {
		t.Errorf("video[0] = %+v", ch.Videos[0])
	}
	if ch.Videos[1].URL != "https://www.youtube.com/watch?v=id2" {
		t.Errorf("video[1] = %+v", ch.Videos[1])
	}
	if ch.Videos[2].URL != "https://www.youtube.com/watch?v=id3" || ch.Videos[2].Title != "未命名" {
		t.Errorf("video[2] fallback = %+v", ch.Videos[2])
	}
	joined := strings.Join(gotArgv, " ")
	if !strings.Contains(joined, "--flat-playlist") || !strings.HasSuffix(joined, "https://www.youtube.com/@chan/videos") {
		t.Errorf("argv = %v", gotArgv)
	}

	runCommand = func(ctx context.Context, argv []string) processResult {
		return processResult{Output: `{"title":"Empty","entries":[]}`, Code: 0}
	}
	_, err = SniffChannel(context.Background(), "u", opts)
	if err == nil || err.Error() != "频道嗅探失败: 未找到频道视频列表" {
		t.Errorf("empty channel error = %v", err)
	}
	runCommand = func(ctx context.Context, argv []string) processResult {
		return processResult{Output: "ERROR: bad channel", Code: 1}
	}
	_, err = SniffChannel(context.Background(), "u", opts)
	if err == nil || err.Error() != "频道嗅探失败: ERROR: bad channel" {
		t.Errorf("failed channel error = %v", err)
	}
}

func TestCheckLiveStatusViaYTDLP(t *testing.T) {
	opts := fakeBundledOpts(t)
	withFakeRun(t, func(ctx context.Context, argv []string) processResult {
		return processResult{Output: `{"live_status":"is_live","title":"Live","channel":"","uploader":"Up","is_live":true,"duration":3600,"scheduled_start_time":null}`, Code: 0}
	})
	ls, err := CheckLiveStatus(context.Background(), "https://www.youtube.com/watch?v=x", opts)
	if err != nil {
		t.Fatalf("CheckLiveStatus: %v", err)
	}
	if ls.LiveStatus != "is_live" || ls.Title != "Live" || ls.Channel != "Up" || !ls.IsLive || ls.Duration == nil || *ls.Duration != 3600 || ls.ScheduledStartTime != nil {
		t.Errorf("live status = %+v", ls)
	}

	// Missing fields: live_status falls back to "unknown", duration stays nil.
	runCommand = func(ctx context.Context, argv []string) processResult {
		return processResult{Output: `{"title":"Upcoming","scheduled_start_time":"2026-12-21T00:00:00Z"}`, Code: 0}
	}
	ls, err = CheckLiveStatus(context.Background(), "u", opts)
	if err != nil {
		t.Fatalf("CheckLiveStatus minimal: %v", err)
	}
	if ls.LiveStatus != "unknown" || ls.IsLive || ls.Duration != nil {
		t.Errorf("minimal live status = %+v", ls)
	}
	want := float64(time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC).Unix())
	if ls.ScheduledStartTime == nil || *ls.ScheduledStartTime != want {
		t.Errorf("scheduled start = %v, want %v", ls.ScheduledStartTime, want)
	}
}

func TestCheckLiveStatusHTTPFallback(t *testing.T) {
	opts := fakeBundledOpts(t)
	oldURL := youtubeWatchURL
	t.Cleanup(func() { youtubeWatchURL = oldURL })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("v") {
		case "upcoming001":
			w.Write([]byte(`<html><script>var ytInitialPlayerResponse = {"videoDetails":{"title":"Premiere","author":"Chan","isUpcoming":true},"microformat":{"playerMicroformatRenderer":{"liveBroadcastDetails":{"isLiveNow":false,"startTimestamp":"2026-12-21T00:00:00Z"}}}};</script></html>`))
		case "live0000001":
			w.Write([]byte(`<script>ytInitialPlayerResponse = {"videoDetails":{"title":"Live now","author":"C"},"microformat":{"playerMicroformatRenderer":{"liveBroadcastDetails":{"isLiveNow":true}}}};</script>`))
		default:
			w.Write([]byte(`<html>no player data</html>`))
		}
	}))
	defer srv.Close()
	youtubeWatchURL = srv.URL + "/watch?v="

	withFakeRun(t, func(ctx context.Context, argv []string) processResult {
		return processResult{Output: "ERROR: This live event will begin in 5 minutes", Code: 1}
	})
	ls, err := CheckLiveStatus(context.Background(), "https://www.youtube.com/watch?v=upcoming001", opts)
	if err != nil {
		t.Fatalf("fallback CheckLiveStatus: %v", err)
	}
	if ls.LiveStatus != "is_upcoming" || ls.Title != "Premiere" || ls.Channel != "Chan" || ls.IsLive {
		t.Errorf("fallback status = %+v", ls)
	}
	want := float64(time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC).Unix())
	if ls.ScheduledStartTime == nil || *ls.ScheduledStartTime != want {
		t.Errorf("scheduled start = %v, want %v", ls.ScheduledStartTime, want)
	}

	// Fallback also works for a live broadcast.
	direct, err := FetchYouTubeMetadata("live0000001")
	if err != nil {
		t.Fatalf("FetchYouTubeMetadata: %v", err)
	}
	if direct.LiveStatus != "is_live" || !direct.IsLive || direct.Title != "Live now" || direct.Channel != "C" {
		t.Errorf("direct live metadata = %+v", direct)
	}

	// If yt-dlp failed and the HTTP page has no usable metadata, the error
	// keeps the old "检测失败: ..." form with the yt-dlp message.
	_, err = CheckLiveStatus(context.Background(), "https://www.youtube.com/watch?v=missing0001", opts)
	if err == nil || err.Error() != "检测失败: ERROR: This live event will begin in 5 minutes" {
		t.Errorf("fallback failure error = %v", err)
	}
	if _, err := FetchYouTubeMetadata("missing0001"); err == nil {
		t.Errorf("missing player response should be an error")
	}
}

func TestLooksLikeAnimatedAndEntryKind(t *testing.T) {
	num := func(v any) any { return v }
	gif := map[string]any{"duration": nil, "width": nil, "height": nil, "resolution": nil, "format_id": "http"}
	if !LooksLikeAnimated(gif) || EntryKind(gif) != "gif" {
		t.Errorf("gif entry misclassified")
	}
	video := map[string]any{"duration": float64(83), "width": float64(640), "height": float64(360), "resolution": "640x360"}
	if LooksLikeAnimated(video) || EntryKind(video) != "video" {
		t.Errorf("video entry misclassified")
	}
	resOnly := map[string]any{"duration": nil, "width": float64(640), "height": float64(360)}
	if LooksLikeAnimated(resOnly) || EntryKind(resOnly) != "" {
		t.Errorf("resolution-only entry should be unlisted, got %q", EntryKind(resOnly))
	}
	zeroDuration := map[string]any{"duration": float64(0), "width": float64(0), "height": float64(0)}
	if !LooksLikeAnimated(zeroDuration) || EntryKind(zeroDuration) != "gif" {
		t.Errorf("zero-duration/zero-size entry should be gif, got %q", EntryKind(zeroDuration))
	}
	_ = num
}

func TestFetchGifItemsOrderingAndIndexes(t *testing.T) {
	opts := fakeBundledOpts(t)
	raw := `{
  "title": "Tweet text", "channel": "author",
  "entries": [
    {"duration":null,"url":"https://x/1","title":"gif one","thumbnail":"https://t/1.jpg","extractor":"generic"},
    {"duration":30,"width":640,"height":360,"resolution":"640x360","url":"https://x/2","title":"video one","thumbnail":"https://t/2.jpg","extractor":"generic"},
    null,
    {"duration":null,"url":"https://x/3","title":"gif two","extractor":"twitter","thumbnails":[{"id":"medium","width":1200,"height":675,"url":"https://pbs.twimg.com/g3.jpg"}],"thumbnail":"https://t/3.jpg"},
    {"duration":45,"width":1280,"height":720,"url":"https://x/4","webpage_url":"https://x/4b","title":"video two","thumbnail":"https://t/4.jpg","extractor":"generic"},
    {"duration":0,"width":320,"height":180,"resolution":"320x180","url":"https://x/5","title":"unlisted"}
  ]
}`
	withFakeRun(t, func(ctx context.Context, argv []string) processResult {
		return processResult{Output: raw, Code: 0}
	})
	items, err := FetchGifItems(context.Background(), "https://x.com/a/status/1", opts)
	if err != nil {
		t.Fatalf("FetchGifItems: %v", err)
	}
	if items.Title != "Tweet text" || items.Channel != "author" {
		t.Errorf("header = %q/%q", items.Title, items.Channel)
	}
	if len(items.Items) != 4 {
		t.Fatalf("items = %+v", items.Items)
	}
	// Gifs first (original order), then videos (original order); Index is the
	// 1-based position among non-empty original entries.
	want := []struct {
		kind    string
		index   int
		videoNo int
		url     string
	}{
		{"gif", 1, 0, "https://x/1"},
		{"gif", 3, 0, "https://x/3"},
		{"video", 2, 1, "https://x/2"},
		{"video", 4, 2, "https://x/4"},
	}
	for i, w := range want {
		it := items.Items[i]
		if it.Kind != w.kind || it.Index != w.index || it.VideoNo != w.videoNo || it.URL != w.url {
			t.Errorf("item[%d] = %+v, want %+v", i, it, w)
		}
	}
	if items.Items[0].Duration != 0 || items.Items[0].CoverURL != "https://t/1.jpg" {
		t.Errorf("gif one = %+v", items.Items[0])
	}
	if items.Items[1].CoverURL != "https://pbs.twimg.com/g3.jpg" {
		t.Errorf("twitter medium cover = %q", items.Items[1].CoverURL)
	}
	if items.Items[2].Duration != 30 || items.Items[2].Width != 640 || items.Items[2].Height != 360 || items.Items[2].CoverURL != "https://t/2.jpg" {
		t.Errorf("video one = %+v", items.Items[2])
	}
	if items.Items[3].Title != "video two" || items.Items[3].Duration != 45 || items.Items[3].Width != 1280 {
		t.Errorf("video two = %+v", items.Items[3])
	}

	// A single (non-playlist) info document is treated as one entry.
	runCommand = func(ctx context.Context, argv []string) processResult {
		return processResult{Output: `{"title":"Single","duration":10,"width":640,"height":360,"url":"https://x/s","thumbnail":"https://t/s.jpg","extractor":"generic"}`, Code: 0}
	}
	single, err := FetchGifItems(context.Background(), "u", opts)
	if err != nil {
		t.Fatalf("single FetchGifItems: %v", err)
	}
	if single.Title != "Single" || len(single.Items) != 1 || single.Items[0].Index != 1 || single.Items[0].Kind != "video" || single.Items[0].VideoNo != 1 {
		t.Errorf("single item result = %+v %+v", single, single.Items)
	}

	// Title/channel fall back to the first entry when top-level values are empty.
	runCommand = func(ctx context.Context, argv []string) processResult {
		return processResult{Output: `{"entries":[{"title":"From entry","uploader":"EntryUp","duration":null,"url":"https://x/9"}],"title":"","channel":"","uploader":""}`, Code: 0}
	}
	fb, err := FetchGifItems(context.Background(), "u", opts)
	if err != nil {
		t.Fatalf("fallback FetchGifItems: %v", err)
	}
	if fb.Title != "From entry" || fb.Channel != "EntryUp" || len(fb.Items) != 1 || fb.Items[0].Kind != "gif" {
		t.Errorf("fallback = %+v", fb)
	}
}

func TestFetchXPosterURLUsesNormalizedStatusURL(t *testing.T) {
	opts := fakeBundledOpts(t)
	var gotArgv []string
	withFakeRun(t, func(ctx context.Context, argv []string) processResult {
		gotArgv = append([]string{}, argv...)
		return processResult{Output: `{"extractor":"twitter","thumbnails":[{"id":"medium","width":1200,"height":675,"url":"https://pbs.twimg.com/media/poster.jpg"}],"thumbnail":"https://pbs.twimg.com/media/best.jpg"}`, Code: 0}
	})
	got := FetchXPosterURL(context.Background(), "https://twitter.com/user/status/123/video/1", opts)
	if got != "https://pbs.twimg.com/media/poster.jpg" {
		t.Errorf("poster = %q", got)
	}
	joined := strings.Join(gotArgv, " ")
	if !strings.Contains(joined, "--ignore-config") || !strings.Contains(joined, "--quiet") || !strings.Contains(joined, "--skip-download") || !strings.HasSuffix(joined, "https://x.com/user/status/123") {
		t.Errorf("argv = %v", gotArgv)
	}
	if got := FetchXPosterURL(context.Background(), "http://x.com/user/status/123", opts); got != "" {
		t.Errorf("invalid status URL should yield empty poster, got %q", got)
	}
	runCommand = func(ctx context.Context, argv []string) processResult { return processResult{Code: 1, Output: "ERROR"} }
	if got := FetchXPosterURL(context.Background(), "https://x.com/user/status/123", opts); got != "" {
		t.Errorf("failed lookup should yield empty poster, got %q", got)
	}
}

func TestParseTimestampHelper(t *testing.T) {
	if p := parseTimestamp(nil); p != nil {
		t.Errorf("nil timestamp = %v", *p)
	}
	if p := parseTimestamp(""); p != nil {
		t.Errorf("empty timestamp = %v", *p)
	}
	if p := parseTimestamp(float64(123)); p == nil || *p != 123 {
		t.Errorf("numeric timestamp = %v", p)
	}
	if p := parseTimestamp("456"); p == nil || *p != 456 {
		t.Errorf("numeric string timestamp = %v", p)
	}
	if p := parseTimestamp("not-a-time"); p != nil {
		t.Errorf("garbage timestamp = %v", *p)
	}
	if p := parseTimestamp("2026-12-21T00:00:00Z"); p == nil || math.Abs(*p-float64(time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC).Unix())) > 0.001 {
		t.Errorf("ISO timestamp = %v", p)
	}
}
