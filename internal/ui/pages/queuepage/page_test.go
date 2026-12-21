package queuepage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/applog"
	"sookit/internal/config"
	"sookit/internal/queue"
	"sookit/internal/ui/kit"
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
	return newHarnessAt(t, t.TempDir())
}

func newHarnessAt(t *testing.T, dir string, setup ...func(*Page)) *harness {
	t.Helper()
	m := queue.NewManager(queue.Options{
		MaxConcurrent:        2,
		CompletedFile:        filepath.Join(dir, "completed_tasks.json"),
		ActiveWorkspacesFile: filepath.Join(dir, "active_workspaces.json"),
		CoverDir:             filepath.Join(dir, "covers"),
		DownloadsDir:         filepath.Join(dir, "dl"),
	})
	a := &app.App{Queue: m, Cfg: config.New(dir), Log: applog.Nop()}
	p := New(a)
	for _, fn := range setup {
		fn(p)
	}
	h := &harness{t: t, dir: dir, m: m, app: a, p: p}
	t.Cleanup(func() { _ = m.Close() })
	tt := ui.NewTester(func() { p.View() }, 881, 640)
	// Registered after the test's own cleanup would run it after tt.Close:
	// the view cleanup must have unsubscribed and marked the page detached.
	t.Cleanup(func() {
		p.mu.Lock()
		attached, detached, pending, unsub := p.attached, p.detached, p.pending, p.unsub
		p.mu.Unlock()
		if attached != nil || !detached || pending || unsub != nil {
			t.Errorf("after Tester.Close: attached=%v detached=%v pending=%v unsubNil=%v", attached != nil, detached, pending, unsub == nil)
		}
	})
	t.Cleanup(tt.Close)
	h.tt = tt
	return h
}

// waitFor polls for up to ten seconds. The real queue goroutines need real
// time; tt.Advance drains the posted UI callbacks and re-lays out the frame.
// Ten seconds leaves headroom for cold/slow CI runners where cover decoding can
// take longer than the old three-second limit.
const waitForTimeout = 10 * time.Second

