package toolspages

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/queue"
)

func newTestApp(t *testing.T) *app.App {
	t.Helper()
	base := t.TempDir()
	q := queue.NewManager(queue.Options{
		CompletedFile:        filepath.Join(base, "completed_tasks.json"),
		ActiveWorkspacesFile: filepath.Join(base, "active_workspaces.json"),
		CoverDir:             filepath.Join(base, "covers"),
		DownloadsDir:         filepath.Join(base, "downloads"),
	})
	t.Cleanup(func() { _ = q.Close() })
	return &app.App{Queue: q}
}

func newTestTester(t *testing.T, view func()) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(view, 1100, 1100)
	t.Cleanup(tt.Close)
	return tt
}

func typeInto(t *testing.T, tt *ui.Tester, label, text string) {
	t.Helper()
	if err := tt.Focus(label); err != nil {
		t.Fatalf("focus %q: %v", label, err)
	}
	tt.Type(text)
	tt.Frame()
}

func click(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %q: %v", label, err)
	}
}

func requireButtonDisabled(t *testing.T, tt *ui.Tester, name string, want bool) {
	t.Helper()
	info, ok := tt.AccessNamed(name)
	if !ok {
		t.Fatalf("button %q not found in accessibility tree", name)
	}
	if info.Disabled != want {
		t.Fatalf("button %q Disabled=%v, want %v", name, info.Disabled, want)
	}
}

func checkClean(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if got := tt.Untracked(); len(got) > 0 {
		t.Errorf("untracked reads: %v", got)
	}
	if got := tt.OwnedWrites(); len(got) > 0 {
		t.Errorf("writes in owned scope: %v", got)
	}
}

// waitFor spins frames until cond holds. It never sleeps: it is only used for
// the browse goroutine, which posts one small callback.
func waitFor(t *testing.T, tt *ui.Tester, cond func() bool) {
	t.Helper()
	for i := 0; i < 200000; i++ {
		tt.Frame()
		if cond() {
			return
		}
		runtime.Gosched()
	}
	t.Fatal("condition was not met")
}

type eventWatch struct {
	ch   chan queue.Event
	stop func()
}

func watchQueue(q *queue.Manager) *eventWatch {
	w := &eventWatch{ch: make(chan queue.Event, 256)}
	w.stop = q.Subscribe(func(ev queue.Event) {
		select {
		case w.ch <- ev:
		default:
		}
	})
	return w
}

func (w *eventWatch) waitTerminal(t *testing.T) queue.Event {
	t.Helper()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		select {
		case ev := <-w.ch:
			if ev.Type == queue.EventTaskCompleted || ev.Type == queue.EventTaskFailed {
				return ev
			}
		case <-timer.C:
			t.Fatal("timed out waiting for a terminal queue event")
		}
	}
}

func writeEmptyFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", path, err)
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
}
