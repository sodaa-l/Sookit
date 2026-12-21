//go:build windows

package queue

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"sookit/internal/proc"
)

// windowsProcessAlive reports whether pid still names a live process. A PID
// can be reused in theory, but the window here is a few seconds and the test
// only queries PIDs it created itself.
func windowsProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == 259 // STILL_ACTIVE
}

func windowsProcessSignaled(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	event, err := windows.WaitForSingleObject(h, 0)
	return err == nil && event == windows.WAIT_OBJECT_0
}

func TestCancelKillsRealProcessTreeAndCleansWorkspace(t *testing.T) {
	m, p := newTestManager(t, 1)
	c := collectEvents(m)
	defer c.stop()

	outDir := filepath.Join(t.TempDir(), "out")
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	// PowerShell is the launcher; it spawns a long-lived ping child and
	// records the child's PID. Cancelling the task must terminate the whole
	// tree, not merely the launcher.
	script := fmt.Sprintf("$p = Start-Process -FilePath ping.exe -ArgumentList '-n','120','127.0.0.1' -WindowStyle Hidden -PassThru; $p.Id | Set-Content -LiteralPath '%s' -Encoding ascii; $p.WaitForExit()", pidFile)
	procCh := make(chan *proc.Running, 1)
	executorReturned := make(chan struct{})
	exitCh := make(chan proc.Exit, 1)
	snap, err := m.AddTask(TaskSpec{
		TaskType:  TaskTypeYTDLP,
		Title:     "real-process-tree-cancel",
		OutputDir: outDir,
		Executor: func(ctx *TaskContext) error {
			r, err := proc.Start(proc.Command{
				Path: "powershell.exe",
				Args: []string{"-NoProfile", "-NonInteractive", "-Command", script},
			}, nil, nil)
			if err != nil {
				return err
			}
			ctx.SetProcess(r)
			if err := os.WriteFile(filepath.Join(ctx.WorkspaceDir(), "partial.part"), []byte("partial"), 0o644); err != nil {
				_ = r.KillTree()
				_ = r.Wait()
				return err
			}
			procCh <- r
			ex := r.Wait()
			exitCh <- ex
			close(executorReturned)
			return fmt.Errorf("launcher exited unexpectedly: code=%d err=%v", ex.Code, ex.Err)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var r *proc.Running
	select {
	case r = <-procCh:
	case <-time.After(8 * time.Second):
		t.Fatal("executor did not start the PowerShell launcher")
	}
	t.Cleanup(func() { _ = r.KillTree() })

	var childPID int
	waitFor(t, 12*time.Second, "PowerShell to write its ping child's PID", func() bool {
		b, err := os.ReadFile(pidFile)
		if err != nil {
			return false
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil || n <= 0 {
			return false
		}
		childPID = n
		return true
	})
	if childPID == r.PID() {
		t.Fatalf("child pid %d equals launcher pid; expected a separate ping process", childPID)
	}
	if !windowsProcessAlive(r.PID()) {
		t.Fatalf("launcher powershell pid %d is not alive before cancel", r.PID())
	}
	if !windowsProcessAlive(childPID) {
		t.Fatalf("child ping pid %d is not alive before cancel", childPID)
	}
	regs := readRegistry(t, p.Workspaces)
	if len(regs) != 1 {
		t.Fatalf("registry = %v, want exactly the running task's workspace", regs)
	}
	ws := regs[0]
	if _, err := os.Stat(filepath.Join(ws, "partial.part")); err != nil {
		t.Fatalf("workspace partial file missing before cancel: %v", err)
	}

	start := time.Now()
	if !m.Cancel(snap.TaskID) {
		t.Fatal("Cancel returned false for running task")
	}
	closeWithin(t, 10*time.Second, executorReturned, "executor to return after real process tree kill")
	t.Logf("cancel/executor return took %v", time.Since(start))
	waitFor(t, 8*time.Second, "child ping process to be terminated with its launcher tree", func() bool {
		return !windowsProcessAlive(childPID)
	})
	if windowsProcessAlive(childPID) {
		t.Errorf("ping child PID %d is still alive after Cancel", childPID)
	}
	select {
	case ex := <-exitCh:
		if ex.Code == 0 && ex.Err == nil {
			t.Log("launcher exited with code 0 after kill")
		}
	default:
	}
	if _, err := os.Stat(ws); !os.IsNotExist(err) {
		t.Errorf("workspace %s still exists after cancel: %v", ws, err)
	}
	if regs := readRegistry(t, p.Workspaces); len(regs) != 0 {
		t.Errorf("registry after cancel = %v, want []", regs)
	}
	if len(m.Active()) != 0 || len(m.Completed()) != 0 {
		t.Errorf("active/completed after cancel = %d/%d, want 0/0", len(m.Active()), len(m.Completed()))
	}
	for _, ev := range c.snapshot() {
		if ev.TaskID == snap.TaskID && (ev.Type == EventTaskFailed || ev.Type == EventTaskCompleted) {
			t.Errorf("cancelled real-process task emitted %s", ev.Type)
		}
	}
}

func TestPauseResumeRealProcessTree(t *testing.T) {
	m, p := newTestManager(t, 1)
	c := collectEvents(m)
	defer c.stop()
	outDir := filepath.Join(t.TempDir(), "out")
	procCh := make(chan *proc.Running, 1)
	returned := make(chan struct{})
	var lineCount int32
	snap, err := m.AddTask(TaskSpec{
		TaskType:  TaskTypeYTDLP,
		Title:     "real-process-pause-resume",
		OutputDir: outDir,
		Executor: func(ctx *TaskContext) error {
			// Match the observed yt-dlp launcher chain: cmd.exe is the registered
			// parent and the ping child is the process emitting download progress.
			// Suspending only the launcher used to leave this child running.
			cmd := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
			r, err := proc.Start(proc.Command{Path: cmd, Args: []string{"/c", "ping.exe", "-n", "60", "127.0.0.1"}}, func(line string) {
				atomic.AddInt32(&lineCount, 1)
				ctx.Log(line)
			}, nil)
			if err != nil {
				return err
			}
			ctx.SetProcess(r)
			if err := os.WriteFile(filepath.Join(ctx.WorkspaceDir(), "downloading.part"), []byte("partial"), 0o644); err != nil {
				_ = r.KillTree()
				_ = r.Wait()
				return err
			}
			procCh <- r
			ex := r.Wait()
			close(returned)
			if ex.Code == 0 {
				return nil
			}
			return fmt.Errorf("ping exit code=%d err=%v", ex.Code, ex.Err)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var r *proc.Running
	select {
	case r = <-procCh:
	case <-time.After(5 * time.Second):
		t.Fatal("executor did not start ping")
	}
	t.Cleanup(func() { _ = r.KillTree() })
	if !windowsProcessAlive(r.PID()) {
		t.Fatalf("ping pid %d is not alive after start", r.PID())
	}
	waitFor(t, 8*time.Second, "ping to emit initial output lines", func() bool {
		return atomic.LoadInt32(&lineCount) >= 2
	})

	if !m.Pause(snap.TaskID) {
		t.Fatal("Pause(running real process) = false, want true")
	}
	cur, ok := m.Get(snap.TaskID)
	if !ok || cur.Status != TaskStatusPaused {
		t.Fatalf("snapshot after Pause = %+v, ok=%v; want paused", cur, ok)
	}
	if m.HasRunning() {
		t.Error("HasRunning() = true while the only task is paused")
	}
	if m.Pause(snap.TaskID) {
		t.Error("second Pause on an already paused task = true, want false")
	}
	if !windowsProcessAlive(r.PID()) {
		t.Fatalf("ping pid %d exited instead of being suspended", r.PID())
	}

	// Let any line already in the pipe/reader make it through, then verify
	// that the suspended ping produces no further output.
	time.Sleep(350 * time.Millisecond)
	pausedCount := atomic.LoadInt32(&lineCount)
	time.Sleep(1600 * time.Millisecond)
	if got := atomic.LoadInt32(&lineCount); got != pausedCount {
		t.Errorf("child downloader output continued while paused: lines %d -> %d", pausedCount, got)
	}
	if !windowsProcessAlive(r.PID()) {
		t.Fatalf("paused ping pid %d disappeared", r.PID())
	}
	if cur, _ := m.Get(snap.TaskID); cur.Status != TaskStatusPaused {
		t.Errorf("task status while paused = %s, want paused", cur.Status)
	}
	regs := readRegistry(t, p.Workspaces)
	if len(regs) != 1 {
		t.Fatalf("paused task registry = %v, want its workspace preserved", regs)
	}
	ws := regs[0]
	if _, err := os.Stat(filepath.Join(ws, "downloading.part")); err != nil {
		t.Errorf("paused task lost workspace partial file: %v", err)
	}

	if !m.Resume(snap.TaskID) {
		t.Fatal("Resume(paused real process) = false, want true")
	}
	if m.Resume(snap.TaskID) {
		t.Error("second Resume on a running task = true, want false")
	}
	cur, _ = m.Get(snap.TaskID)
	if cur.Status != TaskStatusRunning {
		t.Fatalf("status after Resume = %s, want running", cur.Status)
	}
	if !m.HasRunning() {
		t.Error("HasRunning() = false after resuming the only task")
	}
	waitFor(t, 6*time.Second, "ping output to resume after Resume", func() bool {
		return atomic.LoadInt32(&lineCount) > pausedCount
	})

	// End the 60-second ping through the normal queue cancellation path.
	if !m.Cancel(snap.TaskID) {
		t.Fatal("Cancel after pause/resume = false, want true")
	}
	closeWithin(t, 8*time.Second, returned, "ping executor to return after Cancel")
	waitFor(t, 5*time.Second, "workspace removal after cancelling resumed ping", func() bool {
		_, err := os.Stat(ws)
		return os.IsNotExist(err)
	})
	if windowsProcessAlive(r.PID()) {
		t.Errorf("ping pid %d still alive after Cancel", r.PID())
	}
	if regs := readRegistry(t, p.Workspaces); len(regs) != 0 {
		t.Errorf("registry after cancel = %v, want []", regs)
	}
	if len(m.Active()) != 0 || len(m.Completed()) != 0 {
		t.Errorf("active/completed after cancel = %d/%d, want 0/0", len(m.Active()), len(m.Completed()))
	}
}

// TestPauseFailureRevertsToRunning ensures a failed process suspension does
// not leave the queue claiming a task is paused. The executor deliberately
// keeps a terminated Running without calling Wait, so Pause reaches ntdll
// with an ended process and fails.
func TestPauseFailureRevertsToRunning(t *testing.T) {
	m, _ := newTestManager(t, 1)
	c := collectEvents(m)
	defer c.stop()
	started := make(chan *proc.Running, 1)
	cmd := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	snap, err := m.AddTask(TaskSpec{
		TaskType: TaskTypeFFMPEG,
		Title:    "pause-failure-rolls-back",
		Executor: func(ctx *TaskContext) error {
			r, err := proc.Start(proc.Command{Path: cmd, Args: []string{"/c", "exit", "0"}}, nil, nil)
			if err != nil {
				return err
			}
			ctx.SetProcess(r)
			started <- r
			<-ctx.Done()
			_ = r.Wait()
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var ended *proc.Running
	select {
	case ended = <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("executor did not start the short-lived process")
	}
	waitFor(t, 5*time.Second, "short-lived cmd to exit before Wait is called", func() bool {
		return !windowsProcessAlive(ended.PID()) && windowsProcessSignaled(ended.PID())
	})
	if m.Pause(snap.TaskID) {
		t.Fatal("Pause(ended process) = true, want false")
	}
	cur, ok := m.Get(snap.TaskID)
	if !ok || cur.Status != TaskStatusRunning {
		t.Fatalf("snapshot after failed Pause = %+v, ok=%v; want running", cur, ok)
	}
	waitFor(t, 3*time.Second, "pause failure log event", func() bool {
		for _, ev := range c.snapshot() {
			if ev.Type == EventTaskLog && ev.TaskID == snap.TaskID && strings.HasPrefix(ev.Message, "暂停失败: ") {
				return true
			}
		}
		return false
	})
	if !m.Cancel(snap.TaskID) {
		t.Fatal("Cancel after failed Pause = false")
	}
}

func TestWorkspaceIsHiddenOnWindows(t *testing.T) {
	m, _ := newTestManager(t, 1)
	c := collectEvents(m)
	defer c.stop()
	outDir := filepath.Join(t.TempDir(), "out")
	wsCh := make(chan string, 1)
	release := make(chan struct{})
	snap, err := m.AddTask(TaskSpec{
		TaskType:  TaskTypeYTDLP,
		Title:     "hidden-workspace",
		OutputDir: outDir,
		Executor: func(ctx *TaskContext) error {
			ws := ctx.WorkspaceDir()
			wsCh <- ws
			<-release
			// Leave a final product in the workspace root so finalize moves it out
			// and removes the (empty) hidden temporary directory.
			if err := os.WriteFile(filepath.Join(ws, "hidden-output.mp4"), []byte("content"), 0o644); err != nil {
				return err
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ws := <-wsCh
	ptr, err := windows.UTF16PtrFromString(ws)
	if err != nil {
		t.Fatal(err)
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil {
		t.Fatalf("GetFileAttributes(%q): %v", ws, err)
	}
	if attrs&windows.FILE_ATTRIBUTE_HIDDEN == 0 {
		t.Errorf("workspace %s lacks FILE_ATTRIBUTE_HIDDEN (attrs=0x%x)", ws, attrs)
	}
	if attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		t.Errorf("workspace %s is not a directory (attrs=0x%x)", ws, attrs)
	}
	close(release)
	waitCompletedEvent(t, c, snap.TaskID)
	if b, err := os.ReadFile(filepath.Join(outDir, "hidden-output.mp4")); err != nil || string(b) != "content" {
		t.Errorf("hidden workspace output was not moved to out_dir: %q %v", b, err)
	}
	if _, err := os.Stat(ws); !os.IsNotExist(err) {
		t.Errorf("hidden workspace not removed after success: %v", err)
	}
}
