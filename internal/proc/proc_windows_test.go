//go:build windows

package proc

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCaptureAndExitCode(t *testing.T) {
	out, ex := Capture(Command{Path: "cmd", Args: []string{"/c", "echo hello & echo err 1>&2 & exit /b 3"}})
	if ex.Code != 3 {
		t.Fatalf("exit = %+v, out=%q", ex, out)
	}
	if !strings.Contains(out, "hello") || !strings.Contains(out, "err") {
		t.Fatalf("merged output missing: %q", out)
	}
}

func TestStreamsLinesAndBlocksNoConsole(t *testing.T) {
	var mu sync.Mutex
	var got []string
	ex := Run(Command{Path: "cmd", Args: []string{"/c", "echo A& echo B& echo C"}}, func(line string) {
		mu.Lock()
		got = append(got, line)
		mu.Unlock()
	})
	if !ex.OK() {
		t.Fatalf("exit = %+v", ex)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(got, ",") != "A,B,C" {
		t.Fatalf("lines = %v", got)
	}
}

func TestTeeMirrorsMergedOutput(t *testing.T) {
	var buf bytes.Buffer
	var mu sync.Mutex
	var lines []string
	gotTwo := make(chan struct{})
	ex := Run(Command{
		Path: "cmd",
		Args: []string{"/c", "echo out& echo err 1>&2"},
		Tee:  &buf,
	}, func(line string) {
		mu.Lock()
		lines = append(lines, line)
		count := len(lines)
		mu.Unlock()
		if count == 2 {
			close(gotTwo)
		}
	})
	if !ex.OK() {
		t.Fatalf("exit = %+v", ex)
	}
	select {
	case <-gotTwo:
	case <-time.After(2 * time.Second):
		t.Fatal("onLine did not receive both lines")
	}
	mu.Lock()
	onLines := strings.Join(lines, "\n")
	mu.Unlock()
	if strings.Join(strings.Fields(onLines), ",") != "out,err" {
		t.Fatalf("onLine lines = %q, want out and err", onLines)
	}
	got := strings.TrimSuffix(buf.String(), "\n")
	if got != onLines {
		t.Fatalf("Tee output = %q, want the same merged stdout+stderr lines %q", got, onLines)
	}
	if strings.Join(strings.Fields(got), ",") != "out,err" {
		t.Fatalf("Tee output = %q, want out and err", got)
	}
}

func TestTeeSplitsCarriageReturnProgress(t *testing.T) {
	var buf bytes.Buffer
	teeOutput(&buf, "frame=1\rframe=2\r\rframe=3")
	if got := buf.String(); got != "frame=1\nframe=2\nframe=3\n" {
		t.Fatalf("Tee progress output = %q", got)
	}
}

func TestKillTreeCancelsChild(t *testing.T) {
	// A launcher that spawns a long-lived child; killing the launcher's tree
	// must take the child down too.
	dir := t.TempDir()
	childPid := filepath.Join(dir, "child.pid")
	script := `start "" /b powershell -NoProfile -Command "Start-Sleep -Seconds 60" & echo started & ping -n 60 127.0.0.1 >nul`
	r, err := Start(Command{Path: "cmd", Args: []string{"/c", script}}, nil, func(r *Running) {
		go func() { _ = os.WriteFile(childPid, []byte(strconv.Itoa(r.PID())), 0o644) }()
	})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(700 * time.Millisecond)
	start := time.Now()
	if err := r.KillTree(); err != nil {
		t.Fatalf("KillTree: %v", err)
	}
	done := make(chan Exit, 1)
	go func() { done <- r.Wait() }()
	select {
	case ex := <-done:
		if ex.Code == 0 {
			t.Errorf("killed process reported success: %+v", ex)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("KillTree did not stop the process tree")
	}
	if time.Since(start) > 4*time.Second {
		t.Errorf("kill took %v", time.Since(start))
	}
	// a second kill on an exited process must be harmless
	if err := r.KillTree(); err != nil {
		t.Errorf("second KillTree: %v", err)
	}
}

func TestPauseResumeProcess(t *testing.T) {
	r, err := Start(Command{Path: "cmd", Args: []string{"/c", "ping -n 30 127.0.0.1 >nul"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.KillTree(); r.Wait() }()
	time.Sleep(300 * time.Millisecond)
	if err := r.Pause(); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if err := r.Resume(); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	// pausing twice and resuming twice mirrors the queue's idempotent calls
	_ = r.Pause()
	_ = r.Resume()
}

// TestPauseResumeProcessTree reproduces the observed nested yt-dlp launcher
// chain: the registered launcher (cmd.exe) has a child (ping.exe) that emits
// output. The child must stop while the tree is paused and continue after resume.
func TestPauseResumeProcessTree(t *testing.T) {
	cmd := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	var lines atomic.Int32
	r, err := Start(Command{Path: cmd, Args: []string{"/c", "ping.exe", "-n", "60", "127.0.0.1"}}, func(string) {
		lines.Add(1)
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = r.KillTree()
		_ = r.Wait()
	}()

	deadline := time.Now().Add(5 * time.Second)
	for lines.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if lines.Load() < 2 {
		t.Fatalf("launcher tree produced %d output lines, want at least 2", lines.Load())
	}
	if err := r.Pause(); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	// Drain lines already in the pipe/reader, then verify the child produces
	// nothing more while the tree is suspended.
	time.Sleep(350 * time.Millisecond)
	pausedCount := lines.Load()
	time.Sleep(1500 * time.Millisecond)
	if got := lines.Load(); got != pausedCount {
		t.Errorf("child kept producing output while paused: lines %d -> %d", pausedCount, got)
	}
	if err := r.Resume(); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	deadline = time.Now().Add(6 * time.Second)
	for lines.Load() <= pausedCount && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := lines.Load(); got <= pausedCount {
		t.Errorf("child output did not continue after resume: lines still %d", got)
	}
	// Pause/Resume are idempotent while the same tree owns the handles.
	if err := r.Pause(); err != nil {
		t.Errorf("second Pause: %v", err)
	}
	if err := r.Pause(); err != nil {
		t.Errorf("idempotent Pause: %v", err)
	}
	if err := r.Resume(); err != nil {
		t.Errorf("second Resume: %v", err)
	}
	if err := r.Resume(); err != nil {
		t.Errorf("idempotent Resume: %v", err)
	}
}

func TestDescendantPIDsIncludesAllLevelsAndStopsAtCycles(t *testing.T) {
	parents := map[uint32][]uint32{
		10: {11, 12},
		11: {13},
		13: {14},
		14: {10}, // malformed self-referential ancestry must not loop
	}
	got := descendantPIDs(10, parents)
	slices.Sort(got)
	if want := []uint32{11, 12, 13, 14}; !slices.Equal(got, want) {
		t.Errorf("descendantPIDs(10) = %v, want %v", got, want)
	}
}

func TestCaptureBytesTimeoutKillsTree(t *testing.T) {
	start := time.Now()
	out, _, ex, timedOut := CaptureBytesTimeout(Command{Path: "cmd", Args: []string{"/c", "ping -n 30 127.0.0.1 >nul"}}, 500*time.Millisecond)
	if !timedOut || ex.Code == 0 {
		t.Fatalf("timedOut=%v ex=%+v out=%q", timedOut, ex, out)
	}
	if time.Since(start) > 4*time.Second {
		t.Fatalf("timeout took %v", time.Since(start))
	}
}

func TestCaptureBytesSeparatesBinaryStdout(t *testing.T) {
	out, _, ex := CaptureBytes(Command{Path: "cmd", Args: []string{"/c", "echo err 1>&2"}})
	if !ex.OK() || len(out) != 0 {
		t.Fatalf("stdout=%q ex=%+v", out, ex)
	}
}

func TestStartFailure(t *testing.T) {
	_, err := Start(Command{Path: filepath.Join(t.TempDir(), "nope.exe")}, nil, nil)
	if err == nil {
		t.Fatal("expected start failure")
	}
}

func TestShowWindowProcAttributes(t *testing.T) {
	hidden := platformProcAttr(false)
	if !hidden.HideWindow || hidden.CreationFlags&createNoWindow == 0 {
		t.Fatalf("default attributes = %+v, want hidden with no console", hidden)
	}
	shown := platformProcAttr(true)
	if shown.HideWindow || shown.CreationFlags&createNoWindow != 0 {
		t.Fatalf("ShowWindow attributes = %+v, want a visible window", shown)
	}
}
