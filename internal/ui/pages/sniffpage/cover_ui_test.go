package sniffpage

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sookit/internal/sniff"
)

func solidCoverPNG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestCoverGeometryTracksWindowAndPictureAspect(t *testing.T) {
	// Placeholder geometry scales with the window between the documented bounds.
	cases := []struct {
		windowW float32
		wantW   float32
		wantH   float32
	}{
		{966, 180.4, 106.6},
		{1131, 211.2, 124.8},
		{1440, 268.9, 158.9},
		{3000, 560.2, 331.0},
	}
	for _, tc := range cases {
		got := coverGeometryFor(ui.Size{Width: tc.windowW, Height: 800}, nil)
		if math.Abs(float64(got.W-tc.wantW)) > 0.2 || math.Abs(float64(got.H-tc.wantH)) > 0.2 {
			t.Fatalf("window %v: placeholder = %.2fx%.2f, want %.2fx%.2f", tc.windowW, got.W, got.H, tc.wantW, tc.wantH)
		}
		if ratio := got.W / got.H; math.Abs(float64(ratio-176.0/104.0)) > 0.01 {
			t.Fatalf("window %v: placeholder aspect = %v", tc.windowW, ratio)
		}
	}

	covers := []struct {
		name string
		w, h int
	}{
		{"16:9", 320, 180},
		{"4:3", 320, 240},
		{"square", 200, 200},
		{"portrait", 180, 320},
		{"wide", 640, 200},
	}
	for _, tc := range covers {
		bmp, err := ui.DecodeBitmap(solidCoverPNG(t, tc.w, tc.h, color.RGBA{R: 220, G: 30, B: 180, A: 255}))
		if err != nil {
			t.Fatal(err)
		}
		for _, winW := range []float32{880, 1131, 1440} {
			got := coverGeometryFor(ui.Size{Width: winW, Height: 800}, bmp)
			targetW := coverTargetWidth(winW)
			targetH := targetW / coverPlaceholderRatio
			if got.W > targetW+0.05 || got.H > targetH+0.05 {
				t.Fatalf("%s at window %v: geometry %.2fx%.2f exceeds target %.2fx%.2f", tc.name, winW, got.W, got.H, targetW, targetH)
			}
			if math.Abs(float64(got.W/got.H)-float64(tc.w)/float64(tc.h)) > 0.01 {
				t.Fatalf("%s at window %v: aspect %.4f, want %.4f", tc.name, winW, got.W/got.H, float64(tc.w)/float64(tc.h))
			}
			// Tight fit: one dimension fills the target within rounding.
			if math.Abs(float64(got.W-targetW)) > 0.05 && math.Abs(float64(got.H-targetH)) > 0.05 {
				t.Fatalf("%s at window %v: geometry %.2fx%.2f does not fill either target dimension (%.2fx%.2f)", tc.name, winW, got.W, got.H, targetW, targetH)
			}
		}
		bmp.ReleasePixels()
	}
}

