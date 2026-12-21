package sniffpage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"path/filepath"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/config"
	"sookit/internal/queue"
	"sookit/internal/sniff"
	"sookit/internal/subtitle"
)

const testVideoURL = "https://www.youtube.com/watch?v=abc123DEF45"

type testEnv struct {
	page *Page
	app  *app.App
	png  []byte
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: 40, G: 120, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	a := &app.App{Cfg: config.New(dir), DataDir: dir, Root: dir}
	p := New(a)
	pngBytes := testPNG(t)
	p.ThumbFunc = func(ctx context.Context, rawURL string) ([]byte, error) {
		return pngBytes, nil
	}
	return &testEnv{page: p, app: a, png: pngBytes}
}

func (e *testEnv) mount(t *testing.T) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(e.page.View, 880, 820)
	t.Cleanup(tt.Close)
	tt.Frame()
	return tt
}

func sampleInfo() *sniff.Info {
	return &sniff.Info{
		Title: "测试视频", Channel: "测试频道", Duration: 3725, ID: "abc123DEF45", Extractor: "youtube",
		Formats: []sniff.Format{
			{FormatID: "18", Ext: "mp4", Type: sniff.TypeVideoAudio, Quality: "360p", VCodec: "avc1", ACodec: "mp4a", Height: 360, Filesize: 20 << 20},
			{FormatID: "137", Ext: "mp4", Type: sniff.TypeVideoOnly, Quality: "1080p", VCodec: "avc1", Height: 1080, FPS: 30, Filesize: 80 << 20},
			{FormatID: "247", Ext: "webm", Type: sniff.TypeVideoOnly, Quality: "720p", VCodec: "vp9", Height: 720, FPS: 30, Filesize: 40 << 20},
			{FormatID: "140", Ext: "m4a", Type: sniff.TypeAudioOnly, Quality: "128kbps", ACodec: "mp4a", Abr: 128, Language: "en", Filesize: 4 << 20},
			{FormatID: "251", Ext: "webm", Type: sniff.TypeAudioOnly, Quality: "160kbps", ACodec: "opus", Abr: 160, Language: "en", Filesize: 5 << 20},
			{FormatID: "248", Ext: "webm", Type: sniff.TypeVideoOnly, Quality: "1080p", VCodec: "vp9", Height: 1080, FPS: 30, Filesize: 70 << 20},
		},
	}
}

func sampleSubtitleInfo() *sniff.Info {
	info := sampleInfo()
	info.Raw = map[string]any{"language": "en"}
	info.Subtitles = map[string][]sniff.SubtitleEntry{
		"en":        {{Ext: "vtt", Name: "English", URL: "https://example.invalid/en.vtt"}},
		"live_chat": {{Ext: "json", Name: "Live chat", URL: "https://example.invalid/chat.json"}},
	}
	info.AutomaticCaptions = map[string][]sniff.SubtitleEntry{
		"ja-orig": {{Ext: "vtt", Name: "Japanese (original)", URL: "https://example.invalid/ja.vtt"}},
	}
	return info
}

func staticSniff(info *sniff.Info, err error) func(context.Context, string, *sniff.Options) (*sniff.Info, error) {
	return func(ctx context.Context, rawURL string, opts *sniff.Options) (*sniff.Info, error) {
		return info, err
	}
}

func waitFor(t *testing.T, tt *ui.Tester, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		tt.Frame()
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			texts := tt.Texts()
			if len(texts) > 60 {
				texts = texts[:60]
			}
			t.Fatalf("timed out waiting for %s\ntexts: %q", what, texts)
		}
		runtime.Gosched()
	}
}

// waitTestChannel waits for a callback channel while still pumping the UI
// context. Cover fallbacks start from a c.Post callback; blocking on a select
// without tt.Frame would leave that callback queued indefinitely.
func waitTestChannel(t *testing.T, tt *ui.Tester, ch <-chan struct{}, failure string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		tt.Frame()
		select {
		case <-ch:
			return
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal(failure)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func settle(tt *ui.Tester) {
	tt.Frame()
	runtime.Gosched()
	tt.Frame()
}

func countExact(texts []string, want string) int {
	n := 0
	for _, text := range texts {
		if text == want {
			n++
		}
	}
	return n
}

func submitURLViaEnter(t *testing.T, tt *ui.Tester, rawURL string) {
	t.Helper()
	if err := tt.Focus("视频链接"); err != nil {
		t.Fatalf("focus url input: %v", err)
	}
	tt.Type(rawURL)
	tt.Key(0, ui.KeyEnter)
}

func sniffAndWait(t *testing.T, env *testEnv, tt *ui.Tester, rawURL string) {
	t.Helper()
	submitURLViaEnter(t, tt, rawURL)
	waitFor(t, tt, "sniff finished", func() bool {
		return !env.page.sniffing.Peek() && (env.page.info.Peek() != nil || env.page.failed.Peek())
	})
}

func findTrack(tracks []subtitle.Track, key string) (subtitle.Track, bool) {
	for _, tr := range tracks {
		if tr.Key == key {
			return tr, true
		}
	}
	return subtitle.Track{}, false
}

func TestInitialEmptyState(t *testing.T) {
	env := newTestEnv(t)
	tt := env.mount(t)
	if !tt.HasText("视频嗅探") {
		t.Fatalf("header title missing; texts=%q", tt.Texts())
	}
	if !tt.HasText("粘贴视频链接，比较画质与编码，选择精确格式下载") {
		t.Fatalf("header subtitle missing")
	}
	if !tt.HasText("待命") {
		t.Fatalf("status badge missing; texts=%q", tt.Texts())
	}
	// The redundant waiting placeholder inside the media panel is gone; the
	// info card keeps its single "等待嗅探" title above.
	if tt.HasText("粘贴视频链接并点击「嗅探」，这里会列出可选画质") {
		t.Fatalf("redundant default-view waiting hint should be removed; texts=%q", tt.Texts())
	}
	if got := countExact(tt.Texts(), "等待嗅探"); got != 1 {
		t.Fatalf("waiting title count = %d, want only the info-card title (1); texts=%q", got, tt.Texts())
	}
	if tt.HasText("尚未嗅探") {
		t.Fatalf("redundant 尚未嗅探 bottom-bar summary should be removed; texts=%q", tt.Texts())
	}
	if tt.HasText("默认保存到") || tt.HasText("保存到指定目录") || tt.HasText("留空时保存到系统下载目录") {
		t.Fatalf("save-directory hint should be removed; texts=%q", tt.Texts())
	}
	if env.page.titleText() != "等待嗅探" {
		t.Fatalf("title = %q, want 等待嗅探", env.page.titleText())
	}
	if tt.HasText("运行日志") {
		t.Fatalf("the page must not render a log panel")
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked signal reads in view: %v", u)
	}
	if err := tt.Click("字幕"); err != nil {
		t.Fatalf("click subtitle tab: %v", err)
	}
	waitFor(t, tt, "subtitle empty hint", func() bool {
		return tt.HasText("粘贴视频链接并点击「嗅探」，嗅探成功后这里会列出字幕")
	})
	if !tt.HasText("输出格式:") {
		t.Fatalf("subtitle format row missing")
	}
	if err := tt.Click("音视频"); err != nil {
		t.Fatalf("click media tab: %v", err)
	}
	settle(tt)
	if tt.HasText("粘贴视频链接并点击「嗅探」，这里会列出可选画质") {
		t.Fatalf("redundant waiting hint must stay removed after returning from subtitles; texts=%q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked signal reads after tab switch: %v", u)
	}
}

type sniffCall struct {
	url  string
	opts *sniff.Options
}

func TestSniffByEnterShowsInfoAndDefaultCards(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	calls := make(chan sniffCall, 4)
	p.SniffFunc = func(ctx context.Context, rawURL string, opts *sniff.Options) (*sniff.Info, error) {
		calls <- sniffCall{url: rawURL, opts: opts}
		return sampleInfo(), nil
	}
	tt := env.mount(t)
	submitURLViaEnter(t, tt, testVideoURL)
	select {
	case call := <-calls:
		if call.url != testVideoURL {
			t.Fatalf("SniffFunc url = %q, want %q", call.url, testVideoURL)
		}
		if call.opts != &env.app.SniffOpts {
			t.Fatalf("SniffFunc opts = %p, want &app.SniffOpts %p", call.opts, &env.app.SniffOpts)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("SniffFunc was not called after pressing Enter")
	}
	waitFor(t, tt, "sniff result", func() bool {
		return tt.HasText("测试视频") && !p.sniffing.Peek()
	})
	if !tt.HasText("频道: 测试频道    时长: 01:02:05") {
		t.Fatalf("meta line missing; texts=%q", tt.Texts())
	}
	for _, want := range []string{"视频画质", "音频", "1080p", "720p", "360p", "160kbps", "128kbps"} {
		if !tt.HasExactText(want) {
			t.Fatalf("missing card text %q; texts=%q", want, tt.Texts())
		}
	}
	if p.selKind.Peek() != sniff.OptionKindVideo || p.selIndex.Peek() != 0 {
		t.Fatalf("default selection = %q/%d, want video/0", p.selKind.Peek(), p.selIndex.Peek())
	}
	if got := p.mediaSummary(); got != "已选: 视频 1080p" {
		t.Fatalf("summary = %q, want 已选: 视频 1080p", got)
	}
	if got := countExact(tt.Texts(), "已选"); got != 1 {
		t.Fatalf("selected badges = %d, want 1", got)
	}
	if !tt.HasText("已嗅探 · 6 个格式") {
		t.Fatalf("status badge not updated; texts=%q", tt.Texts())
	}
	if got := p.alertText.Peek(); got != "" {
		t.Fatalf("success should not leave an alert bar, got %q", got)
	}
	waitFor(t, tt, "cover decoded", func() bool { return p.cover.Peek() != nil })
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked signal reads in view: %v", u)
	}
}

func TestSniffShowsLoadingAndBlocksDuplicate(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	started := make(chan struct{})
	var calls atomic.Int32
	canceled := make(chan struct{}, 2)
	p.SniffFunc = func(ctx context.Context, rawURL string, opts *sniff.Options) (*sniff.Info, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-ctx.Done()
			canceled <- struct{}{}
			return nil, ctx.Err()
		}
		return sampleInfo(), nil
	}
	tt := env.mount(t)
	if err := tt.Focus("视频链接"); err != nil {
		t.Fatal(err)
	}
	tt.Type(testVideoURL)
	if err := tt.Click("嗅探"); err != nil {
		t.Fatalf("click sniff: %v", err)
	}
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("sniff did not start")
	}
	waitFor(t, tt, "loading state", func() bool {
		return tt.HasText("停止嗅探") && tt.HasText("嗅探中") && tt.HasText("正在嗅探…")
	})
	if !p.sniffing.Peek() {
		t.Fatal("sniffing signal should be true while SniffFunc blocks")
	}
	tt.Click("停止嗅探")
	waitFor(t, tt, "sniff stopped", func() bool {
		return !p.sniffing.Peek() && tt.HasText("嗅探已停止") && !tt.HasText("停止嗅探")
	})
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("stop did not cancel the in-flight sniff context")
	}
	if tt.HasText("嗅探失败") {
		t.Fatalf("manual stop must not report failure: %q", tt.Texts())
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("SniffFunc called %d times after stopping, want 1", got)
	}
	// The page is immediately reusable: a second sniff starts without waiting
	// for the 60 second timeout.
	tt.Focus("视频链接")
	tt.Type(testVideoURL)
	tt.Click("嗅探")
	waitFor(t, tt, "second sniff finished", func() bool {
		return tt.HasText("测试视频") && !p.sniffing.Peek()
	})
	if got := calls.Load(); got != 2 {
		t.Fatalf("SniffFunc called %d times, want 2", got)
	}
	if tt.HasText("停止嗅探") {
		t.Fatal("stop label should be gone after finishing")
	}
}

