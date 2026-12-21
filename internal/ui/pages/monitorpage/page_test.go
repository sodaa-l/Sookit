package monitorpage

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/applog"
	"sookit/internal/config"
	"sookit/internal/queue"
	"sookit/internal/sniff"
)

// harness wires a real queue.Manager with temporary files to the page. The
// App is constructed by hand (never app.New) so no user data is touched.
type harness struct {
	t   *testing.T
	dir string
	m   *queue.Manager
	app *app.App
	p   *Page
	tt  *ui.Tester
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	m := queue.NewManager(queue.Options{
		MaxConcurrent:        2,
		CompletedFile:        filepath.Join(dir, "completed_tasks.json"),
		ActiveWorkspacesFile: filepath.Join(dir, "active_workspaces.json"),
		CoverDir:             filepath.Join(dir, "covers"),
		DownloadsDir:         filepath.Join(dir, "downloads"),
	})
	a := &app.App{
		DataDir: dir,
		Queue:   m,
		Cfg:     config.New(dir),
		Log:     applog.Nop(),
	}
	p := New(a)
	// Avoid real thumbnail HTTP requests in every test unless a test injects
	// its own cover fixtures after newHarness returns.
	p.FetchCover = func(context.Context, string) ([]byte, error) {
		return nil, errors.New("test: cover fetch disabled")
	}
	p.DownloadCoverFile = func(context.Context, string, string) error {
		return errors.New("test: cover download disabled")
	}
	h := &harness{t: t, dir: dir, m: m, app: a, p: p}
	t.Cleanup(func() { _ = m.Close() })
	t.Cleanup(func() { p.StopAll() })
	tt := ui.NewTester(func() { p.View() }, 881, 640)
	t.Cleanup(tt.Close)
	h.tt = tt
	return h
}

// waitFor spins real time up to three seconds. The goroutine under test needs
// wall time; tt.Advance drains posted UI callbacks and re-lays out the frame.
func (h *harness) waitFor(what string, cond func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		h.tt.Advance(5 * time.Millisecond)
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("timeout after 3s waiting for %s; texts=%q cards=%d", what, h.tt.Texts(), len(h.p.Cards()))
		}
		time.Sleep(time.Millisecond)
	}
}

func (h *harness) waitText(s string) {
	h.t.Helper()
	h.waitFor("text "+s, func() bool { return h.tt.HasText(s) })
}

func (h *harness) waitNoText(s string) {
	h.t.Helper()
	h.waitFor("no text "+s, func() bool { return !h.tt.HasText(s) })
}

func (h *harness) waitCards(n int) {
	h.t.Helper()
	h.waitFor(fmt.Sprintf("%d cards", n), func() bool { return len(h.p.Cards()) == n })
}

func (h *harness) click(name string) {
	h.t.Helper()
	// Cards now carry a 16:9 cover like the legacy page, so buttons may be
	// below the fold in the fixed test window; scroll them into view first.
	for i := 0; i < 120; i++ {
		r, ok := h.tt.Find(name)
		if ok && r.H > 0 && r.Y >= 4 && r.Y+r.H <= 636 {
			break
		}
		dy := float32(120)
		if ok && r.Y < 4 {
			dy = -120
		}
		h.tt.Scroll(ui.Point{X: 440, Y: 400}, 0, dy)
		h.tt.Frame()
	}
	if err := h.tt.Click(name); err != nil {
		h.t.Fatalf("click %q: %v; texts=%q", name, err, h.tt.Texts())
	}
}

func (h *harness) typeInto(label, text string) {
	h.t.Helper()
	if err := h.tt.Focus(label); err != nil {
		h.t.Fatalf("focus %q: %v; texts=%q", label, err, h.tt.Texts())
	}
	h.tt.Type(text)
	h.tt.Frame()
}

func (h *harness) addURL(raw string) {
	h.t.Helper()
	h.typeInto("视频或频道链接", raw)
	h.click("+ 添加监控")
}

