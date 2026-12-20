package sniffpage

// Cover fallback ported from the legacy PyQt6 application
// (src/sookit/pages/youtube_page.py: CoverFallbackWorker):
//
//  1. cache hit: fallback_<sha1(url)[:16]>.* (never .img) that decodes
//  2. stream the best thumbnail to fallback_<hash>.img and decode it
//  3. yt-dlp --write-thumbnail as the final fallback, then scan products
//
// Decode failures report the actual image format detected from its magic
// bytes, matching _sniff_image_format in the legacy code.

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"sookit/internal/download"
	"sookit/internal/proc"
	"sookit/internal/sniff"
)

const (
	coverFallbackTimeout = 5 * time.Minute
	coverFallbackImgExt  = ".img"
)

type coverFallbackConfig struct {
	CacheDir  string
	URL       string
	SniffOpts sniff.Options
	// Download defaults to download.DownloadThumbnail.
	Download func(rawURL, dest string) error
	// RunYTDLP runs yt-dlp with the given thumbnail arguments (without the
	// executable). Nil builds and runs the real command with SniffOpts.
	RunYTDLP  func(ctx context.Context, args []string) error
	Decodable func(data []byte) bool
	Timeout   time.Duration
}

type coverFallbackResult struct {
	Data     []byte
	Message  string
	OK       bool
	Canceled bool
}

func coverCacheKey(rawURL string) string {
	sum := sha1.Sum([]byte(rawURL))
	return hex.EncodeToString(sum[:])[:16]
}

func coverFallbackTemplate(cacheDir, name string) string {
	return filepath.Join(cacheDir, "fallback_"+name+".%(ext)s")
}

func coverFallbackDownloadArgs(template, rawURL string) []string {
	return []string{
		"--skip-download",
		"--no-playlist",
		"--no-warnings",
		"--write-thumbnail",
		"--socket-timeout", "20",
		"--retries", "1",
		"-o", template,
		rawURL,
	}
}

func defaultCoverDecodable(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	bmp, err := ui.DecodeBitmap(data)
	if err != nil || bmp == nil {
		return false
	}
	bmp.ReleasePixels()
	return true
}

func defaultCoverYTDLP(opts sniff.Options, timeout time.Duration) func(context.Context, []string) error {
	return func(ctx context.Context, args []string) error {
		argv, err := sniff.BuildYTDLPCmdFor(&opts, args...)
		if err != nil {
			return err
		}
		if len(argv) == 0 {
			return errors.New("yt-dlp 命令为空")
		}
		if timeout <= 0 {
			timeout = coverFallbackTimeout
		}
		_, stderr, ex, timedOut, canceled := proc.CaptureBytesContext(ctx, proc.Command{
			Path: argv[0],
			Args: argv[1:],
		}, timeout)
		if canceled {
			return context.Canceled
		}
		if timedOut {
			return errors.New("yt-dlp 执行超时")
		}
		if ex.Err != nil {
			return ex.Err
		}
		if ex.Code != 0 {
			msg := strings.TrimSpace(stderr)
			if idx := strings.LastIndexByte(msg, '\n'); idx >= 0 {
				msg = strings.TrimSpace(msg[idx+1:])
			}
			if len(msg) > 300 {
				msg = msg[:300]
			}
			if msg != "" {
				return fmt.Errorf("yt-dlp 退出码 %d: %s", ex.Code, msg)
			}
			return fmt.Errorf("yt-dlp 退出码 %d", ex.Code)
		}
		return nil
	}
}

func fallbackProductPaths(cacheDir, name string) []string {
	matches, _ := filepath.Glob(filepath.Join(cacheDir, "fallback_"+name+".*"))
	products := make([]string, 0, len(matches))
	for _, p := range matches {
		if strings.HasSuffix(p, coverFallbackImgExt) {
			continue
		}
		info, err := os.Stat(p)
		if err != nil || info.IsDir() {
			continue
		}
		products = append(products, p)
	}
	return products
}

func findFallbackProduct(cacheDir, name string, decodable func([]byte) bool) ([]byte, bool) {
	for _, p := range fallbackProductPaths(cacheDir, name) {
		data, err := os.ReadFile(p)
		if err != nil || len(data) == 0 {
			continue
		}
		if decodable(data) {
			return data, true
		}
	}
	return nil, false
}

