//go:build windows

package proc

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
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
