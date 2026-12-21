package monitorpage

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sookit/internal/app"
	"sookit/internal/queue"
	"sookit/internal/sniff"
)

func testCoverPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 9))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestMonitorCardUsesLegacyDetailsAndButtons(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = time.Hour
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	h.p.FetchCover = func(context.Context, string) ([]byte, error) {
		return nil, errors.New("offline")
	}
	h.addURL("https://www.youtube.com/watch?v=dQw4w9WgXcQ")
	h.waitCards(1)
	h.waitText("暂无封面")
	for _, want := range []string{"频道：待获取", "开播时间待定", "观看", "删除"} {
		h.waitText(want)
	}
	for _, unwanted := range []string{"立即开始", "封面加载中…"} {
		if h.tt.HasText(unwanted) {
			t.Errorf("unexpected text %q: %q", unwanted, h.tt.Texts())
		}
	}
	// The primary action appears only while waiting for an upcoming start.
	st := h.p.Cards()[0].State()
	if st.Status != statusChecking || st.Waiting || st.Downloading {
		t.Fatalf("initial card state = %+v", st)
	}
}

func TestMonitorCardLoadsCoverAndRemovalCancelsLoad(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = time.Hour
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	var gotURL atomic.Value
	pngData := testCoverPNG(t)
	h.p.FetchCover = func(ctx context.Context, rawURL string) ([]byte, error) {
		gotURL.Store(rawURL)
		return pngData, nil
	}
	h.addURL("https://www.youtube.com/watch?v=dQw4w9WgXcQ")
	h.waitCards(1)
	h.waitFor("cover bitmap loaded", func() bool {
		c := h.p.Cards()[0]
		return c.cover != nil && c.cover.Peek() != nil && c.coverState.Peek() == ""
	})
	want := sniff.BuildThumbnails("dQw4w9WgXcQ")[0].URL
	if got, _ := gotURL.Load().(string); got != want {
		t.Fatalf("cover fetch URL = %q, want best tier %q", got, want)
	}
	if !h.tt.HasText("监控封面") {
		t.Errorf("loaded cover image has no accessible label: %q", h.tt.Texts())
	}
	if h.tt.HasText("暂无封面") || h.tt.HasText("封面加载中…") {
		t.Errorf("placeholder still visible with loaded cover: %q", h.tt.Texts())
	}

	// Removing the card while a fresh cover request is blocked cancels it and
	// drops any late bitmap.
	started := make(chan struct{})
	canceled := make(chan struct{})
	h.p.FetchCover = func(ctx context.Context, rawURL string) ([]byte, error) {
		close(started)
		<-ctx.Done()
		close(canceled)
		return pngData, nil
	}
	h.addURL("https://www.youtube.com/watch?v=aBcDeFgHiJk")
	h.waitCards(2)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("cover fetch did not start for second card")
	}
	h.p.removeCard(h.p.Cards()[1].ID)
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("removing the card did not cancel its cover fetch")
	}
	h.waitCards(1)
	if c := h.p.Cards()[0]; c.ID == "任务2" {
		t.Fatal("removed card still in list")
	}
	time.Sleep(20 * time.Millisecond)
	h.tt.Advance(5 * time.Millisecond)
}

func TestCompletedMonitorDownloadSavesSafeTitleCoverFile(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = time.Hour
	outDir := filepath.Join(h.dir, "monitor-out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	const title = "监控:直播/封面*测试?"
	const videoID = "dQw4w9WgXcQ"
	started := make(chan struct{})
	release := make(chan struct{})
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		return &sniff.LiveStatus{LiveStatus: "was_live", Title: title, Channel: "频道"}, nil
	}
	h.p.Enqueue = func(req app.DownloadRequest) (queue.TaskSnapshot, error) {
		return h.m.AddTask(queue.TaskSpec{
			TaskType:  queue.TaskTypeYTDLP,
			Title:     req.Title,
			OutputDir: req.OutputDir,
			Metadata:  map[string]any{"url": req.URL, "out_dir": req.OutputDir},
			Executor: func(tctx *queue.TaskContext) error {
				close(started)
				select {
				case <-tctx.Done():
					return context.Canceled
				case <-release:
					return nil
				}
			},
		})
	}
	type call struct{ url, dest string }
	calls := make(chan call, 2)
	h.p.DownloadCoverFile = func(ctx context.Context, rawURL, dest string) error {
		calls <- call{rawURL, dest}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return os.WriteFile(dest, []byte("jpeg-cover-bytes"), 0o644)
	}
	h.typeInto("保存目录", outDir)
	h.waitFor("settings mirror out dir", func() bool {
		got, _ := h.p.settings()
		return got == outDir
	})
	h.addURL("https://www.youtube.com/watch?v=" + videoID)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("download executor never started")
	}
	close(release)
	h.waitText("已完成")
	var got call
	select {
	case got = <-calls:
	case <-time.After(2 * time.Second):
		t.Fatal("automatic cover download was not started")
	}
	wantDest := filepath.Join(outDir, "监控直播封面测试_cover.jpg")
	if got.dest != wantDest {
		t.Fatalf("cover destination = %q, want %q", got.dest, wantDest)
	}
	wantURL := sniff.BuildThumbnails(videoID)[0].URL
	if got.url != wantURL {
		t.Fatalf("cover URL = %q, want %q", got.url, wantURL)
	}
	h.waitFor("cover file written", func() bool {
		b, err := os.ReadFile(wantDest)
		return err == nil && string(b) == "jpeg-cover-bytes"
	})
	h.waitFor("auto cover logged", func() bool {
		for _, line := range h.p.Logs() {
			if strings.Contains(line, "封面已自动下载: "+wantDest) {
				return true
			}
		}
		return false
	})
}

