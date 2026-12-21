package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/applog"
	"sookit/internal/browser"
	"sookit/internal/config"
	"sookit/internal/queue"
	"sookit/internal/ui/shell"
)

type capturedNote struct {
	title, body string
	click       func()
}

func mountNotificationDesktop(t *testing.T) (*desktop, *queue.Manager, <-chan capturedNote, *ui.Tester) {
	t.Helper()
	dir := t.TempDir()
	m := queue.NewManager(queue.Options{
		CompletedFile:        filepath.Join(dir, "completed.json"),
		ActiveWorkspacesFile: filepath.Join(dir, "active.json"),
		CoverDir:             filepath.Join(dir, "covers"),
		DownloadsDir:         filepath.Join(dir, "downloads"),
	})
	t.Cleanup(func() { _ = m.Close() })
	a := &app.App{Cfg: config.New(dir), Queue: m, DataDir: dir, Root: dir}
	d := newDesktop(a, false)
	d.pages = &pageSet{}
	notes := make(chan capturedNote, 8)
	d.notifyHook = func(title, body string, onClick func()) {
		notes <- capturedNote{title: title, body: body, click: onClick}
	}
	host := shell.New([]shell.Page{
		{ID: "monitor", Title: "监控", View: func() { ui.Text("monitor page") }},
		{ID: "queue", Title: "队列", View: func() { ui.Text("queue page") }},
		{ID: "sniff", Title: "嗅探", View: func() { ui.Text("sniff page") }},
	})
	d.host = host
	tt := ui.NewTester(host.View(), 400, 300)
	t.Cleanup(tt.Close)
	tt.Frame()
	return d, m, notes, tt
}

func TestQueueNotificationClicksRouteToQueuePage(t *testing.T) {
	d, m, notes, tt := mountNotificationDesktop(t)
	_ = m
	// Completion without an existing folder must still route the click.
	d.onQueueEvent(queue.Event{Type: queue.EventTaskCompleted, Task: queue.TaskSnapshot{
		TaskID: "t1", Title: "完成任务", OutputDir: filepath.Join(t.TempDir(), "missing"),
	}})
	var n capturedNote
	select {
	case n = <-notes:
	case <-time.After(2 * time.Second):
		t.Fatal("no completion notification")
	}
	if n.title != "任务完成" || n.click == nil {
		t.Fatalf("completion note = %+v", n)
	}
	d.host.Go("monitor")
	tt.Frame()
	if d.host.CurrentID() != "monitor" {
		t.Fatalf("failed to move away from queue: %q", d.host.CurrentID())
	}
	n.click()
	tt.Frame()
	if d.host.CurrentID() != "queue" {
		t.Fatalf("completion notification click routed to %q, want queue", d.host.CurrentID())
	}

	d.onQueueEvent(queue.Event{Type: queue.EventTaskFailed, Task: queue.TaskSnapshot{
		TaskID: "t2", Title: "失败任务", Error: "网络错误",
	}})
	select {
	case n = <-notes:
	case <-time.After(2 * time.Second):
		t.Fatal("no failure notification")
	}
	if n.title != "任务失败" || n.click == nil {
		t.Fatalf("failure note = %+v", n)
	}
	d.host.Go("monitor")
	tt.Frame()
	n.click()
	tt.Frame()
	if d.host.CurrentID() != "queue" {
		t.Fatalf("failure notification click routed to %q, want queue", d.host.CurrentID())
	}
}

func TestResolveTaskOpenDirMirrorsLegacyFallbacks(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "output.mp4")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resolveTaskOpenDir(queue.TaskSnapshot{OutputDir: dir}); got != dir {
		t.Fatalf("output_dir = %q, want %q", got, dir)
	}
	if got := resolveTaskOpenDir(queue.TaskSnapshot{Metadata: map[string]any{"out_dir": dir}}); got != dir {
		t.Fatalf("metadata out_dir = %q, want %q", got, dir)
	}
	if got := resolveTaskOpenDir(queue.TaskSnapshot{OutputFiles: []string{file}}); got != dir {
		t.Fatalf("output file dir = %q, want %q", got, dir)
	}
	if got := resolveTaskOpenDir(queue.TaskSnapshot{OutputPath: file}); got != dir {
		t.Fatalf("output_path dir = %q, want %q", got, dir)
	}
	if got := resolveTaskOpenDir(queue.TaskSnapshot{OutputPath: dir}); got != dir {
		t.Fatalf("output_path directory = %q, want %q", got, dir)
	}
	if got := resolveTaskOpenDir(queue.TaskSnapshot{OutputDir: filepath.Join(dir, "missing")}); got != "" {
		t.Fatalf("missing dir resolved to %q, want empty", got)
	}
}