func (h *harness) checkClean() {
	h.t.Helper()
	if u := h.tt.Untracked(); len(u) > 0 {
		h.t.Errorf("untracked signal reads in view: %v", u)
	}
	if w := h.tt.OwnedWrites(); len(w) > 0 {
		h.t.Errorf("signal writes in owned scope: %v", w)
	}
	if se := h.tt.StaticEffects(); len(se) > 0 {
		h.t.Errorf("effects that read no signal: %v", se)
	}
	if dm := h.tt.DisposedMemos(); len(dm) > 0 {
		h.t.Errorf("disposed memos used: %v", dm)
	}
}

func TestEmptyStateAndDefaults(t *testing.T) {
	h := newHarness(t)
	for _, want := range []string{
		"直播 / Premiere 自动监控",
		"还没有监控任务",
		"添加 YouTube 视频或频道链接，开始自动监控",
		"轮询间隔", "30 秒", "保存到:", "保存目录",
		"增强嗅探 (使用 ejs)", "+ 添加监控", "0 个监控任务",
	} {
		if !h.tt.HasText(want) {
			t.Errorf("empty page missing %q; texts=%q", want, h.tt.Texts())
		}
	}
	for _, banned := range []string{"运行日志", "监控日志", "暂无日志"} {
		if h.tt.HasText(banned) {
			t.Errorf("monitor page must not render a log panel, found %q", banned)
		}
	}
	if h.tt.HasText("请输入链接") {
		t.Errorf("alert must be hidden initially")
	}
	if h.tt.Checked("增强嗅探 (使用 ejs)") {
		t.Errorf("增强嗅探 must default to false")
	}
	if got := h.p.interval.Peek(); got != interval30 {
		t.Errorf("interval signal = %q, want %q", got, interval30)
	}
	if len(h.p.Cards()) != 0 {
		t.Errorf("expected no cards, got %d", len(h.p.Cards()))
	}
	h.checkClean()
}

func TestEmptyInputAlertThenAddClearsIt(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = 10 * time.Millisecond
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		return &sniff.LiveStatus{LiveStatus: "is_live", Title: "直播标题", Channel: "频道A"}, nil
	}
	h.click("+ 添加监控")
	h.waitText("请输入链接")
	if len(h.p.Cards()) != 0 {
		t.Fatalf("empty input must not add a card")
	}
	h.typeInto("视频或频道链接", "https://www.youtube.com/watch?v=live1234567")
	h.click("+ 添加监控")
	h.waitCards(1)
	h.waitText("直播中")
	h.waitText("直播标题")
	if h.tt.HasText("请输入链接") {
		t.Errorf("alert should clear once a URL is added")
	}
	if got := h.p.url.Peek(); got != "" {
		t.Errorf("URL input should clear after add, got %q", got)
	}
	h.checkClean()
}

