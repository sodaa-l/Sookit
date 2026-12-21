package queue

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

var workspaceNameRE = regexp.MustCompile(`^\._sookit_tmp_[0-9A-HJKMNP-TV-Z]{26}$`)

func readRegistry(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read registry %s: %v", path, err)
	}
	var out []string
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("parse registry %s: %v (data=%q)", path, err, data)
	}
	if out == nil {
		out = []string{}
	}
	return out
}

func TestWorkspaceSuccessMovesOutputsWithCollisionSuffix(t *testing.T) {
	m, p := newTestManager(t, 1)
	c := collectEvents(m)
	defer c.stop()

	outDir := filepath.Join(t.TempDir(), "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "clip.mp4"), []byte("old0"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "clip_1.mp4"), []byte("old1"), 0o644); err != nil {
		t.Fatal(err)
	}

	wsCh := make(chan string, 1)
	release := make(chan struct{})
	snap, err := m.AddTask(TaskSpec{
		TaskType:  TaskTypeYTDLP,
		Title:     "workspace-success",
		OutputDir: outDir,
		Metadata:  map[string]any{"channel": "ch", "duration": 12},
		Executor: func(ctx *TaskContext) error {
			ws := ctx.WorkspaceDir()
			wsCh <- ws
			<-release
			files := []struct{ name, body string }{{name: "clip.mp4", body: "new0"}, {name: "subtitle.en.srt", body: "new-srt"}, {name: "poster.jpg", body: "new-jpg"}}
			out := make([]string, 0, len(files))
			for _, f := range files {
				path := filepath.Join(ws, f.name)
				if err := os.WriteFile(path, []byte(f.body), 0o644); err != nil {
					return err
				}
				out = append(out, path)
			}
			// Deliberately include an empty and a duplicate entry: SetOutputs filters them.
			ctx.SetOutputs(append([]string{"", out[0]}, out...))
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var ws string
	select {
	case ws = <-wsCh:
	case <-time.After(3 * time.Second):
		t.Fatal("executor did not report its workspace")
	}
	if ws == "" {
		t.Fatal("WorkspaceDir() is empty for yt-dlp task with out_dir")
	}
	if filepath.Dir(ws) != outDir {
		t.Errorf("workspace parent = %q, want %q", filepath.Dir(ws), outDir)
	}
	if base := filepath.Base(ws); !workspaceNameRE.MatchString(base) {
		t.Errorf("workspace name = %q, want ._sookit_tmp_<26-char ULID>", base)
	}
	if st, err := os.Stat(ws); err != nil || !st.IsDir() {
		t.Fatalf("workspace dir missing while task running: %v", err)
	}
	regs := readRegistry(t, p.Workspaces)
	if len(regs) != 1 || regs[0] != ws {
		t.Errorf("registry = %v, want [%s]", regs, ws)
	}
	if regs := readRegistry(t, p.Workspaces); len(regs) != 1 {
		t.Fatalf("registry changed unexpectedly")
	}

	close(release)
	ev := waitCompletedEvent(t, c, snap.TaskID)
	if ev.Task.Status != TaskStatusCompleted || ev.Task.Progress != 100 {
		t.Errorf("completed snapshot = %+v", ev.Task)
	}
	wantMoved := []string{
		filepath.Join(outDir, "clip_2.mp4"),
		filepath.Join(outDir, "subtitle.en.srt"),
		filepath.Join(outDir, "poster.jpg"),
	}
	if ev.Task.OutputPath != wantMoved[0] {
		t.Errorf("OutputPath = %q, want %q", ev.Task.OutputPath, wantMoved[0])
	}
	if len(ev.Task.OutputFiles) != len(wantMoved) {
		t.Fatalf("OutputFiles = %v, want %v", ev.Task.OutputFiles, wantMoved)
	}
	for i := range wantMoved {
		if ev.Task.OutputFiles[i] != wantMoved[i] {
			t.Errorf("OutputFiles[%d] = %q, want %q", i, ev.Task.OutputFiles[i], wantMoved[i])
		}
	}
	if b, err := os.ReadFile(wantMoved[0]); err != nil || string(b) != "new0" {
		t.Errorf("clip_2.mp4 = %q, %v; want new0 (collision suffix)", b, err)
	}
	if b, _ := os.ReadFile(filepath.Join(outDir, "clip.mp4")); string(b) != "old0" {
		t.Errorf("existing clip.mp4 was overwritten: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(outDir, "clip_1.mp4")); string(b) != "old1" {
		t.Errorf("existing clip_1.mp4 was overwritten: %q", b)
	}
	if b, _ := os.ReadFile(wantMoved[1]); string(b) != "new-srt" {
		t.Errorf("subtitle content = %q", b)
	}
	if b, _ := os.ReadFile(wantMoved[2]); string(b) != "new-jpg" {
		t.Errorf("poster content = %q", b)
	}
	if _, err := os.Stat(ws); !os.IsNotExist(err) {
		t.Errorf("workspace still exists after successful finalize: %v", err)
	}
	if regs := readRegistry(t, p.Workspaces); len(regs) != 0 {
		t.Errorf("registry after success = %v, want []", regs)
	}
	if len(m.Active()) != 0 {
		t.Errorf("active after success = %+v", m.Active())
	}
	completed := m.Completed()
	if len(completed) != 1 || completed[0].TaskID != snap.TaskID || completed[0].OutputPath != wantMoved[0] {
		t.Errorf("completed list = %+v", completed)
	}
	if completed[0].Metadata["out_dir"] != outDir {
		t.Errorf("completed metadata out_dir = %v, want %s", completed[0].Metadata["out_dir"], outDir)
	}
}

func TestWorkspaceFailureCleansAndKeepsFailedTask(t *testing.T) {
	m, p := newTestManager(t, 1)
	c := collectEvents(m)
	defer c.stop()

	outDir := filepath.Join(t.TempDir(), "out")
	wsCh := make(chan string, 1)
	proceed := make(chan struct{})
	snap, err := m.AddTask(TaskSpec{
		TaskType:  TaskTypeYTDLP,
		Title:     "workspace-failure",
		OutputDir: outDir,
		Executor: func(ctx *TaskContext) error {
			ws := ctx.WorkspaceDir()
			if err := os.WriteFile(filepath.Join(ws, "partial.part"), []byte("partial"), 0o644); err != nil {
				return err
			}
			wsCh <- ws
			<-proceed
			return errors.New("网络中断")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ws := <-wsCh
	if st, err := os.Stat(ws); err != nil || !st.IsDir() {
		t.Fatalf("workspace missing while running: %v", err)
	}
	if regs := readRegistry(t, p.Workspaces); len(regs) != 1 || regs[0] != ws {
		t.Errorf("registry while running = %v, want [%s]", regs, ws)
	}
	close(proceed)
	ev := waitFailedEvent(t, c, snap.TaskID)
	if ev.Task.Status != TaskStatusFailed || ev.Task.Error != "网络中断" {
		t.Errorf("failed snapshot = %+v", ev.Task)
	}
	if _, err := os.Stat(ws); !os.IsNotExist(err) {
		t.Errorf("workspace still exists after failure: %v", err)
	}
	if regs := readRegistry(t, p.Workspaces); len(regs) != 0 {
		t.Errorf("registry after failure = %v, want []", regs)
	}
	act := m.Active()
	if len(act) != 1 || act[0].TaskID != snap.TaskID || act[0].Status != TaskStatusFailed {
		t.Errorf("failed task must remain active: %+v", act)
	}
	if len(m.Completed()) != 0 {
		t.Errorf("failed task appeared in completed: %+v", m.Completed())
	}
	if !m.Remove(snap.TaskID) {
		t.Fatal("Remove(failed) returned false")
	}
	if len(m.Active()) != 0 {
		t.Errorf("active after remove = %+v", m.Active())
	}
}

func TestWorkspaceCancelCleansAfterExecutorReturns(t *testing.T) {
	m, p := newTestManager(t, 1)
	c := collectEvents(m)
	defer c.stop()
	outDir := filepath.Join(t.TempDir(), "out")
	wsCh := make(chan string, 1)
	executorReturned := make(chan struct{})
	snap, err := m.AddTask(TaskSpec{
		TaskType:  TaskTypeYTDLP,
		Title:     "workspace-cancel",
		OutputDir: outDir,
		Executor: func(ctx *TaskContext) error {
			ws := ctx.WorkspaceDir()
			_ = os.WriteFile(filepath.Join(ws, "partial.part"), []byte("partial"), 0o644)
			wsCh <- ws
			<-ctx.Done()
			// A late writer must not be able to leave files behind: the Manager
			// removes the workspace again after the executor stack unwinds.
			_ = os.MkdirAll(ws, 0o755)
			_ = os.WriteFile(filepath.Join(ws, "late.tmp"), []byte("late"), 0o644)
			close(executorReturned)
			return errors.New("cancelled")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ws := <-wsCh
	if !m.Cancel(snap.TaskID) {
		t.Fatal("Cancel returned false")
	}
	closeWithin(t, 5*time.Second, executorReturned, "cancelled executor to return")
	waitFor(t, 5*time.Second, "workspace removal after canceled executor returns", func() bool {
		_, err := os.Stat(ws)
		return os.IsNotExist(err)
	})
	if regs := readRegistry(t, p.Workspaces); len(regs) != 0 {
		t.Errorf("registry after cancel = %v, want []", regs)
	}
	if len(m.Active()) != 0 || len(m.Completed()) != 0 {
		t.Errorf("active/completed after cancel = %d/%d, want 0/0", len(m.Active()), len(m.Completed()))
	}
	if m.Cancel(snap.TaskID) {
		t.Error("second Cancel returned true")
	}
	var sawRemoved bool
	for _, ev := range c.snapshot() {
		if ev.Type == EventTaskRemoved && ev.TaskID == snap.TaskID {
			sawRemoved = true
		}
		if (ev.Type == EventTaskFailed || ev.Type == EventTaskCompleted) && ev.TaskID == snap.TaskID {
			t.Errorf("canceled task must not emit %s", ev.Type)
		}
	}
	if !sawRemoved {
		t.Error("missing task_removed event for canceled task")
	}
}

func TestCancelKeepPartsThenCloseCleansAll(t *testing.T) {
	m, p := newTestManager(t, 1)
	outDir := filepath.Join(t.TempDir(), "out")
	wsCh := make(chan string, 1)
	returned := make(chan struct{})
	snap, err := m.AddTask(TaskSpec{
		TaskType:  TaskTypeYTDLP,
		Title:     "keep-parts",
		OutputDir: outDir,
		Executor: func(ctx *TaskContext) error {
			ws := ctx.WorkspaceDir()
			_ = os.WriteFile(filepath.Join(ws, "resume.part"), []byte("data"), 0o644)
			wsCh <- ws
			<-ctx.Done()
			close(returned)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ws := <-wsCh
	if !m.Cancel(snap.TaskID, false) {
		t.Fatal("Cancel(deletePart=false) returned false")
	}
	closeWithin(t, 3*time.Second, returned, "executor return after cancel")
	time.Sleep(30 * time.Millisecond)
	if _, err := os.Stat(ws); err != nil {
		t.Errorf("Cancel(deletePart=false) removed workspace: %v", err)
	}
	if regs := readRegistry(t, p.Workspaces); len(regs) != 1 || regs[0] != ws {
		t.Errorf("registry after keep-parts cancel = %v, want [%s]", regs, ws)
	}
	if err := m.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Stat(ws); !os.IsNotExist(err) {
		t.Errorf("Close did not remove registered workspace: %v", err)
	}
	if regs := readRegistry(t, p.Workspaces); len(regs) != 0 {
		t.Errorf("registry after Close = %v, want []", regs)
	}
}

func TestCloseCancelsActiveTasksAndRejectsAdd(t *testing.T) {
	m, p := newTestManager(t, 1)
	outDir := filepath.Join(t.TempDir(), "out")
	wsCh := make(chan string, 1)
	returned := make(chan struct{})
	snap, err := m.AddTask(TaskSpec{
		TaskType:  TaskTypeYTDLP,
		Title:     "long",
		OutputDir: outDir,
		Executor: func(ctx *TaskContext) error {
			ws := ctx.WorkspaceDir()
			wsCh <- ws
			<-ctx.Done()
			close(returned)
			return errors.New("canceled")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ws := <-wsCh
	if err := m.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	closeWithin(t, 3*time.Second, returned, "executor return after Close")
	waitFor(t, 5*time.Second, "workspace removal after Close", func() bool {
		_, err := os.Stat(ws)
		return os.IsNotExist(err)
	})
	if len(m.Active()) != 0 || len(m.Completed()) != 0 {
		t.Errorf("active/completed after Close = %d/%d, want 0/0", len(m.Active()), len(m.Completed()))
	}
	if regs := readRegistry(t, p.Workspaces); len(regs) != 0 {
		t.Errorf("registry after Close = %v, want []", regs)
	}
	if _, err := m.AddTask(TaskSpec{TaskType: TaskTypeFFMPEG, Title: "after-close", Executor: func(ctx *TaskContext) error { return nil }}); !errors.Is(err, ErrClosed) {
		t.Errorf("AddTask after Close error = %v, want ErrClosed", err)
	}
	if _, ok := m.Get(snap.TaskID); ok {
		t.Error("canceled task still visible after Close")
	}
	if err := m.Close(); err != nil { // idempotent
		t.Errorf("second Close: %v", err)
	}
}

func TestNewManagerCleansStaleRegisteredWorkspaces(t *testing.T) {
	base := t.TempDir()
	dataDir := filepath.Join(base, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	completedFile := filepath.Join(dataDir, "completed_tasks.json")
	workspacesFile := filepath.Join(dataDir, "active_workspaces.json")
	covers := filepath.Join(base, "covers")
	downloads := filepath.Join(base, "downloads")
	_ = os.MkdirAll(downloads, 0o755)
	staleDir := filepath.Join(base, "out", workspacePrefix+newULID(time.Now()))
	if err := os.MkdirAll(staleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staleDir, "leftover.part"), []byte("leftover"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A workspace-looking directory that is not in the registry must never be touched.
	unregistered := filepath.Join(base, "out", workspacePrefix+"UNREGISTERED0000000000000")
	if err := os.MkdirAll(unregistered, 0o755); err != nil {
		t.Fatal(err)
	}
	regData, _ := json.Marshal([]string{staleDir})
	if err := os.WriteFile(workspacesFile, regData, 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewManager(Options{MaxConcurrent: 1, CompletedFile: completedFile, ActiveWorkspacesFile: workspacesFile, CoverDir: covers, DownloadsDir: downloads})
	t.Cleanup(func() { _ = m.Close() })
	if _, err := os.Stat(staleDir); !os.IsNotExist(err) {
		t.Errorf("stale registered workspace was not removed: %v", err)
	}
	if st, err := os.Stat(unregistered); err != nil || !st.IsDir() {
		t.Errorf("unregistered workspace-looking directory was touched: %v", err)
	}
	if regs := readRegistry(t, workspacesFile); len(regs) != 0 {
		t.Errorf("registry after startup cleanup = %v, want []", regs)
	}
}

func TestFinalizeWorkspaceFallsBackToDownloads(t *testing.T) {
	m, p := newTestManager(t, 1)
	ws := filepath.Join(t.TempDir(), "ws")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(ws, "video.mp4")
	if err := os.WriteFile(src, []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	missingPrimary := filepath.Join(t.TempDir(), "does-not-exist")
	task := &task{workspace: ws, outputDir: missingPrimary, outputFiles: []string{src}}
	m.mu.Lock()
	moved := m.finalizeWorkspaceLocked(task)
	m.mu.Unlock()
	if len(moved) != 1 || !strings.HasPrefix(moved[0], p.Downloads) {
		t.Fatalf("fallback moved = %v, want a file under %s", moved, p.Downloads)
	}
	if filepath.Base(moved[0]) != "video.mp4" {
		t.Errorf("fallback file name = %s", filepath.Base(moved[0]))
	}
	if b, err := os.ReadFile(moved[0]); err != nil || string(b) != "payload" {
		t.Errorf("fallback content = %q, %v", b, err)
	}
	if _, err := os.Stat(ws); !os.IsNotExist(err) {
		t.Errorf("workspace not removed after all files moved: %v", err)
	}
}

func TestFinalizeWorkspaceUsesCurrentDefaultFallbackDir(t *testing.T) {
	base := t.TempDir()
	first := filepath.Join(base, "first")
	second := filepath.Join(base, "second")
	for _, dir := range []string{first, second} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	current := first
	m := NewManager(Options{
		MaxConcurrent:        1,
		CompletedFile:        filepath.Join(base, "completed.json"),
		ActiveWorkspacesFile: filepath.Join(base, "workspaces.json"),
		CoverDir:             filepath.Join(base, "covers"),
		DownloadsDir:         first,
		DownloadsDirFunc:     func() string { return current },
	})
	t.Cleanup(func() { _ = m.Close() })
	current = second
	ws := filepath.Join(base, "ws")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(ws, "video.mp4")
	if err := os.WriteFile(src, []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	task := &task{workspace: ws, outputDir: filepath.Join(base, "missing"), outputFiles: []string{src}}
	m.mu.Lock()
	moved := m.finalizeWorkspaceLocked(task)
	m.mu.Unlock()
	if len(moved) != 1 || filepath.Dir(moved[0]) != second {
		t.Fatalf("fallback moved = %v, want one file under current default %s", moved, second)
	}
	if b, err := os.ReadFile(moved[0]); err != nil || string(b) != "payload" {
		t.Fatalf("fallback content = %q, err=%v", b, err)
	}
}