func TestStopSniffDropsLateResultWithoutNotification(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	started := make(chan struct{})
	release := make(chan struct{})
	p.SniffFunc = func(ctx context.Context, rawURL string, opts *sniff.Options) (*sniff.Info, error) {
		close(started)
		<-release // deliberately ignores ctx: a late result still arrives
		return sampleInfo(), nil
	}
	tt := env.mount(t)
	tt.Focus("视频链接")
	tt.Type(testVideoURL)
	tt.Click("嗅探")
	select {
	case <-started:
	case <-time.After(4 * time.Second):
		t.Fatal("sniff did not start")
	}
	waitFor(t, tt, "stop button while sniffing", func() bool { return tt.HasText("停止嗅探") })
	tt.Click("停止嗅探")
	waitFor(t, tt, "sniff stopped", func() bool { return !p.sniffing.Peek() })
	close(release)
	settle(tt)
	if tt.HasText("测试视频") {
		t.Fatal("stopped sniff's late result must not be shown")
	}
	if tt.HasText("嗅探失败") {
		t.Fatalf("stopped sniff's late error must not be reported: %q", tt.Texts())
	}
	if p.sniffing.Peek() || !tt.HasText("嗅探已停止") {
		t.Fatalf("stop state lost after late result: sniffing=%v texts=%q", p.sniffing.Peek(), tt.Texts())
	}
}

func TestDefaultViewCardsAreMutuallyExclusive(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	p.SniffFunc = staticSniff(sampleInfo(), nil)
	tt := env.mount(t)
	if err := tt.Focus("视频链接"); err != nil {
		t.Fatal(err)
	}
	tt.Type(testVideoURL)
	if err := tt.Click("嗅探"); err != nil {
		t.Fatalf("click sniff: %v", err)
	}
	waitFor(t, tt, "sniff result", func() bool { return tt.HasText("测试视频") && !p.sniffing.Peek() })
	if err := tt.Click("160kbps"); err != nil {
		t.Fatalf("click audio card: %v", err)
	}
	if p.selKind.Peek() != sniff.OptionKindAudio || p.selIndex.Peek() != 0 {
		t.Fatalf("after audio click selection = %q/%d, want audio/0", p.selKind.Peek(), p.selIndex.Peek())
	}
	if !tt.HasText("已选: 音频 160kbps") {
		t.Fatalf("summary missing audio choice; texts=%q", tt.Texts())
	}
	if got := countExact(tt.Texts(), "已选"); got != 1 {
		t.Fatalf("selected badges = %d, want 1", got)
	}
	if err := tt.Click("720p"); err != nil {
		t.Fatalf("click 720p card: %v", err)
	}
	if p.selKind.Peek() != sniff.OptionKindVideo || p.selIndex.Peek() != 1 {
		t.Fatalf("after video click selection = %q/%d, want video/1", p.selKind.Peek(), p.selIndex.Peek())
	}
	if !tt.HasText("已选: 视频 720p") {
		t.Fatalf("summary missing 720p choice; texts=%q", tt.Texts())
	}
	if got := countExact(tt.Texts(), "已选"); got != 1 {
		t.Fatalf("selected badges = %d, want 1", got)
	}
	if err := tt.Click("360p"); err != nil {
		t.Fatalf("click 360p card: %v", err)
	}
	if p.selIndex.Peek() != 2 || p.selKind.Peek() != sniff.OptionKindVideo {
		t.Fatalf("after 360p click selection = %q/%d, want video/2", p.selKind.Peek(), p.selIndex.Peek())
	}
	if !tt.HasText("已选: 视频 360p") {
		t.Fatalf("summary missing 360p choice; texts=%q", tt.Texts())
	}
}
func TestTableViewSelectionAndViewPreference(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	p.SniffFunc = staticSniff(sampleInfo(), nil)
	tt := env.mount(t)
	sniffAndWait(t, env, tt, testVideoURL)
	waitFor(t, tt, "sniff result", func() bool { return tt.HasText("测试视频") })
	waitFor(t, tt, "cover loaded for task reuse", func() bool { return env.page.cover.Get() != nil })
	if got := env.page.coverData; !bytes.Equal(got, env.png) {
		t.Fatalf("page coverData = %d bytes, want loaded cover bytes (%d)", len(got), len(env.png))
	}
	if err := tt.Click("表格视图"); err != nil {
		t.Fatalf("click table view: %v", err)
	}
	waitFor(t, tt, "table view", func() bool { return tt.HasText("扩展名") && tt.HasText("选择 247") })
	if p.viewMode.Peek() != ViewTable {
		t.Fatalf("viewMode = %q, want table", p.viewMode.Peek())
	}
	if got := env.app.Cfg.LoadSniffView(); got != ViewTable {
		t.Fatalf("saved sniff view = %q, want table", got)
	}
	if !tt.HasText("类型") || !tt.HasText("编码") {
		t.Fatalf("table headers missing; texts=%q", tt.Texts())
	}
	if got := p.tableSel.Peek(); !slices.Equal(got, []string{"18"}) {
		t.Fatalf("preset table selection = %v, want [18]", got)
	}
	if !tt.HasText("已选: 18") {
		t.Fatalf("table summary missing preset; texts=%q", tt.Texts())
	}
	if tt.HasText("预测合并扩展名") || tt.HasText("合并扩展名") {
		t.Fatalf("bottom-bar predicted merge-extension copy should be removed; texts=%q", tt.Texts())
	}
	// A combined video+audio format is an alternative to standalone streams:
	// selecting video-only 137 must deselect combined 18 (and nothing else).
	if err := tt.Click("选择 137"); err != nil {
		t.Fatalf("click format 137: %v", err)
	}
	if got := p.tableSel.Peek(); !slices.Equal(got, []string{"137"}) {
		t.Fatalf("selection after selecting video-only 137 = %v, want [137] (combined 18 must be cleared)", got)
	}
	if !tt.Checked("选择 137") || tt.Checked("选择 18") {
		t.Fatalf("checkbox state after selecting 137: 137=%v 18=%v, want true/false", tt.Checked("选择 137"), tt.Checked("选择 18"))
	}
	if !tt.HasText("已选: 137") {
		t.Fatalf("summary missing standalone selection; texts=%q", tt.Texts())
	}
	if err := tt.Click("选择 248"); err != nil {
		t.Fatalf("click format 248: %v", err)
	}
	if got := p.tableSel.Peek(); !slices.Equal(got, []string{"248"}) {
		t.Fatalf("video-only should be exclusive: selection = %v, want [248]", got)
	}
	if err := tt.Click("选择 140"); err != nil {
		t.Fatalf("click format 140: %v", err)
	}
	if got := p.tableSel.Peek(); !slices.Equal(got, []string{"140", "248"}) {
		t.Fatalf("selection after adding audio-only 140 = %v, want [140 248] (standalone video+audio pair stays allowed)", got)
	}
	if !tt.Checked("选择 140") || !tt.Checked("选择 248") || tt.Checked("选择 18") {
		t.Fatalf("checkbox state after standalone pair: 140=%v 248=%v 18=%v", tt.Checked("选择 140"), tt.Checked("选择 248"), tt.Checked("选择 18"))
	}
	if !tt.HasText("已选: 140 + 248") {
		t.Fatalf("summary missing standalone pair; texts=%q", tt.Texts())
	}
	if err := tt.Click("选择 251"); err != nil {
		t.Fatalf("click format 251: %v", err)
	}
	if got := p.tableSel.Peek(); !slices.Equal(got, []string{"251", "248"}) {
		t.Fatalf("audio-only should be exclusive: selection = %v, want [251 248]", got)
	}
	// Selecting combined 18 must clear both standalone streams.
	if err := tt.Click("选择 18"); err != nil {
		t.Fatalf("click format 18: %v", err)
	}
	if got := p.tableSel.Peek(); !slices.Equal(got, []string{"18"}) {
		t.Fatalf("selection after selecting combined 18 = %v, want [18] (standalone 251/248 must be cleared)", got)
	}
	if !tt.Checked("选择 18") || tt.Checked("选择 251") || tt.Checked("选择 248") {
		t.Fatalf("checkbox state after selecting combined 18: 18=%v 251=%v 248=%v", tt.Checked("选择 18"), tt.Checked("选择 251"), tt.Checked("选择 248"))
	}
	if !tt.HasText("已选: 18") {
		t.Fatalf("summary missing combined selection; texts=%q", tt.Texts())
	}
	if tt.HasText("预测合并扩展名") {
		t.Fatalf("merged-extension copy reappeared after selecting combined 18; texts=%q", tt.Texts())
	}
	// Unchecking combined 18 leaves nothing selected, then build a standalone
	// pair again and let combined 18 replace it in one click.
	if err := tt.Click("选择 18"); err != nil {
		t.Fatalf("uncheck format 18: %v", err)
	}
	if got := p.tableSel.Peek(); len(got) != 0 {
		t.Fatalf("selection after unchecking combined 18 = %v, want empty", got)
	}
	if err := tt.Click("选择 137"); err != nil {
		t.Fatalf("click format 137 again: %v", err)
	}
	if err := tt.Click("选择 140"); err != nil {
		t.Fatalf("click format 140 again: %v", err)
	}
	if got := p.tableSel.Peek(); !slices.Equal(got, []string{"140", "137"}) {
		t.Fatalf("standalone pair selection = %v, want [140 137]", got)
	}
	if err := tt.Click("选择 18"); err != nil {
		t.Fatalf("click format 18 after standalone pair: %v", err)
	}
	if got := p.tableSel.Peek(); !slices.Equal(got, []string{"18"}) {
		t.Fatalf("combined 18 must replace standalone pair 140/137: selection = %v", got)
	}
	if err := tt.Click("默认视图"); err != nil {
		t.Fatalf("click default view: %v", err)
	}
	waitFor(t, tt, "default view", func() bool { return tt.HasExactText("1080p") && !tt.HasText("扩展名") })
	if got := env.app.Cfg.LoadSniffView(); got != ViewDefault {
		t.Fatalf("saved sniff view = %q, want default", got)
	}
	if err := env.app.Cfg.SaveSniffView(ViewTable); err != nil {
		t.Fatalf("SaveSniffView: %v", err)
	}
	if p2 := New(env.app); p2.viewMode.Peek() != ViewTable {
		t.Fatalf("New page did not load saved table view: %q", p2.viewMode.Peek())
	}
}