func TestSingleVideoWasLiveEnqueuesExactlyOnce(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = 5 * time.Millisecond
	var mu sync.Mutex
	var reqs []app.DownloadRequest
	var checks atomic.Int32
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		checks.Add(1)
		d := 125.0
		return &sniff.LiveStatus{LiveStatus: "was_live", Title: "测试直播回放", Channel: "测试频道", Duration: &d}, nil
	}
	h.p.Enqueue = func(req app.DownloadRequest) (queue.TaskSnapshot, error) {
		mu.Lock()
		reqs = append(reqs, req)
		mu.Unlock()
		return queue.TaskSnapshot{TaskID: "q-test", Status: queue.TaskStatusWaiting}, nil
	}
	const outDir = "D:/downloads/monitor-out"
	h.typeInto("保存目录", outDir)
	if !h.tt.Checked("增强嗅探 (使用 ejs)") {
		h.click("增强嗅探 (使用 ejs)")
	}
	if !h.tt.Checked("增强嗅探 (使用 ejs)") || !h.p.remote.Peek() {
		t.Fatalf("增强嗅探 checkbox did not toggle")
	}
	h.addURL("https://www.youtube.com/watch?v=dQw4w9WgXcQ")
	h.waitFor("enqueue called once", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(reqs) == 1
	})
	h.waitText("下载中")
	h.waitText("测试直播回放")
	h.waitText("测试频道")

	card := h.p.Cards()[0]
	st := card.State()
	if st.Status != statusDownloading || !st.Downloading || st.QueueTaskID != "q-test" {
		t.Errorf("after enqueue card state = %+v", st)
	}
	if st.Title != "测试直播回放" || st.Channel != "测试频道" || st.Duration != 125 {
		t.Errorf("card metadata = %+v", st)
	}

	mu.Lock()
	req := reqs[0]
	mu.Unlock()
	if req.URL != "https://www.youtube.com/watch?v=dQw4w9WgXcQ" {
		t.Errorf("URL = %q", req.URL)
	}
	if req.FormatSpec != "bestvideo+bestaudio/best" {
		t.Errorf("FormatSpec = %q", req.FormatSpec)
	}
	if req.OutputDir != outDir {
		t.Errorf("OutputDir = %q, want %q", req.OutputDir, outDir)
	}
	if req.Title != "测试直播回放" {
		t.Errorf("Title = %q", req.Title)
	}
	if req.Channel != "测试频道" {
		t.Errorf("Channel = %q", req.Channel)
	}
	if req.Duration != 125 {
		t.Errorf("Duration = %v", req.Duration)
	}
	wantCover := sniff.BuildThumbnails("dQw4w9WgXcQ")[0].URL
	if req.CoverURL != wantCover {
		t.Errorf("CoverURL = %q, want %q", req.CoverURL, wantCover)
	}
	if !req.Remote {
		t.Errorf("Remote should reflect the checked 增强嗅探 option")
	}
	if len(req.ExtraArgs) != 0 {
		t.Errorf("ExtraArgs = %v, want empty", req.ExtraArgs)
	}

	// Wait several poll intervals: the poller must have ended and never
	// submit a second queue task.
	time.Sleep(60 * time.Millisecond)
	h.tt.Advance(10 * time.Millisecond)
	mu.Lock()
	n := len(reqs)
	mu.Unlock()
	if n != 1 {
		t.Errorf("Enqueue called %d times, want exactly 1", n)
	}
	if checks.Load() != 1 {
		t.Errorf("CheckLive called %d times after a successful submit, want 1", checks.Load())
	}
	h.checkClean()
}

func TestEmptyOutputDirIsPassedThrough(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = 5 * time.Millisecond
	var mu sync.Mutex
	var reqs []app.DownloadRequest
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		return &sniff.LiveStatus{LiveStatus: "not_live", Title: "普通视频"}, nil
	}
	h.p.Enqueue = func(req app.DownloadRequest) (queue.TaskSnapshot, error) {
		mu.Lock()
		reqs = append(reqs, req)
		mu.Unlock()
		return queue.TaskSnapshot{}, nil
	}
	h.addURL("https://example.com/video/1")
	h.waitFor("enqueue", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(reqs) == 1
	})
	h.waitText("下载中")
	mu.Lock()
	req := reqs[0]
	mu.Unlock()
	if req.OutputDir != "" {
		t.Errorf("empty 保存目录 should be passed through as empty (default downloads), got %q", req.OutputDir)
	}
	if req.Remote {
		t.Errorf("Remote should default to false")
	}
	if !strings.Contains(req.CoverURL, "") || req.CoverURL != "" {
		t.Errorf("non-YouTube URL should have no cover, got %q", req.CoverURL)
	}
	if req.Title != "普通视频" {
		t.Errorf("Title = %q", req.Title)
	}
	h.checkClean()
}

func TestIsLiveRepollsAndNeverEnqueues(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = 8 * time.Millisecond
	var calls atomic.Int32
	var enqueues atomic.Int32
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		calls.Add(1)
		return &sniff.LiveStatus{LiveStatus: "is_live", Title: "正在直播", Channel: "直播频道"}, nil
	}
	h.p.Enqueue = func(req app.DownloadRequest) (queue.TaskSnapshot, error) {
		enqueues.Add(1)
		return queue.TaskSnapshot{}, nil
	}
	h.addURL("https://www.youtube.com/watch?v=live1234567")
	h.waitText("直播中")
	h.waitFor("second live check", func() bool { return calls.Load() >= 2 })
	if !h.tt.HasText("正在直播") {
		t.Errorf("title should update from CheckLive; texts=%q", h.tt.Texts())
	}
	if enqueues.Load() != 0 {
		t.Errorf("is_live must not enqueue a download")
	}
	h.checkClean()
}

