package queuepage

import (
	"image"
	"image/color"
	"math"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/applog"
	"sookit/internal/config"
	"sookit/internal/queue"
	"sookit/internal/ui/kit"
)

// newMenuStyleHarness is newHarnessAt with the Sookit light/dark themes
// installed, so the command bar's themed background can be sampled.
func newMenuStyleHarness(t *testing.T, dark bool) *harness {
	t.Helper()
	dir := t.TempDir()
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
	tt := ui.NewTesterWith(func() {
		ui.Current().SetThemes(kit.LightTheme(), kit.DarkTheme())
		p.View()
	}, 881, 640, ui.TesterOptions{Dark: dark})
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

// TestCompletedMenuBackgroundColor pins the completed-card command bar's
// panel color: pure white in the light theme, unchanged in the dark theme.
func TestCompletedMenuBackgroundColor(t *testing.T) {
	cases := []struct {
		name string
		dark bool
		want color.RGBA
	}{
		{name: "light white", dark: false, want: color.RGBA{R: 255, G: 255, B: 255, A: 255}},
		{name: "dark keeps theme background", dark: true, want: color.RGBA{R: 15, G: 19, B: 21, A: 255}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newMenuStyleHarness(t, tc.dark)
			snap, err := h.m.AddTask(queue.TaskSpec{
				TaskType:  queue.TaskTypeFFMPEG,
				Title:     "完成任务",
				OutputDir: filepath.Join(h.dir, "dl"),
				Executor:  func(*queue.TaskContext) error { return nil },
			})
			if err != nil {
				t.Fatal(err)
			}
			h.waitStatus(snap.TaskID, queue.TaskStatusCompleted)
			h.click("已完成")
			h.waitText("完成任务")
			h.click("任务操作 完成任务")
			h.waitText("打开文件夹")
			h.waitText("删除文件")

			// Sample the panel's own left padding, just inside the rounded border.
			panel, ok := h.tt.Find("任务操作")
			if !ok {
				t.Fatalf("command bar panel not found; texts=%q", h.tt.Texts())
			}
			img := h.tt.Image()
			x := int(math.Ceil(float64(panel.X))) + 2
			y := int(panel.Y + panel.H/2)
			pt := image.Pt(x, y)
			if !pt.In(img.Bounds()) {
				t.Fatalf("menu probe %v outside frame %v (panel %+v)", pt, img.Bounds(), panel)
			}
			if got := img.RGBAAt(x, y); got != tc.want {
				t.Errorf("command bar background at %v = %v, want %v", pt, got, tc.want)
			}
			h.checkClean()
		})
	}
}