func TestAutoCoverCancelledWhenCardRemoved(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = time.Hour
	outDir := filepath.Join(h.dir, "out-cancel")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		return &sniff.LiveStatus{LiveStatus: "was_live", Title: "取消封面测试", Channel: "频道"}, nil
	}
	h.p.Enqueue = func(req app.DownloadRequest) (queue.TaskSnapshot, error) {
		return h.m.AddTask(queue.TaskSpec{
			TaskType:  queue.TaskTypeYTDLP,
			Title:     req.Title,
			OutputDir: req.OutputDir,
			Metadata:  map[string]any{"url": req.URL, "out_dir": req.OutputDir},
			Executor:  func(*queue.TaskContext) error { return nil },
		})
	}
	started := make(chan struct{})
	canceled := make(chan struct{})
	h.p.DownloadCoverFile = func(ctx context.Context, rawURL, dest string) error {
		close(started)
		<-ctx.Done()
		close(canceled)
		return ctx.Err()
	}
	h.typeInto("保存目录", outDir)
	h.waitFor("settings mirror out dir", func() bool { got, _ := h.p.settings(); return got == outDir })
	h.addURL("https://www.youtube.com/watch?v=dQw4w9WgXcQ")
	h.waitText("已完成")
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("auto cover never started")
	}
	h.p.removeCard(h.p.Cards()[0].ID)
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("removing the card did not cancel the automatic cover job")
	}
	dest := filepath.Join(outDir, "取消封面测试_cover.jpg")
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("canceled auto cover wrote %s (err=%v)", dest, err)
	}
}

func TestDefaultMonitorCoverWriterSuccessAndCancelCleanup(t *testing.T) {
	data := []byte("cover-bytes")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write(data)
		case "/slow":
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	dest := filepath.Join(dir, "标题_cover.jpg")
	if err := defaultDownloadMonitorCoverFile(context.Background(), srv.URL+"/ok", dest); err != nil {
		t.Fatalf("default writer: %v", err)
	}
	if got, err := os.ReadFile(dest); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("written cover = %q, %v", got, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("leftover files after success: %v", entries)
	}

	// A failed request must leave the existing destination untouched and no
	// partial temp files behind.
	if err := defaultDownloadMonitorCoverFile(context.Background(), srv.URL+"/missing", dest); err == nil {
		t.Fatal("404 cover download should fail")
	}
	if got, _ := os.ReadFile(dest); !bytes.Equal(got, data) {
		t.Fatalf("failed download clobbered existing cover: %q", got)
	}
	// Cancellation while streaming aborts the request and cleans the temp file.
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- defaultDownloadMonitorCoverFile(ctx, srv.URL+"/slow", dest) }()
	time.Sleep(30 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled cover download returned nil")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("canceled cover download did not return")
	}
	if got, _ := os.ReadFile(dest); !bytes.Equal(got, data) {
		t.Fatalf("canceled download clobbered existing cover: %q", got)
	}
	entries, _ = os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("leftover files after cancel: %v", entries)
	}
}

func TestMonitorCardUndecodableCoverShowsPlaceholder(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = time.Hour
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	// RIFF....WEBP / AVIF bytes are outside ui.DecodeBitmap's PNG/JPEG/GIF
	// support: the card must show the explicit placeholder, not crash.
	h.p.FetchCover = func(context.Context, string) ([]byte, error) {
		return []byte("RIFF\x10\x00\x00\x00WEBPVP8 "), nil
	}
	h.addURL("https://www.youtube.com/watch?v=dQw4w9WgXcQ")
	h.waitCards(1)
	h.waitText("暂无封面")
	c := h.p.Cards()[0]
	if c.cover.Peek() != nil || h.tt.HasText("监控封面") {
		t.Fatal("undecodable WEBP cover was accepted")
	}
}

func TestFailureRetryDownloadsAgainWhenWasLive(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = 8 * time.Millisecond
	var checks, enqueues atomic.Int32
	ids := make(chan string, 4)
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		n := checks.Add(1)
		if n <= 2 {
			return &sniff.LiveStatus{LiveStatus: "was_live", Title: "重试回放", Channel: "频道"}, nil
		}
		return &sniff.LiveStatus{LiveStatus: "is_live", Title: "重试回放", Channel: "频道"}, nil
	}
	h.p.Enqueue = func(req app.DownloadRequest) (queue.TaskSnapshot, error) {
		n := enqueues.Add(1)
		snap, err := h.m.AddTask(queue.TaskSpec{
			TaskType: queue.TaskTypeYTDLP, Title: req.Title, OutputDir: req.OutputDir,
			Executor: func(tctx *queue.TaskContext) error {
				if n == 1 {
					return errors.New("第一次下载失败")
				}
				<-tctx.Done()
				return context.Canceled
			},
		})
		if err == nil {
			ids <- snap.TaskID
		}
		return snap, err
	}
	h.addURL("https://www.youtube.com/watch?v=dQw4w9WgXcQ")
	h.waitFor("first failed and second download submitted", func() bool { return enqueues.Load() >= 2 })
	first := <-ids
	second := <-ids
	h.waitFor("second task attached to card", func() bool {
		return h.p.Cards()[0].State().QueueTaskID == second
	})
	for _, a := range h.m.Snapshot().Active {
		if a.TaskID == first {
			t.Fatalf("first FAILED task %s was not cleaned", first)
		}
	}
	if second == first {
		t.Fatal("retry must enqueue a new task id")
	}
	if checks.Load() < 2 {
		t.Fatalf("CheckLive calls = %d, want at least 2", checks.Load())
	}
}
