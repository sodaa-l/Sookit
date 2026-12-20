package queuepage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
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

func newHarnessAt(t *testing.T, dir string) *harness {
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

// waitFor polls for up to three seconds. The real queue goroutines need real
// time; tt.Advance drains the posted UI callbacks and re-lays out the frame.
func (h *harness) waitFor(what string, cond func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		h.tt.Advance(20 * time.Millisecond)
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("timeout after 3s waiting for %s; texts=%q", what, h.tt.Texts())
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
	h.app.Hooks.OpenFolder = func(path string) error {
		opened = path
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
	h.waitText(outFile)
	for _, want := range []string{"类型", "ffmpeg", "输出路径", "打开文件夹", "移除记录"} {
		if !h.tt.HasText(want) {
			t.Errorf("completed card missing %q; texts=%q", want, h.tt.Texts())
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

	h.click("打开文件夹")
	if opened != outDir {
		t.Errorf("OpenFolder got %q, want %q", opened, outDir)
	}

	h.click("移除记录")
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
    "metadata": {"out_dir": %q, "channel": "频道A"}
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
	if !h.tt.HasText(filepath.Join(dl, "new.gif")) {
		t.Errorf("output path of loaded record not shown")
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