func TestThreeConsecutiveErrorsEndInFailure(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = 5 * time.Millisecond
	var calls atomic.Int32
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		calls.Add(1)
		return nil, errors.New("模拟检测失败")
	}
	h.p.Enqueue = func(req app.DownloadRequest) (queue.TaskSnapshot, error) {
		t.Errorf("failure path must not enqueue")
		return queue.TaskSnapshot{}, nil
	}
	h.addURL("https://www.youtube.com/watch?v=err12345678")
	h.waitText("失败")
	h.waitText("模拟检测失败")
	h.waitFor("third check", func() bool { return calls.Load() == 3 })
	time.Sleep(50 * time.Millisecond)
	h.tt.Advance(10 * time.Millisecond)
	if got := calls.Load(); got != 3 {
		t.Errorf("CheckLive called %d times, want exactly 3 before giving up", got)
	}
	st := h.p.Cards()[0].State()
	if st.Status != statusFailed || st.Error == "" || st.Downloading {
		t.Errorf("failed card state = %+v", st)
	}
	h.checkClean()
}

func TestChannelSniffAddsCardsAndFeedback(t *testing.T) {
	h := newHarness(t)
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	releaseOnce := func() { once.Do(func() { close(release) }) }
	t.Cleanup(releaseOnce)
	var sniffCalls atomic.Int32
	videos := []sniff.ChannelVideo{
		{URL: "https://www.youtube.com/watch?v=v1xxxxxxxxx", Title: "频道视频一"},
		{URL: "https://www.youtube.com/watch?v=v2xxxxxxxxx", Title: "频道视频二"},
		{URL: "https://www.youtube.com/watch?v=v3xxxxxxxxx", Title: "频道视频三"},
	}
	h.p.SniffChannel = func(ctx context.Context, rawURL string) (*sniff.Channel, error) {
		if sniffCalls.Add(1) == 1 {
			select {
			case <-started:
			default:
				close(started)
			}
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return &sniff.Channel{Title: "测试频道", Videos: videos}, nil
		}
		return &sniff.Channel{Title: "测试频道", Videos: videos}, nil
	}
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		return &sniff.LiveStatus{LiveStatus: "is_live", Channel: "测试频道"}, nil
	}

	h.addURL("https://www.youtube.com/@testchannel")
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("SniffChannel was not called")
	}
	h.waitText("嗅探频道中…")
	if info, ok := h.tt.AccessNamed("嗅探频道中…"); !ok || !info.Disabled {
		t.Errorf("add button should be disabled while sniffing: ok=%v info=%+v", ok, info)
	}
	// Submitting again during the channel sniff must be ignored (re-entry guard).
	h.typeInto("视频或频道链接", "https://www.youtube.com/watch?v=ignored1234")
	h.tt.Key(0, ui.KeyEnter)
	h.tt.Frame()
	if len(h.p.Cards()) != 0 {
		t.Fatalf("submitting while a channel sniff is in progress must not add cards")
	}
	if got := h.p.url.Peek(); got != "https://www.youtube.com/watch?v=ignored1234" {
		t.Errorf("rejected submission should leave the input intact, got %q", got)
	}
	if got := sniffCalls.Load(); got != 1 {
		t.Errorf("SniffChannel calls during disabled add = %d, want 1", got)
	}
	releaseOnce()

	h.waitCards(3)
	h.waitText("已从频道添加 3 个视频到监控列表")
	for _, want := range []string{"频道视频一", "频道视频二", "频道视频三", "3 个监控任务"} {
		if !h.tt.HasText(want) {
			t.Errorf("channel add missing %q; texts=%q", want, h.tt.Texts())
		}
	}
	for _, c := range h.p.Cards() {
		if c.URL == "" || c.ID == "" {
			t.Errorf("card missing id/url: %+v", c.State())
		}
		h.waitFor("card live status "+c.ID, func() bool { return c.State().Status == statusLive })
	}
	// The button returns to its idle label after the sniff.
	h.waitText("+ 添加监控")
	if info, ok := h.tt.AccessNamed("+ 添加监控"); !ok || info.Disabled {
		t.Errorf("add button should be enabled after sniffing: ok=%v info=%+v", ok, info)
	}

	// The re-entry check deliberately left its typed URL in the field; clear it
	// before adding the next channel link.
	h.p.url.Set("")
	h.tt.Frame()

	// Empty channel: warning alert, no extra cards.
	h.p.SniffChannel = func(ctx context.Context, rawURL string) (*sniff.Channel, error) {
		return &sniff.Channel{Title: "空频道"}, nil
	}
	h.addURL("https://www.youtube.com/@emptychannel")
	h.waitText("频道中未找到任何视频")
	h.waitCards(3)
	if !strings.Contains(h.p.alertText.Peek(), "频道中未找到任何视频") {
		t.Errorf("empty channel alert = %q", h.p.alertText.Peek())
	}

	// Failed channel sniff: persistent error alert and no extra cards.
	h.p.SniffChannel = func(ctx context.Context, rawURL string) (*sniff.Channel, error) {
		return nil, errors.New("模拟频道错误")
	}
	h.addURL("https://www.youtube.com/@badchannel")
	h.waitText("频道嗅探失败")
	h.waitText("模拟频道错误")
	h.waitCards(3)
	if !strings.Contains(h.p.alertText.Peek(), "频道嗅探失败") {
		t.Errorf("channel failure alert = %q", h.p.alertText.Peek())
	}
	if got := h.p.alertTone.Peek(); got != "error" {
		t.Errorf("channel failure tone = %q, want error", got)
	}
	h.checkClean()
}

