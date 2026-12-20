package media

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"sookit/internal/proc"
)

func TestLineForwarderSplitsCarriageReturns(t *testing.T) {
	var lines []string
	fwd := lineForwarder(func(s string) { lines = append(lines, s) })
	fwd("frame=1\r frame=2 \r\rprogress=50%")
	want := []string{"frame=1", "frame=2", "progress=50%"}
	if !reflect.DeepEqual(lines, want) {
		t.Fatalf("forwarded lines = %#v, want %#v", lines, want)
	}
	if lineForwarder(nil) != nil {
		t.Fatal("lineForwarder(nil) should be nil")
	}
}

func TestRunFFmpegSuccessCallbacks(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	var lines []string
	var gotProc *proc.Running
	err := RunFFmpeg(ffmpeg, []string{
		"-hide_banner", "-loglevel", "info",
		"-f", "lavfi", "-i", "testsrc=duration=0.4:size=64x64:rate=5",
		"-f", "null", "-",
	}, Callbacks{
		Log:       func(s string) { lines = append(lines, s) },
		OnProcess: func(r *proc.Running) { gotProc = r },
	})
	if err != nil {
		t.Fatalf("RunFFmpeg: %v", err)
	}
	if gotProc == nil || gotProc.PID() <= 0 {
		t.Fatalf("OnProcess got %v, want started process", gotProc)
	}
	if len(lines) == 0 {
		t.Fatal("Log received no lines")
	}
	for _, ln := range lines {
		if ln == "" || strings.TrimSpace(ln) != ln {
			t.Fatalf("log line not trimmed: %q", ln)
		}
		if strings.Contains(ln, "\r") {
			t.Fatalf("log line contains raw carriage return: %q", ln)
		}
	}
}

func TestRunFFmpegFailurePaths(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	var lines []string
	err := RunFFmpeg(ffmpeg, []string{
		"-hide_banner", "-loglevel", "error",
		"-i", filepath.Join(t.TempDir(), "missing input.mp4"),
		"-f", "null", "-",
	}, Callbacks{Log: func(s string) { lines = append(lines, s) }})
	if err == nil || !strings.Contains(err.Error(), "ffmpeg 执行失败") || !strings.Contains(err.Error(), "退出码") {
		t.Fatalf("RunFFmpeg(missing input) err = %v", err)
	}
	if len(lines) == 0 {
		t.Fatal("stderr was not forwarded to Log")
	}

	if err := RunFFmpeg("sookit-no-such-ffmpeg", []string{"-version"}, Callbacks{}); err == nil || !strings.Contains(err.Error(), "ffmpeg 执行失败") {
		t.Fatalf("RunFFmpeg(bad binary) err = %v", err)
	}
	if err := RunFFmpeg("  ", []string{"-version"}, Callbacks{}); err == nil || !strings.Contains(err.Error(), "未指定程序") {
		t.Fatalf("RunFFmpeg(empty binary) err = %v", err)
	}
}

func TestRunFFmpegCancelKillsProcessTree(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	killed := make(chan struct{})
	var pid int
	start := time.Now()
	err := RunFFmpeg(ffmpeg, []string{
		"-hide_banner", "-loglevel", "error", "-re",
		"-f", "lavfi", "-i", "testsrc=duration=20:size=64x64:rate=5",
		"-f", "null", "-",
	}, Callbacks{OnProcess: func(r *proc.Running) {
		pid = r.PID()
		go func() {
			time.Sleep(250 * time.Millisecond)
			_ = r.KillTree()
			close(killed)
		}()
	}})
	elapsed := time.Since(start)
	if err == nil || !strings.Contains(err.Error(), "ffmpeg 执行失败") {
		t.Fatalf("RunFFmpeg(cancelled) err = %v", err)
	}
	select {
	case <-killed:
	case <-time.After(2 * time.Second):
		t.Fatal("cancel goroutine did not finish")
	}
	if pid <= 0 {
		t.Fatalf("PID = %d", pid)
	}
	if elapsed > 10*time.Second {
		t.Fatalf("cancellation took %v, want prompt exit", elapsed)
	}
}

func TestRunFFmpegCaptured(t *testing.T) {
	ffmpeg, _ := requireFFmpeg(t)
	var logged []string
	out, err := RunFFmpegCaptured(ffmpeg, []string{"-version"}, Callbacks{Log: func(s string) { logged = append(logged, s) }})
	if err != nil {
		t.Fatalf("RunFFmpegCaptured(-version): %v", err)
	}
	if !strings.Contains(out, "ffmpeg version") {
		t.Fatalf("captured output missing version line: %q", out)
	}
	if len(logged) == 0 {
		t.Fatal("RunFFmpegCaptured did not forward Log lines")
	}

	out, err = RunFFmpegCaptured(ffmpeg, []string{
		"-hide_banner", "-loglevel", "error",
		"-i", filepath.Join(t.TempDir(), "no such.mp4"), "-f", "null", "-",
	}, Callbacks{})
	if err == nil || !strings.Contains(err.Error(), "ffmpeg 执行失败") {
		t.Fatalf("RunFFmpegCaptured(failure) err = %v", err)
	}
	if strings.TrimSpace(out) == "" {
		t.Fatal("RunFFmpegCaptured(failure) returned no diagnostic output")
	}
	if out, err = RunFFmpegCaptured("", nil, Callbacks{}); err == nil || !strings.Contains(err.Error(), "未指定程序") {
		t.Fatalf("RunFFmpegCaptured(empty bin) = %q, %v", out, err)
	}
}

func TestRunFFmpegWithHelperExitCode(t *testing.T) {
	bin, reports := useHelper(t)
	t.Setenv("SOOKIT_MEDIA_TEST_EXIT", "3")
	err := RunFFmpeg(bin, []string{"-i", "a.mp4", "out.mkv"}, Callbacks{})
	if err == nil || !strings.Contains(err.Error(), "ffmpeg 执行失败") || !strings.Contains(err.Error(), "退出码 3") {
		t.Fatalf("RunFFmpeg(helper exit 3) err = %v", err)
	}
	rs := reports()
	if len(rs) != 1 || !reflect.DeepEqual(rs[0].Args, []string{"-i", "a.mp4", "out.mkv"}) {
		t.Fatalf("helper reports = %+v", rs)
	}
}