func TestDownloadEnqueuesYTDLPTask(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	p.SniffFunc = staticSniff(sampleInfo(), nil)
	enqueued := make(chan queue.TaskSpec, 4)
	var count atomic.Int32
	p.EnqueueFunc = func(spec queue.TaskSpec) (queue.TaskSnapshot, error) {
		count.Add(1)
		enqueued <- spec
		return queue.TaskSnapshot{TaskID: "task-1"}, nil
	}
	tt := env.mount(t)
	sniffAndWait(t, env, tt, testVideoURL)
	waitFor(t, tt, "sniff result", func() bool { return tt.HasText("测试视频") })
	outDir := filepath.Join(t.TempDir(), "out")
	if err := tt.Focus("保存目录输入"); err != nil {
		t.Fatalf("focus output dir: %v", err)
	}
	tt.Type(outDir)
	settle(tt)
	if got := p.outDir.Peek(); got != outDir {
		t.Fatalf("outDir signal = %q, want %q", got, outDir)
	}
	if err := tt.Click("立即下载"); err != nil {
		t.Fatalf("click download: %v", err)
	}
	var spec queue.TaskSpec
	select {
	case spec = <-enqueued:
	case <-time.After(10 * time.Second):
		t.Fatal("EnqueueFunc was not called")
	}
	waitFor(t, tt, "enqueue success", func() bool {
		return tt.HasText("任务已加入队列: 测试视频") && !p.submitting.Peek()
	})
	if spec.TaskType != queue.TaskTypeYTDLP {
		t.Fatalf("TaskType = %q, want ytdlp", spec.TaskType)
	}
	if spec.Title != "测试视频" {
		t.Fatalf("Title = %q, want 测试视频", spec.Title)
	}
	if spec.OutputDir != outDir {
		t.Fatalf("OutputDir = %q, want %q", spec.OutputDir, outDir)
	}
	if spec.Executor == nil {
		t.Fatal("Executor is nil")
	}
	md := spec.Metadata
	if md["out_dir"] != outDir {
		t.Fatalf("metadata out_dir = %v, want %q", md["out_dir"], outDir)
	}
	if md["format_spec"] != "137+140" {
		t.Fatalf("metadata format_spec = %v, want 137+140", md["format_spec"])
	}
	if md["channel"] != "测试频道" {
		t.Fatalf("metadata channel = %v, want 测试频道", md["channel"])
	}
	if md["duration"] != float64(3725) {
		t.Fatalf("metadata duration = %v, want 3725", md["duration"])
	}
	if md["title"] != "测试视频" {
		t.Fatalf("metadata title = %v, want 测试视频", md["title"])
	}
	if md["url"] != testVideoURL {
		t.Fatalf("metadata url = %v, want %q", md["url"], testVideoURL)
	}
	thumbs := sniff.GetThumbnailsList(testVideoURL)
	if len(thumbs) == 0 {
		t.Fatal("expected YouTube thumbnails for test URL")
	}
	if md["cover_url"] != thumbs[0].URL {
		t.Fatalf("metadata cover_url = %v, want %q", md["cover_url"], thumbs[0].URL)
	}
	if got, ok := md["cover_data"].([]byte); !ok || !bytes.Equal(got, env.png) {
		t.Fatalf("metadata cover_data = %T %d bytes, want the current sniff cover bytes (%d)", md["cover_data"], len(got), len(env.png))
	}
	if got := count.Load(); got != 1 {
		t.Fatalf("enqueue count = %d, want 1", got)
	}
	if err := tt.Click("立即下载"); err != nil {
		t.Fatalf("second click download: %v", err)
	}
	waitFor(t, tt, "duplicate guard", func() bool { return tt.HasText("请勿重复提交") })
	settle(tt)
	if got := count.Load(); got != 1 {
		t.Fatalf("duplicate download was enqueued: count = %d", got)
	}
}

func TestNonStandardPairRequiresConfirmation(t *testing.T) {
	if sniff.IsStandardPair("vp9", "mp4a") {
		t.Fatal("test fixture expects vp9+mp4a to be non-standard")
	}
	env := newTestEnv(t)
	p := env.page
	info := &sniff.Info{
		Title: "非标准视频", Channel: "测试频道", Duration: 120, ID: "ns",
		Formats: []sniff.Format{
			{FormatID: "247", Ext: "webm", Type: sniff.TypeVideoOnly, Quality: "720p", VCodec: "vp9", Height: 720, Filesize: 40 << 20},
			{FormatID: "140", Ext: "m4a", Type: sniff.TypeAudioOnly, Quality: "128kbps", ACodec: "mp4a", Abr: 128, Filesize: 4 << 20},
		},
	}
	p.SniffFunc = staticSniff(info, nil)
	enqueued := make(chan queue.TaskSpec, 2)
	var count atomic.Int32
	p.EnqueueFunc = func(spec queue.TaskSpec) (queue.TaskSnapshot, error) {
		count.Add(1)
		enqueued <- spec
		return queue.TaskSnapshot{TaskID: "task-ns"}, nil
	}
	tt := env.mount(t)
	sniffAndWait(t, env, tt, testVideoURL)
	waitFor(t, tt, "sniff result", func() bool { return tt.HasText("非标准视频") })
	if err := tt.Click("表格视图"); err != nil {
		t.Fatalf("click table view: %v", err)
	}
	waitFor(t, tt, "table view", func() bool { return tt.HasText("选择 247") && tt.HasText("选择 140") })
	if got := p.tableSel.Peek(); !slices.Equal(got, []string{"140", "247"}) {
		t.Fatalf("preset selection = %v, want [140 247]", got)
	}
	if !tt.HasText("已选: 140 + 247") {
		t.Fatalf("standalone pair summary missing; texts=%q", tt.Texts())
	}
	if tt.HasText("预测合并扩展名") {
		t.Fatalf("bottom-bar predicted merge-extension copy should be removed; texts=%q", tt.Texts())
	}
	if err := tt.Click("立即下载"); err != nil {
		t.Fatalf("click download: %v", err)
	}
	waitFor(t, tt, "non-standard dialog", func() bool { return tt.HasText("非标准编码组合") })
	if !p.confirmOpen.Peek() {
		t.Fatal("confirmOpen should be true")
	}
	if !tt.HasText("当前勾选的「视频流 + 音频流」编码没有共同的标准容器") {
		t.Fatalf("dialog message missing; texts=%q", tt.Texts())
	}
	settle(tt)
	if got := count.Load(); got != 0 {
		t.Fatalf("download enqueued before confirmation: %d", got)
	}
	if err := tt.Click("返回修改"); err != nil {
		t.Fatalf("click cancel: %v", err)
	}
	waitFor(t, tt, "dialog closed", func() bool { return !p.confirmOpen.Peek() && !tt.HasText("非标准编码组合") })
	settle(tt)
	if got := count.Load(); got != 0 {
		t.Fatalf("cancel still enqueued: %d", got)
	}
	if err := tt.Click("立即下载"); err != nil {
		t.Fatalf("click download again: %v", err)
	}
	waitFor(t, tt, "non-standard dialog again", func() bool { return tt.HasText("非标准编码组合") })
	if err := tt.Click("仍要下载"); err != nil {
		t.Fatalf("click confirm: %v", err)
	}
	var spec queue.TaskSpec
	select {
	case spec = <-enqueued:
	case <-time.After(10 * time.Second):
		t.Fatal("confirmed download was not enqueued")
	}
	if got := spec.Metadata["format_spec"]; got != "247+140" {
		t.Fatalf("confirmed format_spec = %v, want 247+140", got)
	}
	waitFor(t, tt, "confirmed enqueue alert", func() bool { return tt.HasText("任务已加入队列: 非标准视频") })
}