func TestBrowserCoverNotificationClicksRouteToSniffPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no cover", http.StatusNotFound)
	}))
	defer srv.Close()
	dir := t.TempDir()
	m := queue.NewManager(queue.Options{
		CompletedFile: filepath.Join(dir, "completed.json"), ActiveWorkspacesFile: filepath.Join(dir, "active.json"),
		CoverDir: filepath.Join(dir, "covers"), DownloadsDir: filepath.Join(dir, "downloads"),
	})
	t.Cleanup(func() { _ = m.Close() })
	a := &app.App{Root: dir, DataDir: dir, Cfg: config.New(dir), Queue: m, Log: applog.Nop()}
	d := newDesktop(a, false)
	notes := make(chan capturedNote, 2)
	var pages []string
	a.Hooks.Notify = func(title, body string, onClick func()) {
		notes <- capturedNote{title: title, body: body, click: onClick}
	}
	a.Hooks.ShowPage = func(id string) { pages = append(pages, id) }
	d.downloadBrowserCoverJob("https://example.com/watch?v=x", "标题", "x", "x", srv.URL+"/cover")
	var n capturedNote
	select {
	case n = <-notes:
	case <-time.After(3 * time.Second):
		t.Fatal("browser cover failure notification not sent")
	}
	if n.title != "封面下载失败" || n.click == nil {
		t.Fatalf("cover failure note = %+v", n)
	}
	n.click()
	if len(pages) != 1 || pages[0] != "sniff" {
		t.Fatalf("cover failure click routed to %v, want [sniff]", pages)
	}
}

func TestResolveThemeDarkParsesLightDarkSystem(t *testing.T) {
	cases := []struct {
		name       string
		source     string
		systemDark bool
		want       bool
	}{
		{"light on dark system", "light", true, false},
		{"dark on light system", "dark", false, true},
		{"system dark", "system", true, true},
		{"system light", "system", false, false},
		{"empty follows system dark", "", true, true},
		{"unknown follows system light", "weird", false, false},
	}
	for _, c := range cases {
		if got := resolveThemeDark(mygo.ThemeSource(c.source), c.systemDark); got != c.want {
			t.Errorf("%s: resolveThemeDark(%q,%v)=%v want %v", c.name, c.source, c.systemDark, got, c.want)
		}
	}
}

func TestBrowserStatusDarkFollowsResolvedThemeWithoutRestart(t *testing.T) {
	env := newBrowserTestEnv(t, false)
	var dark bool
	env.d.themeDark = func() bool { return dark }
	resp := env.request(browserStatusRequest())
	if resp["dark"] != false {
		t.Fatalf("light status dark = %v", resp["dark"])
	}
	dark = true
	resp = env.request(browserStatusRequest())
	if resp["dark"] != true {
		t.Fatalf("dark status dark = %v after resolution change", resp["dark"])
	}
	dark = false
	resp = env.request(browserStatusRequest())
	if resp["dark"] != false {
		t.Fatalf("status did not follow theme back to light: %v", resp["dark"])
	}
}

func TestCurrentUIDarkTracksSetTheme(t *testing.T) {
	var got []bool
	run := func(light bool) {
		if light {
			ui.Current().SetTheme(ui.LightTheme())
		} else {
			ui.Current().SetTheme(ui.DarkTheme())
		}
		got = append(got, currentUIDark())
	}
	tt := ui.NewTester(func() {
		ui.Column().Children(func() {
			ui.Button("light").OnClick(func() { run(true) })
			ui.Button("dark").OnClick(func() { run(false) })
		})
	}, 200, 120)
	defer tt.Close()
	if err := tt.Click("light"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("dark"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != false || got[1] != true {
		t.Fatalf("currentUIDark after theme switches = %v, want [false true]", got)
	}
}

func browserStatusRequest() browser.Request { return browser.Request{Action: "status"} }
