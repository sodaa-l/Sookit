package download

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sookit/internal/proc"
	"sookit/internal/sniff"
)

func TestContextCancellationKillsProcessTree(t *testing.T) {
	setupFakeYTDLP(t)
	dir := t.TempDir()
	outDir := filepath.Join(dir, "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	parentHB := filepath.Join(dir, "parent.hb")
	childHB := filepath.Join(dir, "child.hb")
	childPIDFile := filepath.Join(dir, "child.pid")
	setScenario(t, fakeScenario{
		Lines:               []string{"STARTED"},
		SleepMS:             30000,
		ChildHeartbeatFile:  childHB,
		ChildPIDFile:        childPIDFile,
		ParentHeartbeatFile: parentHB,
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var lines []string
	procCalls, procPID := 0, 0
	start := time.Now()
	res, err := DownloadVideo(Options{
		URL: "u", FormatSpec: "best", OutputDir: outDir, Ctx: ctx,
		OnProcess: func(r *proc.Running) {
			procCalls++
			procPID = r.PID()
		},
		OnLine: func(s string) {
			lines = append(lines, s)
			if s == "STARTED" {
				cancel()
			}
		},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if len(res.Files) != 0 {
		t.Fatalf("Files = %v, want none on cancel", res.Files)
	}
	if procCalls != 1 || procPID <= 0 {
		t.Fatalf("OnProcess calls=%d pid=%d", procCalls, procPID)
	}
	expectArgsEqual(t, lines, []string{"STARTED"})
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("cancellation took %v", elapsed)
	}
	data, err := os.ReadFile(childPIDFile)
	if err != nil || len(data) == 0 {
		t.Fatalf("child pid file missing: %v", err)
	}
	// The fake waits for its child heartbeat before printing STARTED, and the
	// parent heartbeat goroutine starts before that; both must have existed.
	for _, hb := range []string{parentHB, childHB} {
		if _, err := os.Stat(hb); err != nil {
			t.Fatalf("heartbeat %s never appeared: %v", hb, err)
		}
		if err := os.Remove(hb); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(450 * time.Millisecond)
	for _, hb := range []string{parentHB, childHB} {
		if _, err := os.Stat(hb); err == nil {
			t.Fatalf("heartbeat %s was recreated: process survived tree kill", hb)
		}
	}
}

func TestPreCancelledContextDoesNotStartProcess(t *testing.T) {
	setupFakeYTDLP(t)
	argsFile := newArgsFile(t)
	setScenario(t, fakeScenario{ArgsFile: argsFile, Lines: []string{"SHOULD NOT RUN"}})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := 0
	_, err := DownloadVideo(Options{
		URL: "u", FormatSpec: "best", OutputDir: t.TempDir(), Ctx: ctx,
		OnProcess: func(*proc.Running) { calls++ },
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if calls != 0 {
		t.Fatalf("OnProcess called %d times for pre-cancelled context", calls)
	}
	if _, statErr := os.Stat(argsFile); !os.IsNotExist(statErr) {
		t.Fatalf("fake yt-dlp ran despite cancelled context (stat err=%v)", statErr)
	}
}

func TestContextDeadlineKillsProcess(t *testing.T) {
	setupFakeYTDLP(t)
	setScenario(t, fakeScenario{
		Lines:    []string{"STARTED"},
		SleepMS:  30000,
		ExitCode: 0,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := DownloadVideo(Options{
		URL: "u", FormatSpec: "best", OutputDir: t.TempDir(), Ctx: ctx,
		Log: func(string) {},
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("deadline cancellation took %v", elapsed)
	}
}

func TestSubtitleManifestStrictMode(t *testing.T) {
	setupFakeYTDLP(t)
	dir := t.TempDir()
	manifest := filepath.Join(dir, "请求 字幕.jsonl")
	manifestContent := "{\"en\":{\"ext\":\"vtt\",\"filepath\":\"C:\\\\x\\\\a.vtt\"}}\n"
	args := []string{
		"--ignore-config", "--no-playlist", "--skip-download", "--no-simulate", "--newline",
		"--write-subs", "--no-write-auto-subs", "--sub-langs", "^en$", "--sub-format", "vtt/srt",
		"-o", filepath.Join(dir, "source.%(ext)s"), "https://example.test/watch?v=abc",
	}

	t.Run("after_video_manifest_and_empty_result", func(t *testing.T) {
		argsFile := newArgsFile(t)
		setScenario(t, fakeScenario{
			ArgsFile:     argsFile,
			RawPrintFile: manifestContent,
			ExitCode:     0,
			Lines:        []string{"[info] Writing video subtitles to: source.vtt"},
		})
		var logs []string
		procCalls := 0
		res, err := RunArgs(RunConfig{
			Args:             args,
			Diagnostics:      true,
			SubtitleManifest: manifest,
			Log:              func(s string) { logs = append(logs, s) },
			OnProcess:        func(*proc.Running) { procCalls++ },
		})
		if err != nil {
			t.Fatalf("RunArgs: %v", err)
		}
		if res.Files == nil || len(res.Files) != 0 {
			t.Fatalf("Files = %#v, want empty non-nil", res.Files)
		}
		if procCalls != 1 {
			t.Fatalf("OnProcess calls = %d, want 1", procCalls)
		}
		data, err := os.ReadFile(manifest)
		if err != nil {
			t.Fatalf("manifest not written: %v", err)
		}
		if string(data) != manifestContent {
			t.Fatalf("manifest = %q, want %q", string(data), manifestContent)
		}
		got := readArgsFile(t, argsFile)
		if len(got) != len(args)+6 {
			t.Fatalf("argv length = %d, want %d: %q", len(got), len(args)+6, got)
		}
		expectArgsEqual(t, got[0:3], []string{"-v", "--encoding", "utf-8"})
		expectArgsEqual(t, got[3:3+len(args)], args)
		expectArgsEqual(t, got[3+len(args):], []string{
			"--print-to-file", "after_video:%(requested_subtitles)j", manifest,
		})
		if hasLine(got, "after_move:filepath") {
			t.Fatalf("manifest argv must not contain after_move:filepath: %q", got)
		}
		expectArgsEqual(t, logs, []string{"[info] Writing video subtitles to: source.vtt"})
	})

	t.Run("nonzero_exit_fails_despite_existing_artifact_and_manifest", func(t *testing.T) {
		artifact := writeTestFile(t, filepath.Join(dir, "source.vtt"), "subtitle data")
		manifest2 := filepath.Join(dir, "请求 字幕2.jsonl")
		setScenario(t, fakeScenario{
			RawPrintFile: manifestContent,
			ExitCode:     1,
			Lines: []string{
				"[download] Destination: " + artifact,
				"ERROR: subtitle download incomplete",
			},
		})
		res, err := RunArgs(RunConfig{
			Args:             args,
			Diagnostics:      true,
			SubtitleManifest: manifest2,
		})
		if err == nil {
			t.Fatal("expected strict failure on nonzero exit")
		}
		if !strings.Contains(err.Error(), "yt-dlp 执行失败: yt-dlp 退出码: 1") {
			t.Fatalf("unexpected error: %q", err.Error())
		}
		if errors.Is(err, ErrSignInRequired) {
			t.Fatalf("must not be sign-in error: %v", err)
		}
		if len(res.Files) != 0 {
			t.Fatalf("Files = %v, want none on failure", res.Files)
		}
		if _, statErr := os.Stat(manifest2); statErr != nil {
			t.Fatalf("caller manifest was removed: %v", statErr)
		}
	})

	t.Run("zero_exit_ignores_logged_destination", func(t *testing.T) {
		artifact := writeTestFile(t, filepath.Join(dir, "source.vtt"), "subtitle data")
		manifest3 := filepath.Join(dir, "请求 字幕3.jsonl")
		setScenario(t, fakeScenario{
			RawPrintFile: manifestContent,
			ExitCode:     0,
			Lines:        []string{"[download] Destination: " + artifact},
		})
		res, err := RunArgs(RunConfig{
			Args:             args,
			Diagnostics:      true,
			SubtitleManifest: manifest3,
		})
		if err != nil {
			t.Fatalf("RunArgs: %v", err)
		}
		if res.Files == nil || len(res.Files) != 0 {
			t.Fatalf("Files = %#v, want empty non-nil (manifest mode never collects logs)", res.Files)
		}
	})
}

func TestMissingYTDLP(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VIDEOTOOLBOX_TOOLS_DIR", filepath.Join(root, "tools"))
	t.Setenv("VIDEOTOOLBOX_YTDLP_DIR", filepath.Join(root, "tools", "yt-dlp"))
	t.Setenv("PATH", filepath.Join(root, "empty-path"))

	_, err := DownloadVideo(Options{URL: "u", FormatSpec: "best", OutputDir: root})
	if !errors.Is(err, sniff.ErrYTDLPNotFound) {
		t.Fatalf("DownloadVideo err = %v, want sniff.ErrYTDLPNotFound", err)
	}
	if err.Error() != "未找到 yt-dlp，请在设置页下载安装" {
		t.Fatalf("err = %q", err.Error())
	}
	_, err = RunArgs(RunConfig{Args: []string{"u"}})
	if !errors.Is(err, sniff.ErrYTDLPNotFound) {
		t.Fatalf("RunArgs err = %v, want sniff.ErrYTDLPNotFound", err)
	}
}