func TestRemoveCancelsContextAndStopsPolling(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = 10 * time.Millisecond
	var calls atomic.Int32
	canceled := make(chan struct{})
	var closeOnce sync.Once
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		if calls.Add(1) == 1 {
			return &sniff.LiveStatus{LiveStatus: "is_live", Title: "直播中标题", Channel: "频道"}, nil
		}
		<-ctx.Done()
		closeOnce.Do(func() { close(canceled) })
		return nil, ctx.Err()
	}
	h.addURL("https://www.youtube.com/watch?v=remove12345")
	h.waitText("直播中")
	h.waitFor("second check started", func() bool { return calls.Load() >= 2 })
	h.click("删除")
	h.waitCards(0)
	h.waitText("还没有监控任务")
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("CheckLive context was not canceled by 移除")
	}
	before := calls.Load()
	time.Sleep(60 * time.Millisecond)
	h.tt.Advance(10 * time.Millisecond)
	if got := calls.Load(); got != before {
		t.Errorf("CheckLive called after removal: before=%d after=%d", before, got)
	}
	h.checkClean()
}

func TestUpcomingCountdownAutoRechecksAtZero(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = 10 * time.Millisecond
	h.p.CountdownTick = 5 * time.Millisecond
	base := int64(1767225600)
	var nowUnix atomic.Int64
	nowUnix.Store(base)
	h.p.Now = func() time.Time { return time.Unix(nowUnix.Load(), 0) }
	var calls atomic.Int32
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		if calls.Add(1) == 1 {
			scheduled := float64(base + 125)
			return &sniff.LiveStatus{
				LiveStatus: "is_upcoming", Title: "预约直播", Channel: "预告频道",
				ScheduledStartTime: &scheduled,
			}, nil
		}
		return &sniff.LiveStatus{LiveStatus: "is_live", Title: "预约直播", Channel: "预告频道"}, nil
	}
	h.addURL("https://www.youtube.com/watch?v=upcoming123")
	h.waitText("等待中（剩余 3 分钟）")
	h.waitText("立即开始")
	// Time has not reached the scheduled instant: countdown keeps ticking but
	// the worker must not re-check yet.
	time.Sleep(30 * time.Millisecond)
	h.tt.Advance(10 * time.Millisecond)
	if got := calls.Load(); got != 1 {
		t.Errorf("CheckLive called %d times before the scheduled time, want 1", got)
	}
	if !h.tt.HasText("等待中（剩余 3 分钟）") {
		t.Errorf("countdown text should stay while clock is frozen; texts=%q", h.tt.Texts())
	}
	// Advance the injected clock to the scheduled instant: the next tick
	// triggers an immediate re-check and the card becomes 直播中.
	nowUnix.Store(base + 125)
	h.waitText("直播中")
	h.waitFor("recheck at scheduled time", func() bool { return calls.Load() >= 2 })
	h.waitNoText("立即开始")
	if st := h.p.Cards()[0].State(); st.Waiting {
		t.Errorf("waiting flag should clear once polling starts")
	}
	h.checkClean()
}

