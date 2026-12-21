package main

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/browser"
	"sookit/internal/sniff"
)

// startBrowserBridge opens the per-session local IPC channel the Sookit
// browser extension (through the native messaging host) talks to. Failure to
// listen is logged and non-fatal: the desktop app still works without it.
func (d *desktop) startBrowserBridge() {
	srv := browser.NewServer(browser.ServerOptions{Handler: d.handleBrowserRequest})
	if err := srv.Listen(); err != nil {
		d.a.Log.Warnf("[browser] 本地通道监听失败（浏览器扩展可能无法连接）: %v", err)
		return
	}
	d.browser = srv
	d.a.Log.Infof("[browser] 本地通道已监听 %s", srv.Name())
}

func (d *desktop) closeBrowserBridge() {
	if d.bgCancel != nil {
		d.bgCancel()
	}
	if d.browser != nil {
		_ = d.browser.Close()
		d.browser = nil
	}
}

func browserFailure(msg string) browser.Response {
	return browser.ErrorResponse(msg)
}

// resolveThemeDark maps a MyGo theme source and the system appearance to
// whether the resolved appearance is dark. An empty or unknown source follows
// the system, like MyGo's ThemeSystem.
func resolveThemeDark(source mygo.ThemeSource, systemDark bool) bool {
	switch source {
	case mygo.ThemeDark:
		return true
	case mygo.ThemeLight:
		return false
	default:
		return systemDark
	}
}

// browserDarkMode reports the appearance the app is actually showing right
// now. The window's resolved UI theme is authoritative (it already includes
// the saved/in-app ThemeSource and a system-following switch). When no live
// window context is mounted (headless callers), fall back to the saved
// ThemeSource plus MyGo's resolved dark state.
func (d *desktop) browserDarkMode() bool {
	if d.themeDark != nil {
		return d.themeDark()
	}
	dark := false
	got := d.callOnUI(func() { dark = currentUIDark() })
	if got {
		return dark
	}
	source := mygo.ThemeSystem
	if d.a != nil && d.a.Cfg != nil {
		source = savedThemeSource(d.a.Cfg)
	}
	return resolveThemeDark(source, mygo.Theme.IsDark())
}

// currentUIDark reads the theme of the UI context currently being handled.
// It never panics outside a window handler; callers fall back to the saved
// appearance when the window is not available yet.
func currentUIDark() (dark bool) {
	defer func() {
		if recover() != nil {
			dark = false
		}
	}()
	if c := ui.Current(); c != nil {
		if th := c.Theme(); th != nil {
			return th.Dark
		}
	}
	return false
}

// handleBrowserRequest is called from a connection goroutine by
// browser.Server. Keep it non-blocking; UI work is posted to the main thread.
func (d *desktop) handleBrowserRequest(req browser.Request) browser.Response {
	if d.quitting.Load() {
		return browserFailure("Sookit 正在退出，请稍后重试")
	}
	if d.a.Cfg == nil {
		return browserFailure("配置尚未就绪")
	}
	switch req.Action {
	case "status":
		enabled, err := d.a.Cfg.BrowserExtensionEnabled()
		if err != nil {
			return browserFailure("无法确认浏览器扩展开关：" + err.Error())
		}
		color := d.a.Cfg.LoadThemeColor()
		return browser.Response{"ok": true, "enabled": enabled, "theme_color": color, "dark": d.browserDarkMode()}
	case "activate":
		d.showMain()
		return browser.Response{"ok": true, "activated": true}
	}
	enabled, err := d.a.Cfg.BrowserExtensionEnabled()
	if err != nil {
		return browserFailure("无法确认浏览器扩展开关：" + err.Error())
	}
	if !enabled {
		return browserFailure("浏览器扩展调用已暂停")
	}
	switch req.Action {
	case "download_best":
		return d.browserDownloadBest(req)
	case "download_cover":
		return d.browserDownloadCover(req)
	case "sniff":
		return d.browserSniff(req)
	case "parse_gif":
		return d.browserParseGIF(req)
	case "monitor":
		return d.browserMonitor(req)
	default:
		return browserFailure("不支持的浏览器下载请求")
	}
}

