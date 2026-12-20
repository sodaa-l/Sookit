package sniff

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func writeTestFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("dummy"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func pathMissing(string) (string, error) { return "", errors.New("not found") }

func TestYTDLPStatusBundledWithDenoAndFFmpeg(t *testing.T) {
	toolsDir := t.TempDir()
	ytdlpDir := filepath.Join(toolsDir, "yt-dlp")
	exe := filepath.Join(ytdlpDir, exeName("yt-dlp"))
	deno := filepath.Join(ytdlpDir, exeName("deno"))
	ffmpegDir := filepath.Join(toolsDir, "ffmpeg")
	writeTestFile(t, exe)
	writeTestFile(t, deno)
	writeTestFile(t, filepath.Join(ffmpegDir, exeName("ffmpeg")))
	writeTestFile(t, filepath.Join(ffmpegDir, exeName("ffprobe")))
	lookedUp := false
	opts := &Options{
		ToolsDir: toolsDir,
		YTDLPDir: ytdlpDir,
		LookPath: func(string) (string, error) { lookedUp = true; return "/should/not/be/used", nil },
	}
	st := YTDLPStatus(opts)
	if st.Source != "tools" || st.YTDLP != exe {
		t.Fatalf("status = %+v", st)
	}
	if lookedUp {
		t.Errorf("PATH must not be consulted when the bundled copy exists")
	}
	if st.Deno != deno || st.FFmpegDir != ffmpegDir || st.ToolsDir != toolsDir || st.YTDLPDir != ytdlpDir {
		t.Errorf("status details = %+v", st)
	}
	wantCmd := []string{exe, "--js-runtimes", "deno:" + deno, "--ffmpeg-location", ffmpegDir}
	if strings.Join(st.Cmd, "|") != strings.Join(wantCmd, "|") {
		t.Errorf("Cmd = %v, want %v", st.Cmd, wantCmd)
	}
	if got := FindYTDLP(opts); got != exe {
		t.Errorf("FindYTDLP = %q", got)
	}
	argv, err := BuildYTDLPCmdFor(opts, "-J", "--no-warnings", "https://u")
	if err != nil {
		t.Fatalf("BuildYTDLPCmdFor: %v", err)
	}
	wantArgv := append(append([]string{}, wantCmd...), "-J", "--no-warnings", "https://u")
	if strings.Join(argv, "|") != strings.Join(wantArgv, "|") {
		t.Errorf("argv = %v, want %v", argv, wantArgv)
	}
	// Returned argv must be a fresh slice: mutating it cannot alter the Status.
	argv[0] = "mutated"
	if st2 := YTDLPStatus(opts); st2.Cmd[0] != exe {
		t.Errorf("Status.Cmd was aliased into the returned argv")
	}
}

func TestYTDLPStatusMinimalBundled(t *testing.T) {
	toolsDir := t.TempDir()
	ytdlpDir := filepath.Join(toolsDir, "yt-dlp")
	exe := filepath.Join(ytdlpDir, exeName("yt-dlp"))
	writeTestFile(t, exe)
	// Only ffmpeg present, ffprobe missing: no --ffmpeg-location. No deno.
	writeTestFile(t, filepath.Join(toolsDir, "ffmpeg", exeName("ffmpeg")))
	opts := &Options{ToolsDir: toolsDir, YTDLPDir: ytdlpDir, LookPath: pathMissing}
	st := YTDLPStatus(opts)
	if st.Source != "tools" || st.Deno != "" || st.FFmpegDir != "" {
		t.Errorf("status = %+v", st)
	}
	if len(st.Cmd) != 1 || st.Cmd[0] != exe {
		t.Errorf("Cmd = %v, want [%s]", st.Cmd, exe)
	}
	// A deno file is picked up when present.
	writeTestFile(t, filepath.Join(ytdlpDir, exeName("deno")))
	st = YTDLPStatus(opts)
	want := []string{exe, "--js-runtimes", "deno:" + filepath.Join(ytdlpDir, exeName("deno"))}
	if strings.Join(st.Cmd, "|") != strings.Join(want, "|") {
		t.Errorf("Cmd with deno = %v, want %v", st.Cmd, want)
	}
}

func TestYTDLPStatusPathFallback(t *testing.T) {
	toolsDir := t.TempDir()
	ytdlpDir := filepath.Join(toolsDir, "yt-dlp")
	if err := os.MkdirAll(ytdlpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// A deno.exe next to a missing bundled yt-dlp does not apply to PATH copies.
	writeTestFile(t, filepath.Join(ytdlpDir, exeName("deno")))
	// Bundled ffmpeg is complete and applies to every yt-dlp source.
	ffmpegDir := filepath.Join(toolsDir, "ffmpeg")
	writeTestFile(t, filepath.Join(ffmpegDir, exeName("ffmpeg")))
	writeTestFile(t, filepath.Join(ffmpegDir, exeName("ffprobe")))
	pathExe := filepath.Join(t.TempDir(), "path-yt-dlp")
	var asked string
	opts := &Options{
		ToolsDir: toolsDir,
		YTDLPDir: ytdlpDir,
		LookPath: func(name string) (string, error) { asked = name; return pathExe, nil },
	}
	st := YTDLPStatus(opts)
	if asked != "yt-dlp" {
		t.Errorf("LookPath asked for %q", asked)
	}
	if st.Source != "path" || st.YTDLP != pathExe || st.Deno != "" {
		t.Errorf("path status = %+v", st)
	}
	want := []string{pathExe, "--ffmpeg-location", ffmpegDir}
	if strings.Join(st.Cmd, "|") != strings.Join(want, "|") {
		t.Errorf("path Cmd = %v, want %v", st.Cmd, want)
	}
	// Without bundled ffmpeg the PATH copy gets no extra arguments.
	toolsDir2 := t.TempDir()
	st2 := YTDLPStatus(&Options{ToolsDir: toolsDir2, YTDLPDir: filepath.Join(toolsDir2, "yt-dlp"), LookPath: func(string) (string, error) { return pathExe, nil }})
	if st2.Source != "path" || len(st2.Cmd) != 1 || st2.Cmd[0] != pathExe {
		t.Errorf("path Cmd without ffmpeg = %+v", st2)
	}
}

func TestYTDLPStatusUnavailable(t *testing.T) {
	opts := &Options{ToolsDir: t.TempDir(), YTDLPDir: t.TempDir(), LookPath: pathMissing}
	st := YTDLPStatus(opts)
	if st.Source != "" || st.YTDLP != "" || len(st.Cmd) != 0 {
		t.Errorf("empty status = %+v", st)
	}
	if got := FindYTDLP(opts); got != "" {
		t.Errorf("FindYTDLP = %q", got)
	}
	if _, err := BuildYTDLPCmdFor(opts, "-J"); !errors.Is(err, ErrYTDLPNotFound) {
		t.Errorf("BuildYTDLPCmdFor error = %v, want ErrYTDLPNotFound", err)
	}
	if err := ErrYTDLPNotFound.Error(); err != "未找到 yt-dlp，请在设置页下载安装" {
		t.Errorf("sentinel text = %q", err)
	}
}

func testShell() (string, func(script string) []string) {
	if runtime.GOOS == "windows" {
		comspec := os.Getenv("ComSpec")
		if comspec == "" {
			comspec = "cmd.exe"
		}
		return comspec, func(script string) []string { return []string{comspec, "/c", script} }
	}
	return "/bin/sh", func(script string) []string { return []string{"/bin/sh", "-c", script} }
}

func TestRunProcCommandRealProcess(t *testing.T) {
	if runtime.GOOS == "windows" && os.Getenv("ComSpec") == "" {
		t.Skip("no cmd.exe available")
	}
	_, shell := testShell()
	res := runProcCommand(context.Background(), shell("echo hello-sniff"))
	if res.StartErr != nil || res.WaitErr != nil || res.Code != 0 {
		t.Fatalf("echo result = %+v", res)
	}
	if got := strings.TrimSpace(res.Output); got != "hello-sniff" {
		t.Errorf("echo output = %q", got)
	}
	res = runProcCommand(context.Background(), shell("echo oops 1>&2 & exit 3"))
	if res.StartErr != nil || res.WaitErr != nil || res.Code != 3 {
		t.Errorf("exit result = %+v, want code 3", res)
	}
	if !strings.Contains(res.Output, "oops") {
		t.Errorf("merged output = %q, want stderr content", res.Output)
	}
}

func TestRunProcCommandCancellation(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-specific process sleep command")
	}
	if os.Getenv("ComSpec") == "" {
		t.Skip("no cmd.exe available")
	}
	_, shell := testShell()
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	res := runProcCommand(ctx, shell("ping -n 10 127.0.0.1 > nul"))
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("cancellation did not stop the process promptly: %v (%+v)", elapsed, res)
	}
}