func (h *harness) waitFor(what string, cond func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(waitForTimeout)
	for {
		h.tt.Advance(20 * time.Millisecond)
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("timeout after %s waiting for %s; texts=%q", waitForTimeout, what, h.tt.Texts())
		}
		time.Sleep(10 * time.Millisecond)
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

func (h *harness) waitStatus(id string, status queue.TaskStatus) {
	h.t.Helper()
	h.waitFor("status "+string(status), func() bool {
		snap, ok := h.m.Get(id)
		return ok && snap.Status == status
	})
}

func (h *harness) click(label string) {
	h.t.Helper()
	if err := h.tt.Click(label); err != nil {
		h.t.Fatalf("click %q: %v; texts=%q", label, err, h.tt.Texts())
	}
}

func absF32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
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

func TestEmptyStates(t *testing.T) {
	h := newHarness(t)
	if !h.tt.HasText("任务队列") {
		t.Errorf("missing page heading; texts=%q", h.tt.Texts())
	}
	if !h.tt.HasText("暂无进行中的任务") {
		t.Errorf("missing active empty state; texts=%q", h.tt.Texts())
	}
	if h.tt.HasText("暂无已完成的任务") {
		t.Errorf("completed empty state should be hidden on the active tab")
	}
	if !h.tt.HasText("进行中") || !h.tt.HasText("已完成") {
		t.Errorf("missing tabs; texts=%q", h.tt.Texts())
	}

	h.click("已完成")
	if !h.tt.HasText("暂无已完成的任务") {
		t.Errorf("missing completed empty state; texts=%q", h.tt.Texts())
	}
	if h.tt.HasText("暂无进行中的任务") {
		t.Errorf("active pane should be hidden on the completed tab")
	}

	h.click("进行中")
	if !h.tt.HasText("暂无进行中的任务") {
		t.Errorf("clicking 进行中 should show the active pane")
	}
	h.checkClean()
}

func TestActiveLifecyclePauseResumeCancel(t *testing.T) {
	h := newHarness(t)
	var opened []string
	h.app.Hooks.OpenFolder = func(path string) error {
		opened = append(opened, path)
		return nil
	}

	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	var once sync.Once
	closeRelease := func() { once.Do(func() { close(release) }) }
	t.Cleanup(func() {
		closeRelease()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Errorf("executor did not finish after cancel")
		}
	})

	outDir := filepath.Join(h.dir, "dl")
	snap, err := h.m.AddTask(queue.TaskSpec{
		TaskType:  queue.TaskTypeYTDLP,
		Title:     "测试下载任务",
		OutputDir: outDir,
		Executor: func(ctx *queue.TaskContext) error {
			close(started)
			select {
			case <-ctx.Done():
			case <-release:
			}
			close(done)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	h.waitText("测试下载任务")
	h.waitText("下载中")
	select {
	case <-started:
	default:
		t.Fatal("executor should have started")
	}
	for _, want := range []string{"暂停", "取消", "打开文件夹", "输出目录", outDir} {
		if !h.tt.HasText(want) {
			t.Errorf("running card missing %q; texts=%q", want, h.tt.Texts())
		}
	}
	h.checkClean()

	h.click("暂停")
	h.waitStatus(snap.TaskID, queue.TaskStatusPaused)
	h.waitText("已暂停")
	h.waitText("继续")
	if h.tt.HasExactText("暂停") {
		t.Errorf("paused card should not offer 暂停")
	}

	h.click("继续")
	h.waitStatus(snap.TaskID, queue.TaskStatusRunning)
	h.waitText("下载中")
	h.waitText("暂停")
	if h.tt.HasText("继续") {
		t.Errorf("running card should not offer 继续")
	}

	h.click("打开文件夹")
	if len(opened) != 1 || opened[0] != outDir {
		t.Errorf("OpenFolder got %q, want [%q]", opened, outDir)
	}

	h.click("取消")
	h.waitFor("task removed from queue", func() bool {
		_, ok := h.m.Get(snap.TaskID)
		return !ok
	})
	h.waitNoText("测试下载任务")
	h.waitText("暂无进行中的任务")
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("executor did not finish after cancel (ctx.Done was not observed)")
	}
	if len(h.m.Active()) != 0 {
		t.Errorf("active tasks remain: %v", h.m.Active())
	}
	h.checkClean()
}

func solidCoverJPEG(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 480, 270))
	for y := 0; y < 270; y++ {
		for x := 0; x < 480; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// framedCoverPNG marks the four edges with a colored border so a rendered
// cover can be checked for cropping (all four edges must remain visible).
func framedCoverPNG(t *testing.T, w, h int, edge, center color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	border := min(w, h) / 10
	if border < 4 {
		border = 4
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := center
			if x < border || y < border || x >= w-border || y >= h-border {
				c = edge
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestActiveCoverGeometryMatchesSniffPage verifies the active card uses the
// sniff page rule: keep the 270x152 placeholder, then tighten the wrapper to
// the largest rectangle matching the picture's own aspect ratio.
func TestActiveCoverGeometryMatchesSniffPage(t *testing.T) {
	if w, h := activeCoverGeometryFor(nil); absF32(w-270) > 0.01 || absF32(h-152) > 0.01 {
		t.Errorf("placeholder geometry = %.2fx%.2f, want 270x152", w, h)
	}
	cases := []struct {
		name string
		w, h int
	}{
		{"16:9", 480, 270},
		{"4:3", 320, 240},
		{"square", 200, 200},
		{"portrait", 180, 320},
		{"wide", 630, 270},
	}
	for _, tc := range cases {
		bmp, err := ui.DecodeBitmap(framedCoverPNG(t, tc.w, tc.h, color.RGBA{R: 220, G: 30, B: 40, A: 255}, color.RGBA{R: 40, G: 80, B: 200, A: 255}))
		if err != nil {
			t.Fatal(err)
		}
		w, h := activeCoverGeometryFor(bmp)
		bmp.ReleasePixels()
		ratio := float32(tc.w) / float32(tc.h)
		wantW, wantH := float32(270), float32(152)
		if ratio >= 270.0/152.0 {
			wantH = 270.0 / ratio
		} else {
			wantW = 152.0 * ratio
		}
		if absF32(w-wantW) > 0.05 || absF32(h-wantH) > 0.05 {
			t.Errorf("%s geometry = %.2fx%.2f, want %.2fx%.2f", tc.name, w, h, wantW, wantH)
		}
		if w > 270.05 || h > 152.05 {
			t.Errorf("%s geometry %.2fx%.2f exceeds the 270x152 slot", tc.name, w, h)
		}
		if absF32(w/h-ratio) > 0.01 {
			t.Errorf("%s aspect = %.4f, want %.4f", tc.name, w/h, ratio)
		}
		if absF32(w-270) > 0.05 && absF32(h-152) > 0.05 {
			t.Errorf("%s geometry %.2fx%.2f should fill one slot dimension (tight fit)", tc.name, w, h)
		}
	}
}

// TestActiveCardCoverAndNoAccentBar locks the active-card refresh: information
// on the left, a fully visible rounded cover on the right, and no accent bar
// in the left gutter. The cover uses the same thumbnail state as completed.
func TestActiveCardCoverAndNoAccentBar(t *testing.T) {
	h := newMenuStyleHarness(t, false)
	h.tt.Resize(1131, 760)
	const title = "进行中封面"
	coverBytes := solidCoverJPEG(t, color.RGBA{R: 32, G: 86, B: 170, A: 255})
	outDir := filepath.Join(h.dir, "dl")
	snap, err := h.m.AddTask(queue.TaskSpec{
		TaskType:  queue.TaskTypeYTDLP,
		Title:     title,
		OutputDir: outDir,
		Metadata:  map[string]any{"cover_data": coverBytes},
		Executor: func(ctx *queue.TaskContext) error {
			ctx.SetProgressDetails(queue.Progress{
				Percent: 61, Speed: "10.20MiB/s", ETA: "00:03", Size: "83.79MiB", HasPercent: true, HasSpeed: true,
			})
			<-ctx.Done()
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.waitText(title)
	h.waitText("下载中")
	h.waitText("61%")
	h.waitFor("active cover decoded from cover_data", func() bool {
		_, ok := h.tt.Find("任务封面 " + title)
		return ok
	})

	area, ok := h.tt.Find("任务封面区域 " + title)
	if !ok {
		t.Fatalf("active cover region missing; texts=%q", h.tt.Texts())
	}
	pic, ok := h.tt.Find("任务封面 " + title)
	if !ok {
		t.Fatalf("active cover image missing; texts=%q", h.tt.Texts())
	}
	const wantCoverH = 270.0 * 9.0 / 16.0
	if absF32(area.W-270) > 0.8 || absF32(area.H-wantCoverH) > 0.8 {
		t.Errorf("active 16:9 cover region = %.2fx%.2f, want 270x%.3f", area.W, area.H, wantCoverH)
	}
	if absF32(pic.X-area.X) > 0.8 || absF32(pic.Y-area.Y) > 0.8 || absF32(pic.W-area.W) > 0.8 || absF32(pic.H-area.H) > 0.8 {
		t.Errorf("active cover image should equal the aspect-matched wrapper: picture=%+v wrapper=%+v", pic, area)
	}
	titleRect, ok := h.tt.Find(title)
	if !ok {
		t.Fatalf("active title missing")
	}
	if titleRect.X >= area.X || titleRect.X+titleRect.W > area.X+1 {
		t.Errorf("title must stay in the left info column: title=%+v cover=%+v", titleRect, area)
	}
	pauseRect, _ := h.tt.Find("暂停")
	if area.Y < titleRect.Y || area.Y > pauseRect.Y {
		t.Errorf("cover should align within the card's information block: title=%+v cover=%+v footer=%+v", titleRect, area, pauseRect)
	}
	for _, label := range []string{"下载中", "61%", "暂停", "取消", "打开文件夹"} {
		r, found := h.tt.Find(label)
		if !found {
			t.Fatalf("active info control %q missing; texts=%q", label, h.tt.Texts())
		}
		if r.X+r.W > area.X {
			t.Errorf("active info control %q must not overlap the right-side cover: control=%+v cover=%+v", label, r, area)
		}
	}

	// The removed accent bar occupied the gutter directly left of the title
	// (4 DIP wide, spanning the row). Sample that whole strip instead of
	// depending on a private node key so the regression guards the visual.
	frame := h.tt.Image()
	accent := kit.LightTheme().Accent
	wantAccent := color.RGBA{R: accent.R, G: accent.G, B: accent.B, A: 255}
	barPixels := 0
	for y := int(titleRect.Y) - 8; y < int(pauseRect.Y+pauseRect.H)+8; y++ {
		for x := int(titleRect.X) - 20; x < int(titleRect.X)-2; x++ {
			if x < 0 || y < 0 || x >= frame.Bounds().Dx() || y >= frame.Bounds().Dy() {
				continue
			}
			if frame.RGBAAt(x, y) == wantAccent {
				barPixels++
			}
		}
	}
	if barPixels > 0 {
		t.Errorf("active card left gutter still contains %d accent pixels; the vertical status bar must be removed", barPixels)
	}

	// A 16:9 cover keeps its 270 DIP width at the app's narrow desktop width
	// (which leaves ~720 DIP for page content), and the info column wraps.
	h.tt.Resize(720, 760)
	h.tt.Frame()
	narrow, ok := h.tt.Find("任务封面区域 " + title)
	if !ok || absF32(narrow.W-270) > 0.8 || absF32(narrow.H-wantCoverH) > 0.8 {
		t.Errorf("narrow active 16:9 cover = %+v ok=%v, want 270x%.3f", narrow, ok, wantCoverH)
	}
	narrowTitle, _ := h.tt.Find(title)
	if narrowTitle.X >= narrow.X || narrowTitle.X+narrowTitle.W > narrow.X+1 {
		t.Errorf("narrow layout overlaps title and cover: title=%+v cover=%+v", narrowTitle, narrow)
	}

	h.click("取消")
	h.waitNoText(title)
	h.waitFor("cancelled active thumbnail pruned", func() bool {
		_, state := h.p.thumbState[snap.TaskID]
		_, bitmap := h.p.thumbSig.Peek()[snap.TaskID]
		return !state && !bitmap
	})
	h.checkClean()
}

// TestActiveCoverShowsWholePictureByAspect renders 16:9, 4:3, square,
// portrait and ultra-wide bordered covers. The rendered wrapper must match
// the picture's aspect (the sniff page rule), and all four colored edges plus
// the center must remain visible with no Cover-style crop or letterboxing.
func TestActiveCoverShowsWholePictureByAspect(t *testing.T) {
	edge := color.RGBA{R: 232, G: 74, B: 82, A: 255}
	center := color.RGBA{R: 38, G: 104, B: 190, A: 255}
	cases := []struct {
		name string
		w, h int
	}{
		{"16:9", 480, 270},
		{"4:3", 320, 240},
		{"square", 200, 200},
		{"portrait", 180, 320},
		{"wide", 630, 270},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.tt.Resize(1131, 760)
			title := "比例封面 " + tc.name
			snap, err := h.m.AddTask(queue.TaskSpec{
				TaskType: queue.TaskTypeFFMPEG,
				Title:    title,
				Metadata: map[string]any{"cover_data": framedCoverPNG(t, tc.w, tc.h, edge, center)},
				Executor: func(ctx *queue.TaskContext) error {
					<-ctx.Done()
					return nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			h.waitText(title)
			h.waitFor("aspect cover decoded", func() bool {
				_, ok := h.tt.Find("任务封面 " + title)
				return ok
			})
			area, ok := h.tt.Find("任务封面区域 " + title)
			if !ok {
				t.Fatalf("aspect cover wrapper missing")
			}
			pic, ok := h.tt.Find("任务封面 " + title)
			if !ok {
				t.Fatalf("aspect cover picture missing")
			}
			ratio := float32(tc.w) / float32(tc.h)
			wantW, wantH := float32(270), float32(152)
			if ratio >= 270.0/152.0 {
				wantH = 270.0 / ratio
			} else {
				wantW = 152.0 * ratio
			}
			if absF32(area.W-wantW) > 0.8 || absF32(area.H-wantH) > 0.8 {
				t.Errorf("%s wrapper = %.2fx%.2f, want %.2fx%.2f", tc.name, area.W, area.H, wantW, wantH)
			}
			if area.W > 270.8 || area.H > 152.8 {
				t.Errorf("%s wrapper %.2fx%.2f exceeds 270x152 slot", tc.name, area.W, area.H)
			}
			if absF32(pic.X-area.X) > 0.8 || absF32(pic.Y-area.Y) > 0.8 || absF32(pic.W-area.W) > 0.8 || absF32(pic.H-area.H) > 0.8 {
				t.Errorf("%s picture must coincide with its aspect-matched wrapper: picture=%+v wrapper=%+v", tc.name, pic, area)
			}

			frame := h.tt.Image()
			x0, y0 := int(math.Round(float64(area.X))), int(math.Round(float64(area.Y)))
			w0, h0 := int(math.Round(float64(area.W))), int(math.Round(float64(area.H)))
			mx, my := x0+w0/2, y0+h0/2
			for label, pt := range map[string]image.Point{
				"left":   image.Pt(x0+4, my),
				"right":  image.Pt(x0+w0-5, my),
				"top":    image.Pt(mx, y0+4),
				"bottom": image.Pt(mx, y0+h0-5),
			} {
				if got := frame.RGBAAt(pt.X, pt.Y); got != edge {
					t.Errorf("%s %s edge at %v = %v, want %v (cover cropped?)", tc.name, label, pt, got, edge)
				}
			}
			if got := frame.RGBAAt(mx, my); got != center {
				t.Errorf("%s center at (%d,%d) = %v, want %v", tc.name, mx, my, got, center)
			}

			h.click("取消")
			h.waitNoText(title)
			h.waitFor("aspect thumbnail pruned", func() bool {
				_, state := h.p.thumbState[snap.TaskID]
				return !state
			})
			h.checkClean()
		})
	}
}

// TestActiveCoverPlaceholderLateURLAndCancel covers the no-source gray
// placeholder, a late cover_url arriving on an active task, and pruning the
// decoded bitmap after cancellation (so removed cards cannot retain memory).
func TestActiveCoverPlaceholderLateURLAndCancel(t *testing.T) {
	h := newHarness(t)
	const title = "等待迟到封面的任务"
	coverBytes := solidCoverJPEG(t, color.RGBA{R: 184, G: 82, B: 42, A: 255})
	var mu sync.Mutex
	var downloads []string
	h.p.downloadCoverFn = func(ctx context.Context, rawURL string) ([]byte, error) {
		mu.Lock()
		downloads = append(downloads, rawURL)
		mu.Unlock()
		return append([]byte(nil), coverBytes...), nil
	}
	snap, err := h.m.AddTask(queue.TaskSpec{
		TaskType: queue.TaskTypeYTDLP,
		Title:    title,
		Executor: func(ctx *queue.TaskContext) error {
			<-ctx.Done()
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.waitText(title)
	h.waitFor("source-less active cover settles to placeholder", func() bool {
		return h.p.thumbState[snap.TaskID] == "failed"
	})
	if _, ok := h.tt.Find("任务封面 " + title); ok {
		t.Errorf("source-less active task must not show a cover image")
	}
	area, ok := h.tt.Find("任务封面区域 " + title)
	if !ok || absF32(area.W-270) > 0.8 || absF32(area.H-152) > 0.8 {
		t.Errorf("active placeholder cover slot = %+v ok=%v, want 270x152", area, ok)
	}

	if !h.m.UpdateCoverURL(snap.TaskID, "https://example.invalid/active-late.jpg") {
		t.Fatalf("UpdateCoverURL did not apply to active task")
	}
	h.waitFor("late active cover decoded", func() bool {
		_, ok := h.tt.Find("任务封面 " + title)
		return ok
	})
	mu.Lock()
	gotDownloads := append([]string(nil), downloads...)
	mu.Unlock()
	if len(gotDownloads) != 1 || gotDownloads[0] != "https://example.invalid/active-late.jpg" {
		t.Errorf("active late cover downloads=%v, want exactly the late URL", gotDownloads)
	}

	h.click("取消")
	h.waitNoText(title)
	h.waitFor("cancelled active thumbnail pruned", func() bool {
		_, state := h.p.thumbState[snap.TaskID]
		_, url := h.p.thumbURL[snap.TaskID]
		_, bitmap := h.p.thumbSig.Peek()[snap.TaskID]
		return !state && !url && !bitmap
	})
	h.checkClean()
}

// TestActiveCoverSurvivesCompletion verifies that the active card and the
// completed tile share one decoded bitmap rather than loading the cover twice.
func TestActiveCoverSurvivesCompletion(t *testing.T) {
	h := newHarness(t)
	const title = "完成后沿用封面"
	coverBytes := solidCoverJPEG(t, color.RGBA{R: 40, G: 132, B: 94, A: 255})
	release := make(chan struct{})
	snap, err := h.m.AddTask(queue.TaskSpec{
		TaskType: queue.TaskTypeFFMPEG,
		Title:    title,
		Metadata: map[string]any{"cover_data": coverBytes},
		Executor: func(*queue.TaskContext) error {
			<-release
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.waitText(title)
	h.waitFor("active cover decoded before completion", func() bool {
		_, ok := h.tt.Find("任务封面 " + title)
		return ok
	})
	before := h.p.thumbnail(snap.TaskID)
	if before == nil {
		t.Fatal("active thumbnail bitmap missing before completion")
	}
	close(release)
	h.waitStatus(snap.TaskID, queue.TaskStatusCompleted)
	h.waitNoText(title)
	h.click("已完成")
	h.waitText(title)
	if _, ok := h.tt.Find("任务封面 " + title); !ok {
		t.Errorf("completed tile did not reuse the active card's cover; texts=%q", h.tt.Texts())
	}
	if after := h.p.thumbnail(snap.TaskID); after == nil || after != before {
		t.Errorf("completion should keep the same decoded bitmap: before=%p after=%p", before, after)
	}
	if h.p.thumbState[snap.TaskID] != "loaded" {
		t.Errorf("thumbnail state after completion = %q, want loaded", h.p.thumbState[snap.TaskID])
	}
	h.checkClean()
}

func TestFailedTaskShowsErrorAndRemove(t *testing.T) {
	h := newHarness(t)
	longErr := "下载失败：" + strings.Repeat("网络连接中断；", 40)
	snap, err := h.m.AddTask(queue.TaskSpec{
		TaskType: queue.TaskTypeFFMPEG,
		Title:    "失败的任务",
		Executor: func(ctx *queue.TaskContext) error {
			return errors.New(longErr)
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	h.waitText("失败的任务")
	h.waitStatus(snap.TaskID, queue.TaskStatusFailed)
	h.waitText("失败")
	h.waitText(longErr)
	for _, want := range []string{"移除", "取消"} {
		if !h.tt.HasText(want) {
			t.Errorf("failed card missing %q; texts=%q", want, h.tt.Texts())
		}
	}
	if h.tt.HasExactText("暂停") || h.tt.HasExactText("继续") {
		t.Errorf("failed card must not offer pause/resume/retry")
	}
	h.checkClean()

	h.click("移除")
	h.waitNoText("失败的任务")
	h.waitText("暂无进行中的任务")
	if _, ok := h.m.Get(snap.TaskID); ok {
		t.Errorf("failed task still in queue after 移除")
	}
	if len(h.m.Active()) != 0 {
		t.Errorf("active tasks remain: %v", h.m.Active())
	}
	h.checkClean()
}

func TestCompletedTaskPersistRemoveKeepsFile(t *testing.T) {
	h := newHarness(t)
	var opened string
	var openedFile string
	h.app.Hooks.OpenFolder = func(path string) error {
		opened = path
		return nil
	}
	h.app.Hooks.OpenFile = func(path string) error {
		openedFile = path
		return nil
	}
	outDir := filepath.Join(h.dir, "dl")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	outFile := filepath.Join(outDir, "成片.mp4")
	snap, err := h.m.AddTask(queue.TaskSpec{
		TaskType:  queue.TaskTypeFFMPEG,
		Title:     "完成任务",
		OutputDir: outDir,
		Executor: func(ctx *queue.TaskContext) error {
			if err := os.WriteFile(outFile, []byte("video-data"), 0o644); err != nil {
				return err
			}
			ctx.SetOutputs([]string{outFile})
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	h.waitStatus(snap.TaskID, queue.TaskStatusCompleted)
	h.waitNoText("完成任务")
	h.waitText("暂无进行中的任务")

	h.click("已完成")
	h.waitText("完成任务")
	// The polished legacy tile shows only the cover, title and metadata;
	// type labels, paths, status badges and footer buttons are gone.
	for _, want := range []string{"任务操作 完成任务", "完成任务"} {
		if !h.tt.HasExactText(want) {
			t.Errorf("completed card missing %q; texts=%q", want, h.tt.Texts())
		}
	}
	for _, gone := range []string{outFile, "类型", "ffmpeg", "输出路径", "移除记录", "打开文件夹", "已完成任务"} {
		if h.tt.HasExactText(gone) {
			t.Errorf("completed card should not show %q; texts=%q", gone, h.tt.Texts())
		}
	}

	completedFile := filepath.Join(h.dir, "completed_tasks.json")
	data, err := os.ReadFile(completedFile)
	if err != nil {
		t.Fatalf("completed_tasks.json not written: %v", err)
	}
	var records []map[string]any
	if err := json.Unmarshal(data, &records); err != nil {
		t.Fatalf("completed_tasks.json invalid: %v", err)
	}
	if len(records) != 1 || records[0]["task_id"] != snap.TaskID || records[0]["title"] != "完成任务" {
		t.Errorf("unexpected completed_tasks.json: %s", data)
	}

	// Clicking the cover opens the legacy command bar.
	h.click("任务操作 完成任务")
	h.waitText("打开文件")
	h.waitText("打开文件夹")
	h.waitText("删除文件")
	h.click("打开文件")
	if openedFile != outFile {
		t.Errorf("OpenFile got %q, want %q", openedFile, outFile)
	}
	h.waitFor("command bar closed after open file", func() bool { return !h.tt.HasText("删除文件") })

	h.click("任务操作 完成任务")
	h.click("打开文件夹")
	if opened != outDir {
		t.Errorf("OpenFolder got %q, want %q", opened, outDir)
	}
	h.waitFor("command bar closed after open folder", func() bool { return !h.tt.HasText("删除文件") })

	// Delete file asks first; "同时删除本地文件" starts unchecked, and 取消
	// keeps both the record and the file.
	h.click("任务操作 完成任务")
	h.click("删除文件")
	h.waitText("确定要删除吗？")
	if h.tt.Checked("同时删除本地文件") {
		t.Errorf("同时删除本地文件 must start unchecked")
	}
	h.click("取消")
	h.waitFor("delete confirmation dismissed", func() bool { return !h.tt.HasText("确定要删除吗？") })
	if len(h.m.Completed()) != 1 {
		t.Fatalf("取消 removed the completed record: %v", h.m.Completed())
	}
	if _, err := os.Stat(outFile); err != nil {
		t.Errorf("取消 removed the output file: %v", err)
	}

	// Confirming with the checkbox still unchecked removes only the record.
	h.click("任务操作 完成任务")
	h.click("删除文件")
	h.waitText("确定要删除吗？")
	h.click("确定删除")
	h.waitNoText("完成任务")
	h.waitText("暂无已完成的任务")
	if len(h.m.Completed()) != 0 {
		t.Errorf("completed record still present: %v", h.m.Completed())
	}
	if _, err := os.Stat(outFile); err != nil {
		t.Errorf("removing the record must not delete the output file: %v", err)
	}
	after, err := os.ReadFile(completedFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(after), snap.TaskID) || strings.Contains(string(after), "完成任务") {
		t.Errorf("completed_tasks.json still has the removed record: %s", after)
	}
	h.checkClean()
}

func TestLoadedFixtureEnteredShowsNewestFirst(t *testing.T) {
	dir := t.TempDir()
	dl := filepath.Join(dir, "dl")
	completedFile := filepath.Join(dir, "completed_tasks.json")
	fixture := fmt.Sprintf(`[
  {
    "task_id": "11111111",
    "task_type": "ytdlp",
    "title": "较早完成",
    "output_path": %q,
    "metadata": {"out_dir": %q, "channel": "频道A", "duration": 217}
  },
  {
    "task_id": "22222222",
    "task_type": "gif",
    "title": "最新完成",
    "output_path": %q,
    "metadata": {"out_dir": %q}
  }
]
`, filepath.Join(dl, "old.mp4"), dl, filepath.Join(dl, "new.gif"), dl)
	if err := os.WriteFile(completedFile, []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}

	h := newHarnessAt(t, dir)
	if !h.tt.HasText("暂无进行中的任务") {
		t.Fatalf("active tab should start empty; texts=%q", h.tt.Texts())
	}

	// Entered switches to completed only when active is empty and completed
	// is not; the fixture records must have been loaded by NewManager.
	h.p.Entered()
	h.waitText("最新完成")
	h.waitText("较早完成")
	if h.tt.HasText("暂无进行中的任务") {
		t.Errorf("Entered should switch to the completed tab")
	}
	texts := h.tt.Texts()
	newest, oldest := -1, -1
	for i, s := range texts {
		if s == "最新完成" && newest < 0 {
			newest = i
		}
		if s == "较早完成" && oldest < 0 {
			oldest = i
		}
	}
	if newest < 0 || oldest < 0 || newest > oldest {
		t.Errorf("completed cards should be newest first: newest=%d oldest=%d texts=%q", newest, oldest, texts)
	}
	if h.tt.HasText(filepath.Join(dl, "new.gif")) || h.tt.HasText(filepath.Join(dl, "old.mp4")) {
		t.Errorf("completed thumbnail tiles must not show output paths; texts=%q", h.tt.Texts())
	}
	for _, gone := range []string{"类型", "输出路径", "移除记录", "ytdlp", "ffmpeg"} {
		if h.tt.HasExactText(gone) {
			t.Errorf("completed thumbnail tile must not show %q", gone)
		}
	}
	// Metadata line: legacy 4-space gap and HH:MM:SS duration.
	if !h.tt.HasExactText("频道: 频道A    时长: 00:03:37") {
		t.Errorf("legacy metadata line missing; texts=%q", h.tt.Texts())
	}
	newestCover, ok1 := h.tt.Find("任务操作 最新完成")
	oldestCover, ok2 := h.tt.Find("任务操作 较早完成")
	if !ok1 || !ok2 {
		t.Fatalf("completed cover anchors missing: newest=%v oldest=%v", ok1, ok2)
	}
	if newestCover.X >= oldestCover.X || absF32(newestCover.Y-oldestCover.Y) > 1 {
		t.Errorf("newest record should be the leftmost tile on the first row: newest=%+v oldest=%+v", newestCover, oldestCover)
	}

	// Refresh republishes the current snapshot without losing the view.
	h.p.Refresh()
	h.tt.Advance(20 * time.Millisecond)
	if !h.tt.HasText("最新完成") {
		t.Errorf("Refresh lost the completed cards")
	}
	h.checkClean()
}

func TestCompletedThumbnails(t *testing.T) {
	dir := t.TempDir()
	covers := filepath.Join(dir, "covers")
	if err := os.MkdirAll(covers, 0o755); err != nil {
		t.Fatal(err)
	}
	var jpg bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 16, 9))
	for y := 0; y < 9; y++ {
		for x := 0; x < 16; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 20, G: 140, B: 120, A: 255})
		}
	}
	if err := jpeg.Encode(&jpg, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(covers, "aaaaaaaa.jpg"), jpg.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(covers, "bbbbbbbb.jpg"), []byte("not a jpeg at all"), 0o644); err != nil {
		t.Fatal(err)
	}
	fixture := `[
  {"task_id":"aaaaaaaa","task_type":"ytdlp","title":"有封面任务","output_path":"/tmp/a.mp4","metadata":{}},
  {"task_id":"bbbbbbbb","task_type":"ffmpeg","title":"坏封面任务","output_path":"/tmp/b.mp4","metadata":{}},
  {"task_id":"cccccccc","task_type":"gif","title":"无封面任务","output_path":"/tmp/c.gif","metadata":{}}
]
`
	if err := os.WriteFile(filepath.Join(dir, "completed_tasks.json"), []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}

	h := newHarnessAt(t, dir)
	h.click("已完成")
	h.waitText("有封面任务")
	h.waitText("坏封面任务")
	h.waitText("无封面任务")

	h.waitFor("valid cover decoded and shown", func() bool {
		_, ok := h.tt.Find("任务封面 有封面任务")
		return ok
	})
	h.waitFor("corrupt cover marked failed", func() bool {
		return h.p.thumbState["bbbbbbbb"] == "failed"
	})
	if _, ok := h.tt.Find("任务操作 有封面任务"); !ok {
		t.Errorf("completed tile lost its clickable cover anchor")
	}
	h.tt.Advance(20 * time.Millisecond)
	if _, ok := h.tt.Find("任务封面 坏封面任务"); ok {
		t.Errorf("undecodable cover must not be shown")
	}
	if _, ok := h.tt.Find("任务封面 无封面任务"); ok {
		t.Errorf("missing cover must not be shown")
	}
	// The other two cards are still intact after the failed decode.
	if !h.tt.HasText("坏封面任务") || !h.tt.HasText("无封面任务") {
		t.Errorf("cards disappeared after a bad cover")
	}
	h.checkClean()
}

// TestCompletedThumbnailSourcesAndLateCover covers the legacy cover loading
// fallback chain on completed tiles (cache -> input_img -> input_video frame
// extraction/cache -> cover_url download) and the late cover_url retry.
func TestCompletedThumbnailSourcesAndLateCover(t *testing.T) {
	dir := t.TempDir()
	dl := filepath.Join(dir, "dl")
	covers := filepath.Join(dir, "covers")
	if err := os.MkdirAll(dl, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(covers, 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 16, 9))
	for y := 0; y < 9; y++ {
		for x := 0; x < 16; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 180, G: 70, B: 40, A: 255})
		}
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, img, nil); err != nil {
		t.Fatal(err)
	}
	coverBytes := jpg.Bytes()
	if err := os.WriteFile(filepath.Join(covers, "eeeeee01.jpg"), coverBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	inputImg := filepath.Join(dl, "input-img.jpg")
	if err := os.WriteFile(inputImg, coverBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	inputVideo := filepath.Join(dl, "input-video.mp4")
	if err := os.WriteFile(inputVideo, []byte("placeholder video for frame hook"), 0o644); err != nil {
		t.Fatal(err)
	}
	records := []map[string]any{
		{"task_id": "eeeeee01", "task_type": "ytdlp", "title": "缓存封面", "output_path": filepath.Join(dl, "1.mp4"), "metadata": map[string]any{"out_dir": dl, "cover_url": "https://example.invalid/cached.jpg"}},
		{"task_id": "eeeeee02", "task_type": "ffmpeg", "title": "输入图片", "output_path": filepath.Join(dl, "2.mkv"), "metadata": map[string]any{"out_dir": dl, "input_img": inputImg}},
		{"task_id": "eeeeee03", "task_type": "ffmpeg", "title": "视频抽帧", "output_path": filepath.Join(dl, "3.mkv"), "metadata": map[string]any{"out_dir": dl, "input_video": inputVideo}},
		{"task_id": "eeeeee04", "task_type": "gif", "title": "远程封面", "output_path": filepath.Join(dl, "4.gif"), "metadata": map[string]any{"out_dir": dl, "cover_url": "https://example.invalid/download.jpg"}},
		{"task_id": "eeeeee05", "task_type": "ytdlp", "title": "无封面记录", "output_path": filepath.Join(dl, "5.mp4"), "metadata": map[string]any{"out_dir": dl}},
	}
	body, err := json.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "completed_tasks.json"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var extractCalls, downloadCalls []string
	h := newHarnessAt(t, dir, func(p *Page) {
		p.extractFrameFn = func(videoPath string) ([]byte, error) {
			mu.Lock()
			extractCalls = append(extractCalls, videoPath)
			mu.Unlock()
			return append([]byte(nil), coverBytes...), nil
		}
		p.downloadCoverFn = func(ctx context.Context, rawURL string) ([]byte, error) {
			mu.Lock()
			downloadCalls = append(downloadCalls, rawURL)
			mu.Unlock()
			return append([]byte(nil), coverBytes...), nil
		}
	})
	h.p.Entered()
	for _, title := range []string{"缓存封面", "输入图片", "视频抽帧", "远程封面"} {
		h.waitFor("cover shown for "+title, func() bool {
			_, ok := h.tt.Find("任务封面 " + title)
			return ok
		})
	}
	h.waitFor("source-less tile marked failed", func() bool {
		// Runs after the four source tiles above; ensure ordering for sources.
		return h.p.thumbState["eeeeee05"] == "failed"
	})
	if _, ok := h.tt.Find("任务封面 无封面记录"); ok {
		t.Errorf("source-less completed tile must show the legacy glyph placeholder, not an image")
	}
	if r, ok := h.tt.Find("任务操作 无封面记录"); !ok || r.W < 238 || r.H < 140 {
		t.Errorf("placeholder tile cover box missing or wrong size: %+v ok=%v", r, ok)
	}
	mu.Lock()
	gotExtract := append([]string(nil), extractCalls...)
	gotDownload := append([]string(nil), downloadCalls...)
	mu.Unlock()
	if len(gotExtract) != 1 || gotExtract[0] != inputVideo {
		t.Errorf("input_video frame extraction calls=%v, want exactly [%s]", gotExtract, inputVideo)
	}
	if len(gotDownload) != 1 || gotDownload[0] != "https://example.invalid/download.jpg" {
		t.Errorf("cover_url download calls=%v, want only the URL without a local source", gotDownload)
	}
	// Only an extracted frame is written back to the covers cache.
	if b, err := os.ReadFile(filepath.Join(covers, "eeeeee03.jpg")); err != nil || !bytes.Equal(b, coverBytes) {
		t.Errorf("extracted frame was not cached to covers/<task_id>.jpg: err=%v bytes=%d", err, len(b))
	}
	for _, id := range []string{"eeeeee02", "eeeeee04"} {
		if _, err := os.Stat(filepath.Join(covers, id+".jpg")); !os.IsNotExist(err) {
			t.Errorf("non-frame source %s should not create a cover cache file; stat err=%v", id, err)
		}
	}

	// A cover_url arriving after the tile failed revives it via download.
	if !h.m.UpdateCoverURL("eeeeee05", "https://example.invalid/late.jpg") {
		t.Fatalf("UpdateCoverURL did not apply to completed record")
	}
	h.waitFor("late cover_url loads tile", func() bool {
		_, ok := h.tt.Find("任务封面 无封面记录")
		return ok
	})
	mu.Lock()
	gotDownload = append([]string(nil), downloadCalls...)
	mu.Unlock()
	if len(gotDownload) != 2 || gotDownload[1] != "https://example.invalid/late.jpg" {
		t.Errorf("late cover_url was not downloaded: calls=%v", gotDownload)
	}
	h.checkClean()
}

// TestCompletedGridMatchesLegacyLook locks the completed tab to the legacy
// CompletedThumbnailCard grid: flat cover + bold title + channel/duration
// caption, responsive 250..500 DIP columns with 16 DIP horizontal and 24 DIP
// vertical gaps, and covers at max(140, width * 9 / 16).
func TestCompletedGridMatchesLegacyLook(t *testing.T) {
	dir := t.TempDir()
	dl := filepath.Join(dir, "dl")
	if err := os.MkdirAll(dl, 0o755); err != nil {
		t.Fatal(err)
	}
	records := []map[string]any{
		{"task_id": "00000001", "task_type": "ytdlp", "title": "完成 1", "output_path": filepath.Join(dl, "1.mp4"), "metadata": map[string]any{"out_dir": dl, "channel": "频道一", "duration": 45}},
		{"task_id": "00000002", "task_type": "gif", "title": "完成 2", "output_path": filepath.Join(dl, "2.gif"), "metadata": map[string]any{"out_dir": dl, "duration": 3723}},
		{"task_id": "00000003", "task_type": "ffmpeg", "title": "完成 3", "output_path": filepath.Join(dl, "3.m4a"), "metadata": map[string]any{"out_dir": dl, "channel": "频道三", "duration": 65}},
		{"task_id": "00000004", "task_type": "ytdlp", "title": "完成 4", "output_path": filepath.Join(dl, "4.mp4"), "metadata": map[string]any{"out_dir": dl}},
		{"task_id": "00000005", "task_type": "ytdlp", "title": "完成 5", "output_path": filepath.Join(dl, "5.mp4"), "metadata": map[string]any{"out_dir": dl, "channel": "频道五", "duration": 217}},
	}
	body, err := json.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "completed_tasks.json"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	h := newHarnessAt(t, dir)
	h.tt.Resize(881, 900)
	h.p.Entered()
	h.waitText("完成 5")
	h.tt.Advance(20 * time.Millisecond)

	// Legacy meta: "频道: xxx    时长: HH:MM:SS", optional parts omitted.
	for _, want := range []string{
		"频道: 频道五    时长: 00:03:37",
		"频道: 频道三    时长: 00:01:05",
		"时长: 01:02:03",
		"频道: 频道一    时长: 00:00:45",
	} {
		if !h.tt.HasExactText(want) {
			t.Errorf("missing legacy metadata %q; texts=%q", want, h.tt.Texts())
		}
	}
	for _, gone := range []string{"类型", "输出路径", "移除记录", "打开文件夹", "已完成任务", "ytdlp", "ffmpeg", filepath.Join(dl, "5.mp4")} {
		if h.tt.HasExactText(gone) {
			t.Errorf("completed grid should not show %q; texts=%q", gone, h.tt.Texts())
		}
	}
	coverOf := func(title string) ui.Rect {
		t.Helper()
		r, ok := h.tt.Find("任务操作 " + title)
		if !ok {
			t.Fatalf("cover anchor for %q not found; texts=%q", title, h.tt.Texts())
		}
		return r
	}
	titleOf := func(title string) ui.Rect {
		t.Helper()
		r, ok := h.tt.Find(title)
		if !ok {
			t.Fatalf("title %q not found", title)
		}
		return r
	}
	checkCoverBox := func(title string, r ui.Rect) {
		t.Helper()
		if r.W < 238 || r.W > 488 {
			t.Errorf("%s cover width=%.2f, want card 250..500 minus 12 DIP padding", title, r.W)
		}
		wantH := r.W * 9 / 16
		if wantH < 140 {
			wantH = 140
		}
		if absF32(r.H-wantH) > 1.25 {
			t.Errorf("%s cover height=%.2f, want max(140, width*9/16)=%.2f", title, r.H, wantH)
		}
		titleRect := titleOf(title)
		if absF32(titleRect.X-r.X) > 1 {
			t.Errorf("%s title X=%.2f, want aligned with cover X=%.2f", title, titleRect.X, r.X)
		}
		if titleRect.Y < r.Y+r.H {
			t.Errorf("%s title Y=%.2f overlaps cover bottom %.2f", title, titleRect.Y, r.Y+r.H)
		}
		if h.tt.HasExactText("已完成 " + title) {
			t.Errorf("unexpected status badge on %s", title)
		}
	}

	// At 881 wide the grid fits 3 columns: newest 5,4,3 on row one; 2,1 on row two.
	c5, c4, c3 := coverOf("完成 5"), coverOf("完成 4"), coverOf("完成 3")
	c2, c1 := coverOf("完成 2"), coverOf("完成 1")
	for title, r := range map[string]ui.Rect{"完成 5": c5, "完成 4": c4, "完成 3": c3, "完成 2": c2, "完成 1": c1} {
		checkCoverBox(title, r)
	}
	if absF32(c5.Y-c4.Y) > 1 || absF32(c4.Y-c3.Y) > 1 {
		t.Errorf("first three newest tiles should share a row: %+v %+v %+v", c5, c4, c3)
	}
	// 16 DIP between grid tracks plus the tile's 6 DIP padding on each side.
	if absF32(c4.X-(c5.X+c5.W+28)) > 1 || absF32(c3.X-(c4.X+c4.W+28)) > 1 {
		t.Errorf("cover-to-cover column gap must be 28 DIP (16 tile gap + 2x6 padding): c5=%+v c4=%+v c3=%+v", c5, c4, c3)
	}
	if absF32(c4.W-c5.W) > 0.5 || absF32(c3.W-c5.W) > 0.5 {
		t.Errorf("same-row tiles should have equal adaptive width: %+v %+v %+v", c5, c4, c3)
	}
	if absF32(c2.X-c5.X) > 1 || absF32(c1.X-c2.X-28-c2.W) > 1 {
		t.Errorf("second row should wrap to the first column: c5=%+v c2=%+v c1=%+v", c5, c2, c1)
	}
	if c2.Y <= c5.Y+c5.H+24 {
		t.Errorf("row gap should include the 24 DIP vertical spacing: c5=%+v c2=%+v", c5, c2)
	}
	if absF32(c1.Y-c2.Y) > 1 {
		t.Errorf("cards 2 and 1 should share the second row: %+v %+v", c2, c1)
	}
	meta5, ok := h.tt.Find("频道: 频道五    时长: 00:03:37")
	if !ok {
		t.Fatalf("meta for 完成 5 not found")
	}
	t5 := titleOf("完成 5")
	if meta5.Y < t5.Y+t5.H || absF32(meta5.X-c5.X) > 1 {
		t.Errorf("meta should sit under the title at the tile's left edge: title=%+v meta=%+v cover=%+v", t5, meta5, c5)
	}

	// Narrow window: two columns, wider covers and aspect-driven height > 140.
	h.tt.Resize(720, 900)
	h.tt.Frame()
	h.tt.Advance(20 * time.Millisecond)
	n5, n4, n3 := coverOf("完成 5"), coverOf("完成 4"), coverOf("完成 3")
	for title, r := range map[string]ui.Rect{"完成 5": n5, "完成 4": n4, "完成 3": n3} {
		checkCoverBox(title, r)
	}
	if absF32(n5.Y-n4.Y) > 1 || absF32(n4.X-(n5.X+n5.W+28)) > 1 {
		t.Errorf("720 wide should show two columns: %+v %+v", n5, n4)
	}
	if absF32(n3.X-n5.X) > 1 || n3.Y <= n5.Y+n5.H {
		t.Errorf("third newest tile should wrap to row two at 720 wide: %+v %+v", n5, n3)
	}
	if n5.W <= c5.W || n5.H <= 140 {
		t.Errorf("narrow columns should widen with aspect-driven height: before=%+v narrow=%+v", c5, n5)
	}

	// Wide window: the shared PageContent caps the grid at 1000 DIP and
	// centers it with 24 DIP page insets, so the grid stays three columns
	// (newest 5,4,3 on row one; 2,1 on row two) instead of stretching
	// across the full 1440 DIP window.
	h.tt.Resize(1440, 900)
	h.tt.Frame()
	h.tt.Advance(20 * time.Millisecond)
	w5, w4, w3, w2, w1 := coverOf("完成 5"), coverOf("完成 4"), coverOf("完成 3"), coverOf("完成 2"), coverOf("完成 1")
	for title, r := range map[string]ui.Rect{"完成 5": w5, "完成 4": w4, "完成 3": w3, "完成 2": w2, "完成 1": w1} {
		checkCoverBox(title, r)
	}
	for _, r := range []ui.Rect{w4, w3} {
		if absF32(r.Y-w5.Y) > 1 {
			t.Errorf("1440 wide should keep the first three tiles on one row: %+v ... %+v", w5, r)
		}
	}
	if absF32(w2.Y-w5.Y) <= 1 || absF32(w1.Y-w2.Y) > 1 || absF32(w2.X-w5.X) > 1 || absF32(w1.X-w4.X) > 1 {
		t.Errorf("1440 wide should wrap tiles 2 and 1 to the second row: %+v %+v %+v %+v %+v", w5, w4, w3, w2, w1)
	}
	if absF32(w4.X-(w5.X+w5.W+28)) > 1 || absF32(w3.W-w5.W) > 0.5 {
		t.Errorf("1440 wide three-column gap/width wrong: %+v %+v %+v", w5, w4, w3)
	}
	// 1000 DIP content column centered in 1440: (1440-1000)/2 = 220; plus
	// the grid's 8 DIP padding and tile's 6 DIP padding puts the cover at 234.
	if absF32(w5.X-234) > 1 || absF32(w3.X+w3.W-(1440-234)) > 1 {
		t.Errorf("1440 wide content should stay centered at max 1000 DIP: left=%.2f right=%.2f", w5.X, w3.X+w3.W)
	}
	h.checkClean()
}

// TestCompletedDeleteCanDeleteDiskFileAndCoverCache exercises the legacy
// confirmation checkbox: checked confirmation removes the output file, the
// completed record and the cached cover.
func TestCompletedDeleteCanDeleteDiskFileAndCoverCache(t *testing.T) {
	h := newHarness(t)
	outDir := filepath.Join(h.dir, "dl")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(h.dir, "covers"), 0o755); err != nil {
		t.Fatal(err)
	}
	outFile := filepath.Join(outDir, "可删除.mp4")
	started := make(chan struct{})
	release := make(chan struct{})
	snap, err := h.m.AddTask(queue.TaskSpec{
		TaskType:  queue.TaskTypeYTDLP,
		Title:     "可删除视频",
		OutputDir: outDir,
		Executor: func(ctx *queue.TaskContext) error {
			if err := os.WriteFile(outFile, []byte("video-data"), 0o644); err != nil {
				return err
			}
			ctx.SetOutputs([]string{outFile})
			close(started)
			select {
			case <-ctx.Done():
				return context.Canceled
			case <-release:
				return nil
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("task executor did not start")
	}

	// Write the cover cache before allowing the task to complete. ensureThumb
	// treats a missing file as a failed load and only retries when a new
	// cover_url arrives, so writing the cache after the completion snapshot was
	// observed by the UI could leave the tile on its placeholder forever.
	img := image.NewRGBA(image.Rect(0, 0, 16, 9))
	for y := 0; y < 9; y++ {
		for x := 0; x < 16; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 20, G: 140, B: 120, A: 255})
		}
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, img, nil); err != nil {
		t.Fatal(err)
	}
	coverPath := filepath.Join(h.dir, "covers", snap.TaskID+".jpg")
	if err := os.WriteFile(coverPath, jpg.Bytes(), 0o644); err != nil {
		close(release)
		t.Fatal(err)
	}
	close(release)
	h.waitStatus(snap.TaskID, queue.TaskStatusCompleted)

	h.click("已完成")
	h.waitText("可删除视频")
	h.waitFor("cover decoded into tile", func() bool {
		_, ok := h.tt.Find("任务封面 可删除视频")
		return ok
	})
	h.click("任务操作 可删除视频")
	h.click("删除文件")
	h.waitText("确定要删除吗？")
	if h.tt.Checked("同时删除本地文件") {
		t.Fatalf("同时删除本地文件 must start unchecked")
	}
	h.click("同时删除本地文件")
	h.waitFor("checkbox checked", func() bool { return h.tt.Checked("同时删除本地文件") })
	h.click("确定删除")
	h.waitNoText("可删除视频")
	h.waitText("暂无已完成的任务")
	if len(h.m.Completed()) != 0 {
		t.Errorf("completed record still present: %v", h.m.Completed())
	}
	if _, err := os.Stat(outFile); !os.IsNotExist(err) {
		t.Errorf("checked confirmation should delete the output file; stat err=%v", err)
	}
	if _, err := os.Stat(coverPath); !os.IsNotExist(err) {
		t.Errorf("deleting the record should remove the cached cover; stat err=%v", err)
	}
	h.tt.Advance(20 * time.Millisecond)
	if _, ok := h.tt.Find("任务封面 可删除视频"); ok {
		t.Errorf("deleted tile cover still shown")
	}
	if _, ok := h.p.thumbState[snap.TaskID]; ok {
		t.Errorf("in-memory thumbnail state not cleared")
	}
	h.checkClean()
}

// TestCompletedDeleteBatchCleansRecordOnly: a batch result (directory path)
// is cleaned immediately with no confirmation and no disk deletion; only its
// record and cached cover disappear.
func TestCompletedDeleteBatchCleansRecordOnly(t *testing.T) {
	dir := t.TempDir()
	dl := filepath.Join(dir, "dl")
	if err := os.MkdirAll(filepath.Join(dir, "covers"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dl, 0o755); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(dl, "batch-result.gif")
	if err := os.WriteFile(keep, []byte("GIF89a"), 0o644); err != nil {
		t.Fatal(err)
	}
	coverPath := filepath.Join(dir, "covers", "dddddddd.jpg")
	if err := os.WriteFile(coverPath, []byte("not decoded here"), 0o644); err != nil {
		t.Fatal(err)
	}
	fixture := fmt.Sprintf("[{\"task_id\":\"dddddddd\",\"task_type\":\"gif\",\"title\":\"批量动图\",\"output_path\":%q,\"metadata\":{\"out_dir\":%q}}]", dl, dl)
	if err := os.WriteFile(filepath.Join(dir, "completed_tasks.json"), []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	h := newHarnessAt(t, dir)
	h.p.Entered()
	h.waitText("批量动图")
	h.click("任务操作 批量动图")
	h.waitText("打开文件夹")
	h.waitText("删除文件")
	if h.tt.HasExactText("打开文件") {
		t.Errorf("batch command bar must not offer 打开文件")
	}
	h.click("删除文件")
	h.waitFor("batch record removed without dialog", func() bool {
		return !h.tt.HasText("批量动图") && len(h.m.Completed()) == 0
	})
	if h.tt.HasExactText("确定要删除吗？") {
		t.Errorf("batch deletion must not ask for confirmation")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("batch deletion must not delete files inside the directory: %v", err)
	}
	if _, err := os.Stat(dl); err != nil {
		t.Errorf("batch deletion removed the output directory: %v", err)
	}
	if _, err := os.Stat(coverPath); !os.IsNotExist(err) {
		t.Errorf("batch deletion should remove cached cover; stat err=%v", err)
	}
	h.checkClean()
}

func TestWaitingTaskShowsWaitingAndCancel(t *testing.T) {
	dir := t.TempDir()
	m := queue.NewManager(queue.Options{
		MaxConcurrent:        1,
		CompletedFile:        filepath.Join(dir, "completed_tasks.json"),
		ActiveWorkspacesFile: filepath.Join(dir, "active_workspaces.json"),
		CoverDir:             filepath.Join(dir, "covers"),
		DownloadsDir:         filepath.Join(dir, "dl"),
	})
	t.Cleanup(func() { _ = m.Close() })
	a := &app.App{Queue: m, Cfg: config.New(dir), Log: applog.Nop()}
	p := New(a)
	tt := ui.NewTester(func() { p.View() }, 881, 640)
	t.Cleanup(tt.Close)
	h := &harness{t: t, dir: dir, m: m, app: a, p: p, tt: tt}

	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	var once sync.Once
	t.Cleanup(func() {
		once.Do(func() { close(release) })
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Errorf("first executor did not finish")
		}
	})
	first, err := m.AddTask(queue.TaskSpec{
		TaskType: queue.TaskTypeFFMPEG,
		Title:    "先运行的任务",
		Executor: func(ctx *queue.TaskContext) error {
			close(started)
			ctx.SetProgressDetails(queue.Progress{
				Percent: 42, Speed: "1.2MB/s", ETA: "00:10", Size: "10MB",
				Text: "转码中", HasPercent: true, HasSpeed: true,
			})
			select {
			case <-ctx.Done():
			case <-release:
			}
			close(done)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.AddTask(queue.TaskSpec{
		TaskType: queue.TaskTypeFFMPEG,
		Title:    "排队任务",
		Executor: func(ctx *queue.TaskContext) error {
			t.Errorf("the waiting task must not start while the slot is busy")
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	h.waitText("先运行的任务")
	h.waitText("运行中")
	h.waitText("排队任务")
	h.waitText("等待中")
	for _, want := range []string{"42%", "速度 1.2MB/s", "ETA 00:10", "大小 10MB", "转码中"} {
		if !tt.HasText(want) {
			t.Errorf("progress details missing %q; texts=%q", want, tt.Texts())
		}
	}
	if snap, _ := m.Get(second.TaskID); snap.Status != queue.TaskStatusWaiting {
		t.Fatalf("second task status = %s, want waiting", snap.Status)
	}

	// Active cards are newest first, so the waiting card's 取消 comes first.
	h.click("取消")
	h.waitNoText("排队任务")
	if _, ok := m.Get(second.TaskID); ok {
		t.Errorf("waiting task still present after cancel")
	}
	if snap, _ := m.Get(first.TaskID); snap.Status != queue.TaskStatusRunning {
		t.Errorf("first task status = %s, want running", snap.Status)
	}
	h.waitText("先运行的任务")

	h.click("取消")
	h.waitNoText("先运行的任务")
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("first executor did not observe ctx.Done")
	}
	_ = started
	h.checkClean()
}

func TestEventBeforeViewIsPending(t *testing.T) {
	dir := t.TempDir()
	m := queue.NewManager(queue.Options{
		MaxConcurrent:        2,
		CompletedFile:        filepath.Join(dir, "completed_tasks.json"),
		ActiveWorkspacesFile: filepath.Join(dir, "active_workspaces.json"),
		CoverDir:             filepath.Join(dir, "covers"),
		DownloadsDir:         filepath.Join(dir, "dl"),
	})
	t.Cleanup(func() { _ = m.Close() })
	a := &app.App{Queue: m, Cfg: config.New(dir), Log: applog.Nop()}
	p := New(a)
	done := make(chan struct{})
	snap, err := m.AddTask(queue.TaskSpec{
		TaskType: queue.TaskTypeYTDLP,
		Title:    "视图前加入的任务",
		Executor: func(ctx *queue.TaskContext) error {
			<-ctx.Done()
			close(done)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		p.mu.Lock()
		pending := p.pending
		p.mu.Unlock()
		if pending {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("event dispatched before View should set pending")
		}
		time.Sleep(10 * time.Millisecond)
	}

	tt := ui.NewTester(func() { p.View() }, 881, 640)
	t.Cleanup(tt.Close)
	h := &harness{t: t, dir: dir, m: m, app: a, p: p, tt: tt}
	h.waitText("视图前加入的任务")
	h.waitText("下载中")
	if snap.TaskID == "" {
		t.Fatal("AddTask returned no id")
	}
	h.click("取消")
	h.waitNoText("视图前加入的任务")
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("executor did not finish after cancel")
	}
	h.checkClean()
}

func TestClampProgress(t *testing.T) {
	cases := []struct {
		in   float64
		want float64
	}{
		{-10, 0},
		{0, 0},
		{42, 0.42},
		{100, 1},
		{250, 1},
	}
	for _, c := range cases {
		if got := clampProgress(c.in); got != c.want {
			t.Errorf("clampProgress(%v) = %v, want %v", c.in, got, c.want)
		}
	}
	nan := math.NaN()
	if got := clampProgress(nan); got != 0 {
		t.Errorf("clampProgress(NaN) = %v, want 0", got)
	}
}