// callOnUI runs fn on the shell's UI goroutine and waits for it to finish.
// Browser bridge handlers run on connection goroutines, so page signals must
// be touched there. It reports false when the app began shutting down before
// the callback could run; callers must not read values the callback may still
// write in that case.
func (d *desktop) callOnUI(fn func()) bool {
	if d.host == nil {
		fn()
		return true
	}
	done := make(chan struct{})
	d.host.Post(func() {
		defer close(done)
		fn()
	})
	if d.bgCtx == nil {
		<-done
		return true
	}
	select {
	case <-done:
		return true
	case <-d.bgCtx.Done():
		return false
	}
}

// browserSniff routes the extension's "嗅探视频" action into the sniff page.
// Like the legacy sniff_from_browser it neither shows nor activates the
// window; only a successful start switches the page.
func (d *desktop) browserSniff(req browser.Request) browser.Response {
	url, err := browser.NormalizeBrowserURL(req.URL, "sniff")
	if err != nil {
		return browserFailure(err.Error())
	}
	if d.pages == nil || d.pages.sniff == nil {
		return browserFailure("嗅探页尚未就绪")
	}
	var msg string
	var actionErr error
	if !d.callOnUI(func() { msg, actionErr = d.pages.sniff.SniffFromBrowser(url) }) {
		return browserFailure("Sookit 正在退出，请稍后重试")
	}
	if actionErr != nil {
		return browserFailure(actionErr.Error())
	}
	d.host.Go("sniff")
	return browser.Response{"ok": true, "message": msg}
}

// browserParseGIF routes the extension's "解析动图" action into the gif page.
// Like the legacy parse_from_browser an in-flight parse is superseded rather
// than rejected, and the page switches only after a successful start.
func (d *desktop) browserParseGIF(req browser.Request) browser.Response {
	url, err := browser.NormalizeBrowserURL(req.URL, "parse_gif")
	if err != nil {
		return browserFailure(err.Error())
	}
	if d.pages == nil || d.pages.gif == nil {
		return browserFailure("动图页尚未就绪")
	}
	var msg string
	var actionErr error
	if !d.callOnUI(func() { msg, actionErr = d.pages.gif.ParseFromBrowser(url) }) {
		return browserFailure("Sookit 正在退出，请稍后重试")
	}
	if actionErr != nil {
		return browserFailure(actionErr.Error())
	}
	d.host.Go("gif")
	return browser.Response{"ok": true, "message": msg}
}

// browserMonitor routes the extension's "加入直播监控" action into the
// monitor page. Duplicate video IDs return the existing card ID with
// duplicate:true (and still switch to the page, like the legacy handler).
func (d *desktop) browserMonitor(req browser.Request) browser.Response {
	url, err := browser.NormalizeBrowserURL(req.URL, "monitor")
	if err != nil {
		return browserFailure(err.Error())
	}
	if d.pages == nil || d.pages.monitor == nil {
		return browserFailure("监控页尚未就绪")
	}
	title, channel := "", ""
	if req.VideoMetadata != nil {
		title, channel = req.VideoMetadata.Title, req.VideoMetadata.Channel
	}
	var cardID string
	var duplicate bool
	var actionErr error
	if !d.callOnUI(func() {
		cardID, duplicate, actionErr = d.pages.monitor.MonitorFromBrowser(url, title, channel)
	}) {
		return browserFailure("Sookit 正在退出，请稍后重试")
	}
	if actionErr != nil {
		return browserFailure(actionErr.Error())
	}
	d.host.Go("monitor")
	resp := browser.Response{
		"ok": true, "task_id": cardID,
		"message": "已添加到 Sookit 监控列表，结束后自动下载",
	}
	if duplicate {
		resp["duplicate"] = true
		resp["message"] = "此视频已在 Sookit 监控列表中"
	}
	return resp
}

func browserTitle(url string, meta *browser.VideoMetadata) string {
	if meta != nil && meta.Title != "" {
		return meta.Title
	}
	if id := sniff.ExtractYouTubeID(url); id != "" {
		return id
	}
	// X status URL: last path segment is the status id.
	clean := url
	for len(clean) > 0 && clean[len(clean)-1] == '/' {
		clean = clean[:len(clean)-1]
	}
	for i := len(clean) - 1; i >= 0; i-- {
		if clean[i] == '/' {
			return "X 视频 " + clean[i+1:]
		}
	}
	return "视频"
}

