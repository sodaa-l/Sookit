package monitorpage

import (
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"

	"sookit/internal/queue"
	"sookit/internal/sniff"
)

const (
	monitorCoverLoadTimeout     = 10 * time.Second
	monitorCoverDownloadTimeout = 15 * time.Second
	monitorCoverMaxBytes        = 32 << 20
)

// decodableMonitorCover reports whether data is an image the native UI can
// decode (PNG/JPEG/GIF in this build). It runs off the UI goroutine so a
// WEBP/AVIF or HTML error page never reaches the renderer.
func decodableMonitorCover(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	cfg, _, err := image.DecodeConfig(bytesReader(data))
	return err == nil && cfg.Width > 0 && cfg.Height > 0
}

// bytesReader avoids importing bytes in every helper caller.
type byteReader struct {
	b []byte
	i int
}

func bytesReader(b []byte) *byteReader { return &byteReader{b: b} }
func (r *byteReader) Read(p []byte) (int, error) {
	if r.i >= len(r.b) {
		return 0, io.EOF
	}
	n := copy(p, r.b[r.i:])
	r.i += n
	return n, nil
}

func defaultFetchMonitorCover(ctx context.Context, rawURL string) ([]byte, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil, errors.New("封面地址为空")
	}
	cctx, cancel := context.WithTimeout(ctx, monitorCoverLoadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, monitorCoverMaxBytes))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("封面数据为空")
	}
	return data, nil
}

func (p *Page) coverThumbsFor(rawURL string) []sniff.Thumbnail {
	if p.CoverThumbs != nil {
		return p.CoverThumbs(rawURL)
	}
	return sniff.GetThumbnailsList(rawURL)
}

// coverJobContext derives a cancellable job context tied to the page. Every
// started job is registered under its card so removing a card cancels only its
// cover work, while StopAll cancels everything and waits for exits.
func (p *Page) coverJobContext(cardID string) (context.Context, context.CancelFunc) {
	p.mu.Lock()
	base := p.coverBase
	if base == nil {
		base, p.coverCancel = context.WithCancel(context.Background())
		p.coverBase = base
	}
	p.mu.Unlock()
	ctx, cancel := context.WithCancel(base)
	p.mu.Lock()
	if p.coverJobs == nil {
		p.coverJobs = map[string][]context.CancelFunc{}
	}
	p.coverJobs[cardID] = append(p.coverJobs[cardID], cancel)
	p.mu.Unlock()
	return ctx, cancel
}

