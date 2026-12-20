package main

import (
	"context"
	"os"
	"path/filepath"
	"time"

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
		return browser.Response{"ok": true, "enabled": enabled, "theme_color": color, "dark": false}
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
	case "sniff", "parse_gif", "monitor":
		// The page-direct actions are not wired to the reactive pages yet.
		// Answer honestly instead of claiming work that did not start.
		return browserFailure("此版本的浏览器直推 " + req.Action + " 尚未接入页面，请在 Sookit 对应页面粘贴链接")
	default:
		return browserFailure("不支持的浏览器下载请求")
	}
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
	meta := req.VideoMetadata
	if meta == nil {
		meta = &browser.VideoMetadata{}
	}
	title := browserTitle(url, meta)
	cover := meta.CoverURL
	if cover == "" {
		if vid := sniff.ExtractYouTubeID(url); vid != "" {
			if thumbs := sniff.BuildThumbnails(vid); len(thumbs) > 0 {
				cover = thumbs[0].URL
			}
		}
	}
	duration := 0.0
	if meta.Duration > 0 && meta.Duration <= browser.MaxVideoDurationSecond {
		duration = float64(meta.Duration)
	}
	task, err := d.a.EnqueueYTDLP(app.DownloadRequest{
		URL:           url,
		FormatSpec:    browser.BestVideoFormat,
		Title:         title,
		CoverURL:      cover,
		Channel:       meta.Channel,
		Duration:      duration,
		ExtraArgs:     []string{"--ignore-config", "--no-playlist"},
		BrowserAction: "download_best",
	})
	if err != nil {
		return browserFailure(err.Error())
	}
	return browser.Response{"ok": true, "task_id": task.TaskID, "message": "最佳画质下载已加入 Sookit 任务队列"}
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
		d.a.Notify("封面下载失败", "无法获取该视频的封面链接", nil)
		return
	}
	path, err := d.a.DownloadBrowserCover(urls, title, fallback, "")
	if err != nil {
		if ctx.Err() == nil {
			d.a.Log.Warnf("[browser] 封面下载失败: %v", err)
			d.a.Notify("封面下载失败", err.Error(), nil)
		}
		return
	}
	if ctx.Err() != nil {
		return
	}
	d.a.Log.Infof("[browser] 封面已保存: %s", path)
	d.a.Notify("封面下载完成", path, func() { d.a.OpenFolder(path) })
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
