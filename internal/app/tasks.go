package app

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"sookit/internal/download"
	"sookit/internal/queue"
)

// DownloadRequest describes one yt-dlp download task to enqueue.
type DownloadRequest struct {
	URL        string
	FormatSpec string
	OutputDir  string // empty means the configured default download folder
	Title      string
	// Optional metadata persisted with the task record.
	CoverURL      string
	Channel       string
	Duration      float64
	ExtraArgs     []string
	Remote        bool   // --remote-components ejs:github / enhanced sniff
	BrowserAction string // e.g. "download_best" from the browser bridge
}

// EnqueueYTDLP adds a yt-dlp download to the shared task queue. The queue owns
// the hidden workspace, moves finished files to the output directory and
// persists the completed record; the executor only runs the download.
func (a *App) EnqueueYTDLP(req DownloadRequest) (queue.TaskSnapshot, error) {
	if a.Queue == nil {
		return queue.TaskSnapshot{}, errors.New("任务队列尚未初始化")
	}
	u := strings.TrimSpace(req.URL)
	if u == "" {
		return queue.TaskSnapshot{}, errors.New("下载链接不能为空")
	}
	spec := strings.TrimSpace(req.FormatSpec)
	if spec == "" {
		spec = "bestvideo*+bestaudio/best"
	}
	outDir := strings.TrimSpace(req.OutputDir)
	if outDir == "" {
		outDir = a.DefaultDownloadDir()
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = u
	}
	meta := map[string]any{
		"out_dir":     outDir,
		"url":         u,
		"format_spec": spec,
	}
	if req.CoverURL != "" {
		meta["cover_url"] = req.CoverURL
	}
	if req.Channel != "" {
		meta["channel"] = req.Channel
	}
	if req.Duration > 0 {
		meta["duration"] = req.Duration
	}
	if req.BrowserAction != "" {
		meta["browser_action"] = req.BrowserAction
	}
	cfg := a.Cfg.LoadDownloadConfig()
	extra := append([]string(nil), req.ExtraArgs...)
	remote := req.Remote
	exec := func(tctx *queue.TaskContext) error {
		runCtx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			select {
			case <-tctx.Done():
				cancel()
			case <-runCtx.Done():
			}
		}()
		res, err := download.DownloadVideo(download.Options{
			URL:                 u,
			FormatSpec:          spec,
			OutputDir:           outDir,
			Workspace:           tctx.WorkspaceDir(),
			RemoteComponents:    remote,
			ConcurrentFragments: cfg.ConcurrentFragments,
			UseAria2c:           cfg.UseAria2c,
			Aria2cConnections:   cfg.Aria2cConnections,
			ExtraArgs:           extra,
			Ctx:                 runCtx,
			Log:                 tctx.Log,
			OnProcess:           tctx.SetProcess,
		})
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return context.Canceled
			}
			return err
		}
		_ = tctx.WorkspaceDir() // workspace may be empty when output directory is unwritable
		tctx.SetOutputs(res.Files)
		return nil
	}
	return a.Queue.AddTask(queue.TaskSpec{
		TaskType:  queue.TaskTypeYTDLP,
		Title:     title,
		Metadata:  meta,
		OutputDir: outDir,
		Executor:  exec,
	})
}

// CoverFilenameBase mirrors the legacy title sanitising used for downloaded
// cover names.
func CoverFilenameBase(title, fallback string) string {
	var b strings.Builder
	for _, r := range title {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(" _-.,()[]", r) {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	s := strings.Join(strings.Fields(b.String()), " ")
	s = strings.Trim(s, " .")
	rs := []rune(s)
	if len(rs) > 120 {
		rs = rs[:120]
	}
	s = strings.Trim(string(rs), " .")
	if s == "" {
		return fallback
	}
	return s
}

var coverExts = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".avif": true}

func coverExtension(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		ext := strings.ToLower(filepath.Ext(u.Path))
		if coverExts[ext] {
			return ext
		}
	}
	return ".jpg"
}

// NextAvailablePath returns dir/name, or name with _0, _1 … inserted before the
// extension when a file with that name already exists.
func NextAvailablePath(dir, name string) string {
	target := filepath.Join(dir, name)
	if _, err := os.Stat(target); os.IsNotExist(err) {
		return target
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 0; ; i++ {
		cand := filepath.Join(dir, fmt.Sprintf("%s_%d%s", stem, i, ext))
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
}

// DownloadBrowserCover downloads a cover (trying each URL in order) to the
// output directory. It returns the saved path.
func (a *App) DownloadBrowserCover(urls []string, title, fallback, outDir string) (string, error) {
	if len(urls) == 0 {
		return "", errors.New("无法获取该视频的封面链接")
	}
	if strings.TrimSpace(outDir) == "" {
		outDir = a.DefaultDownloadDir()
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", fmt.Errorf("无法创建保存目录: %w", err)
	}
	name := CoverFilenameBase(title, fallback) + "_cover" + coverExtension(urls[0])
	dest := NextAvailablePath(outDir, name)
	var lastErr error
	for _, raw := range urls {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		err := download.DownloadThumbnail(raw, dest, nil)
		if err == nil {
			if info, statErr := os.Stat(dest); statErr == nil && info.Size() > 0 {
				return dest, nil
			}
			err = errors.New("未生成非空封面文件")
		}
		lastErr = err
		_ = os.Remove(dest)
	}
	if lastErr == nil {
		lastErr = errors.New("没有可用的封面链接")
	}
	return "", fmt.Errorf("封面下载失败: %v", lastErr)
}