func TestUpcomingSecondsTextAndStartNow(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = 10 * time.Millisecond
	h.p.CountdownTick = 5 * time.Millisecond
	base := int64(1767225600)
	var nowUnix atomic.Int64
	nowUnix.Store(base)
	h.p.Now = func() time.Time { return time.Unix(nowUnix.Load(), 0) }
	var calls atomic.Int32
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		n := calls.Add(1)
		scheduled := float64(base + 45)
		switch n {
		case 1:
			return &sniff.LiveStatus{LiveStatus: "is_upcoming", Title: "秒级预告", ScheduledStartTime: &scheduled}, nil
		case 2:
			return &sniff.LiveStatus{LiveStatus: "is_upcoming", Title: "秒级预告", ScheduledStartTime: &scheduled}, nil
		default:
			return &sniff.LiveStatus{LiveStatus: "is_live", Title: "秒级预告"}, nil
		}
	}
	h.addURL("https://www.youtube.com/watch?v=seconds1234")
	h.waitText("等待中（剩余 45 秒）")
	h.waitText("立即开始")
	// 立即开始 wakes the countdown without waiting for the clock.
	h.click("立即开始")
	h.waitFor("re-check after 立即开始", func() bool { return calls.Load() >= 2 })
	if nowUnix.Load() != base {
		t.Fatalf("test did not move the clock; It should stay at base")
	}
	h.waitText("直播中")
	h.waitFor("live after start now", func() bool { return calls.Load() >= 3 })
	h.waitNoText("立即开始")
	h.checkClean()
}

func TestQueueCompletionUpdatesCard(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = 5 * time.Millisecond
	started := make(chan struct{})
	progress := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	releaseOnce := func() { once.Do(func() { close(release) }) }
	t.Cleanup(releaseOnce)
	var checks atomic.Int32
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		checks.Add(1)
		d := 10.0
		return &sniff.LiveStatus{LiveStatus: "was_live", Title: "队列完成任务", Channel: "频道", Duration: &d}, nil
	}
	h.p.Enqueue = func(req app.DownloadRequest) (queue.TaskSnapshot, error) {
		return h.m.AddTask(queue.TaskSpec{
			TaskType:  queue.TaskTypeYTDLP,
			Title:     req.Title,
			OutputDir: req.OutputDir,
			Executor: func(tctx *queue.TaskContext) error {
				close(started)
				tctx.SetProgress(42, "分片下载中")
				close(progress)
				select {
				case <-tctx.Done():
					return context.Canceled
				case <-release:
					return nil
				}
			},
		})
	}
	h.addURL("https://www.youtube.com/watch?v=queuedone123")
	h.waitText("下载中")
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("queue executor never started")
	}
	h.waitText("42%")
	h.waitText("分片下载中")
	<-progress
	releaseOnce()
	h.waitText("已完成")
	h.waitFor("completed state", func() bool {
		st := h.p.Cards()[0].State()
		return st.Status == statusCompleted && st.Progress == 100 && !st.Downloading
	})
	if got := checks.Load(); got != 1 {
		t.Errorf("CheckLive called %d times after submitting, want 1", got)
	}
	// Completed cards keep their result; no second enqueue happens.
	time.Sleep(40 * time.Millisecond)
	h.tt.Advance(5 * time.Millisecond)
	if st := h.p.Cards()[0].State(); st.Status != statusCompleted {
		t.Errorf("completed card should stay 已完成, got %q", st.Status)
	}
	h.checkClean()
}