func (d *desktop) browserDownloadBest(req browser.Request) browser.Response {
	url, err := browser.NormalizeBrowserURL(req.URL, "download_best")
	if err != nil {
		return browserFailure(err.Error())
	}
	// Legacy download_from_browser refuses before touching the queue when
	// yt-dlp is missing, instead of reporting a task that is bound to fail.
	if d.a.ToolStatus().Source == "" {
		return browserFailure("Sookit 尚未安装 yt-dlp，请到设置页下载安装")
	}
	meta := req.VideoMetadata
	if meta == nil {
		meta = &browser.VideoMetadata{}
	}
	title := browserTitle(url, meta)
	cover := meta.CoverURL
	vid := sniff.ExtractYouTubeID(url)
	if cover == "" && vid != "" {
		if thumbs := sniff.BuildThumbnails(vid); len(thumbs) > 0 {
			cover = thumbs[0].URL
		}
	}
	// The browser action shares the sniff page's save directory and enhanced
	// sniff (remote components ejs) switch; signals are read on the UI thread.
	if d.pages == nil || d.pages.sniff == nil {
		return browserFailure("嗅探页尚未就绪")
	}
	var outDir string
	var remote bool
	if !d.callOnUI(func() { outDir, remote = d.pages.sniff.BrowserDownloadSettings() }) {
		return browserFailure("Sookit 正在退出，请稍后重试")
	}
	duration := 0.0
	if meta.Duration > 0 && meta.Duration <= browser.MaxVideoDurationSecond {
		duration = float64(meta.Duration)
	}
	enqueue := d.enqueueYTDLP
	if enqueue == nil {
		enqueue = d.a.EnqueueYTDLP
	}
	task, err := enqueue(app.DownloadRequest{
		URL:           url,
		FormatSpec:    browser.BestVideoFormat,
		OutputDir:     outDir,
		Title:         title,
		CoverURL:      cover,
		Channel:       meta.Channel,
		Duration:      duration,
		Remote:        remote,
		ExtraArgs:     []string{"--ignore-config", "--no-playlist"},
		BrowserAction: "download_best",
	})
	if err != nil {
		return browserFailure(err.Error())
	}
	// An X status without a known cover gets it from yt-dlp in the background;
	// the task is already queued (legacy flow) and the late URL is written back
	// to the active or completed record.
	if vid == "" && cover == "" {
		d.startLateXPoster(task.TaskID, url)
	}
	return browser.Response{"ok": true, "task_id": task.TaskID, "message": "最佳画质下载已加入 Sookit 任务队列"}
}

// startLateXPoster backgrounds the X poster lookup for a queued browser
// download. It uses the desktop background context (cancelled on quit) and a
// 20 second cap like the legacy fetch_x_poster_url worker; a late result is
// ignored after shutdown or when the task no longer exists.
func (d *desktop) startLateXPoster(taskID, rawURL string) {
	ctx := d.bgCtx
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				d.a.Log.Warnf("[browser] 补抓 X 封面异常: %v", r)
			}
		}()
		fetchCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		poster := d.lookupXPoster(fetchCtx, rawURL)
		cancel()
		if ctx.Err() != nil || poster == "" {
			return
		}
		if d.a.Queue != nil && d.a.Queue.UpdateCoverURL(taskID, poster) {
			d.a.Log.Infof("[browser] 已补写 X 视频封面: %s", taskID)
		}
	}()
}

func (d *desktop) lookupXPoster(ctx context.Context, rawURL string) string {
	if d.fetchXPoster != nil {
		return d.fetchXPoster(ctx, rawURL)
	}
	return sniff.FetchXPosterURL(ctx, rawURL, &d.a.SniffOpts)
}