func TestSniffFailureShowsPersistentErrorAndRecovers(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	var fail atomic.Bool
	fail.Store(true)
	p.SniffFunc = func(ctx context.Context, rawURL string, opts *sniff.Options) (*sniff.Info, error) {
		if fail.Load() {
			return nil, errors.New("模拟失败: 视频不存在")
		}
		return sampleInfo(), nil
	}
	tt := env.mount(t)
	sniffAndWait(t, env, tt, testVideoURL)
	waitFor(t, tt, "error alert", func() bool {
		return tt.HasText("嗅探失败: 模拟失败: 视频不存在") && !p.sniffing.Peek()
	})
	if p.info.Peek() != nil {
		t.Fatal("info should be nil after failure")
	}
	if !tt.HasText("封面下载（嗅探失败）") {
		t.Fatalf("failed title missing; texts=%q", tt.Texts())
	}
	if !tt.HasText("视频信息获取失败，但仍可尝试下载封面") {
		t.Fatalf("failed meta missing; texts=%q", tt.Texts())
	}
	if !tt.HasText("嗅探失败") {
		t.Fatalf("status badge should show 嗅探失败")
	}
	if err := tt.Click("字幕"); err != nil {
		t.Fatalf("click subtitle tab: %v", err)
	}
	if err := tt.Click("音视频"); err != nil {
		t.Fatalf("click media tab: %v", err)
	}
	settle(tt)
	if !tt.HasText("嗅探失败: 模拟失败: 视频不存在") {
		t.Fatal("error alert did not persist across tab switches")
	}
	if p.subDownloadDisabled() != true {
		t.Fatal("subtitle download should be disabled without a sniffed URL")
	}
	fail.Store(false)
	if err := tt.Click("嗅探"); err != nil {
		t.Fatalf("click sniff to retry: %v", err)
	}
	waitFor(t, tt, "recovered sniff", func() bool {
		return tt.HasText("测试视频") && !p.sniffing.Peek()
	})
	if got := p.alertText.Peek(); got != "" {
		t.Fatalf("alert should clear after a successful sniff, got %q", got)
	}
	if tt.HasText("嗅探失败: 模拟失败") {
		t.Fatal("stale error alert is still visible after recovery")
	}
}
func TestCoverFallbackAndSelection(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	good := env.png
	var tried []string
	var mu atomic.Pointer[[]string]
	p.ThumbFunc = func(ctx context.Context, rawURL string) ([]byte, error) {
		prev := []string{}
		if ptr := mu.Load(); ptr != nil {
			prev = append(prev, *ptr...)
		}
		tried = append(prev, rawURL)
		mu.Store(&tried)
		switch rawURL {
		case "https://example.invalid/bad.jpg":
			return nil, errors.New("HTTP 404")
		case "https://example.invalid/good.png":
			return good, nil
		}
		return nil, errors.New("unexpected url " + rawURL)
	}
	info := sampleInfo()
	info.Thumbnails = []sniff.Thumbnail{
		{ID: "bad", Width: 1280, Height: 720, URL: "https://example.invalid/bad.jpg"},
		{ID: "good", Width: 640, Height: 360, URL: "https://example.invalid/good.png"},
	}
	p.SniffFunc = staticSniff(info, nil)
	tt := env.mount(t)
	sniffAndWait(t, env, tt, "https://example.com/watch?v=xyz")
	waitFor(t, tt, "cover fallback loaded", func() bool {
		return p.cover.Peek() != nil && !p.coverLoading.Peek()
	})
	if got := p.coverOptions.Peek(); !slices.Equal(got, []string{"1280x720 (bad)", "640x360 (good)"}) {
		t.Fatalf("cover options = %v", got)
	}
	if got := p.coverChoice.Peek(); got != "1280x720 (bad)" {
		t.Fatalf("cover choice = %q, want best resolution", got)
	}
	if ptr := mu.Load(); ptr == nil || !slices.Equal(*ptr, []string{"https://example.invalid/bad.jpg", "https://example.invalid/good.png"}) {
		t.Fatalf("thumbnail fallback order = %v", ptr)
	}
	if err := tt.Click("1280x720 (bad)"); err != nil {
		t.Fatalf("open cover resolution select: %v", err)
	}
	waitFor(t, tt, "cover options menu", func() bool { return tt.HasExactText("640x360 (good)") })
	if err := tt.Click("640x360 (good)"); err != nil {
		t.Fatalf("choose lower resolution: %v", err)
	}
	waitFor(t, tt, "cover choice changed", func() bool { return p.coverChoice.Peek() == "640x360 (good)" })
}

func TestStaleCoverIsDiscarded(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	started := make(chan struct{})
	release := make(chan struct{})
	finished := make(chan struct{})
	var calls atomic.Int32
	p.ThumbFunc = func(ctx context.Context, rawURL string) ([]byte, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
			close(finished)
		}
		return env.png, nil
	}
	info := sampleInfo()
	info.Thumbnails = []sniff.Thumbnail{{ID: "one", Width: 1280, Height: 720, URL: "https://example.invalid/one.jpg"}}
	p.SniffFunc = staticSniff(info, nil)
	tt := env.mount(t)
	sniffAndWait(t, env, tt, "https://example.com/watch?v=one")
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("cover load did not start")
	}
	waitFor(t, tt, "first sniff done", func() bool {
		return !p.sniffing.Peek() && tt.HasText("测试视频") && p.coverLoading.Peek()
	})
	info2 := sampleInfo()
	info2.Title = "第二个视频"
	info2.Thumbnails = nil
	p.SniffFunc = staticSniff(info2, nil)
	if err := tt.Click("嗅探"); err != nil {
		t.Fatalf("click sniff again: %v", err)
	}
	waitFor(t, tt, "second sniff done", func() bool {
		return tt.HasText("第二个视频") && !p.sniffing.Peek()
	})
	if p.coverLoading.Peek() {
		t.Fatal("new sniff must reset the cover loading state")
	}
	close(release)
	select {
	case <-finished:
	case <-time.After(10 * time.Second):
		t.Fatal("stale cover fetch did not finish")
	}
	settle(tt)
	if p.cover.Peek() != nil {
		t.Fatal("stale cover from generation 1 was written after generation 2 started")
	}
}

func TestSubtitleEmptyHint(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	p.SniffFunc = staticSniff(sampleInfo(), nil)
	tt := env.mount(t)
	sniffAndWait(t, env, tt, testVideoURL)
	waitFor(t, tt, "sniff result", func() bool { return tt.HasText("测试视频") })
	if err := tt.Click("字幕"); err != nil {
		t.Fatalf("click subtitle tab: %v", err)
	}
	waitFor(t, tt, "subtitle empty hint", func() bool { return tt.HasText("未发现可下载字幕") })
	if !p.subDownloadDisabled() {
		t.Fatal("subtitle download must be disabled with no tracks")
	}
	if !tt.Checked("SRT") {
		t.Fatal("SRT should be the default format")
	}
	if tt.Checked("VTT") || tt.Checked("TXT") {
		t.Fatal("only SRT should be checked by default")
	}
}