func TestCoverBorderOnlyPlaceholderAndPictureAreaMatchesBox(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	coverColor := color.RGBA{R: 225, G: 40, B: 190, A: 255}
	pngBytes := solidCoverPNG(t, 320, 180, coverColor)
	p.ThumbFunc = func(ctx context.Context, rawURL string) ([]byte, error) {
		return pngBytes, nil
	}
	info := sampleInfo()
	info.Thumbnails = []sniff.Thumbnail{{ID: "maxres", Width: 1280, Height: 720, URL: "https://example.invalid/cover.png"}}
	p.SniffFunc = staticSniff(info, nil)

	tt := ui.NewTester(p.View, 1131, 900)
	t.Cleanup(tt.Close)
	tt.Frame()

	// Placeholder: 211.2x124.8 at the default window width, with a visible border.
	box, ok := tt.Find("视频封面")
	if !ok {
		t.Fatalf("placeholder cover box not found; texts=%q", tt.Texts())
	}
	if math.Abs(float64(box.W)-211.2) > 0.8 || math.Abs(float64(box.H)-124.8) > 0.8 {
		t.Fatalf("placeholder box = %.2fx%.2f, want 211.2x124.8", box.W, box.H)
	}
	img := tt.Image()
	px := func(x, y int) color.RGBA {
		if x < 0 {
			x = 0
		}
		if y < 0 {
			y = 0
		}
		if x >= img.Bounds().Dx() {
			x = img.Bounds().Dx() - 1
		}
		if y >= img.Bounds().Dy() {
			y = img.Bounds().Dy() - 1
		}
		return img.RGBAAt(x, y)
	}
	tx := int(math.Round(float64(box.X + box.W/2)))
	topBorder := px(tx, int(math.Floor(float64(box.Y))))
	placeholderBG := px(tx, int(math.Floor(float64(box.Y)))+6)
	t.Logf("placeholder box=%+v topBorder=%v inside=%v", box, topBorder, placeholderBG)
	if topBorder == placeholderBG {
		t.Fatalf("placeholder should draw a border: top=%v inside=%v", topBorder, placeholderBG)
	}

	sniffAndWait(t, env, tt, testVideoURL)
	waitFor(t, tt, "cover decoded", func() bool { return p.cover.Peek() != nil && !p.coverLoading.Peek() })
	tt.Frame()

	cover, ok := tt.Find("视频封面")
	if !ok {
		t.Fatalf("loaded cover box not found")
	}
	pic, ok := tt.Find("封面图片")
	if !ok {
		t.Fatalf("cover picture not found; texts=%q", tt.Texts())
	}
	if math.Abs(float64(cover.X-pic.X)) > 0.8 || math.Abs(float64(cover.Y-pic.Y)) > 0.8 ||
		math.Abs(float64(cover.W-pic.W)) > 0.8 || math.Abs(float64(cover.H-pic.H)) > 0.8 {
		t.Fatalf("cover region must equal picture region: cover=%+v picture=%+v", cover, pic)
	}
	if math.Abs(float64(cover.W)-211.2) > 0.8 || math.Abs(float64(cover.H)-118.8) > 0.8 {
		t.Fatalf("16:9 picture box at window width 1131 = %.2fx%.2f, want 211.2x118.8", cover.W, cover.H)
	}
	if got := cover.W / cover.H; math.Abs(float64(got)-16.0/9.0) > 0.02 {
		t.Fatalf("picture box aspect = %v, want 16/9", got)
	}

	img = tt.Image()
	px = func(x, y int) color.RGBA {
		if x < 0 {
			x = 0
		}
		if y < 0 {
			y = 0
		}
		if x >= img.Bounds().Dx() {
			x = img.Bounds().Dx() - 1
		}
		if y >= img.Bounds().Dy() {
			y = img.Bounds().Dy() - 1
		}
		return img.RGBAAt(x, y)
	}
	x0, y0 := int(math.Round(float64(cover.X))), int(math.Round(float64(cover.Y)))
	w0, h0 := int(math.Round(float64(cover.W))), int(math.Round(float64(cover.H)))
	center := px(x0+w0/2, y0+h0/2)
	edge := px(x0+w0/2, y0)
	corner := px(x0+1, y0+1)
	t.Logf("picture box=%+v rounded x0=%d y0=%d w=%d h=%d center=%v edge=%v corner=%v", cover, x0, y0, w0, h0, center, edge, corner)
	if center != coverColor {
		t.Fatalf("picture center = %v, want %v (draw not filled?)", center, coverColor)
	}
	if edge != coverColor {
		t.Fatalf("picture top-center edge = %v, want picture color %v (loaded cover must have no border)", edge, coverColor)
	}
	if corner == coverColor {
		t.Fatalf("rounded corner pixel = %v: corner should be clipped outside the picture radius", corner)
	}
	if px(x0+w0-2, y0+1) == coverColor || px(x0+1, y0+h0-2) == coverColor || px(x0+w0-2, y0+h0-2) == coverColor {
		t.Fatalf("all four rounded corners should be clipped; samples TL=%v TR=%v BL=%v BR=%v",
			corner, px(x0+w0-2, y0+1), px(x0+1, y0+h0-2), px(x0+w0-2, y0+h0-2))
	}

	// Window resizing scales the loaded cover and the picture together.
	tt.Resize(1440, 900)
	tt.Frame()
	coverWide, ok := tt.Find("视频封面")
	if !ok {
		t.Fatalf("wide cover box not found")
	}
	picWide, ok := tt.Find("封面图片")
	if !ok {
		t.Fatalf("wide cover picture not found")
	}
	if coverWide.W <= cover.W+20 {
		t.Fatalf("cover should grow with a wider window: before=%.2f after=%.2f", cover.W, coverWide.W)
	}
	wantWideW := float32(1440.0 * 211.2 / 1131.0)
	if math.Abs(float64(coverWide.W-wantWideW)) > 1.0 || math.Abs(float64(coverWide.H-wantWideW*9.0/16.0)) > 1.0 {
		t.Fatalf("wide cover = %.2fx%.2f, want %.2fx%.2f", coverWide.W, coverWide.H, wantWideW, wantWideW*9.0/16.0)
	}
	if math.Abs(float64(coverWide.X-picWide.X)) > 0.8 || math.Abs(float64(coverWide.Y-picWide.Y)) > 0.8 ||
		math.Abs(float64(coverWide.W-picWide.W)) > 0.8 || math.Abs(float64(coverWide.H-picWide.H)) > 0.8 {
		t.Fatalf("wide cover region must equal picture region: cover=%+v picture=%+v", coverWide, picWide)
	}

	tt.Resize(966, 731)
	tt.Frame()
	coverNarrow, ok := tt.Find("视频封面")
	if !ok {
		t.Fatalf("narrow cover box not found")
	}
	if coverNarrow.W >= cover.W {
		t.Fatalf("cover should shrink with a narrower window: default=%.2f narrow=%.2f", cover.W, coverNarrow.W)
	}
}