func TestQueueFailureRetriesAndCleansFailedTask(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = 80 * time.Millisecond
	var checks atomic.Int32
	var enqueued atomic.Int32
	failedTask := make(chan string, 2)
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		n := checks.Add(1)
		if n == 1 {
			return &sniff.LiveStatus{LiveStatus: "post_live", Title: "将要失败的任务"}, nil
		}
		return &sniff.LiveStatus{LiveStatus: "is_live", Title: "将要失败的任务"}, nil
	}
	h.p.Enqueue = func(req app.DownloadRequest) (queue.TaskSnapshot, error) {
		enqueued.Add(1)
		snap, err := h.m.AddTask(queue.TaskSpec{
			TaskType:  queue.TaskTypeYTDLP,
			Title:     req.Title,
			OutputDir: req.OutputDir,
			Executor: func(tctx *queue.TaskContext) error {
				return errors.New("网络中断，下载失败")
			},
		})
		if err == nil {
			failedTask <- snap.TaskID
		}
		return snap, err
	}
	h.addURL("https://www.youtube.com/watch?v=queuefail123")
	var taskID string
	select {
	case taskID = <-failedTask:
	case <-time.After(3 * time.Second):
		t.Fatal("monitor did not enqueue a download")
	}
	h.waitFor("failed task removed and card waits for retry", func() bool {
		st := h.p.Cards()[0].State()
		return st.Status == statusRetry && st.Error == "" && !st.Downloading && st.QueueTaskID == ""
	})
	h.waitText("等待重试")
	for _, a := range h.m.Snapshot().Active {
		if a.TaskID == taskID {
			t.Fatalf("FAILED queue task %s was not removed from the active list", taskID)
		}
	}
	// After one poll interval the restarted poller checks live again; here it
	// reports is_live so no second download is submitted.
	h.waitText("直播中")
	h.waitFor("auto recheck after retry wait", func() bool { return checks.Load() >= 2 })
	if got := enqueued.Load(); got != 1 {
		t.Fatalf("Enqueue calls = %d, want 1 (no re-download for is_live)", got)
	}
	h.checkClean()
}

func TestSettingsAffectNextPollAndDownload(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = 10 * time.Millisecond
	allow := make(chan struct{})
	var allowOnce sync.Once
	releaseAllow := func() { allowOnce.Do(func() { close(allow) }) }
	t.Cleanup(releaseAllow)
	var calls atomic.Int32
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		if calls.Add(1) == 1 {
			return &sniff.LiveStatus{LiveStatus: "is_live", Title: "热更新"}, nil
		}
		select {
		case <-allow:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return &sniff.LiveStatus{LiveStatus: "was_live", Title: "热更新", Channel: "频道"}, nil
	}
	var mu sync.Mutex
	var reqs []app.DownloadRequest
	h.p.Enqueue = func(req app.DownloadRequest) (queue.TaskSnapshot, error) {
		mu.Lock()
		reqs = append(reqs, req)
		mu.Unlock()
		return queue.TaskSnapshot{TaskID: "q-hot", Status: queue.TaskStatusWaiting}, nil
	}
	h.addURL("https://www.youtube.com/watch?v=hotupdate12")
	h.waitText("直播中")
	h.waitFor("second check waiting", func() bool { return calls.Load() >= 2 })
	// Second CheckLive is blocked; change settings before letting it finish.
	const outDir = "D:/hot-out"
	h.typeInto("保存目录", outDir)
	h.click("增强嗅探 (使用 ejs)")
	h.click("轮询间隔")
	h.click("60 秒")
	h.tt.Frame()
	if got := h.p.pollSeconds(); got != 60 {
		t.Errorf("pollSeconds after selecting 60 秒 = %d, want 60", got)
	}
	if got := h.p.interval.Peek(); got != interval60 {
		t.Errorf("interval signal = %q, want %q", got, interval60)
	}
	releaseAllow()
	h.waitFor("enqueue after settings change", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(reqs) == 1
	})
	mu.Lock()
	req := reqs[0]
	mu.Unlock()
	if req.OutputDir != outDir || !req.Remote {
		t.Errorf("settings were not hot-applied to the download request: OutputDir=%q Remote=%v", req.OutputDir, req.Remote)
	}
	h.checkClean()
}

func TestFiveSecondCountdownTexts(t *testing.T) {
	cases := []struct {
		remaining float64
		want      string
	}{
		{125, "等待中（剩余 3 分钟）"},
		{61, "等待中（剩余 2 分钟）"},
		{60, "等待中（剩余 60 秒）"},
		{45.9, "等待中（剩余 45 秒）"},
		{0, "等待中（剩余 0 秒）"},
		{-3, "等待中（剩余 0 秒）"},
	}
	for _, tc := range cases {
		if got := countdownText(tc.remaining); got != tc.want {
			t.Errorf("countdownText(%v) = %q, want %q", tc.remaining, got, tc.want)
		}
	}
	if !isChannelURL("https://www.youtube.com/@somechannel") || !isChannelURL("https://www.youtube.com/channel/UC123") ||
		!isChannelURL("https://www.youtube.com/c/name") || !isChannelURL("https://www.youtube.com/user/name") ||
		!isChannelURL("@handle") {
		t.Errorf("channel URL detection missed a channel form")
	}
	if isChannelURL("https://www.youtube.com/watch?v=dQw4w9WgXcQ") {
		t.Errorf("plain watch URL must not be treated as a channel")
	}
}