func (p *Page) cancelCardCovers(cardID string) {
	p.mu.Lock()
	cancels := p.coverJobs[cardID]
	delete(p.coverJobs, cardID)
	p.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

func (p *Page) stopCoverJobs() {
	p.mu.Lock()
	if p.coverCancel != nil {
		p.coverCancel()
	}
	for id, cancels := range p.coverJobs {
		for _, cancel := range cancels {
			cancel()
		}
		delete(p.coverJobs, id)
	}
	p.mu.Unlock()
	p.coverWG.Wait()
}

// startCardCover loads the monitor card's thumbnail in the background, trying
// each YouTube resolution in order like the legacy MonitorCard._CoverLoader.
// The first decodable image is decoded on the UI goroutine; failures leave a
// clear "暂无封面" placeholder and never touch polling or the queue.
func (p *Page) startCardCover(card *CardModel, gen uint64) {
	if p == nil || card == nil {
		return
	}
	var urls []string
	for _, t := range p.coverThumbsFor(card.URL) {
		if u := strings.TrimSpace(t.URL); u != "" {
			urls = append(urls, u)
		}
	}
	if len(urls) == 0 {
		card.cover.Set(nil)
		card.coverState.Set("暂无封面")
		return
	}
	fetch := p.FetchCover
	if fetch == nil {
		fetch = defaultFetchMonitorCover
	}
	ctx, cancel := p.coverJobContext(card.ID)
	p.coverWG.Add(1)
	go func() {
		defer p.coverWG.Done()
		defer cancel()
		for _, rawURL := range urls {
			if ctx.Err() != nil {
				return
			}
			data, err := fetch(ctx, rawURL)
			if ctx.Err() != nil {
				return
			}
			if err != nil || !decodableMonitorCover(data) {
				continue
			}
			p.post(gen, func() {
				if p.cardByID(card.ID) != card {
					return
				}
				bmp, derr := ui.DecodeBitmap(data)
				if derr != nil || bmp == nil {
					card.cover.Set(nil)
					card.coverState.Set("暂无封面")
					return
				}
				card.cover.Set(bmp)
				card.coverState.Set("")
			})
			return
		}
		if ctx.Err() != nil {
			return
		}
		p.post(gen, func() {
			if p.cardByID(card.ID) != card {
				return
			}
			card.cover.Set(nil)
			card.coverState.Set("暂无封面")
		})
	}()
}

// safeMonitorCoverTitle mirrors the legacy MonitorPage safe_title filter: keep
// Unicode letters/numbers, spaces and _-.,()[] and drop every other rune.
func safeMonitorCoverTitle(title string) string {
	var b strings.Builder
	for _, r := range title {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || strings.ContainsRune(" _-.,()[]", r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// monitorCoverPath is the legacy auto-cover destination in outDir.
func monitorCoverPath(outDir, title string) string {
	return filepath.Join(outDir, safeMonitorCoverTitle(title)+"_cover.jpg")
}

// defaultDownloadMonitorCoverFile writes rawURL to dest atomically using a
// temp file in dest's directory. On error/cancellation the temp file is
// removed and an existing dest is left untouched; ctx is honoured up to the
// rename boundary so a removed card or quit never produces a late file.
func defaultDownloadMonitorCoverFile(ctx context.Context, rawURL, dest string) error {
	rawURL = strings.TrimSpace(rawURL)
	dest = strings.TrimSpace(dest)
	if rawURL == "" {
		return errors.New("封面地址为空")
	}
	if dest == "" {
		return errors.New("封面保存路径为空")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	cctx, cancel := context.WithTimeout(ctx, monitorCoverDownloadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %s", resp.Status)
	}
	tmp, err := os.CreateTemp(dir, ".sookit-monitor-cover-*.part")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	success := false
	defer func() {
		_ = tmp.Close()
		if !success {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := io.Copy(tmp, io.LimitReader(resp.Body, monitorCoverMaxBytes)); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if info, err := os.Stat(tmpName); err != nil {
		return err
	} else if info.Size() <= 0 {
		return errors.New("封面文件为空")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return err
	}
	success = true
	return nil
}

// startAutoCover queues the legacy post-download cover save: after a monitor
// download succeeds, look up its thumbnails and write the best one to
// "<safe_title>_cover.jpg" in the task's output directory. It runs off the
// queue and is cancelled with its card/page; failures are only logged.
func (p *Page) startAutoCover(cardID string, snap queue.TaskSnapshot) {
	if p == nil {
		return
	}
	card := p.cardByID(cardID)
	if card == nil {
		return
	}
	outDir := strings.TrimSpace(snap.OutputDir)
	if outDir == "" && snap.Metadata != nil {
		outDir, _ = snap.Metadata["out_dir"].(string)
	}
	if outDir == "" && strings.TrimSpace(snap.OutputPath) != "" {
		outDir = filepath.Dir(snap.OutputPath)
	}
	if outDir == "" {
		outDir, _ = p.settings()
	}
	if strings.TrimSpace(outDir) == "" && p.a != nil {
		outDir = p.a.DefaultDownloadDir()
	}
	outDir = strings.TrimSpace(outDir)
	if outDir == "" {
		p.appendLog(fmt.Sprintf("[%s] 封面自动下载失败: 未确定保存目录", cardID))
		return
	}
	title := strings.TrimSpace(snap.Title)
	if title == "" {
		title = strings.TrimSpace(card.State().Title)
	}
	if title == "" {
		title = card.URL
	}
	rawURL := ""
	if snap.Metadata != nil {
		rawURL, _ = snap.Metadata["url"].(string)
	}
	if strings.TrimSpace(rawURL) == "" {
		rawURL = card.URL
	}
	dest := monitorCoverPath(outDir, title)
	download := p.DownloadCoverFile
	if download == nil {
		download = defaultDownloadMonitorCoverFile
	}
	ctx, cancel := p.coverJobContext(cardID)
	p.coverWG.Add(1)
	go func() {
		defer p.coverWG.Done()
		defer cancel()
		var rawCover string
		for _, t := range p.coverThumbsFor(rawURL) {
			if u := strings.TrimSpace(t.URL); u != "" {
				rawCover = u
				break
			}
		}
		if rawCover == "" {
			p.appendLog(fmt.Sprintf("[%s] 未找到可用封面", cardID))
			return
		}
		if ctx.Err() != nil {
			return
		}
		if err := download(ctx, rawCover, dest); err != nil {
			if ctx.Err() == nil {
				p.appendLog(fmt.Sprintf("[%s] 封面自动下载失败: %v", cardID, err))
			}
			return
		}
		if ctx.Err() != nil {
			return
		}
		p.appendLog(fmt.Sprintf("[%s] 封面已自动下载: %s", cardID, dest))
	}()
}
