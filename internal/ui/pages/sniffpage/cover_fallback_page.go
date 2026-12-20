package sniffpage

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"sookit/internal/paths"
	"sookit/internal/sniff"
)

const (
	// coverCornerRadius matches the legacy CoverImageWidget's 16px rounding.
	coverCornerRadius float32 = 16

	// The cover slot scales with the content width from its 211.2x124.8 DIP
	// size at the default 1131-wide window. It keeps growing with larger
	// windows without an upper cap; 176 DIP is the lower bound (the
	// pre-enlargement 176x104 box) for very narrow hosts.
	coverBaseWindowWidth  float32 = 1131
	coverBaseWidth        float32 = 211.2
	coverMinWidth         float32 = 176
	coverPlaceholderRatio float32 = 176.0 / 104.0
)

type coverGeometry struct {
	W, H float32
}

// coverTargetWidth returns the responsive width of the cover slot.
func coverTargetWidth(windowWidth float32) float32 {
	if windowWidth <= 0 {
		windowWidth = coverBaseWindowWidth
	}
	w := windowWidth * (coverBaseWidth / coverBaseWindowWidth)
	if w < coverMinWidth {
		w = coverMinWidth
	}
	return w
}

// coverGeometryFor sizes the cover region. Without a picture it is the
// responsive placeholder box (176:104). With a picture it is the largest
// rectangle of the picture's own aspect ratio fitting inside that box, so the
// region and the drawn picture coincide: no letterbox bars, and rounding the
// picture only rounds the real picture area.
func coverGeometryFor(win ui.Size, bmp *ui.Bitmap) coverGeometry {
	targetW := coverTargetWidth(win.Width)
	targetH := targetW / coverPlaceholderRatio
	if bmp == nil {
		return coverGeometry{W: targetW, H: targetH}
	}
	iw, ih := bmp.Size()
	if iw <= 0 || ih <= 0 {
		return coverGeometry{W: targetW, H: targetH}
	}
	r := float32(iw) / float32(ih)
	if r >= targetW/targetH {
		return coverGeometry{W: targetW, H: targetW / r}
	}
	return coverGeometry{W: targetH * r, H: targetH}
}

type coverFallbackRun struct {
	gen    uint64
	cancel context.CancelFunc
}

// Stop cancels this page's background sniff and cover fallback work. It is
// registered as an app cleanup so a fallback yt-dlp process tree does not
// outlive the desktop application. Safe to call from any goroutine and more
// than once.
func (p *Page) Stop() {
	p.cancelMu.Lock()
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.cancelMu.Unlock()
	p.cancelCoverFallback()
}

func (p *Page) cancelCoverFallback() {
	p.fallbackMu.Lock()
	if p.fallbackRun != nil {
		p.fallbackRun.cancel()
		p.fallbackRun = nil
	}
	p.fallbackMu.Unlock()
}

func (p *Page) coverCacheDir() string {
	if p.app != nil {
		if dir := strings.TrimSpace(p.app.CoverDir); dir != "" {
			return dir
		}
		if dir := strings.TrimSpace(p.app.DataDir); dir != "" {
			return filepath.Join(dir, "covers")
		}
	}
	return paths.CoverDir()
}

// maybeStartCoverFallback runs the legacy final fallback after every regular
// cover loader failed. Like the legacy page it only tries the best thumbnail
// URL once per page session (the tried set survives new sniffs), never runs
// two fallbacks at once, and logs its outcome. It must be called on the UI
// thread with the current sniff generation.
func (p *Page) maybeStartCoverFallback(gen uint64) {
	if p.gen.Load() != gen || len(p.coverThumbs) == 0 {
		return
	}
	best := strings.TrimSpace(p.coverThumbs[0].URL)
	if best == "" {
		return
	}
	p.fallbackMu.Lock()
	if p.fallbackRun != nil {
		p.fallbackMu.Unlock()
		return
	}
	if p.fallbackTried == nil {
		p.fallbackTried = map[string]bool{}
	}
	if p.fallbackTried[best] {
		p.fallbackMu.Unlock()
		return
	}
	p.fallbackTried[best] = true
	ctx, cancel := context.WithCancel(context.Background())
	run := &coverFallbackRun{gen: gen, cancel: cancel}
	p.fallbackRun = run
	p.fallbackMu.Unlock()

	p.coverLoading.Set(false)
	p.coverFailed.Set(true)
	p.appendLog("常规封面加载失败，尝试最终兜底（落盘下载 + 转码）...")

	var opts sniff.Options
	if p.app != nil {
		opts = p.app.SniffOpts
	}
	cfg := coverFallbackConfig{
		CacheDir:  p.coverCacheDir(),
		URL:       best,
		SniffOpts: opts,
		Download:  p.CoverFallbackDownload,
		RunYTDLP:  p.CoverFallbackYTDLP,
		Timeout:   coverFallbackTimeout,
	}
	c := ui.Current()
	go func() {
		res := runCoverFallback(ctx, cfg)
		c.Post(func() {
			p.fallbackMu.Lock()
			current := p.fallbackRun == run
			if current {
				p.fallbackRun = nil
			}
			p.fallbackMu.Unlock()
			cancel()
			if !current {
				return
			}
			if res.Canceled || p.gen.Load() != run.gen {
				return
			}
			if !res.OK || len(res.Data) == 0 {
				msg := res.Message
				if msg == "" {
					msg = "未知错误"
				}
				p.cover.Set(nil)
				p.coverFailed.Set(true)
				p.appendLog("封面兜底失败: " + msg)
				return
			}
			bmp, err := ui.DecodeBitmap(res.Data)
			if err != nil {
				p.cover.Set(nil)
				p.coverFailed.Set(true)
				p.appendLog("封面兜底失败: 兜底字节无法解码: " + res.Message)
				return
			}
			p.cover.Set(bmp)
			p.coverFailed.Set(false)
			p.coverData = append([]byte(nil), res.Data...)
			p.appendLog("封面兜底成功: " + res.Message)
		})
	}()
}