func TestSubtitleTracksSelectionAndDownloads(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	p.SniffFunc = staticSniff(sampleSubtitleInfo(), nil)
	tt := env.mount(t)
	sniffAndWait(t, env, tt, testVideoURL)
	waitFor(t, tt, "sniff result", func() bool { return tt.HasText("测试视频") })
	tracks := p.tracks.Peek()
	platformTrack, ok := findTrack(tracks, "subtitles:en")
	if !ok {
		t.Fatalf("platform track missing: %+v", tracks)
	}
	var autoTrack subtitle.Track
	for _, tr := range tracks {
		if tr.IsAutomatic() {
			autoTrack = tr
		}
	}
	if autoTrack.Key == "" {
		t.Fatal("automatic track missing from BuildTracks")
	}
	if err := tt.Click("字幕"); err != nil {
		t.Fatalf("click subtitle tab: %v", err)
	}
	waitFor(t, tt, "subtitle track list", func() bool { return tt.HasText("English") && tt.HasText("平台字幕") })
	if tt.HasText("Japanese") {
		t.Fatal("automatic caption should be hidden until the switch is on")
	}
	if !tt.HasText("已选 0 条 · 当前显示 1 条") {
		t.Fatalf("selection summary missing; texts=%q", tt.Texts())
	}
	if err := tt.Click("全选"); err != nil {
		t.Fatalf("click select all: %v", err)
	}
	waitFor(t, tt, "select all", func() bool { return slices.Equal(p.trackSel.Peek(), []string{platformTrack.Key}) })
	if !tt.HasText("全不选") {
		t.Fatalf("select-all label should flip to 全不选; texts=%q", tt.Texts())
	}
	if err := tt.Click("全不选"); err != nil {
		t.Fatalf("click select none: %v", err)
	}
	waitFor(t, tt, "select none", func() bool { return len(p.trackSel.Peek()) == 0 })
	if err := tt.Click(trackCheckboxLabel(platformTrack)); err != nil {
		t.Fatalf("click platform track checkbox: %v", err)
	}
	waitFor(t, tt, "platform track selected", func() bool {
		return slices.Equal(p.trackSel.Peek(), []string{platformTrack.Key})
	})
	if !tt.HasText("已选 1 条 · 当前显示 1 条") {
		t.Fatalf("selection summary after pick missing; texts=%q", tt.Texts())
	}
	if err := tt.Click("显示自动生成字幕"); err != nil {
		t.Fatalf("toggle automatic captions: %v", err)
	}
	waitFor(t, tt, "automatic caption shown", func() bool {
		return p.showAuto.Peek() && tt.HasText("Japanese (original)") && tt.HasText("自动生成字幕")
	})
	if err := tt.Click(trackCheckboxLabel(autoTrack)); err != nil {
		t.Fatalf("click automatic track checkbox: %v", err)
	}
	waitFor(t, tt, "automatic track selected", func() bool {
		return len(p.trackSel.Peek()) == 2 && slices.Contains(p.trackSel.Peek(), autoTrack.Key)
	})
	if !tt.HasText("已选 2 条 · 当前显示 2 条") {
		t.Fatalf("selection summary with auto missing; texts=%q", tt.Texts())
	}
	if err := tt.Click("显示自动生成字幕"); err != nil {
		t.Fatalf("hide automatic captions: %v", err)
	}
	waitFor(t, tt, "automatic track hidden and deselected", func() bool {
		return !p.showAuto.Peek() && !tt.HasText("Japanese (original)") && slices.Equal(p.trackSel.Peek(), []string{platformTrack.Key})
	})
	if err := tt.Click("VTT"); err != nil {
		t.Fatalf("check VTT: %v", err)
	}
	waitFor(t, tt, "subtitle button count", func() bool { return tt.HasText("▶ 下载字幕（2）") })
	if got := p.selectedFormatsPeek(); !slices.Equal(got, []string{"srt", "vtt"}) {
		t.Fatalf("selected formats = %v, want [srt vtt]", got)
	}

	started := make(chan struct{})
	release := make(chan struct{})
	var gotOpts subtitle.Options
	var gotSet atomic.Bool
	files := []string{
		filepath.Join(env.app.DownloadsDir(), "English_platform_en.srt"),
		filepath.Join(env.app.DownloadsDir(), "English_platform_en.vtt"),
	}
	p.SubtitleFunc = func(opts subtitle.Options) ([]string, error) {
		gotOpts = opts
		gotSet.Store(true)
		if opts.OnProgress != nil {
			opts.OnProgress(50)
		}
		if opts.Log != nil {
			_ = opts.Log("测试进度")
		}
		close(started)
		<-release
		return files, nil
	}
	if err := tt.Click("▶ 下载字幕（2）"); err != nil {
		t.Fatalf("click subtitle download: %v", err)
	}
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("SubtitleFunc was not called")
	}
	waitFor(t, tt, "subtitle progress", func() bool { return tt.HasText("50%") && p.subRunning.Peek() })
	if !tt.HasText("正在下载字幕…") {
		t.Fatalf("progress alert missing; texts=%q", tt.Texts())
	}
	if !gotSet.Load() {
		t.Fatal("options were not captured")
	}
	if gotOpts.URL != testVideoURL {
		t.Fatalf("subtitle URL = %q, want %q", gotOpts.URL, testVideoURL)
	}
	if gotOpts.OutputDir != env.app.DownloadsDir() {
		t.Fatalf("subtitle OutputDir = %q, want %q", gotOpts.OutputDir, env.app.DownloadsDir())
	}
	if gotOpts.Workspace != "" {
		t.Fatalf("subtitle Workspace should be empty, got %q", gotOpts.Workspace)
	}
	if len(gotOpts.Tracks) != 1 || gotOpts.Tracks[0].Key != platformTrack.Key {
		t.Fatalf("subtitle tracks = %+v", gotOpts.Tracks)
	}
	if !slices.Equal(gotOpts.Formats, []string{"srt", "vtt"}) {
		t.Fatalf("subtitle formats = %v, want [srt vtt]", gotOpts.Formats)
	}
	if gotOpts.Remote {
		t.Fatal("remote should be false by default")
	}
	if gotOpts.Context == nil {
		t.Fatal("subtitle Context is nil")
	}
	if gotOpts.Log == nil || gotOpts.OnProgress == nil {
		t.Fatal("subtitle Log/OnProgress callbacks should be wired")
	}
	if gotOpts.Runner != nil {
		t.Fatal("subtitle Runner should be nil without injection")
	}
	close(release)
	waitFor(t, tt, "subtitle download done", func() bool {
		return tt.HasText("字幕下载完成，已保存到:") && !p.subRunning.Peek()
	})
	if !tt.HasText(files[0]) || !tt.HasText(files[1]) {
		t.Fatalf("completion alert should name saved files; alert=%q", p.alertText.Peek())
	}
	if !tt.HasText("▶ 下载字幕（2）") {
		t.Fatal("download button label should return after completion")
	}

	commentFiles := []string{filepath.Join(env.app.DownloadsDir(), "Live chat_live_chat.json")}
	commentCh := make(chan subtitle.Options, 1)
	p.CommentFunc = func(opts subtitle.Options) ([]string, error) {
		commentCh <- opts
		return commentFiles, nil
	}
	if err := tt.Click("下载实时评论"); err != nil {
		t.Fatalf("click download comments: %v", err)
	}
	var commentOpts subtitle.Options
	select {
	case commentOpts = <-commentCh:
	case <-time.After(10 * time.Second):
		t.Fatal("CommentFunc was not called")
	}
	waitFor(t, tt, "comments download done", func() bool {
		return tt.HasText("实时评论下载完成，已保存到:") && !p.subRunning.Peek()
	})
	if len(commentOpts.Tracks) != 1 || commentOpts.Tracks[0].Source != subtitle.SourceComment {
		t.Fatalf("comment tracks = %+v", commentOpts.Tracks)
	}
	if len(commentOpts.Formats) != 0 {
		t.Fatalf("comment formats = %v, want none", commentOpts.Formats)
	}
	if commentOpts.URL != testVideoURL || commentOpts.OutputDir != env.app.DownloadsDir() {
		t.Fatalf("comment opts URL/OutputDir = %q/%q", commentOpts.URL, commentOpts.OutputDir)
	}
	if !tt.HasText(commentFiles[0]) {
		t.Fatalf("comment completion alert missing file path; alert=%q", p.alertText.Peek())
	}
}

