package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/applog"
	"sookit/internal/browser"
	"sookit/internal/config"
	"sookit/internal/queue"
	"sookit/internal/sniff"
	"sookit/internal/ui/shell"
)

const (
	browserTestXURL  = "https://x.com/demo/status/1234567890"
	browserTestYTURL = "https://www.youtube.com/watch?v=abc123DEF45"
)

type browserTestEnv struct {
	t     *testing.T
	a     *app.App
	d     *desktop
	pages *pageSet
	tt    *ui.Tester
	dir   string
}

// newBrowserTestEnv builds a headless desktop shell with the sniff, gif and
// monitor pages mounted and an isolated data directory. withYTDLP creates a
// dummy bundled yt-dlp executable so the availability precheck passes.
func newBrowserTestEnv(t *testing.T, withYTDLP bool, completed ...map[string]any) *browserTestEnv {
	t.Helper()
	dir := t.TempDir()
	if len(completed) > 0 {
		body, err := json.Marshal(completed)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "completed_tasks.json"), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := queue.NewManager(queue.Options{
		CompletedFile:        filepath.Join(dir, "completed_tasks.json"),
		ActiveWorkspacesFile: filepath.Join(dir, "active_workspaces.json"),
		CoverDir:             filepath.Join(dir, "covers"),
		DownloadsDir:         filepath.Join(dir, "downloads"),
	})
	a := &app.App{Version: appVersion, Root: dir, DataDir: dir, Cfg: config.New(dir), Log: applog.Nop(), Queue: m}
	toolsDir := filepath.Join(dir, "tools")
	ytDir := filepath.Join(toolsDir, "yt-dlp")
	if err := os.MkdirAll(ytDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if withYTDLP {
		name := "yt-dlp"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if err := os.WriteFile(filepath.Join(ytDir, name), []byte("stub"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.SniffOpts = sniff.Options{
		ToolsDir: toolsDir,
		YTDLPDir: ytDir,
		LookPath: func(string) (string, error) { return "", errors.New("not on PATH") },
	}
	pages := buildPageSet(a)
	// Monitor cards load thumbnails in the background (and save an auto-cover
	// after completion); never hit the real network from these tests.
	pages.monitor.FetchCover = func(context.Context, string) ([]byte, error) {
		return nil, errors.New("test: cover fetch disabled")
	}
	pages.monitor.DownloadCoverFile = func(context.Context, string, string) error {
		return errors.New("test: cover download disabled")
	}
	d := newDesktop(a, false)
	d.pages = pages
	d.host = shell.New([]shell.Page{
		{ID: "sniff", Title: "视频嗅探", View: pages.sniff.View},
		{ID: "monitor", Title: "直播监控", View: pages.monitor.View},
		{ID: "gif", Title: "动图下载", View: pages.gif.View},
	})
	tt := ui.NewTester(d.host.View(), 1000, 720)
	t.Cleanup(func() {
		d.bgCancel()
		pages.gif.Stop()
		tt.Close()
		a.Close()
	})
	tt.Frame()
	return &browserTestEnv{t: t, a: a, d: d, pages: pages, tt: tt, dir: dir}
}

// request invokes handleBrowserRequest from a separate goroutine (like the
// browser server's connection goroutine) while the test pumps UI frames.
func (e *browserTestEnv) request(req browser.Request) browser.Response {
	e.t.Helper()
	ch := make(chan browser.Response, 1)
	go func() { ch <- e.d.handleBrowserRequest(req) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		e.tt.Frame()
		select {
		case resp := <-ch:
			e.tt.Frame()
			return resp
		default:
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("timed out waiting for browser response to %q", req.Action)
		}
		runtime.Gosched()
		time.Sleep(time.Millisecond)
	}
}

func (e *browserTestEnv) waitFor(what string, cond func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		e.tt.Frame()
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("timed out waiting for %s", what)
		}
		runtime.Gosched()
		time.Sleep(time.Millisecond)
	}
}

func requireBrowserOK(t *testing.T, resp browser.Response) {
	t.Helper()
	if resp["ok"] != true {
		t.Fatalf("browser response = %v, want ok", resp)
	}
}

func requireBrowserError(t *testing.T, resp browser.Response, want string) {
	t.Helper()
	if resp["ok"] != false {
		t.Fatalf("browser response = %v, want failure", resp)
	}
	if got, _ := resp["error"].(string); got != want {
		t.Fatalf("browser error = %q, want %q", got, want)
	}
}

func TestBrowserSniffFromExtensionStartsAndRejectsBusy(t *testing.T) {
	env := newBrowserTestEnv(t, true)
	page := env.pages.sniff
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var calls atomic.Int32
	gotURL := make(chan string, 2)
	page.SniffFunc = func(ctx context.Context, rawURL string, opts *sniff.Options) (*sniff.Info, error) {
		calls.Add(1)
		gotURL <- rawURL
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-release:
			return &sniff.Info{
				Title:   "浏览器嗅探",
				Channel: "频道",
				Formats: []sniff.Format{{FormatID: "18", Ext: "mp4", Type: sniff.TypeVideoAudio, Quality: "360p"}},
			}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	env.d.host.Go("monitor")
	resp := env.request(browser.Request{Action: "sniff", URL: browserTestXURL})
	requireBrowserOK(t, resp)
	if resp["message"] != "Sookit 已在后台开始嗅探" {
		t.Fatalf("sniff message = %v", resp["message"])
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("browser sniff did not call SniffFunc")
	}
	env.waitFor("sniff page becomes current", func() bool { return env.d.host.CurrentID() == "sniff" })
	select {
	case got := <-gotURL:
		if got != browserTestXURL {
			t.Fatalf("SniffFunc url = %q, want %q", got, browserTestXURL)
		}
	default:
		t.Fatal("SniffFunc did not receive the normalized URL")
	}
	if !env.tt.HasText("停止嗅探") {
		t.Fatal("sniff button should switch to 停止嗅探 while SniffFunc is in flight")
	}
	// A second request while sniffing is rejected, does not call SniffFunc
	// again and does not switch the page (legacy sniff_from_browser).
	env.d.host.Go("monitor")
	busy := env.request(browser.Request{Action: "sniff", URL: "https://x.com/demo/status/999"})
	requireBrowserError(t, busy, "Sookit 正在嗅探其他请求，请完成后再试")
	if calls.Load() != 1 {
		t.Fatalf("SniffFunc calls = %d, want 1", calls.Load())
	}
	if env.d.host.CurrentID() != "monitor" {
		t.Fatalf("busy sniff switched page to %q", env.d.host.CurrentID())
	}
	env.d.host.Go("sniff")
	close(release)
	env.waitFor("sniff completes", func() bool { return env.tt.HasText("浏览器嗅探") })
	if env.tt.HasText("停止嗅探") {
		t.Fatal("停止嗅探 should disappear after the sniff finishes")
	}
}

func TestBrowserSniffNeedsYTDLP(t *testing.T) {
	env := newBrowserTestEnv(t, false)
	var calls atomic.Int32
	env.pages.sniff.SniffFunc = func(ctx context.Context, rawURL string, opts *sniff.Options) (*sniff.Info, error) {
		calls.Add(1)
		return &sniff.Info{}, nil
	}
	resp := env.request(browser.Request{Action: "sniff", URL: browserTestXURL})
	requireBrowserError(t, resp, "Sookit 尚未安装 yt-dlp，请到设置页下载安装")
	if calls.Load() != 0 {
		t.Fatal("missing yt-dlp must reject before starting a sniff")
	}
	if env.tt.HasText("停止嗅探") {
		t.Fatal("sniffing should not start after the yt-dlp precheck")
	}
}

func TestBrowserMonitorAddsAndDeduplicates(t *testing.T) {
	env := newBrowserTestEnv(t, true)
	page := env.pages.monitor
	page.PollInterval = time.Hour
	started := make(chan string, 2)
	release := make(chan struct{})
	page.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		select {
		case started <- rawURL:
		default:
		}
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return &sniff.LiveStatus{LiveStatus: "is_live", Title: "浏览器标题", Channel: "浏览器频道"}, nil
	}
	env.d.host.Go("sniff")
	resp := env.request(browser.Request{
		Action: "monitor", URL: browserTestYTURL,
		VideoMetadata: &browser.VideoMetadata{Title: "浏览器标题", Channel: "浏览器频道"},
	})
	requireBrowserOK(t, resp)
	taskID, _ := resp["task_id"].(string)
	if taskID == "" {
		t.Fatalf("monitor response missing task_id: %v", resp)
	}
	if resp["message"] != "已添加到 Sookit 监控列表，结束后自动下载" {
		t.Fatalf("monitor message = %v", resp["message"])
	}
	if resp["duplicate"] != nil {
		t.Fatalf("first add must not be duplicate: %v", resp)
	}
	env.waitFor("monitor page becomes current", func() bool { return env.d.host.CurrentID() == "monitor" })
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("monitor add did not start the first live check")
	}
	cards := page.Cards()
	if len(cards) != 1 {
		t.Fatalf("monitor cards = %d, want 1", len(cards))
	}
	if got := cards[0].State(); got.Title != "浏览器标题" || got.Channel != "浏览器频道" {
		t.Fatalf("card metadata = %+v, want browser title/channel before first check returns", got)
	}
	// Same video under the youtu.be spelling must dedupe by video ID.
	dup := env.request(browser.Request{Action: "monitor", URL: "https://youtu.be/abc123DEF45"})
	if dup["ok"] != true || dup["duplicate"] != true || dup["task_id"] != taskID {
		t.Fatalf("duplicate monitor response = %v, want duplicate with %q", dup, taskID)
	}
	if dup["message"] != "此视频已在 Sookit 监控列表中" {
		t.Fatalf("duplicate monitor message = %v", dup["message"])
	}
	if n := len(page.Cards()); n != 1 {
		t.Fatalf("duplicate monitor added a card: %d cards", n)
	}
	close(release)
	env.waitFor("first live check result applied", func() bool {
		cards := page.Cards()
		return len(cards) == 1 && cards[0].State().Status == "直播中"
	})
}

func TestBrowserMonitorNeedsYTDLP(t *testing.T) {
	env := newBrowserTestEnv(t, false)
	resp := env.request(browser.Request{Action: "monitor", URL: browserTestYTURL})
	requireBrowserError(t, resp, "yt-dlp 不可用，请先在设置页配置")
	if n := len(env.pages.monitor.Cards()); n != 0 {
		t.Fatalf("missing yt-dlp added %d monitor card(s)", n)
	}
}

func TestBrowserParseGIFFromExtensionSupersedesInFlightParse(t *testing.T) {
	env := newBrowserTestEnv(t, true)
	page := env.pages.gif
	firstStarted := make(chan struct{})
	var calls atomic.Int32
	urls := make(chan string, 2)
	page.Fetch = func(ctx context.Context, url string) (*sniff.GifItems, error) {
		urls <- url
		if calls.Add(1) == 1 {
			close(firstStarted)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return &sniff.GifItems{
			Title: "推文",
			Items: []sniff.GifItem{{Index: 1, Kind: "gif", URL: "https://video.example/1.mp4", Title: "动图"}},
		}, nil
	}
	env.d.host.Go("sniff")
	first := env.request(browser.Request{Action: "parse_gif", URL: browserTestXURL})
	requireBrowserOK(t, first)
	if first["message"] != "已在 Sookit 动图页开始解析" {
		t.Fatalf("parse_gif message = %v", first["message"])
	}
	select {
	case <-firstStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("browser parse_gif did not call Fetch")
	}
	env.waitFor("gif page becomes current", func() bool { return env.d.host.CurrentID() == "gif" })
	select {
	case got := <-urls:
		if got != browserTestXURL {
			t.Fatalf("first Fetch url = %q, want %q", got, browserTestXURL)
		}
	default:
		t.Fatal("first Fetch did not receive its URL")
	}
	// The legacy parse_from_browser supersedes the in-flight parse instead of
	// rejecting it as busy.
	secondURL := "https://x.com/demo/status/999888777"
	second := env.request(browser.Request{Action: "parse_gif", URL: secondURL})
	requireBrowserOK(t, second)
	env.waitFor("second parse finishes", func() bool {
		return calls.Load() == 2 && env.tt.HasText("解析成功 · 共 1 个动图")
	})
	select {
	case got := <-urls:
		if got != secondURL {
			t.Fatalf("second Fetch url = %q, want %q", got, secondURL)
		}
	default:
		t.Fatal("second Fetch did not receive its URL")
	}
	if !env.tt.HasText("动图") {
		t.Fatalf("second parse's card not shown; texts=%q", env.tt.Texts())
	}
}

func TestBrowserExtensionGateBlocksDirectActions(t *testing.T) {
	env := newBrowserTestEnv(t, true)
	var sniffCalls, fetchCalls atomic.Int32
	env.pages.sniff.SniffFunc = func(ctx context.Context, rawURL string, opts *sniff.Options) (*sniff.Info, error) {
		sniffCalls.Add(1)
		return &sniff.Info{}, nil
	}
	env.pages.gif.Fetch = func(ctx context.Context, url string) (*sniff.GifItems, error) {
		fetchCalls.Add(1)
		return &sniff.GifItems{}, nil
	}
	if err := env.a.Cfg.SaveBrowserExtensionEnabled(false); err != nil {
		t.Fatal(err)
	}
	requests := []browser.Request{
		{Action: "sniff", URL: browserTestXURL},
		{Action: "parse_gif", URL: browserTestXURL},
		{Action: "monitor", URL: browserTestYTURL},
		{Action: "download_best", URL: browserTestYTURL},
	}
	for _, req := range requests {
		resp := env.request(req)
		requireBrowserError(t, resp, "浏览器扩展调用已暂停")
	}
	if sniffCalls.Load() != 0 || fetchCalls.Load() != 0 || len(env.pages.monitor.Cards()) != 0 ||
		env.d.host.CurrentID() != "sniff" || env.tt.HasText("嗅探中…") {
		t.Fatal("a gated browser request reached a page")
	}
	status := env.request(browser.Request{Action: "status"})
	if status["ok"] != true || status["enabled"] != false {
		t.Fatalf("status with gate off = %v, want ok+enabled:false", status)
	}
	activate := env.request(browser.Request{Action: "activate"})
	if activate["ok"] != true {
		t.Fatalf("activate with gate off = %v, want ok", activate)
	}
}

func TestBrowserDownloadBestUsesSniffPageSettings(t *testing.T) {
	env := newBrowserTestEnv(t, true)
	var got app.DownloadRequest
	calls := 0
	env.d.enqueueYTDLP = func(req app.DownloadRequest) (queue.TaskSnapshot, error) {
		calls++
		got = req
		return queue.TaskSnapshot{TaskID: "task-1"}, nil
	}
	outDir := filepath.Join(env.dir, "browser-out")
	if err := env.tt.Focus("保存目录输入"); err != nil {
		t.Fatalf("focus output dir: %v", err)
	}
	env.tt.Type(outDir)
	env.tt.Frame()
	if err := env.tt.Click("增强嗅探 (使用 ejs)"); err != nil {
		t.Fatalf("click enhanced sniff: %v", err)
	}
	env.tt.Frame()
	resp := env.request(browser.Request{
		Action: "download_best", URL: browserTestYTURL,
		VideoMetadata: &browser.VideoMetadata{Title: "标题", Channel: "频道", Duration: 125},
	})
	requireBrowserOK(t, resp)
	if resp["task_id"] != "task-1" {
		t.Fatalf("download_best task_id = %v", resp["task_id"])
	}
	if calls != 1 {
		t.Fatalf("enqueue calls = %d, want 1", calls)
	}
	if got.OutputDir != outDir {
		t.Errorf("OutputDir = %q, want sniff page field %q", got.OutputDir, outDir)
	}
	if !got.Remote {
		t.Error("Remote = false, want the sniff page enhanced-sniff switch")
	}
	if got.FormatSpec != browser.BestVideoFormat {
		t.Errorf("FormatSpec = %q", got.FormatSpec)
	}
	if got.Title != "标题" || got.Channel != "频道" || got.Duration != 125 {
		t.Errorf("metadata fields = %+v", got)
	}
	if got.BrowserAction != "download_best" || got.URL != browserTestYTURL {
		t.Errorf("request = %+v", got)
	}
	if len(got.ExtraArgs) != 2 || got.ExtraArgs[0] != "--ignore-config" || got.ExtraArgs[1] != "--no-playlist" {
		t.Errorf("ExtraArgs = %v", got.ExtraArgs)
	}
	if !strings.Contains(got.CoverURL, "abc123DEF45") {
		t.Errorf("YouTube cover URL = %q", got.CoverURL)
	}
}

func TestBrowserDownloadBestFallsBackToDefaultDir(t *testing.T) {
	env := newBrowserTestEnv(t, true)
	var got app.DownloadRequest
	env.d.enqueueYTDLP = func(req app.DownloadRequest) (queue.TaskSnapshot, error) {
		got = req
		return queue.TaskSnapshot{TaskID: "task-2"}, nil
	}
	resp := env.request(browser.Request{Action: "download_best", URL: browserTestYTURL})
	requireBrowserOK(t, resp)
	if got.OutputDir != env.a.DownloadsDir() {
		t.Fatalf("empty sniff dir resolved to %q, want default %q", got.OutputDir, env.a.DownloadsDir())
	}
	if got.Remote {
		t.Fatal("Remote = true without the enhanced-sniff switch")
	}
}

func TestBrowserDownloadBestPrechecksYTDLP(t *testing.T) {
	env := newBrowserTestEnv(t, false)
	called := false
	env.d.enqueueYTDLP = func(app.DownloadRequest) (queue.TaskSnapshot, error) {
		called = true
		return queue.TaskSnapshot{TaskID: "should-not-exist"}, nil
	}
	resp := env.request(browser.Request{Action: "download_best", URL: browserTestYTURL})
	requireBrowserError(t, resp, "Sookit 尚未安装 yt-dlp，请到设置页下载安装")
	if called {
		t.Fatal("missing yt-dlp must not enqueue a download task")
	}
}

func completedXRecord() map[string]any {
	return map[string]any{
		"task_id": "latepost01", "task_type": "ytdlp", "title": "X 视频", "output_path": "out.mp4",
		"metadata": map[string]any{
			"url": browserTestXURL, "browser_action": "download_best",
			"format_spec": browser.BestVideoFormat,
		},
	}
}

func TestBrowserDownloadBestWritesLateXPosterToCompletedTask(t *testing.T) {
	env := newBrowserTestEnv(t, true, completedXRecord())
	env.d.enqueueYTDLP = func(app.DownloadRequest) (queue.TaskSnapshot, error) {
		return queue.TaskSnapshot{TaskID: "latepost01"}, nil
	}
	fetched := make(chan string, 1)
	poster := "https://pbs.twimg.com/media/late-cover.jpg"
	env.d.fetchXPoster = func(ctx context.Context, rawURL string) string {
		fetched <- rawURL
		return poster
	}
	resp := env.request(browser.Request{Action: "download_best", URL: browserTestXURL})
	requireBrowserOK(t, resp)
	select {
	case got := <-fetched:
		if got != browserTestXURL {
			t.Fatalf("poster lookup URL = %q, want %q", got, browserTestXURL)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("late X poster lookup was not started")
	}
	env.waitFor("late X poster written to completed task", func() bool {
		snap, ok := env.a.Queue.Get("latepost01")
		return ok && snap.CoverURL == poster
	})
	body, err := os.ReadFile(filepath.Join(env.dir, "completed_tasks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), poster) {
		t.Fatalf("completed_tasks.json did not persist the late cover URL: %s", body)
	}
}

func TestBrowserDownloadBestLateXPosterFailureLeavesTaskWithoutCover(t *testing.T) {
	env := newBrowserTestEnv(t, true, completedXRecord())
	env.d.enqueueYTDLP = func(app.DownloadRequest) (queue.TaskSnapshot, error) {
		return queue.TaskSnapshot{TaskID: "latepost01"}, nil
	}
	done := make(chan struct{})
	env.d.fetchXPoster = func(ctx context.Context, rawURL string) string {
		defer close(done)
		return ""
	}
	resp := env.request(browser.Request{Action: "download_best", URL: browserTestXURL})
	requireBrowserOK(t, resp)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("poster lookup did not return")
	}
	env.tt.Frame()
	snap, ok := env.a.Queue.Get("latepost01")
	if !ok {
		t.Fatal("failed poster lookup must not remove the download task")
	}
	if snap.CoverURL != "" {
		t.Fatalf("cover URL = %q after failed lookup, want empty", snap.CoverURL)
	}
}

func TestBrowserDownloadBestLateXPosterStopsOnQuit(t *testing.T) {
	env := newBrowserTestEnv(t, true, completedXRecord())
	env.d.enqueueYTDLP = func(app.DownloadRequest) (queue.TaskSnapshot, error) {
		return queue.TaskSnapshot{TaskID: "latepost01"}, nil
	}
	started := make(chan struct{})
	finished := make(chan struct{})
	env.d.fetchXPoster = func(ctx context.Context, rawURL string) string {
		close(started)
		<-ctx.Done()
		close(finished)
		return "https://pbs.twimg.com/media/should-not-write.jpg"
	}
	resp := env.request(browser.Request{Action: "download_best", URL: browserTestXURL})
	requireBrowserOK(t, resp)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("poster lookup did not start")
	}
	env.d.bgCancel()
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("poster lookup did not observe the quit cancellation")
	}
	// The cancelled lookup has already returned; its goroutine must not write
	// the poster after shutdown.
	deadline := time.Now().Add(50 * time.Millisecond)
	for time.Now().Before(deadline) {
		env.tt.Frame()
		if snap, ok := env.a.Queue.Get("latepost01"); !ok || snap.CoverURL != "" {
			t.Fatalf("cancelled late cover wrote cover URL %q (exists=%v)", snap.CoverURL, ok)
		}
		time.Sleep(time.Millisecond)
	}
}
