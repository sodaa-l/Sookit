package gifpage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"sookit/internal/config"
	"sookit/internal/gifconv"
	"sookit/internal/proc"
	"sookit/internal/sniff"
)

// ConvertRequest is the injection-friendly description of one GIF conversion.
// The real ConvertFunc adapts it to gifconv.DownloadAndConvert (see wire.go).
type ConvertRequest struct {
	URL             string
	OutDir          string
	Quality         gifconv.Quality
	Custom          *gifconv.CustomParams
	SelectedIndexes []int
	Config          config.DownloadConfig
	Log             func(string)
	OnProgress      func(float64)
	OnProcess       func(*proc.Running)
}

// defaultCoverDownload fetches one cover image with the legacy UA and timeout.
func defaultCoverDownload(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	client := &http.Client{Timeout: defaultCoverTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("封面数据为空")
	}
	return data, nil
}

// baseOptions builds gifconv options from the app's tool overrides. The
// explicit executable fields stay empty so gifconv resolves bundled tools
// first and falls back to PATH, exactly like the legacy code.
func (p *Page) baseOptions(ctx context.Context) gifconv.Options {
	opts := gifconv.Options{Context: ctx}
	if p.app != nil {
		opts.ToolsDir = p.app.SniffOpts.ToolsDir
		opts.YTDLPDir = p.app.SniffOpts.YTDLPDir
	}
	return opts
}

// defaultFetch runs gifconv.FetchItems and adapts its result to the page's
// *sniff.GifItems view model.
func (p *Page) defaultFetch(ctx context.Context, url string) (*sniff.GifItems, error) {
	opts := p.baseOptions(ctx)
	opts.Log = func(line string) { p.appendLog(line) }
	info, err := gifconv.FetchItems(strings.TrimSpace(url), opts)
	if err != nil {
		return nil, err
	}
	out := &sniff.GifItems{Title: info.Title, Channel: info.Channel, Items: make([]sniff.GifItem, 0, len(info.Items))}
	for _, it := range info.Items {
		out.Items = append(out.Items, sniff.GifItem{
			Index:    it.Index,
			Kind:     it.Kind,
			URL:      it.URL,
			Title:    it.Title,
			Duration: it.Duration,
			CoverURL: it.CoverURL,
			VideoNo:  it.VideoNo,
		})
	}
	return out, nil
}

// defaultConvert calls the real gifconv download-and-convert entry point and
// flattens its []Result into the output paths reported to the queue.
func (p *Page) defaultConvert(ctx context.Context, req ConvertRequest) ([]string, error) {
	opts := p.baseOptions(ctx)
	opts.Quality = req.Quality
	if req.Custom != nil {
		cp := *req.Custom
		opts.Custom = &cp
	}
	opts.SelectedIndexes = append([]int(nil), req.SelectedIndexes...)
	useAria := req.Config.UseAria2c
	opts.UseAria2C = &useAria
	opts.Aria2CConnections = req.Config.Aria2cConnections
	opts.ConcurrentFragments = req.Config.ConcurrentFragments
	opts.Log = req.Log
	opts.OnProgress = req.OnProgress
	opts.OnProcess = req.OnProcess
	results, err := gifconv.DownloadAndConvert(strings.TrimSpace(req.URL), req.OutDir, opts)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(results))
	for _, r := range results {
		if r.Path != "" {
			paths = append(paths, r.Path)
		}
	}
	if len(paths) == 0 {
		return nil, errors.New("GIF 转换未产出输出文件")
	}
	return paths, nil
}
