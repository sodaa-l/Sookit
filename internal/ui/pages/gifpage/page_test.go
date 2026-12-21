package gifpage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/config"
	"sookit/internal/gifconv"
	"sookit/internal/queue"
	"sookit/internal/sniff"
	"sookit/internal/ui/kit"
)

const (
	testStatusID = "1234567890"
	testURL      = "https://x.com/demo/status/" + testStatusID
)

// testCoverPNG is a tiny valid PNG so cover decoding exercises the real path
// without any network access.
var testCoverPNG = func() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 8, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: uint8(20 * x), G: uint8(30 * y), B: 120, A: 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}()

func fixtureResult() *sniff.GifItems {
	return &sniff.GifItems{
		Title:   "测试推文",
		Channel: "demo_channel",
		Items: []sniff.GifItem{
			{Index: 1, Kind: "gif", URL: "https://video.twimg.com/1.mp4", Title: "gif-one", Duration: 0, CoverURL: "https://pbs.twimg.com/1.jpg"},
			{Index: 3, Kind: "gif", URL: "https://video.twimg.com/3.mp4", Title: "gif-two", Duration: 0, CoverURL: ""},
			{Index: 5, Kind: "video", URL: "https://video.twimg.com/5.mp4", Title: "video-one", Duration: 42.4, CoverURL: "https://pbs.twimg.com/5.jpg", VideoNo: 1},
		},
	}
}

func videoOnlyResult() *sniff.GifItems {
	return &sniff.GifItems{
		Title:   "纯视频推文",
		Channel: "demo_channel",
		Items: []sniff.GifItem{
			{Index: 2, Kind: "video", URL: "https://video.twimg.com/2.mp4", Duration: 12, CoverURL: "https://pbs.twimg.com/2.jpg", VideoNo: 1},
			{Index: 4, Kind: "video", URL: "https://video.twimg.com/4.mp4", Duration: 30, CoverURL: "https://pbs.twimg.com/4.jpg", VideoNo: 2},
		},
	}
}

// harness wires a real queue.Manager (temporary files) and a Tester to the
// page. Fetch, cover download, conversion and enqueue are injectable per test;
// nothing touches the network or runs yt-dlp/ffmpeg.
type harness struct {
	t   *testing.T
	dir string
	m   *queue.Manager
	a   *app.App
	p   *Page
	tt  *ui.Tester

	mu             sync.Mutex
	fetchFn        func(ctx context.Context, url string) (*sniff.GifItems, error)
	coverFn        func(ctx context.Context, url string) ([]byte, error)
	convertFn      func(ctx context.Context, req ConvertRequest) ([]string, error)
	enqueueFn      func(queue.TaskSpec) (queue.TaskSnapshot, error)
	fetchCalls     []string
	coverCalls     []string
	specs          []queue.TaskSpec
	reqs           []ConvertRequest
	snapSeq        int
	convertStarted chan struct{}
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	m := queue.NewManager(queue.Options{
		MaxConcurrent:        2,
		CompletedFile:        filepath.Join(dir, "completed_tasks.json"),
		ActiveWorkspacesFile: filepath.Join(dir, "active_workspaces.json"),
		CoverDir:             filepath.Join(dir, "covers"),
		DownloadsDir:         filepath.Join(dir, "dl"),
	})
	a := &app.App{Queue: m, Cfg: config.New(dir)}
	p := New(a)
	h := &harness{t: t, dir: dir, m: m, a: a, p: p}
	h.fetchFn = func(ctx context.Context, url string) (*sniff.GifItems, error) {
		return fixtureResult(), nil
	}
	h.coverFn = func(ctx context.Context, url string) ([]byte, error) {
		return testCoverPNG, nil
	}
	h.convertFn = func(ctx context.Context, req ConvertRequest) ([]string, error) {
		return h.defaultConvert(ctx, req)
	}
	h.enqueueFn = func(spec queue.TaskSpec) (queue.TaskSnapshot, error) {
		return h.recordEnqueue(spec)
	}
	p.Fetch = func(ctx context.Context, url string) (*sniff.GifItems, error) {
		h.mu.Lock()
		h.fetchCalls = append(h.fetchCalls, url)
		fn := h.fetchFn
		h.mu.Unlock()
		return fn(ctx, url)
	}
	p.CoverFunc = func(ctx context.Context, url string) ([]byte, error) {
		h.mu.Lock()
		h.coverCalls = append(h.coverCalls, url)
		fn := h.coverFn
		h.mu.Unlock()
		return fn(ctx, url)
	}
	p.ConvertFunc = func(ctx context.Context, req ConvertRequest) ([]string, error) {
		h.mu.Lock()
		h.reqs = append(h.reqs, req)
		fn := h.convertFn
		h.mu.Unlock()
		return fn(ctx, req)
	}
	p.EnqueueFunc = func(spec queue.TaskSpec) (queue.TaskSnapshot, error) {
		h.mu.Lock()
		fn := h.enqueueFn
		h.mu.Unlock()
		return fn(spec)
	}
	tt := ui.NewTester(func() { p.View() }, 881, 640)
	t.Cleanup(tt.Close)
	t.Cleanup(func() {
		p.Stop()
		_ = m.Close()
	})
	h.tt = tt
	return h
}

func (h *harness) defaultConvert(ctx context.Context, req ConvertRequest) ([]string, error) {
	h.mu.Lock()
	n := len(h.reqs)
	h.mu.Unlock()
	if req.OnProgress != nil {
		req.OnProgress(60)
	}
	if req.Log != nil {
		req.Log("[GIF] 测试转换")
	}
	path := filepath.Join(req.OutDir, fmt.Sprintf("fake-%d.gif", n))
	if err := os.WriteFile(path, []byte("GIF89a"), 0o644); err != nil {
		return nil, err
	}
	return []string{path}, nil
}

// recordEnqueue records the spec and returns a synthetic snapshot without
// starting it; tests that exercise the real queue switch h.enqueueFn.
func (h *harness) recordEnqueue(spec queue.TaskSpec) (queue.TaskSnapshot, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.snapSeq++
	h.specs = append(h.specs, spec)
	return queue.TaskSnapshot{
		TaskID:    fmt.Sprintf("fake-%d", h.snapSeq),
		TaskType:  spec.TaskType,
		Title:     spec.Title,
		Status:    queue.TaskStatusWaiting,
		OutputDir: spec.OutputDir,
	}, nil
}

func (h *harness) setFetch(fn func(ctx context.Context, url string) (*sniff.GifItems, error)) {
	h.mu.Lock()
	h.fetchFn = fn
	h.mu.Unlock()
}

func (h *harness) setCover(fn func(ctx context.Context, url string) ([]byte, error)) {
	h.mu.Lock()
	h.coverFn = fn
	h.mu.Unlock()
}