// sniffImageFormat identifies the actual image format from its magic bytes.
// It is only used to explain why a fallback product could not be decoded.
func sniffImageFormat(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return "未知"
	}
	defer f.Close()
	head := make([]byte, 32)
	n, _ := f.Read(head)
	head = head[:n]
	if n >= 3 && bytes.Equal(head[:3], []byte{0xFF, 0xD8, 0xFF}) {
		return "JPEG"
	}
	if n >= 8 && bytes.Equal(head[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}) {
		return "PNG"
	}
	if n >= 12 && bytes.Equal(head[:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP")) {
		return "WEBP"
	}
	if n >= 12 && bytes.Equal(head[4:8], []byte("ftyp")) {
		brand := strings.ToLower(string(head[8:12]))
		if strings.HasPrefix(brand, "avi") {
			return "AVIF"
		}
		switch brand {
		case "heic", "heix", "mif1", "msf1", "hevc", "hevx":
			return "HEIF/HEIC"
		}
		return strings.ToUpper(brand)
	}
	if n >= 4 && (bytes.Equal(head[:4], []byte{'I', 'I', 0x2A, 0x00}) || bytes.Equal(head[:4], []byte{'M', 'M', 0x00, 0x2A})) {
		return "TIFF"
	}
	if n >= 2 && bytes.Equal(head[:2], []byte("BM")) {
		return "BMP"
	}
	if n >= 2 && bytes.Equal(head[:2], []byte{0xFF, 0x0A}) {
		return "JPEG XL"
	}
	if n >= 12 && bytes.Equal(head[:12], []byte{0x00, 0x00, 0x00, 0x0C, 'J', 'X', 'L', ' ', '\r', '\n', 0x87, '\n'}) {
		return "JPEG XL"
	}
	if n >= 1 && head[0] == '<' {
		limit := n
		if limit > 64 {
			limit = 64
		}
		if bytes.Contains(head[:limit], []byte("<svg")) || (n >= 5 && bytes.Equal(head[:5], []byte("<?xml"))) {
			return "SVG"
		}
	}
	if n >= 4 && bytes.Equal(head[:4], []byte{0x00, 0x00, 0x01, 0x00}) {
		return "ICO"
	}
	return "未知"
}

func runCoverFallback(ctx context.Context, cfg coverFallbackConfig) (res coverFallbackResult) {
	defer func() {
		if r := recover(); r != nil {
			res = coverFallbackResult{Message: fmt.Sprintf("兜底失败: %v", r)}
		}
	}()
	fail := func(msg string) coverFallbackResult {
		return coverFallbackResult{Message: msg}
	}
	failErr := func(prefix string, err error) coverFallbackResult {
		return coverFallbackResult{Message: prefix + err.Error()}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return coverFallbackResult{Canceled: true, Message: err.Error()}
	}
	cacheDir := strings.TrimSpace(cfg.CacheDir)
	if cacheDir == "" {
		return fail("兜底失败: 封面缓存目录为空")
	}
	rawURL := strings.TrimSpace(cfg.URL)
	if rawURL == "" {
		return fail("兜底失败: 封面链接为空")
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return failErr("兜底失败: ", err)
	}
	name := coverCacheKey(rawURL)
	decodable := cfg.Decodable
	if decodable == nil {
		decodable = defaultCoverDecodable
	}
	// 0) cache hit
	if data, ok := findFallbackProduct(cacheDir, name, decodable); ok {
		return coverFallbackResult{Data: data, Message: "缓存命中，加载成功", OK: true}
	}
	if ctx.Err() != nil {
		return coverFallbackResult{Canceled: true, Message: ctx.Err().Error()}
	}
	// 1) disk download (best URL), skipping it if it cannot be decoded
	rawPath := filepath.Join(cacheDir, "fallback_"+name+coverFallbackImgExt)
	dl := cfg.Download
	if dl == nil {
		dl = func(rawURL, dest string) error {
			return download.DownloadThumbnail(rawURL, dest, nil)
		}
	}
	if err := dl(rawURL, rawPath); err == nil {
		if data, rerr := os.ReadFile(rawPath); rerr == nil && len(data) > 0 && decodable(data) {
			_ = os.Remove(rawPath)
			return coverFallbackResult{Data: data, Message: "落盘后直接加载成功", OK: true}
		}
	}
	_ = os.Remove(rawPath)
	if ctx.Err() != nil {
		return coverFallbackResult{Canceled: true, Message: ctx.Err().Error()}
	}
	// 2) yt-dlp --write-thumbnail (extractor headers/cookies as final fallback)
	template := coverFallbackTemplate(cacheDir, name)
	args := coverFallbackDownloadArgs(template, rawURL)
	run := cfg.RunYTDLP
	if run == nil {
		run = defaultCoverYTDLP(cfg.SniffOpts, cfg.Timeout)
	}
	if err := run(ctx, args); err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return coverFallbackResult{Canceled: true, Message: context.Canceled.Error()}
		}
		return failErr("yt-dlp 兜底失败: ", err)
	}
	if ctx.Err() != nil {
		return coverFallbackResult{Canceled: true, Message: ctx.Err().Error()}
	}
	if data, ok := findFallbackProduct(cacheDir, name, decodable); ok {
		return coverFallbackResult{Data: data, Message: "yt-dlp 兜底加载成功", OK: true}
	}
	if products := fallbackProductPaths(cacheDir, name); len(products) > 0 {
		return fail(fmt.Sprintf("yt-dlp 产物无法解码（%s）", sniffImageFormat(products[0])))
	}
	return fail("yt-dlp 兜底未产出可用封面")
}