func (d *desktop) browserDownloadCover(req browser.Request) browser.Response {
	url, err := browser.NormalizeBrowserURL(req.URL, "download_cover")
	if err != nil {
		return browserFailure(err.Error())
	}
	meta := req.VideoMetadata
	if meta == nil {
		meta = &browser.VideoMetadata{}
	}
	title := browserTitle(url, meta)
	vid := sniff.ExtractYouTubeID(url)
	coverURL := ""
	if meta.CoverURL != "" {
		coverURL = meta.CoverURL
	}
	if coverURL == "" && vid == "" {
		// X status without a known poster can only be resolved on the
		// network; keep that work in the background job below so the IPC
		// handler returns immediately and shutdown never waits on it.
	} else if coverURL == "" {
		for _, t := range sniff.BuildThumbnails(vid) {
			if t.URL != "" {
				coverURL = t.URL
				break
			}
		}
	}
	if coverURL == "" && vid == "" {
		// Validate nothing else synchronously; worker resolves the X poster.
	}
	fallback := vid
	if fallback == "" {
		fallback = "cover"
	}
	// Match the old desktop app: download_cover is a fire-and-forget
	// background job that reports through notifications, not a handler that
	// blocks the bridge for tens of seconds.
	go d.downloadBrowserCoverJob(url, title, fallback, vid, coverURL)
	return browser.Response{"ok": true, "message": "封面下载已开始"}
}

// downloadBrowserCoverJob runs off the IPC connection goroutine. It uses the
// desktop background context so a quit cancels the X page lookup and skips
// further thumbnail downloads.
func (d *desktop) downloadBrowserCoverJob(url, title, fallback, vid, coverURL string) {
	defer func() {
		if r := recover(); r != nil {
			d.a.Log.Warnf("[browser] 封面下载异常: %v", r)
		}
	}()
	ctx := d.bgCtx
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return
	}
	var urls []string
	if coverURL != "" {
		urls = []string{coverURL}
	}
	if len(urls) == 0 && vid != "" {
		for _, t := range sniff.BuildThumbnails(vid) {
			urls = append(urls, t.URL)
		}
	}
	if len(urls) == 0 {
		fetchCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		poster := sniff.FetchXPosterURL(fetchCtx, url, nil)
		cancel()
		if poster != "" {
			urls = []string{poster}
		}
	}
	if len(urls) == 0 {
		d.a.Notify("封面下载失败", "无法获取该视频的封面链接", func() { d.a.ShowPage("sniff") })
		return
	}
	path, err := d.a.DownloadBrowserCover(urls, title, fallback, "")
	if err != nil {
		if ctx.Err() == nil {
			d.a.Log.Warnf("[browser] 封面下载失败: %v", err)
			d.a.Notify("封面下载失败", err.Error(), func() { d.a.ShowPage("sniff") })
		}
		return
	}
	if ctx.Err() != nil {
		return
	}
	d.a.Log.Infof("[browser] 封面已保存: %s", path)
	d.a.Notify("封面下载完成", path, func() { d.a.ShowPage("sniff") })
}

// ensurePackagedBrowserManifest keeps the Chrome native-messaging manifest
// next to a packaged Sookit.exe in sync with its actual location. A portable
// copy may be moved to any writable folder; the absolute host path must follow.
// Source checkouts (no host beside the test executable) are left alone.
func (d *desktop) ensurePackagedBrowserManifest() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	exeDir := filepath.Dir(exe)
	if _, err := os.Stat(filepath.Join(exeDir, browser.HostExecutableName)); err != nil {
		return
	}
	layout := browser.Layout{Frozen: true, Executable: exe}
	want := layout.NewHostManifest()
	if data, err := os.ReadFile(layout.HostManifestPath()); err == nil {
		if bytesContainAll(data, want.Path) {
			return
		}
	}
	if err := browser.WriteHostManifest(layout.HostManifestPath(), want); err != nil {
		d.a.Log.Warnf("[browser] 无法写入浏览器宿主清单（目录不可写？）: %v", err)
	} else {
		d.a.Log.Infof("[browser] 已更新浏览器宿主清单 %s", layout.HostManifestPath())
	}
}

// bytesContainAll reports whether every wanted substring occurs in data.
func bytesContainAll(data []byte, wants ...string) bool {
	s := string(data)
	for _, w := range wants {
		if len(w) == 0 || !contains(s, w) {
			return false
		}
	}
	return true
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