func TestSubtitleDownloadFailureShowsError(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	p.SniffFunc = staticSniff(sampleSubtitleInfo(), nil)
	tt := env.mount(t)
	sniffAndWait(t, env, tt, testVideoURL)
	waitFor(t, tt, "sniff result", func() bool { return tt.HasText("测试视频") })
	if err := tt.Click("字幕"); err != nil {
		t.Fatalf("click subtitle tab: %v", err)
	}
	platformTrack, ok := findTrack(p.tracks.Peek(), "subtitles:en")
	if !ok {
		t.Fatal("platform track missing")
	}
	waitFor(t, tt, "subtitle list", func() bool { return tt.HasText("English") })
	if err := tt.Click(trackCheckboxLabel(platformTrack)); err != nil {
		t.Fatalf("select track: %v", err)
	}
	waitFor(t, tt, "track selected", func() bool { return len(p.trackSel.Peek()) == 1 })
	p.SubtitleFunc = func(opts subtitle.Options) ([]string, error) {
		return nil, errors.New("磁盘已满")
	}
	if err := tt.Click("▶ 下载字幕（1）"); err != nil {
		t.Fatalf("click subtitle download: %v", err)
	}
	waitFor(t, tt, "subtitle error alert", func() bool {
		return tt.HasText("字幕下载失败: 磁盘已满") && !p.subRunning.Peek()
	})
	if got := p.alertTone.Peek(); got != "error" {
		t.Fatalf("alert tone = %q, want error", got)
	}
	if err := tt.Click("音视频"); err != nil {
		t.Fatalf("click media tab: %v", err)
	}
	settle(tt)
	if !tt.HasText("字幕下载失败: 磁盘已满") {
		t.Fatal("subtitle error alert should persist across tab switches")
	}
}
func TestBrowseOutputDirViaInjectedPicker(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	chosen := filepath.Join(t.TempDir(), "picked")
	defaults := make(chan string, 1)
	p.PickDirFunc = func(defaultDir string) (string, error) {
		defaults <- defaultDir
		return chosen, nil
	}
	tt := env.mount(t)
	if err := tt.Click("浏览…"); err != nil {
		t.Fatalf("click browse: %v", err)
	}
	waitFor(t, tt, "picked output dir", func() bool { return p.outDir.Peek() == chosen && !p.browsing.Peek() })
	select {
	case got := <-defaults:
		if got != env.app.DownloadsDir() {
			t.Fatalf("picker default dir = %q, want %q", got, env.app.DownloadsDir())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("PickDirFunc was not called")
	}
	for _, gone := range []string{"保存到指定目录", "默认保存到", "留空时保存到系统下载目录", "尚未嗅探"} {
		if tt.HasText(gone) {
			t.Fatalf("removed bottom-bar copy %q reappeared after choosing a directory; texts=%q", gone, tt.Texts())
		}
	}
	if err := tt.Focus("保存目录输入"); err != nil {
		t.Fatalf("focus output dir: %v", err)
	}
	if !tt.Focused("保存目录输入") {
		t.Fatal("output dir input did not take focus")
	}
}

func TestCustomFormatSpecOverridesTableSelection(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	p.SniffFunc = staticSniff(sampleInfo(), nil)
	enqueued := make(chan queue.TaskSpec, 2)
	p.EnqueueFunc = func(spec queue.TaskSpec) (queue.TaskSnapshot, error) {
		enqueued <- spec
		return queue.TaskSnapshot{TaskID: "task-custom"}, nil
	}
	tt := env.mount(t)
	sniffAndWait(t, env, tt, testVideoURL)
	waitFor(t, tt, "sniff result", func() bool { return tt.HasText("测试视频") })
	if err := tt.Click("表格视图"); err != nil {
		t.Fatalf("click table view: %v", err)
	}
	waitFor(t, tt, "table view", func() bool { return tt.HasText("自定义格式") })
	if err := tt.Focus("自定义格式输入"); err != nil {
		t.Fatalf("focus custom spec: %v", err)
	}
	tt.Type("bestvideo+bestaudio")
	waitFor(t, tt, "custom spec summary", func() bool { return tt.HasText("使用自定义格式: bestvideo+bestaudio") })
	if err := tt.Click("立即下载"); err != nil {
		t.Fatalf("click download: %v", err)
	}
	select {
	case spec := <-enqueued:
		if got := spec.Metadata["format_spec"]; got != "bestvideo+bestaudio" {
			t.Fatalf("custom format_spec = %v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("custom spec download was not enqueued")
	}
}

func TestSniffLayoutIsVerticalWithBottomActionBar(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	p.SniffFunc = staticSniff(sampleInfo(), nil)
	p.ThumbFunc = func(ctx context.Context, rawURL string) ([]byte, error) {
		return solidCoverPNG(t, 320, 180, color.RGBA{R: 225, G: 40, B: 190, A: 255}), nil
	}
	tt := ui.NewTester(p.View, 880, 820)
	t.Cleanup(tt.Close)
	tt.Frame()
	sniffAndWait(t, env, tt, testVideoURL)
	waitFor(t, tt, "title and cover after sniff", func() bool {
		return tt.HasText("测试视频") && !p.sniffing.Peek() && p.cover.Peek() != nil && !p.coverLoading.Peek()
	})
	tt.Frame()

	cover, ok := tt.Find("视频封面")
	if !ok {
		t.Fatalf("cover box not found; texts=%q", tt.Texts())
	}
	// This test mounts at 880 DIP (below the default 1131-wide window), so the
	// responsive placeholder width floors at 176 DIP. The loaded 16:9 picture
	// fills that width and the cover box tightens to the picture's own aspect.
	if math.Abs(float64(cover.W)-176.0) > 0.8 || math.Abs(float64(cover.H)-99.0) > 0.8 {
		t.Fatalf("cover region = %.2fx%.2f DIP, want 176x99 for a 16:9 cover at 880 wide", cover.W, cover.H)
	}
	if got := cover.W / cover.H; math.Abs(float64(got)-16.0/9.0) > 0.02 {
		t.Fatalf("cover region aspect ratio = %v, want 16/9 (matches loaded picture)", got)
	}
	title, ok := tt.Find("测试视频")
	if !ok {
		t.Fatalf("title not found; texts=%q", tt.Texts())
	}
	if title.X <= cover.X+cover.W {
		t.Fatalf("title should sit to the right of the cover: cover=%+v title=%+v", cover, title)
	}
	if title.Y >= cover.Y+cover.H || title.Y+title.H <= cover.Y {
		t.Fatalf("title should share the top info card row with the cover: cover=%+v title=%+v", cover, title)
	}
	tabs, ok := tt.Find("音视频")
	if !ok {
		t.Fatalf("content tabs not found; texts=%q", tt.Texts())
	}
	if title.Y+title.H > tabs.Y {
		t.Fatalf("info card must be above the media panel: title=%+v tabs=%+v", title, tabs)
	}
	// The info area and the formats panel share one continuous white surface:
	// scan a blank column at the right inside edge from the cover top to the
	// tabs row. Before the merge the 16 DIP gap showed the page background here;
	// any leftover border or radius seam would also break the surface-colour run.
	// This page-level Tester has no shell/kit theme installed, so its light
	// surface is MyGo's default #F4F4F5 (the real app's kit theme is #FFFFFF).
	// Stop at the top of the content panel's controls: its top padding is 12
	// DIP below the cover bottom + 12 DIP info padding, so everything before
	// that is blank surface. The former gap sat right in this range.
	img := tt.Image()
	scanEnd := int(cover.Y+cover.H+24) - 1
	for y := int(math.Ceil(float64(cover.Y))); y <= scanEnd; y++ {
		if c := img.RGBAAt(834, y); c.R != 244 || c.G != 244 || c.B != 245 || c.A != 255 {
			t.Fatalf("gap in shared media surface at (834,%d) = rgba(%d,%d,%d,%d), want opaque #F4F4F5", y, c.R, c.G, c.B, c.A)
		}
	}
	formatHeading, ok := tt.Find("视频画质")
	if !ok {
		t.Fatalf("format heading not found; texts=%q", tt.Texts())
	}
	if formatHeading.Y <= tabs.Y {
		t.Fatalf("format cards must be below the media tabs: heading=%+v tabs=%+v", formatHeading, tabs)
	}
	download, ok := tt.Find("立即下载")
	if !ok {
		t.Fatalf("download button not found; texts=%q", tt.Texts())
	}
	if download.Y < formatHeading.Y {
		t.Fatalf("download action should be in the bottom bar below formats: button=%+v heading=%+v", download, formatHeading)
	}
	openBtn, ok := tt.Find("打开目录")
	if !ok {
		t.Fatalf("open directory button not found; texts=%q", tt.Texts())
	}
	if download.Y > openBtn.Y+openBtn.H || openBtn.Y > download.Y+download.H {
		t.Fatalf("save-dir controls and download action should share the bottom bar: open=%+v download=%+v", openBtn, download)
	}

	// The bottom bar is wider than the old narrow left pane and spans the page.
	if openBtn.X < title.X {
		t.Fatalf("bottom save-dir controls should start near the page left edge, not in a narrow side pane: open=%+v title=%+v", openBtn, title)
	}

	// Open-folder action resolves the current save directory and calls the injected hook.
	dir := t.TempDir()
	p.outDir.Set(dir)
	got := make(chan string, 1)
	p.OpenFolderFunc = func(path string) { got <- path }
	if err := tt.Click("打开目录"); err != nil {
		t.Fatalf("click open directory: %v", err)
	}
	select {
	case path := <-got:
		if path != dir {
			t.Fatalf("opened %q, want %q", path, dir)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("OpenFolderFunc was not called")
	}
}

func TestBuildOptionRowsAdaptiveColumns(t *testing.T) {
	makeOpts := func(n int) []sniff.ViewOption {
		out := make([]sniff.ViewOption, n)
		for i := range out {
			out[i] = sniff.ViewOption{
				ID: fmt.Sprintf("v%d", i), Kind: sniff.OptionKindVideo,
				Title: fmt.Sprintf("format-%d", i), Subtitle: "avc1 · mp4", Spec: fmt.Sprintf("spec-%d", i),
			}
		}
		return out
	}
	cases := []struct {
		n        int
		rows     int
		rowSizes []int
		cols     int
	}{
		{0, 0, nil, 0},
		{1, 1, []int{1}, 1},
		{2, 1, []int{2}, 2},
		{3, 1, []int{3}, 3},    // 3 formats: one full row (no orphan card)
		{4, 2, []int{2, 2}, 2}, // 4 formats: balanced 2x2 instead of 3+1
		{5, 2, []int{3, 2}, 3}, // last row has 2 cards but keeps 3-column track width
		{6, 2, []int{3, 3}, 3},
		{7, 3, []int{3, 3, 1}, 3},
	}
	for _, tc := range cases {
		rows := buildOptionRows(sniff.OptionKindVideo, makeOpts(tc.n), optionColumns(tc.n))
		if len(rows) != tc.rows {
			t.Fatalf("n=%d: got %d rows, want %d", tc.n, len(rows), tc.rows)
		}
		gotIndex := 0
		for ri, row := range rows {
			if row.Cols != tc.cols {
				t.Fatalf("n=%d row=%d: Cols=%d, want %d", tc.n, ri, row.Cols, tc.cols)
			}
			if len(row.Cells) != tc.rowSizes[ri] {
				t.Fatalf("n=%d row=%d: got %d cells, want %d", tc.n, ri, len(row.Cells), tc.rowSizes[ri])
			}
			for _, cell := range row.Cells {
				if cell.Index != gotIndex || cell.Kind != sniff.OptionKindVideo || cell.Opt.ID != fmt.Sprintf("v%d", gotIndex) {
					t.Fatalf("n=%d row=%d: cell=%+v, want index %d in order", tc.n, ri, cell, gotIndex)
				}
				gotIndex++
			}
		}
		if gotIndex != tc.n {
			t.Fatalf("n=%d: placed %d cells", tc.n, gotIndex)
		}
	}
}

func TestDefaultViewThreeColumnsFillRow(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	p.SniffFunc = staticSniff(&sniff.Info{
		Title: "三列布局", Channel: "测试频道", Duration: 3725, ID: "abc123DEF45", Extractor: "youtube",
		Formats: []sniff.Format{
			{FormatID: "18", Ext: "mp4", Type: sniff.TypeVideoAudio, Quality: "360p", VCodec: "avc1", ACodec: "mp4a", Height: 360, Filesize: 20 << 20},
			{FormatID: "137", Ext: "mp4", Type: sniff.TypeVideoOnly, Quality: "1080p", VCodec: "avc1", Height: 1080, FPS: 30, Filesize: 80 << 20},
			{FormatID: "247", Ext: "webm", Type: sniff.TypeVideoOnly, Quality: "720p", VCodec: "vp9", Height: 720, FPS: 30, Filesize: 40 << 20},
			{FormatID: "140", Ext: "m4a", Type: sniff.TypeAudioOnly, Quality: "128kbps", ACodec: "mp4a", Abr: 128, Filesize: 4 << 20},
			{FormatID: "251", Ext: "webm", Type: sniff.TypeAudioOnly, Quality: "160kbps", ACodec: "opus", Abr: 160, Filesize: 5 << 20},
			{FormatID: "250", Ext: "webm", Type: sniff.TypeAudioOnly, Quality: "32kbps", ACodec: "opus", Abr: 32, Filesize: 2 << 20},
		},
	}, nil)
	tt := ui.NewTester(p.View, 880, 820)
	t.Cleanup(tt.Close)
	tt.Frame()
	submitURLViaEnter(t, tt, testVideoURL)
	waitFor(t, tt, "three-column default view", func() bool {
		return tt.HasText("三列布局") && !p.sniffing.Peek() && len(p.videoRows.Peek()) > 0
	})
	// Three video formats share one row instead of wrapping 2+1 and leaving
	// half the row empty; the same applies to the three audio formats.
	if rows := p.videoRows.Peek(); len(rows) != 1 || len(rows[0].Cells) != 3 {
		t.Fatalf("video rows = %d (first has %d cells), want one row of three", len(rows), len(rows[0].Cells))
	}
	if rows := p.audioRows.Peek(); len(rows) != 1 || len(rows[0].Cells) != 3 {
		t.Fatalf("audio rows = %d, want one row of three", len(rows))
	}
	r1080, ok := tt.Find("1080p")
	if !ok {
		t.Fatalf("1080p card title not found; texts=%q", tt.Texts())
	}
	r720, ok := tt.Find("720p")
	if !ok {
		t.Fatalf("720p card title not found; texts=%q", tt.Texts())
	}
	r360, ok := tt.Find("360p")
	if !ok {
		t.Fatalf("360p card title not found; texts=%q", tt.Texts())
	}
	// A selected card has a 2px accent border instead of 1px, which shifts
	// its text by one pixel; allow that within the same visual row.
	sameRow := func(ys ...float32) bool {
		for _, y := range ys[1:] {
			d := y - ys[0]
			if d < 0 {
				d = -d
			}
			if d > 2 {
				return false
			}
		}
		return true
	}
	if !sameRow(r1080.Y, r720.Y, r360.Y) {
		t.Fatalf("three video cards should share one row: 1080p=%+v 720p=%+v 360p=%+v", r1080, r720, r360)
	}
	if !(r1080.X < r720.X && r720.X < r360.X) {
		t.Fatalf("three video cards should be laid out left to right: 1080p=%+v 720p=%+v 360p=%+v", r1080, r720, r360)
	}
	if r720.X-r1080.X < 150 || r360.X-r720.X < 150 {
		t.Fatalf("three columns should spread across the panel width: 1080p=%+v 720p=%+v 360p=%+v", r1080, r720, r360)
	}
	a160, _ := tt.Find("160kbps")
	a128, _ := tt.Find("128kbps")
	a32, _ := tt.Find("32kbps")
	if !sameRow(a160.Y, a128.Y, a32.Y) || !(a160.X < a128.X && a128.X < a32.X) {
		t.Fatalf("three audio cards should share one row: 160=%+v 128=%+v 32=%+v", a160, a128, a32)
	}
	if a160.Y <= r1080.Y {
		t.Fatalf("audio group should sit below video group: audio=%+v video=%+v", a160, r1080)
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked reads: %v", u)
	}
}

func TestSharedOptionColumnsTakeLargerRuleAcrossGroups(t *testing.T) {
	makeOpts := func(kind, prefix string, n int) []sniff.ViewOption {
		out := make([]sniff.ViewOption, n)
		for i := range out {
			out[i] = sniff.ViewOption{ID: fmt.Sprintf("%s%d", prefix, i), Kind: kind, Title: fmt.Sprintf("%s-%d", prefix, i), Subtitle: "avc1 · mp4", Spec: "mp4"}
		}
		return out
	}
	cases := []struct{ video, audio, want int }{
		{0, 0, 0},
		{1, 0, 1}, {2, 3, 3}, {4, 2, 2}, {4, 3, 3}, {3, 4, 3},
		{5, 1, 3}, {1, 4, 2}, {4, 0, 2}, {0, 4, 2}, {5, 5, 3}, {7, 4, 3},
	}
	for _, tc := range cases {
		if got := sharedOptionColumns(tc.video, tc.audio); got != tc.want {
			t.Fatalf("sharedOptionColumns(%d,%d)=%d, want %d", tc.video, tc.audio, got, tc.want)
		}
		if tc.want == 0 {
			continue
		}
		groups := []struct {
			kind, prefix string
			n            int
		}{
			{sniff.OptionKindVideo, "v", tc.video},
			{sniff.OptionKindAudio, "a", tc.audio},
		}
		for _, g := range groups {
			if g.n == 0 {
				continue
			}
			rows := buildOptionRows(g.kind, makeOpts(g.kind, g.prefix, g.n), tc.want)
			if wantRows := (g.n + tc.want - 1) / tc.want; len(rows) != wantRows {
				t.Fatalf("video=%d audio=%d kind=%s: got %d rows, want %d", tc.video, tc.audio, g.kind, len(rows), wantRows)
			}
			placed := 0
			for ri, row := range rows {
				if row.Cols != tc.want {
					t.Fatalf("video=%d audio=%d kind=%s row=%d: Cols=%d, want shared %d", tc.video, tc.audio, g.kind, ri, row.Cols, tc.want)
				}
				wantCells := tc.want
				if ri == len(rows)-1 {
					wantCells = g.n - ri*tc.want
				}
				if len(row.Cells) != wantCells {
					t.Fatalf("video=%d audio=%d kind=%s row=%d: got %d cells, want %d", tc.video, tc.audio, g.kind, ri, len(row.Cells), wantCells)
				}
				for _, cell := range row.Cells {
					if cell.Kind != g.kind || cell.Opt.ID != fmt.Sprintf("%s%d", g.prefix, placed) {
						t.Fatalf("kind=%s: cell=%+v, want index %d in order", g.kind, cell, placed)
					}
					placed++
				}
			}
			if placed != g.n {
				t.Fatalf("kind=%s: placed %d cells, want %d", g.kind, placed, g.n)
			}
		}
	}
}

func TestSharedColumnsAlignVideoAndAudioCards(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	p.info.Set(&sniff.Info{Title: "共享列数", Channel: "测试频道", Duration: 120, ID: "abc123DEF45"})
	mk := func(kind, prefix string, n int) []sniff.ViewOption {
		out := make([]sniff.ViewOption, n)
		for i := range out {
			out[i] = sniff.ViewOption{ID: fmt.Sprintf("%s%d", prefix, i), Kind: kind, Title: fmt.Sprintf("%s%d", prefix, i+1), Subtitle: "avc1 · mp4", Spec: "mp4"}
		}
		return out
	}
	videoOpts := mk(sniff.OptionKindVideo, "V", 4)
	audioOpts := mk(sniff.OptionKindAudio, "A", 3)
	// Four videos alone would use two columns; three audio options use three,
	// so both groups must share three columns and the video group becomes 3+1.
	cols := sharedOptionColumns(len(videoOpts), len(audioOpts))
	if cols != 3 {
		t.Fatalf("shared columns = %d, want 3", cols)
	}
	p.viewOpts.Set(sniff.ViewOptions{Video: videoOpts, Audio: audioOpts})
	p.videoRows.Set(buildOptionRows(sniff.OptionKindVideo, videoOpts, cols))
	p.audioRows.Set(buildOptionRows(sniff.OptionKindAudio, audioOpts, cols))
	tt := ui.NewTester(p.View, 880, 1000)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	rect := func(title string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(title + " · avc1 · mp4")
		if !ok {
			t.Fatalf("card %s not found; texts=%q", title, tt.Texts())
		}
		return r
	}
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) <= 0.6 }
	v := []ui.Rect{rect("V1"), rect("V2"), rect("V3"), rect("V4")}
	a := []ui.Rect{rect("A1"), rect("A2"), rect("A3")}
	for i := 1; i < 3; i++ {
		if !near(v[i].Y, v[0].Y) {
			t.Fatalf("video card %d should share the first row with V1: V1=%+v card=%+v", i+1, v[0], v[i])
		}
	}
	if !(v[0].X < v[1].X && v[1].X < v[2].X) {
		t.Fatalf("first three video cards should occupy three left-to-right columns: %+v %+v %+v", v[0], v[1], v[2])
	}
	if !(v[3].Y > v[0].Y+v[0].H-1) {
		t.Fatalf("V4 should wrap to a second video row: V1=%+v V4=%+v", v[0], v[3])
	}
	if !near(v[3].X, v[0].X) || !near(v[3].W, v[0].W) {
		t.Fatalf("V4 should keep the first video column width, not stretch: V1=%+v V4=%+v", v[0], v[3])
	}
	if !near(a[0].Y, a[1].Y) || !near(a[1].Y, a[2].Y) || !(a[0].X < a[1].X && a[1].X < a[2].X) {
		t.Fatalf("three audio cards should share one row and three columns: %+v %+v %+v", a[0], a[1], a[2])
	}
	for i := 0; i < 3; i++ {
		if !near(a[i].X, v[i].X) || !near(a[i].W, v[i].W) {
			t.Fatalf("audio card %d should align with video column %d: audio=%+v video=%+v", i+1, i+1, a[i], v[i])
		}
	}
	for i := 1; i < len(v); i++ {
		if !near(v[i].W, v[0].W) {
			t.Fatalf("video card %d width %.2f differs from V1 width %.2f; all rows must share three tracks", i+1, v[i].W, v[0].W)
		}
	}
}

func TestOptionCardsKeepGeometryWhenSelectionChanges(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	// Three video and three audio cards with long HLS specs like the real
	// X/live formats: selecting a card must not change any card's box.
	p.info.Set(&sniff.Info{Title: "测试视频", Channel: "测试频道", Duration: 3725, ID: "abc123DEF45"})
	videoOpts := []sniff.ViewOption{
		{ID: "v1", Kind: sniff.OptionKindVideo, Title: "1280p", Subtitle: "avc1+音频 · mp4", Spec: "hls-1131+hls-audio-128000-Audio"},
		{ID: "v2", Kind: sniff.OptionKindVideo, Title: "852p", Subtitle: "avc1+音频 · mp4", Spec: "hls-561+hls-audio-128000-Audio"},
		{ID: "v3", Kind: sniff.OptionKindVideo, Title: "568p", Subtitle: "avc1+音频 · mp4", Spec: "hls-285+hls-audio-128000-Audio"},
	}
	audioOpts := []sniff.ViewOption{
		{ID: "a1", Kind: sniff.OptionKindAudio, Title: "128kbps", Subtitle: "mp4", Spec: "hls-audio-128000-Audio"},
		{ID: "a2", Kind: sniff.OptionKindAudio, Title: "64kbps", Subtitle: "mp4", Spec: "hls-audio-64000-Audio"},
		{ID: "a3", Kind: sniff.OptionKindAudio, Title: "32kbps", Subtitle: "mp4", Spec: "hls-audio-32000-Audio"},
	}
	p.viewOpts.Set(sniff.ViewOptions{Video: videoOpts, Audio: audioOpts})
	sharedCols := sharedOptionColumns(len(videoOpts), len(audioOpts))
	p.videoRows.Set(buildOptionRows(sniff.OptionKindVideo, videoOpts, sharedCols))
	p.audioRows.Set(buildOptionRows(sniff.OptionKindAudio, audioOpts, sharedCols))
	p.selKind.Set(sniff.OptionKindVideo)
	p.selIndex.Set(0)
	tt := ui.NewTester(p.View, 880, 820)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	// Card containers carry the Label "Title · Subtitle"; titles alone are
	// the click targets found by Tester.Click.
	cardLabels := []string{
		"1280p · avc1+音频 · mp4", "852p · avc1+音频 · mp4", "568p · avc1+音频 · mp4",
		"128kbps · mp4", "64kbps · mp4", "32kbps · mp4",
	}
	baseline := make(map[string]ui.Rect, len(cardLabels))
	for _, label := range cardLabels {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("card %q not found; texts=%q", label, tt.Texts())
		}
		if r.W <= 0 || r.H <= 0 {
			t.Fatalf("card %q has invalid size %+v", label, r)
		}
		baseline[label] = r
	}
	// The default view shows only title + human subtitle: raw hls-xxxx specs
	// must not appear anywhere, and the summary names kind + title only.
	if tt.HasText("hls-") || tt.HasText("格式 ") {
		t.Fatalf("raw format specs leaked into default view: %q", tt.Texts())
	}
	if got := p.mediaSummary(); got != "已选: 视频 1280p" {
		t.Fatalf("initial summary = %q, want 已选: 视频 1280p", got)
	}
	videoTitles := []string{"1280p", "852p", "568p"}
	audioTitles := []string{"128kbps", "64kbps", "32kbps"}
	// Before the fix, the selected card's dynamic 2px border made it 2 DIP
	// wider and taller, shifting the neighbouring cards; the appearing badge
	// also made rows with a selected card taller.
	steps := []struct {
		click  string
		kind   string
		index  int
		reason string
	}{
		{"852p", sniff.OptionKindVideo, 1, "select a sibling in the same row"},
		{"852p", sniff.OptionKindVideo, 1, "click the already selected card again"},
		{"64kbps", sniff.OptionKindAudio, 1, "select a card in the audio row"},
		{"32kbps", sniff.OptionKindAudio, 2, "select another audio card"},
		{"1280p", sniff.OptionKindVideo, 0, "return to the first video card"},
	}
	for _, step := range steps {
		if err := tt.Click(step.click); err != nil {
			t.Fatalf("click %s: %v", step.click, err)
		}
		tt.Frame()
		tt.Frame()
		if p.selKind.Peek() != step.kind || p.selIndex.Peek() != step.index {
			t.Fatalf("%s: selection = (%q,%d), want (%q,%d)", step.reason, p.selKind.Peek(), p.selIndex.Peek(), step.kind, step.index)
		}
		for _, label := range cardLabels {
			r, ok := tt.Find(label)
			if !ok {
				t.Fatalf("%s: card %q disappeared; texts=%q", step.reason, label, tt.Texts())
			}
			if want := baseline[label]; r != want {
				t.Errorf("%s: card %q moved/resized: got %+v, want %+v", step.reason, label, r, want)
			}
		}
		// The legacy-style right-edge circle is part of the accessible tree:
		// exactly one card is marked 已选 (filled check), the rest 未选中.
		if got := countExact(tt.Texts(), "已选"); got != 1 {
			t.Fatalf("%s: selected check count = %d, want exactly 1", step.reason, got)
		}
		if got := countExact(tt.Texts(), "未选中"); got != len(cardLabels)-1 {
			t.Fatalf("%s: unselected circle count = %d, want %d", step.reason, got, len(cardLabels)-1)
		}
		wantSummary := "已选: 视频 " + videoTitles[step.index]
		if step.kind == sniff.OptionKindAudio {
			wantSummary = "已选: 音频 " + audioTitles[step.index]
		}
		if got := p.mediaSummary(); got != wantSummary {
			t.Fatalf("%s: summary = %q, want %q", step.reason, got, wantSummary)
		}
		if !tt.HasText(wantSummary) {
			t.Fatalf("%s: bottom bar does not show %q; texts=%q", step.reason, wantSummary, tt.Texts())
		}
		if tt.HasText("hls-") || tt.HasText("格式 ") {
			t.Fatalf("%s: raw format specs leaked into default view: %q", step.reason, tt.Texts())
		}
	}
	if got := countExact(tt.Texts(), "已选"); got != 1 {
		t.Fatalf("selected check count = %d, want exactly 1", got)
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked reads: %v", u)
	}
}

func TestDarkThemeRenders(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	p.SniffFunc = staticSniff(sampleInfo(), nil)
	tt := ui.NewTesterWith(p.View, 880, 640, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	tt.Frame()
	if !tt.HasText("视频嗅探") || !tt.HasText("待命") {
		t.Fatalf("dark theme header missing; texts=%q", tt.Texts())
	}
	submitURLViaEnter(t, tt, testVideoURL)
	waitFor(t, tt, "dark sniff result", func() bool { return tt.HasText("测试视频") && !p.sniffing.Peek() })
	if !tt.HasExactText("1080p") || !tt.HasText("已选: 视频 1080p") {
		t.Fatalf("dark theme cards missing; texts=%q", tt.Texts())
	}
	waitFor(t, tt, "dark cover", func() bool { return p.cover.Peek() != nil })
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked reads in dark theme: %v", u)
	}
}

func TestDefaultViewPartialLastRowKeepsColumnWidth(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	p.info.Set(&sniff.Info{Title: "五档画质", Channel: "测试频道", Duration: 120, ID: "abc123DEF45"})
	mk := func(id, title string, height int) sniff.ViewOption {
		return sniff.ViewOption{ID: id, Kind: sniff.OptionKindVideo, Title: title, Subtitle: "vp9+opus · webm", Spec: "hls-" + title}
	}
	videoOpts := []sniff.ViewOption{
		mk("v1", "2160p", 2160), mk("v2", "1440p", 1440), mk("v3", "1080p", 1080),
		mk("v4", "720p", 720), mk("v5", "480p", 480),
	}
	p.viewOpts.Set(sniff.ViewOptions{Video: videoOpts})
	cols := sharedOptionColumns(len(videoOpts), 0)
	p.videoRows.Set(buildOptionRows(sniff.OptionKindVideo, videoOpts, cols))
	tt := ui.NewTester(p.View, 880, 820)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()

	card := func(title string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(title + " · vp9+opus · webm")
		if !ok {
			t.Fatalf("card titled %s not found; texts=%q", title, tt.Texts())
		}
		return r
	}
	c2160, c1440, c1080 := card("2160p"), card("1440p"), card("1080p")
	c720, c480 := card("720p"), card("480p")
	if !(c2160.X < c1440.X && c1440.X < c1080.X) {
		t.Fatalf("first row should have three cards left to right: %+v %+v %+v", c2160, c1440, c1080)
	}
	if c720.Y <= c1080.Y+c1080.H || c480.Y <= c1080.Y+c1080.H {
		t.Fatalf("second row should sit below first row: row1=%+v row2=%+v,%+v", c2160, c720, c480)
	}
	if c720.Y != c480.Y || c480.X <= c720.X+c720.W {
		t.Fatalf("second row should place 720p and 480p side by side: %+v %+v", c720, c480)
	}
	// Every card in the 5-item grid keeps the exact same width as a top-row
	// card; the second row's two cards align to the first two column tracks.
	for name, c := range map[string]ui.Rect{"1440p": c1440, "1080p": c1080, "720p": c720, "480p": c480} {
		if math.Abs(float64(c.W-c2160.W)) > 0.6 {
			t.Fatalf("%s width = %.2f, want same as 2160p card %.2f", name, c.W, c2160.W)
		}
	}
	if math.Abs(float64(c720.X-c2160.X)) > 0.6 || math.Abs(float64(c480.X-c1440.X)) > 0.6 {
		t.Fatalf("second-row cards should align to top-row columns: 720p=%+v 480p=%+v top1=%+v top2=%+v", c720, c480, c2160, c1440)
	}
	// The trailing third track stays empty: the second row must not reach the
	// right edge of the third top-row card.
	if c480.X+c480.W > c1080.X+c1080.W-8 {
		t.Fatalf("second row stretched into the trailing track: 480p right=%.1f, third-column right=%.1f", c480.X+c480.W, c1080.X+c1080.W)
	}
	if err := tt.Click("720p"); err != nil {
		t.Fatalf("click 720p: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if got := card("720p"); got != c720 {
		t.Fatalf("selecting 720p changed the card geometry: before=%+v after=%+v", c720, got)
	}
	if got := card("2160p"); got != c2160 {
		t.Fatalf("selecting 720p moved the 2160p card: before=%+v after=%+v", c2160, got)
	}
	if p.selKind.Peek() != sniff.OptionKindVideo || p.selIndex.Peek() != 3 {
		t.Fatalf("selection = (%q,%d), want video/3", p.selKind.Peek(), p.selIndex.Peek())
	}
}