func TestOldCoverFallbackRunsInPageAndTriesBestURLOnce(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	cacheDir := t.TempDir()
	env.app.CoverDir = cacheDir
	bestURL := "https://example.invalid/best.jpg"
	info := sampleInfo()
	info.Thumbnails = []sniff.Thumbnail{{ID: "maxres", Width: 1280, Height: 720, URL: bestURL}}
	p.SniffFunc = staticSniff(info, nil)
	p.ThumbFunc = func(ctx context.Context, rawURL string) ([]byte, error) {
		return nil, errors.New("HTTP 403 from direct loader")
	}
	var downloads atomic.Int32
	p.CoverFallbackDownload = func(rawURL, dest string) error {
		downloads.Add(1)
		if rawURL != bestURL {
			t.Errorf("fallback download URL = %q, want best URL %q", rawURL, bestURL)
		}
		return errors.New("HTTP 403 from disk download")
	}
	var ytdlpCalls atomic.Int32
	argsCh := make(chan []string, 4)
	p.CoverFallbackYTDLP = func(ctx context.Context, args []string) error {
		ytdlpCalls.Add(1)
		argsCh <- append([]string(nil), args...)
		return os.WriteFile(filepath.Join(cacheDir, "fallback_"+coverCacheKey(bestURL)+".png"), env.png, 0o644)
	}
	tt := env.mount(t)
	sniffAndWait(t, env, tt, "https://example.com/watch?v=fallback")
	waitFor(t, tt, "legacy cover fallback success", func() bool {
		return p.cover.Peek() != nil && !p.coverLoading.Peek()
	})
	if p.coverFailed.Peek() {
		t.Fatal("coverFailed should clear after fallback success")
	}
	if downloads.Load() != 1 || ytdlpCalls.Load() != 1 {
		t.Fatalf("fallback calls: download=%d ytdlp=%d, want 1 each", downloads.Load(), ytdlpCalls.Load())
	}
	args := <-argsCh
	wantArgs := []string{
		"--skip-download", "--no-playlist", "--no-warnings", "--write-thumbnail",
		"--socket-timeout", "20", "--retries", "1",
		"-o", filepath.Join(cacheDir, "fallback_"+coverCacheKey(bestURL)+".%(ext)s"), bestURL,
	}
	if !slices.Equal(args, wantArgs) {
		t.Fatalf("yt-dlp args = %#v, want %#v", args, wantArgs)
	}
	logs := strings.Join(p.logs.Peek(), " | ")
	if !strings.Contains(logs, "常规封面加载失败，尝试最终兜底（落盘下载 + 转码）...") {
		t.Fatalf("fallback start log missing; logs=%q", p.logs.Peek())
	}
	if !strings.Contains(logs, "封面兜底成功: yt-dlp 兜底加载成功") {
		t.Fatalf("fallback success log missing; logs=%q", p.logs.Peek())
	}

	// The tried URL set survives a new sniff: a second failure of the same
	// best URL must not start the fallback again.
	if err := tt.Click("嗅探"); err != nil {
		t.Fatalf("click sniff again: %v", err)
	}
	waitFor(t, tt, "second sniff cover failure", func() bool {
		return !p.sniffing.Peek() && !p.coverLoading.Peek() && p.cover.Peek() == nil && p.coverFailed.Peek()
	})
	settle(tt)
	if downloads.Load() != 1 || ytdlpCalls.Load() != 1 {
		t.Fatalf("same URL fallback retried: download=%d ytdlp=%d", downloads.Load(), ytdlpCalls.Load())
	}
	if !tt.HasText("无法加载封面") {
		t.Fatalf("failure placeholder should be visible; texts=%q", tt.Texts())
	}
	if got := strings.Count(strings.Join(p.logs.Peek(), " | "), "尝试最终兜底"); got != 1 {
		t.Fatalf("fallback start logged %d times, want 1", got)
	}
}