func (h *harness) setConvert(fn func(ctx context.Context, req ConvertRequest) ([]string, error)) {
	h.mu.Lock()
	h.convertFn = fn
	h.mu.Unlock()
}

func (h *harness) setEnqueueReal() {
	h.mu.Lock()
	h.enqueueFn = func(spec queue.TaskSpec) (queue.TaskSnapshot, error) {
		return h.m.AddTask(spec)
	}
	h.mu.Unlock()
}

func (h *harness) fetchURLs() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.fetchCalls...)
}

func (h *harness) covers() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.coverCalls...)
}

func (h *harness) specsSnapshot() []queue.TaskSpec {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]queue.TaskSpec(nil), h.specs...)
}

func (h *harness) requests() []ConvertRequest {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]ConvertRequest(nil), h.reqs...)
}

func (h *harness) waitFor(what string, cond func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for {
		h.tt.Advance(20 * time.Millisecond)
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("timeout waiting for %s; texts=%q", what, h.tt.Texts())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (h *harness) waitText(s string) {
	h.t.Helper()
	h.waitFor("text "+s, func() bool { return h.tt.HasText(s) })
}

func (h *harness) click(label string) {
	h.t.Helper()
	if err := h.tt.Click(label); err != nil {
		h.t.Fatalf("click %q: %v; texts=%q", label, err, h.tt.Texts())
	}
	h.tt.Frame()
}

func (h *harness) typeInto(label, text string) {
	h.t.Helper()
	if err := h.tt.Focus(label); err != nil {
		h.t.Fatalf("focus %q: %v; texts=%q", label, err, h.tt.Texts())
	}
	h.tt.Type(text)
	h.tt.Frame()
}

// replace types text into an already filled field: select all, delete, type.
func (h *harness) replace(label, text string) {
	h.t.Helper()
	if err := h.tt.Focus(label); err != nil {
		h.t.Fatalf("focus %q: %v; texts=%q", label, err, h.tt.Texts())
	}
	h.tt.Key(ui.Ctrl, ui.KeyA)
	h.tt.Key(0, ui.KeyBackspace)
	h.tt.Type(text)
	h.tt.Frame()
}

func (h *harness) isDisabled(name string) bool {
	h.t.Helper()
	info, ok := h.tt.AccessNamed(name)
	if !ok {
		h.t.Fatalf("control %q not found in accessibility tree; texts=%q", name, h.tt.Texts())
	}
	return info.Disabled
}

func (h *harness) cardStates() []bool {
	cards := h.p.cards.Peek()
	out := make([]bool, len(cards))
	for i, c := range cards {
		out[i] = c.checked.Peek()
	}
	return out
}

func (h *harness) parseFixture() {
	h.t.Helper()
	h.typeInto("动图链接输入", testURL)
	h.click("解析")
	h.waitFor("cards", func() bool { return len(h.p.cards.Peek()) == 3 })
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
}

func (h *harness) hasExact(text string) bool {
	for _, got := range h.tt.Texts() {
		if got == text {
			return true
		}
	}
	return false
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func statesEqual(got []bool, want ...bool) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// --- tests -----------------------------------------------------------------

func TestInitialRenderEmptyState(t *testing.T) {
	h := newHarness(t)
	h.tt.Frame()
	for _, want := range []string{"X (Twitter) 动图下载", "还没有解析条目", "请粘贴 X 链接并解析", "编码质量", "高质量"} {
		if !h.tt.HasText(want) {
			h.t.Errorf("missing initial text %q; texts=%q", want, h.tt.Texts())
		}
	}
	if h.tt.HasText("暂无日志") {
		h.t.Errorf("log panel must not be rendered on the page")
	}
	for _, txt := range h.tt.Texts() {
		if txt == "GIF" {
			h.t.Errorf("removed GIF header badge must not render")
		}
	}
	if !h.isDisabled("下载并转 GIF") {
		h.t.Errorf("download button must be disabled before parsing")
	}
	if !h.isDisabled("全选动图") {
		h.t.Errorf("select-toggle must be disabled without cards")
	}
	if h.isDisabled("解析") {
		h.t.Errorf("parse button must be enabled initially")
	}
	h.checkClean()
}

func TestParseValidation(t *testing.T) {
	h := newHarness(t)
	// Empty link: Enter submits the field.
	if err := h.tt.Focus("动图链接输入"); err != nil {
		t.Fatal(err)
	}
	h.tt.Key(0, ui.KeyEnter)
	h.waitText("请输入链接")

	h.typeInto("动图链接输入", "https://example.com/a/status/1")
	h.tt.Key(0, ui.KeyEnter)
	h.waitText("请输入 X/Twitter 状态链接（含 /status/<id>）")
	if calls := h.fetchURLs(); len(calls) != 0 {
		t.Errorf("invalid links must not be fetched, calls=%v", calls)
	}
	h.checkClean()
}

func TestParseSuccessDefaultsAndCovers(t *testing.T) {
	h := newHarness(t)
	h.typeInto("动图链接输入", testURL+"/video/1")
	h.click("解析")
	h.waitFor("cards", func() bool { return len(h.p.cards.Peek()) == 3 })

	if calls := h.fetchURLs(); len(calls) != 1 || calls[0] != testURL {
		t.Errorf("Fetch calls=%v, want [%s] (media suffix stripped)", calls, testURL)
	}
	for _, want := range []string{"动图 1", "动图 3", "视频 1", "共 2 个动图、1 个视频 · 已选 2 个", "全不选"} {
		if !h.tt.HasText(want) {
			t.Errorf("missing text %q; texts=%q", want, h.tt.Texts())
		}
	}
	if got := h.cardStates(); !statesEqual(got, true, true, false) {
		t.Errorf("default selection=%v, want [true true false]", got)
	}
	if h.isDisabled("下载并转 GIF") {
		t.Errorf("download button should be enabled when GIFs are selected")
	}
	// Covers load asynchronously: one with a URL, one without, one for video.
	h.waitFor("covers decoded", func() bool {
		for _, c := range h.p.cards.Peek() {
			if c.item.CoverURL != "" && c.cover.Peek() == nil {
				return false
			}
		}
		return true
	})
	cards := h.p.cards.Peek()
	if cards[1].coverText.Peek() != "无封面" {
		t.Errorf("item without cover_url should show 无封面, got %q", cards[1].coverText.Peek())
	}
	if got := h.covers(); len(got) != 2 {
		t.Errorf("cover downloads=%v, want 2 URLs (empty cover_url skipped)", got)
	}
	h.tt.Frame()
	for _, c := range cards {
		_, hasBadge := h.tt.Find("已选: " + c.title())
		if hasBadge != c.checked.Peek() {
			t.Errorf("card %q selection badge shown=%v, want %v", c.title(), hasBadge, c.checked.Peek())
		}
	}
	for _, gone := range []string{"✓ 已选", "已选 2 / 3"} {
		if h.hasExact(gone) {
			t.Errorf("legacy card look must not show %q; texts=%q", gone, h.tt.Texts())
		}
	}
	if !h.tt.HasText("解析成功 · 共 2 个动图、1 个视频") {
		t.Errorf("missing parse success status; texts=%q", h.tt.Texts())
	}
	h.checkClean()
}

// TestGifSelectionMatchesLegacyCardLook locks the layout copied from the
// legacy GifItemCard/GifPage: fixed 240 DIP flat tiles (no tinted surface or
// selection border), a 228x135 rounded cover, title underneath, and only the
// accent circular check badge in the cover's top-right corner (10 DIP inset).
// The action row is the caption on the left and 96 / 180 DIP buttons on the
// right, with a leading download glyph on the primary button.
func TestGifSelectionMatchesLegacyCardLook(t *testing.T) {
	h := newHarness(t)
	items := make([]sniff.GifItem, 0, 5)
	for i := 1; i <= 5; i++ {
		items = append(items, sniff.GifItem{
			Index: i, Kind: "gif", URL: fmt.Sprintf("https://video.twimg.com/%d.mp4", i),
			CoverURL: fmt.Sprintf("https://pbs.twimg.com/%d.jpg", i),
		})
	}
	h.setFetch(func(ctx context.Context, url string) (*sniff.GifItems, error) {
		return &sniff.GifItems{Title: "五连动图", Items: items}, nil
	})
	h.tt.Resize(881, 900)
	h.typeInto("动图链接输入", testURL)
	h.click("解析")
	h.waitFor("five cards", func() bool { return len(h.p.cards.Peek()) == 5 })
	h.waitFor("covers decoded", func() bool {
		for _, c := range h.p.cards.Peek() {
			if c.cover.Peek() == nil {
				return false
			}
		}
		return true
	})
	h.tt.Frame()
	h.tt.Advance(20 * time.Millisecond)

	hint, ok := h.tt.Find("共 5 个动图 · 已选 5 个")
	if !ok {
		t.Fatalf("selection hint not shown; texts=%q", h.tt.Texts())
	}
	toggle, ok := h.tt.Find("全不选")
	if !ok {
		t.Fatalf("toggle button not found")
	}
	download, ok := h.tt.Find("下载并转 GIF")
	if !ok {
		t.Fatalf("download button not found")
	}
	if abs32(download.W-180) > 0.75 {
		t.Errorf("download button width=%.2f, want 180", download.W)
	}
	if toggle.W < 95 || toggle.W > 97 {
		t.Errorf("toggle button width=%.2f, want 96", toggle.W)
	}
	if hint.X >= toggle.X || hint.Y+hint.H <= toggle.Y || hint.Y >= toggle.Y+toggle.H {
		t.Errorf("hint should sit left of the buttons on the same row: hint=%+v toggle=%+v", hint, toggle)
	}
	if abs32((toggle.Y+toggle.H/2)-(download.Y+download.H/2)) > 1.5 {
		t.Errorf("buttons not vertically centered together: toggle=%+v download=%+v", toggle, download)
	}
	if download.X+download.W > 881 {
		t.Errorf("download button overflows window: %+v", download)
	}
	for _, gone := range []string{"✓ 已选", "已选 5 / 5"} {
		if h.hasExact(gone) {
			t.Errorf("unexpected legacy-style extra text %q; texts=%q", gone, h.tt.Texts())
		}
	}
	for _, got := range h.tt.Texts() {
		if strings.HasPrefix(got, "视频 ·") || strings.HasPrefix(got, "GIF ·") {
			t.Errorf("card meta line should match the legacy card (no duration meta): %q", got)
		}
	}

	var firstX, prevX, prevY, prevW, prevH float32
	for i, c := range h.p.cards.Peek() {
		title := c.title()
		cover, ok := h.tt.Find("动图封面 " + title)
		if !ok {
			t.Fatalf("cover %q not found", title)
		}
		badge, ok := h.tt.Find("已选: " + title)
		if !ok {
			t.Fatalf("selected badge %q not found", title)
		}
		label, ok := h.tt.Find(title)
		if !ok {
			t.Fatalf("title %q not found", title)
		}
		if abs32(cover.W-228) > 0.75 || abs32(cover.H-135) > 0.75 {
			t.Errorf("%s cover=%.2fx%.2f, want 228x135", title, cover.W, cover.H)
		}
		if abs32(badge.W-22) > 0.5 || abs32(badge.H-22) > 0.5 {
			t.Errorf("%s badge=%.2fx%.2f, want 22x22", title, badge.W, badge.H)
		}
		wantBadgeX := cover.X + cover.W - 10 - 22
		wantBadgeY := cover.Y + 10
		if abs32(badge.X-wantBadgeX) > 1 || abs32(badge.Y-wantBadgeY) > 1 {
			t.Errorf("%s badge at (%.1f,%.1f), want (%.1f,%.1f) inside cover %+v", title, badge.X, badge.Y, wantBadgeX, wantBadgeY, cover)
		}
		if abs32(label.X-cover.X) > 1.5 || label.Y < cover.Y+cover.H {
			t.Errorf("%s title at (%.1f,%.1f), want below cover at its left edge (%+.1f,%+.1f)", title, label.X, label.Y, cover.X, cover.Y+cover.H)
		}
		if i == 0 {
			firstX, prevX, prevY, prevW, prevH = cover.X, cover.X, cover.Y, cover.W, cover.H
			if cover.X >= 54 {
				t.Errorf("first card X=%.6f, want 30 (page + grid + card insets)", cover.X)
			}
			continue
		}
		dx := cover.X - prevX
		if abs32(cover.Y-prevY) < 1 {
			if abs32(dx-256) > 1 {
				t.Errorf("%s same-row column pitch=%.2f, want 240 card + 16 gap = 256", title, dx)
			}
		} else {
			if abs32(cover.X-firstX) > 1 {
				t.Errorf("%s new row starts at X=%.2f, want %.2f", title, cover.X, firstX)
			}
			if cover.Y < prevY+prevH+16 {
				t.Errorf("%s new row Y=%.2f too close to previous row bottom %.2f", title, cover.Y, prevY+prevH)
			}
		}
		prevX, prevY, prevW, prevH = cover.X, cover.Y, cover.W, cover.H
	}
	_ = prevW

	// Toggling a card swaps only its marker and accent title; geometry holds.
	h.click("动图 1")
	if h.p.cards.Peek()[0].checked.Peek() {
		t.Fatalf("clicking card did not deselect it")
	}
	if _, still := h.tt.Find("已选: 动图 1"); still {
		t.Errorf("deselected card still shows check badge")
	}
	if !h.tt.HasText("共 5 个动图 · 已选 4 个") {
		t.Errorf("count not updated; texts=%q", h.tt.Texts())
	}
	before, _ := h.tt.Find("动图封面 动图 1")
	h.click("动图 1")
	after, _ := h.tt.Find("动图封面 动图 1")
	if before != after {
		t.Errorf("card geometry moved on selection change: %+v -> %+v", before, after)
	}
	h.checkClean()
}

func TestCardSelectionAndToggleAllScope(t *testing.T) {
	h := newHarness(t)
	h.parseFixture()
	// Default: both GIFs selected, video not; the scope (GIFs) is fully on.
	if !h.p.hasCards.Peek() || h.isDisabled("下载并转 GIF") {
		t.Errorf("download should be enabled with GIFs selected")
	}
	if got := h.p.toggleLabel.Peek(); got != "全不选" {
		t.Errorf("toggle label=%q, want 全不选 when the GIF scope is fully selected", got)
	}

	// Clicking the video card selects it and updates the hint.
	h.click("视频 1")
	if got := h.cardStates(); !statesEqual(got, true, true, true) {
		t.Errorf("after video click=%v, want all three selected", got)
	}
	if !h.tt.HasText("共 2 个动图、1 个视频 · 已选 3 个") {
		t.Errorf("missing selected-all hint; texts=%q", h.tt.Texts())
	}
	h.click("视频 1")
	if got := h.cardStates(); !statesEqual(got, true, true, false) {
		t.Errorf("after second video click=%v, want video deselected", got)
	}
	if !h.tt.HasText("已选 2 个") {
		t.Errorf("hint should count 2 selected")
	}

	// 全不选 clears everything, including a manually selected video.
	h.click("视频 1")
	h.click("全不选")
	if got := h.cardStates(); !statesEqual(got, false, false, false) {
		t.Errorf("全不选 left %v, want all false", got)
	}
	if got := h.p.toggleLabel.Peek(); got != "全选动图" {
		t.Errorf("toggle label=%q after clearing, want 全选动图", got)
	}
	if !h.isDisabled("下载并转 GIF") {
		t.Errorf("download must be disabled with nothing selected")
	}
	if !h.tt.HasText("已选 0 个") {
		t.Errorf("hint should show zero selected")
	}

	// With a video manually selected, 全选动图 adds only the GIFs (video stays).
	h.click("视频 1")
	if got := h.cardStates(); !statesEqual(got, false, false, true) {
		t.Errorf("video-only selection=%v, want [false false true]", got)
	}
	h.click("全选动图")
	if got := h.cardStates(); !statesEqual(got, true, true, true) {
		t.Errorf("全选动图 should select the GIFs and leave the video selected: %v", got)
	}
	if got := h.p.toggleLabel.Peek(); got != "全不选" {
		t.Errorf("toggle label=%q after selecting scope, want 全不选", got)
	}

	// Clearing again empties the video too.
	h.click("全不选")
	if got := h.cardStates(); !statesEqual(got, false, false, false) {
		t.Errorf("second 全不选 left %v, want all false", got)
	}
	// 全选动图 never turns on the video.
	h.click("全选动图")
	if got := h.cardStates(); !statesEqual(got, true, true, false) {
		t.Errorf("全选动图 selected a video: %v", got)
	}
	h.checkClean()
}

func TestPureVideoToggle(t *testing.T) {
	h := newHarness(t)
	h.setFetch(func(ctx context.Context, url string) (*sniff.GifItems, error) {
		return videoOnlyResult(), nil
	})
	h.typeInto("动图链接输入", testURL)
	h.click("解析")
	h.waitFor("cards", func() bool { return len(h.p.cards.Peek()) == 2 })
	for _, want := range []string{"视频 1", "视频 2", "共 2 个视频 · 已选 0 个", "全选"} {
		if !h.tt.HasText(want) {
			t.Errorf("missing text %q; texts=%q", want, h.tt.Texts())
		}
	}
	if got := h.cardStates(); !statesEqual(got, false, false) {
		t.Errorf("videos must start unselected, got %v", got)
	}
	if got := h.p.toggleLabel.Peek(); got != "全选" {
		t.Errorf("pure-video toggle label=%q, want 全选", got)
	}
	if !h.isDisabled("下载并转 GIF") {
		t.Errorf("download must stay disabled until a video is selected")
	}
	h.click("全选")
	if got := h.cardStates(); !statesEqual(got, true, true) {
		t.Errorf("pure-video 全选=%v, want both selected", got)
	}
	if got := h.p.toggleLabel.Peek(); got != "全不选" {
		t.Errorf("pure-video toggle label=%q after selecting all, want 全不选", got)
	}
	if h.isDisabled("下载并转 GIF") {
		t.Errorf("download should be enabled after selecting videos")
	}
	h.click("全不选")
	if got := h.cardStates(); !statesEqual(got, false, false) {
		t.Errorf("pure-video 全不选=%v, want both deselected", got)
	}
	if got := h.p.toggleLabel.Peek(); got != "全选" {
		t.Errorf("pure-video toggle label=%q after clearing, want 全选", got)
	}
	h.checkClean()
}

func TestDownloadGuardMessages(t *testing.T) {
	h := newHarness(t)
	// No cards yet: run the handler directly (the button is disabled).
	h.typeInto("动图链接输入", testURL)
	h.p.startDownload()
	h.tt.Frame()
	h.waitText("请先解析链接并选择要下载的条目")

	h.click("解析")
	h.waitFor("cards", func() bool { return len(h.p.cards.Peek()) == 3 })
	h.click("全不选")
	h.p.startDownload()
	h.tt.Frame()
	h.waitText("请至少勾选一个动图或视频")
	if len(h.specsSnapshot()) != 0 {
		t.Errorf("no task should be enqueued while validation fails")
	}

	// A changed link must be re-parsed before downloading.
	h.click("全选动图")
	h.replace("动图链接输入", "https://x.com/other/status/777")
	h.click("下载并转 GIF")
	h.waitText("链接已更改，请重新解析后再下载")
	if len(h.specsSnapshot()) != 0 {
		t.Errorf("changed link must not enqueue")
	}

	// A non-X link and an empty link are rejected with the legacy messages.
	h.replace("动图链接输入", "https://example.com/other/status/777")
	h.click("下载并转 GIF")
	h.waitText("请输入 X/Twitter 状态链接（含 /status/<id>）")
	h.replace("动图链接输入", "")
	h.click("下载并转 GIF")
	h.waitText("请输入链接")
	if len(h.specsSnapshot()) != 0 {
		t.Errorf("invalid links must not enqueue")
	}
	h.checkClean()
}

func TestDownloadEnqueueSpecAndQuality(t *testing.T) {
	h := newHarness(t)
	outDir := filepath.Join(h.dir, "out with space")
	h.typeInto("输出目录输入", outDir)
	h.parseFixture()
	h.waitFor("first cover decoded", func() bool {
		cards := h.p.cards.Peek()
		return len(cards) > 0 && cards[0].cover.Peek() != nil
	})

	// Change the quality through the real Select control.
	h.click("高质量")
	h.click("标准")
	h.tt.Frame()
	if got := h.p.quality.Peek(); got != labelStandard {
		t.Fatalf("quality signal=%q, want 标准", got)
	}

	h.click("下载并转 GIF")
	h.tt.Frame()
	specs := h.specsSnapshot()
	if len(specs) != 1 {
		t.Fatalf("enqueued %d tasks, want 1", len(specs))
	}
	spec := specs[0]
	if spec.TaskType != queue.TaskTypeGIF {
		t.Errorf("TaskType=%q, want %q", spec.TaskType, queue.TaskTypeGIF)
	}
	if spec.Title != "测试推文" {
		t.Errorf("Title=%q, want 测试推文", spec.Title)
	}
	if spec.OutputDir != outDir {
		t.Errorf("OutputDir=%q, want %q", spec.OutputDir, outDir)
	}
	if spec.UseWorkspace {
		t.Errorf("GIF tasks must not request a legacy workspace")
	}
	if spec.Executor == nil {
		t.Fatalf("Executor is nil")
	}
	if fi, err := os.Stat(outDir); err != nil || !fi.IsDir() {
		t.Errorf("output dir was not created: %v", err)
	}
	meta := spec.Metadata
	checks := map[string]any{
		"url":       testURL,
		"out_dir":   outDir,
		"quality":   "标准",
		"filename":  testStatusID,
		"title":     "测试推文",
		"channel":   "demo_channel",
		"duration":  float64(0),
		"cover_url": "https://pbs.twimg.com/1.jpg",
	}
	for key, want := range checks {
		if got := meta[key]; got != want {
			t.Errorf("Metadata[%q]=%#v, want %#v", key, got, want)
		}
	}
	if got, ok := meta["selected_indexes"].([]int); !ok || len(got) != 2 || got[0] != 1 || got[1] != 3 {
		t.Errorf("Metadata[selected_indexes]=%#v, want [1 3]", meta["selected_indexes"])
	}
	if data, ok := meta["cover_data"].([]byte); !ok || len(data) == 0 {
		t.Errorf("Metadata[cover_data] missing: %#v", meta["cover_data"])
	}
	if _, ok := meta["custom_params"]; ok {
		t.Errorf("preset quality must not write custom_params")
	}
	if !h.tt.HasText("已加入队列 · 共 2 个条目，下载完成后自动转码为 GIF") {
		t.Errorf("missing enqueue status; texts=%q", h.tt.Texts())
	}

	// Another preset, with the default output directory and a selected subset.
	h.replace("输出目录输入", "")
	h.click("标准")
	h.click("最佳质量")
	h.tt.Frame()
	h.click("动图 3") // deselect the second GIF
	h.click("下载并转 GIF")
	h.tt.Frame()
	specs = h.specsSnapshot()
	if len(specs) != 2 {
		t.Fatalf("enqueued %d tasks, want 2", len(specs))
	}
	second := specs[1]
	if second.OutputDir != h.a.DownloadsDir() {
		t.Errorf("default OutputDir=%q, want %q", second.OutputDir, h.a.DownloadsDir())
	}
	if got := second.Metadata["quality"]; got != "最佳质量" {
		t.Errorf("Metadata[quality]=%#v, want 最佳质量", got)
	}
	if got, ok := second.Metadata["selected_indexes"].([]int); !ok || len(got) != 1 || got[0] != 1 {
		t.Errorf("subset selected_indexes=%#v, want [1]", second.Metadata["selected_indexes"])
	}
	h.checkClean()
}

func TestEnqueueTitleFallback(t *testing.T) {
	h := newHarness(t)
	h.setFetch(func(ctx context.Context, url string) (*sniff.GifItems, error) {
		r := fixtureResult()
		r.Title = ""
		return r, nil
	})
	h.parseFixture()
	h.click("下载并转 GIF")
	h.tt.Frame()
	specs := h.specsSnapshot()
	if len(specs) != 1 {
		t.Fatalf("enqueued %d tasks, want 1", len(specs))
	}
	if want := "动图下载 - " + testStatusID; specs[0].Title != want {
		t.Errorf("fallback Title=%q, want %q", specs[0].Title, want)
	}
	if got := specs[0].Metadata["title"]; got != "动图下载 - "+testStatusID {
		t.Errorf("fallback Metadata[title]=%#v", got)
	}
}

func TestVideoSelectionRequiresConfirmation(t *testing.T) {
	h := newHarness(t)
	h.parseFixture()
	h.click("全不选")
	h.click("视频 1")
	if got := h.cardStates(); !statesEqual(got, false, false, true) {
		t.Fatalf("video-only selection=%v, want [false false true]", got)
	}

	h.click("下载并转 GIF")
	h.tt.Frame()
	h.waitText("视频将转为 GIF")
	for _, want := range []string{"选中的 1 个均为普通视频", "仍要转 GIF", "返回修改", "视频转 GIF 会明显增大体积并耗时较长"} {
		if !h.tt.HasText(want) {
			t.Errorf("confirmation dialog missing %q; texts=%q", want, h.tt.Texts())
		}
	}
	if len(h.specsSnapshot()) != 0 {
		t.Errorf("task must not be enqueued before the video confirmation")
	}

	// 返回修改 cancels the whole submission.
	h.click("返回修改")
	h.tt.Frame()
	if len(h.specsSnapshot()) != 0 {
		t.Errorf("cancel must not enqueue")
	}
	if h.tt.HasText("仍要转 GIF") {
		t.Errorf("confirmation dialog should close after 返回修改")
	}

	// Confirm: only the video is in the spec.
	h.click("下载并转 GIF")
	h.waitText("仍要转 GIF")
	h.click("仍要转 GIF")
	h.tt.Frame()
	specs := h.specsSnapshot()
	if len(specs) != 1 {
		t.Fatalf("after confirmation enqueued %d tasks, want 1", len(specs))
	}
	if got, ok := specs[0].Metadata["selected_indexes"].([]int); !ok || len(got) != 1 || got[0] != 5 {
		t.Errorf("video selected_indexes=%#v, want [5]", specs[0].Metadata["selected_indexes"])
	}
	if got := specs[0].Metadata["duration"]; got != float64(42.4) {
		t.Errorf("video duration=%#v, want 42.4", got)
	}
	if got := specs[0].Metadata["cover_url"]; got != "https://pbs.twimg.com/5.jpg" {
		t.Errorf("video cover_url=%#v", got)
	}
	if h.tt.HasText("仍要转 GIF") {
		t.Errorf("confirmation dialog should close after confirming")
	}

	// With GIFs also selected the dialog reports the mixed selection.
	h.click("全选动图")
	if got := h.cardStates(); !statesEqual(got, true, true, true) {
		t.Fatalf("mixed selection=%v, want all three", got)
	}
	h.click("下载并转 GIF")
	h.waitText("其中 1 个为普通视频")
	h.click("仍要转 GIF")
	h.tt.Frame()
	specs = h.specsSnapshot()
	if len(specs) != 2 {
		t.Fatalf("mixed confirmation enqueued %d tasks total, want 2", len(specs))
	}
	got, _ := specs[1].Metadata["selected_indexes"].([]int)
	if len(got) != 3 || got[0] != 1 || got[1] != 3 || got[2] != 5 {
		t.Errorf("mixed selected_indexes=%v, want [1 3 5]", got)
	}
	h.checkClean()
}

func TestCustomParamsDialogValidationAndApply(t *testing.T) {
	h := newHarness(t)
	h.parseFixture()
	h.click("高质量")
	h.click("自定义…")
	h.waitText("自定义编码参数")
	for _, want := range []string{"尚未确认参数", "调整参数", "宽度 (px)", "帧率上限 (fps)", "dither 算法"} {
		if !h.tt.HasText(want) {
			t.Errorf("custom dialog missing %q; texts=%q", want, h.tt.Texts())
		}
	}

	// Empty required fields keep the dialog open and explain what is missing.
	h.click("确定")
	h.waitText("请填写自定义宽度")
	if !h.tt.HasText("自定义编码参数") {
		t.Errorf("dialog closed on empty width")
	}
	h.typeInto("自定义宽度", "1")
	h.click("确定")
	h.waitText("宽度必须在 2~99999 之间")
	h.replace("自定义宽度", "480")
	h.click("确定")
	h.waitText("请填写帧率上限")
	h.typeInto("自定义帧率上限", "300")
	h.click("确定")
	h.waitText("帧率上限必须在 0.1~240 之间")
	h.replace("自定义帧率上限", "12.345")
	h.click("确定")
	h.waitText("帧率上限最多保留两位小数")
	if h.p.customParams.Peek() != nil {
		t.Errorf("invalid params must not be committed")
	}

	// Fix the values, pick 64 colours and the bayer dither.
	h.replace("自定义帧率上限", "24")
	h.click("128")
	h.click("64")
	h.tt.Frame()
	h.click("关闭（无抖动）")
	h.click("bayer（有序抖动）")
	h.tt.Frame()
	h.click("确定")
	h.tt.Frame()
	if h.tt.HasText("自定义编码参数") {
		t.Errorf("dialog should close after a valid apply; texts=%q", h.tt.Texts())
	}
	want := gifconv.CustomParams{Width: 480, FpsCap: 24, Colors: 64, Dither: "bayer"}
	got := h.p.customParams.Peek()
	if got == nil || *got != want {
		t.Fatalf("custom params=%+v, want %+v", got, want)
	}
	if q := h.p.quality.Peek(); q != labelCustom {
		t.Errorf("quality=%q after confirming custom params, want 自定义…", q)
	}
	if !h.tt.HasText("480px · 24fps · 64 色 · bayer") {
		t.Errorf("custom summary not updated; texts=%q", h.tt.Texts())
	}

	// The download metadata carries the confirmed custom params.
	h.click("下载并转 GIF")
	h.tt.Frame()
	specs := h.specsSnapshot()
	if len(specs) != 1 {
		t.Fatalf("enqueued %d tasks, want 1", len(specs))
	}
	if q := specs[0].Metadata["quality"]; q != "自定义" {
		t.Errorf("Metadata[quality]=%#v, want 自定义", q)
	}
	cp, ok := specs[0].Metadata["custom_params"].(gifconv.CustomParams)
	if !ok || cp != want {
		t.Errorf("Metadata[custom_params]=%#v, want %+v", specs[0].Metadata["custom_params"], want)
	}

	// Reopen: the dialog is prefilled with the committed values. An invalid
	// edit reports the error and leaves the old params in force.
	h.click("调整参数")
	h.waitText("自定义编码参数")
	h.replace("自定义宽度", "1")
	h.click("确定")
	h.waitText("宽度必须在 2~99999 之间")
	if !h.tt.HasText("自定义编码参数") {
		t.Errorf("dialog closed on invalid edit")
	}
	if got := h.p.customParams.Peek(); got == nil || *got != want {
		t.Errorf("invalid edit replaced the committed params: %+v", got)
	}
	h.click("取消")
	h.tt.Frame()
	if q := h.p.quality.Peek(); q != labelCustom {
		t.Errorf("cancel with committed params should keep the custom quality, got %q", q)
	}
	if !h.tt.HasText("480px · 24fps · 64 色 · bayer") {
		t.Errorf("summary lost after cancel; texts=%q", h.tt.Texts())
	}

	// Defensive guard: the custom quality without confirmed params cannot
	// enqueue.
	h.p.customParams.Set(nil)
	h.click("下载并转 GIF")
	h.tt.Frame()
	h.waitText("请先点「调整参数」确认自定义参数")
	if len(h.specsSnapshot()) != 1 {
		t.Errorf("unconfirmed custom params must not enqueue")
	}
	h.checkClean()
}

func TestCancelUncommittedCustomRevertsToPreset(t *testing.T) {
	h := newHarness(t)
	h.parseFixture()
	h.click("高质量")
	h.click("自定义…")
	h.waitText("自定义编码参数")
	if !h.tt.HasText("尚未确认参数") {
		t.Errorf("uncommitted custom quality should show 尚未确认参数")
	}
	// An invalid apply keeps the dialog open; cancelling then reverts to the
	// previous committed preset.
	h.typeInto("自定义宽度", "1")
	h.typeInto("自定义帧率上限", "30")
	h.click("确定")
	h.waitText("宽度必须在 2~99999 之间")
	h.click("取消")
	h.tt.Frame()
	if q := h.p.quality.Peek(); q != labelHigh {
		t.Errorf("quality=%q after cancelling uncommitted custom params, want 高质量", q)
	}
	if h.p.customParams.Peek() != nil {
		t.Errorf("cancelled custom params must not be committed")
	}
	if h.tt.HasText("调整参数") {
		t.Errorf("custom summary row should hide after reverting to a preset")
	}
	if h.tt.HasText("自定义编码参数") {
		t.Errorf("dialog should be closed")
	}
	h.checkClean()
}

func TestParseEmptyResultAndFailure(t *testing.T) {
	h := newHarness(t)
	h.setFetch(func(ctx context.Context, url string) (*sniff.GifItems, error) {
		return &sniff.GifItems{Title: "图片推文", Channel: "demo"}, nil
	})
	h.typeInto("动图链接输入", testURL)
	h.click("解析")
	h.waitText("该链接没有动图或视频（推文只含图片）")
	if hint := h.p.selHint.Peek(); hint != "该链接没有动图或视频" {
		t.Errorf("selection hint=%q, want 该链接没有动图或视频", hint)
	}
	if len(h.p.cards.Peek()) != 0 {
		t.Errorf("empty result must not create cards")
	}

	// A failing fetch shows a persistent error alert and re-enables parsing.
	h.setFetch(func(ctx context.Context, url string) (*sniff.GifItems, error) {
		return nil, errors.New("boom")
	})
	h.click("解析")
	h.waitText("解析失败：boom")
	if h.p.alertTone.Peek() != kit.ToneError {
		t.Errorf("parse failure tone=%q, want error", h.p.alertTone.Peek())
	}
	if h.isDisabled("解析") {
		t.Errorf("parse button should be re-enabled after the failed fetch")
	}
	if h.tt.HasText("解析失败：boom") == false || h.p.alertText.Peek() == "" {
		t.Errorf("parse failure alert should stay visible")
	}
	h.checkClean()
}

func TestStaleParseResultIsDropped(t *testing.T) {
	h := newHarness(t)
	firstStarted := make(chan struct{})
	firstRelease := make(chan struct{})
	h.setFetch(func(ctx context.Context, url string) (*sniff.GifItems, error) {
		if strings.Contains(url, "/first/") {
			close(firstStarted)
			<-firstRelease
			return &sniff.GifItems{Title: "过期结果", Channel: "old", Items: []sniff.GifItem{
				{Index: 1, Kind: "gif", URL: "https://video.twimg.com/old.mp4"},
			}}, nil
		}
		return fixtureResult(), nil
	})
	h.typeInto("动图链接输入", "https://x.com/first/status/111")
	h.click("解析")
	select {
	case <-firstStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("first parse did not start")
	}
	// While parsing, the button is disabled and the handler is reentrant-safe.
	if !h.isDisabled("解析") {
		t.Errorf("parse button must be disabled while parsing")
	}
	h.p.startParse()
	if calls := h.fetchURLs(); len(calls) != 1 {
		t.Errorf("reentrant parse started another fetch: %v", calls)
	}

	// Simulate a superseding parse (the visible button is disabled, so force
	// the parsing flag); the first, still-blocked result must be dropped.
	h.p.parsing.Set(false)
	h.replace("动图链接输入", "https://x.com/second/status/222")
	h.click("解析")
	h.waitFor("second cards", func() bool { return len(h.p.cards.Peek()) == 3 })
	close(firstRelease)
	time.Sleep(60 * time.Millisecond)
	h.tt.Advance(60 * time.Millisecond)
	if len(h.p.cards.Peek()) != 3 {
		t.Errorf("stale parse result replaced the new cards")
	}
	if got := h.p.lastTitle; got != "测试推文" {
		t.Errorf("stale parse overwrote the title: %q", got)
	}
	if hint := h.p.selHint.Peek(); !strings.Contains(hint, "共 2 个动图、1 个视频 · 已选 2 个") {
		t.Errorf("stale parse changed the selection hint: %q", hint)
	}
}

func TestCoverFailureAndDecodeFailure(t *testing.T) {
	h := newHarness(t)
	h.setFetch(func(ctx context.Context, url string) (*sniff.GifItems, error) {
		r := fixtureResult()
		r.Items[0].CoverURL = "https://pbs.twimg.com/fail.jpg"
		r.Items[1].CoverURL = "https://pbs.twimg.com/garbage.jpg"
		r.Items[2].CoverURL = ""
		return r, nil
	})
	h.setCover(func(ctx context.Context, url string) ([]byte, error) {
		if strings.Contains(url, "fail") {
			return nil, errors.New("network down")
		}
		return []byte("not an image"), nil
	})
	h.parseFixture()
	h.waitFor("cover failure states", func() bool {
		cards := h.p.cards.Peek()
		return len(cards) == 3 && cards[0].coverText.Peek() == "封面加载失败" && cards[1].coverText.Peek() == "封面无法解码"
	})
	for _, want := range []string{"封面加载失败", "封面无法解码", "无封面"} {
		if !h.tt.HasText(want) {
			t.Errorf("missing cover state %q; texts=%q", want, h.tt.Texts())
		}
	}
	for _, c := range h.p.cards.Peek() {
		if c.cover.Peek() != nil {
			t.Errorf("failed cover %s should not decode a bitmap", c.title())
		}
	}
	// A cover download failure must not block enqueueing: no cover_data.
	h.click("下载并转 GIF")
	h.tt.Frame()
	specs := h.specsSnapshot()
	if len(specs) != 1 {
		t.Fatalf("enqueued %d tasks, want 1", len(specs))
	}
	if _, ok := specs[0].Metadata["cover_data"]; ok {
		t.Errorf("failed cover must not be attached as cover_data")
	}
	h.checkClean()
}

func TestQueueExecutorProgressCompletionAndFailure(t *testing.T) {
	h := newHarness(t)
	h.setEnqueueReal()
	cfg := config.DownloadConfig{ConcurrentFragments: 4, UseAria2c: false, Aria2cConnections: 8}
	if err := h.a.Cfg.SaveDownloadConfig(cfg); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(h.dir, "gif-out")
	h.typeInto("输出目录输入", outDir)
	h.parseFixture()
	h.waitFor("first cover decoded", func() bool {
		cards := h.p.cards.Peek()
		return len(cards) > 0 && cards[0].cover.Peek() != nil
	})

	release := make(chan struct{})
	converted := make(chan ConvertRequest, 1)
	outputPath := filepath.Join(outDir, "converted-1.gif")
	h.setConvert(func(ctx context.Context, req ConvertRequest) ([]string, error) {
		converted <- req
		if req.OnProgress != nil {
			req.OnProgress(42)
		}
		<-release
		if err := os.WriteFile(outputPath, []byte("GIF89a"), 0o644); err != nil {
			return nil, err
		}
		return []string{outputPath}, nil
	})
	h.click("下载并转 GIF")
	h.tt.Frame()

	var id string
	for _, s := range h.m.Active() {
		if s.TaskType == queue.TaskTypeGIF {
			id = s.TaskID
			if s.Workspace != "" {
				t.Errorf("GIF task must not have a queue workspace, got %q", s.Workspace)
			}
		}
	}
	if id == "" {
		t.Fatalf("no GIF task in the real queue; active=%+v", h.m.Active())
	}

	var req ConvertRequest
	select {
	case req = <-converted:
	case <-time.After(3 * time.Second):
		t.Fatal("executor did not invoke the converter")
	}
	if req.URL != testURL || req.OutDir != outDir {
		t.Errorf("converter URL/OutDir=%q/%q", req.URL, req.OutDir)
	}
	if req.Quality != gifconv.QualityHigh || req.Custom != nil {
		t.Errorf("converter quality=%q custom=%+v", req.Quality, req.Custom)
	}
	if len(req.SelectedIndexes) != 2 || req.SelectedIndexes[0] != 1 || req.SelectedIndexes[1] != 3 {
		t.Errorf("converter SelectedIndexes=%v, want [1 3]", req.SelectedIndexes)
	}
	if req.Config != cfg {
		t.Errorf("converter download config=%+v, want %+v", req.Config, cfg)
	}
	if req.Log == nil || req.OnProgress == nil || req.OnProcess == nil {
		t.Errorf("converter callbacks must all be wired")
	}

	// The OnProgress callback reaches the queue snapshot (download 0..30,
	// conversion 30..100; the fake reports 42 directly).
	h.waitFor("progress 42", func() bool {
		s, ok := h.m.Get(id)
		return ok && s.Status == queue.TaskStatusRunning && s.Progress == 42
	})
	close(release)
	h.waitFor("task completed", func() bool {
		s, ok := h.m.Get(id)
		return ok && s.Status == queue.TaskStatusCompleted
	})
	done, _ := h.m.Get(id)
	if len(done.OutputFiles) != 1 || done.OutputFiles[0] != outputPath {
		t.Errorf("completed OutputFiles=%v, want [%s]", done.OutputFiles, outputPath)
	}
	h.waitFor("completion status text", func() bool { return h.tt.HasText("GIF 转换完成 · 测试推文") })
	if h.p.alertText.Peek() != "" {
		t.Errorf("completion should not leave an alert: %q", h.p.alertText.Peek())
	}

	// A task owned by someone else must not touch this page.
	statusBefore, alertBefore := h.p.status.Peek(), h.p.alertText.Peek()
	_, err := h.m.AddTask(queue.TaskSpec{
		TaskType: queue.TaskTypeYTDLP,
		Title:    "别人的任务",
		Executor: func(*queue.TaskContext) error { return errors.New("unrelated-task-error") },
	})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	h.tt.Advance(80 * time.Millisecond)
	if h.p.status.Peek() != statusBefore || h.p.alertText.Peek() != alertBefore {
		t.Errorf("unrelated queue task changed the page: status=%q alert=%q", h.p.status.Peek(), h.p.alertText.Peek())
	}

	// A failed conversion keeps the error as a persistent error alert.
	h.setConvert(func(ctx context.Context, req ConvertRequest) ([]string, error) {
		return nil, errors.New("转码失败 boom")
	})
	h.click("下载并转 GIF")
	h.waitFor("failure alert", func() bool { return h.tt.HasText("转码失败 boom") })
	if h.p.alertTone.Peek() != kit.ToneError {
		t.Errorf("failure tone=%q, want error", h.p.alertTone.Peek())
	}
	if !h.tt.HasText("测试推文：转码失败 boom") {
		t.Errorf("missing persistent failure alert text; texts=%q", h.tt.Texts())
	}
	failed := false
	for _, s := range h.m.Active() {
		if s.TaskType == queue.TaskTypeGIF && s.Status == queue.TaskStatusFailed {
			failed = true
		}
	}
	if !failed {
		t.Errorf("failed GIF task should stay in the active list")
	}
	h.checkClean()
}

func TestStopCancelsInFlightFetch(t *testing.T) {
	h := newHarness(t)
	started := make(chan struct{})
	done := make(chan struct{})
	h.setFetch(func(ctx context.Context, url string) (*sniff.GifItems, error) {
		close(started)
		<-ctx.Done()
		close(done)
		return nil, ctx.Err()
	})
	h.typeInto("动图链接输入", testURL)
	h.click("解析")
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("fetch did not start")
	}
	h.p.Stop()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop did not cancel the in-flight fetch context")
	}
	time.Sleep(20 * time.Millisecond)
	h.tt.Advance(40 * time.Millisecond)
	if len(h.p.cards.Peek()) != 0 {
		t.Errorf("a cancelled fetch must not populate cards")
	}
}

func TestReparseCancelsOldCoverLoads(t *testing.T) {
	h := newHarness(t)
	h.setFetch(func(ctx context.Context, url string) (*sniff.GifItems, error) {
		if strings.Contains(url, "/first/") {
			r := fixtureResult()
			r.Items[0].CoverURL = "https://pbs.twimg.com/slow.jpg"
			return r, nil
		}
		return &sniff.GifItems{Title: "第二个", Channel: "demo", Items: []sniff.GifItem{
			{Index: 1, Kind: "gif", URL: "https://video.twimg.com/new.mp4", CoverURL: "https://pbs.twimg.com/fast.jpg"},
		}}, nil
	})
	slowStarted := make(chan struct{})
	slowDone := make(chan struct{})
	h.setCover(func(ctx context.Context, url string) ([]byte, error) {
		if strings.Contains(url, "slow") {
			close(slowStarted)
			<-ctx.Done()
			close(slowDone)
			return nil, ctx.Err()
		}
		return testCoverPNG, nil
	})
	h.typeInto("动图链接输入", "https://x.com/first/status/111")
	h.click("解析")
	h.waitFor("first cards", func() bool { return len(h.p.cards.Peek()) == 3 })
	select {
	case <-slowStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("first cover download did not start")
	}
	h.replace("动图链接输入", "https://x.com/second/status/222")
	h.click("解析")
	h.waitFor("second cards", func() bool { return len(h.p.cards.Peek()) == 1 && h.p.lastTitle == "第二个" })
	h.waitFor("second cover decoded", func() bool {
		cards := h.p.cards.Peek()
		return len(cards) == 1 && cards[0].cover.Peek() != nil
	})
	select {
	case <-slowDone:
	case <-time.After(2 * time.Second):
		t.Fatal("re-parsing did not cancel the old cover download")
	}
	h.tt.Advance(40 * time.Millisecond)
	if len(h.p.cards.Peek()) != 1 || h.p.cards.Peek()[0].cover.Peek() == nil {
		t.Errorf("stale cover callback disturbed the new result")
	}
	if got := h.covers(); len(got) < 2 {
		t.Errorf("cover calls=%v, want slow and fast URLs", got)
	}
	h.checkClean()
}