func TestRemoveDownloadingCardCancelsQueueTask(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = 5 * time.Millisecond
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		return &sniff.LiveStatus{LiveStatus: "was_live", Title: "取消下载的直播回放"}, nil
	}
	started := make(chan struct{})
	canceled := make(chan struct{})
	taskIDs := make(chan string, 1)
	h.p.Enqueue = func(req app.DownloadRequest) (queue.TaskSnapshot, error) {
		snap, err := h.m.AddTask(queue.TaskSpec{
			TaskType:  queue.TaskTypeYTDLP,
			Title:     req.Title,
			OutputDir: req.OutputDir,
			Executor: func(tctx *queue.TaskContext) error {
				close(started)
				<-tctx.Done()
				close(canceled)
				return context.Canceled
			},
		})
		if err == nil {
			taskIDs <- snap.TaskID
		}
		return snap, err
	}
	h.addURL("https://www.youtube.com/watch?v=cancelqueue1")
	h.waitText("下载中")
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("queue executor never started")
	}
	h.waitText("取消")
	h.click("取消")
	h.waitCards(0)
	h.waitText("还没有监控任务")
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("queue task context was not canceled by 取消")
	}
	id := <-taskIDs
	if _, ok := h.m.Get(id); ok {
		t.Errorf("queue task %s should be removed after cancel", id)
	}
	h.checkClean()
}

func TestInitialCheckFailureFallsBackToMetadata(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = 5 * time.Millisecond
	var fallbacks atomic.Int32
	var checks atomic.Int32
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		checks.Add(1)
		return nil, errors.New("yt-dlp 初次检测失败")
	}
	h.p.FetchMetadata = func(videoID string) (*sniff.LiveStatus, error) {
		fallbacks.Add(1)
		if videoID != "dQw4w9WgXcQ" {
			t.Errorf("FetchMetadata videoID = %q", videoID)
		}
		return &sniff.LiveStatus{LiveStatus: "is_live", Title: "元数据回退标题", Channel: "回退频道"}, nil
	}
	h.addURL("https://www.youtube.com/watch?v=dQw4w9WgXcQ")
	h.waitText("直播中")
	h.waitText("元数据回退标题")
	h.waitText("回退频道")
	if fallbacks.Load() < 1 {
		t.Errorf("FetchMetadata fallback was not used")
	}
	if got := h.p.alertText.Peek(); got != "" {
		t.Errorf("initial sniff failure should not raise an alert, got %q", got)
	}
	// The failed CheckLive call above was the initial sniff and does not count
	// as a failed poll; subsequent polling errors still fail after three tries.
	h.waitFor("failed after metadata fallback", func() bool {
		return h.p.Cards()[0].State().Status == statusFailed
	})
	h.waitText("失败")
	if got := checks.Load(); got != 4 {
		t.Errorf("CheckLive calls = %d, want 1 initial + 3 polling errors", got)
	}
	h.checkClean()
}

func TestViewCleanupStopsWorkers(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = 10 * time.Millisecond
	started := make(chan struct{})
	canceled := make(chan struct{})
	var startOnce, cancelOnce sync.Once
	h.p.CheckLive = func(ctx context.Context, rawURL string) (*sniff.LiveStatus, error) {
		startOnce.Do(func() { close(started) })
		<-ctx.Done()
		cancelOnce.Do(func() { close(canceled) })
		return nil, ctx.Err()
	}
	h.addURL("https://www.youtube.com/watch?v=cleanup1234")
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("worker never called CheckLive")
	}
	// Closing the view runs OnCleanup, which must cancel and wait for the
	// card goroutine even without an explicit StopAll call.
	h.tt.Close()
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("view cleanup did not cancel the card CheckLive context")
	}
	done := make(chan struct{})
	go func() { h.p.StopAll(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("StopAll blocked after view cleanup")
	}
}