func TestCoverFallbackCanceledWhenNewSniffStarts(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	env.app.CoverDir = t.TempDir()
	bestURL := "https://example.invalid/best.jpg"
	info := sampleInfo()
	info.Thumbnails = []sniff.Thumbnail{{ID: "maxres", URL: bestURL}}
	p.SniffFunc = staticSniff(info, nil)
	p.ThumbFunc = func(ctx context.Context, rawURL string) ([]byte, error) {
		return nil, errors.New("HTTP 403")
	}
	p.CoverFallbackDownload = func(string, string) error { return errors.New("HTTP 403") }
	started := make(chan struct{})
	finished := make(chan struct{})
	p.CoverFallbackYTDLP = func(ctx context.Context, args []string) error {
		close(started)
		<-ctx.Done()
		close(finished)
		return ctx.Err()
	}
	tt := env.mount(t)
	sniffAndWait(t, env, tt, "https://example.com/watch?v=first")
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("fallback yt-dlp did not start")
	}
	info2 := sampleInfo()
	info2.Title = "第二次嗅探"
	info2.Thumbnails = nil
	p.SniffFunc = staticSniff(info2, nil)
	if err := tt.Click("嗅探"); err != nil {
		t.Fatalf("click sniff: %v", err)
	}
	select {
	case <-finished:
	case <-time.After(10 * time.Second):
		t.Fatal("fallback yt-dlp was not canceled by the new sniff")
	}
	waitFor(t, tt, "second sniff without cover", func() bool {
		return tt.HasText("第二次嗅探") && !p.sniffing.Peek() && !p.coverLoading.Peek()
	})
	settle(tt)
	logs := strings.Join(p.logs.Peek(), " | ")
	if strings.Contains(logs, "封面兜底成功") || strings.Contains(logs, "封面兜底失败") {
		t.Fatalf("canceled fallback should not report a result; logs=%q", p.logs.Peek())
	}
	if p.cover.Peek() != nil {
		t.Fatal("canceled fallback must not restore a cover for the new sniff")
	}
}

func TestAppCloseCancelsCoverFallbackProcess(t *testing.T) {
	env := newTestEnv(t)
	p := env.page
	env.app.CoverDir = t.TempDir()
	info := sampleInfo()
	info.Thumbnails = []sniff.Thumbnail{{ID: "maxres", URL: "https://example.invalid/best.jpg"}}
	p.SniffFunc = staticSniff(info, nil)
	p.ThumbFunc = func(ctx context.Context, rawURL string) ([]byte, error) { return nil, errors.New("HTTP 403") }
	p.CoverFallbackDownload = func(string, string) error { return errors.New("HTTP 403") }
	started := make(chan struct{})
	finished := make(chan struct{})
	p.CoverFallbackYTDLP = func(ctx context.Context, args []string) error {
		close(started)
		<-ctx.Done()
		close(finished)
		return ctx.Err()
	}
	tt := env.mount(t)
	sniffAndWait(t, env, tt, "https://example.com/watch?v=app-close")
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("fallback yt-dlp did not start")
	}
	env.app.Close()
	select {
	case <-finished:
	case <-time.After(10 * time.Second):
		t.Fatal("app Close did not cancel the fallback yt-dlp process")
	}
}
