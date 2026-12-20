package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestParseVersionOutputs(t *testing.T) {
	cases := []struct {
		name, raw, want string
		deno            bool
	}{
		{"ytdlp simple", "2026.12.01\n", "2026.12.01", false},
		{"ytdlp warnings", "\nWARNING: something bad\n  2026.12.01  \nsecond line\n", "2026.12.01", false},
		{"ytdlp crlf", "2026.12.01\r\n", "2026.12.01", false},
		{"ytdlp empty", "", "", false},
		{"ytdlp only warnings", "WARNING: x\n\n", "", false},
		{"deno", "deno 2.5.0 (stable, release, x86_64-pc-windows-msvc)\nv8 14.0\n", "2.5.0", true},
		{"deno warning first", "WARNING: foo\ndeno 2.10.3 (stable)\n", "2.10.3", true},
		{"deno no match", "v8 14.0\ntypescript 5.9\n", "", true},
		{"deno blank", "", "", true},
	}
	for _, c := range cases {
		got := ParseYtdlpVersionOutput(c.raw)
		if c.deno {
			got = ParseDenoVersionOutput(c.raw)
		}
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestProbeVersionWithRealChildProcess(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SOOKIT_UPDATE_TEST_VERSION_OUTPUT", "\nWARNING: fake warning\ndeno 2.5.0 (stable, release)\n2026.12.01\n")
	if got := ProbeYtdlpVersion(context.Background(), exe); got != "deno 2.5.0 (stable, release)" {
		t.Fatalf("ProbeYtdlpVersion = %q", got)
	}
	// Use a separate raw output that is valid for both parsers.
	t.Setenv("SOOKIT_UPDATE_TEST_VERSION_OUTPUT", "2026.12.01\ndeno 2.5.0 (stable, release)\n")
	if got := ProbeYtdlpVersion(context.Background(), exe); got != "2026.12.01" {
		t.Fatalf("ProbeYtdlpVersion = %q", got)
	}
	if got := ProbeDenoVersion(context.Background(), exe); got != "2.5.0" {
		t.Fatalf("ProbeDenoVersion = %q", got)
	}
	if got := ProbeYtdlpVersion(context.Background(), filepath.Join(t.TempDir(), "does-not-exist.exe")); got != "" {
		t.Fatalf("missing exe probe = %q, want empty", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := ProbeYtdlpVersion(ctx, exe); got != "" {
		t.Fatalf("canceled probe = %q, want empty", got)
	}
}

func copyTestBinary(t *testing.T, dest string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, data, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(dest, 0o755)
}

func TestYtdlpPathsSourceAndBuildCommand(t *testing.T) {
	root := t.TempDir()
	toolsDir := filepath.Join(root, "tools")
	ytDir := filepath.Join(toolsDir, "yt-dlp")
	pathDir := filepath.Join(root, "pathbin")
	for _, d := range []string{ytDir, pathDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("VIDEOTOOLBOX_YTDLP_DIR", ytDir)
	t.Setenv("VIDEOTOOLBOX_TOOLS_DIR", toolsDir)
	t.Setenv("PATH", pathDir)

	if YtdlpDir() != ytDir || YtdlpExePath() != filepath.Join(ytDir, "yt-dlp.exe") || DenoExePath() != filepath.Join(ytDir, "deno.exe") {
		t.Fatalf("unexpected paths: %q %q %q", YtdlpDir(), YtdlpExePath(), DenoExePath())
	}
	if YtdlpSource() != "" || YtdlpCmd() != nil || IsYtdlpAvailable() {
		t.Fatalf("empty dirs should mean no yt-dlp: source=%q cmd=%v", YtdlpSource(), YtdlpCmd())
	}
	if _, ok := DenoPath(); ok {
		t.Fatal("DenoPath should be false when deno.exe is absent")
	}
	if _, err := BuildYtdlpCmd("--version"); err == nil {
		t.Fatal("BuildYtdlpCmd without yt-dlp should error")
	}

	ytExe := filepath.Join(ytDir, "yt-dlp.exe")
	if err := os.WriteFile(ytExe, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	denoExe := filepath.Join(ytDir, "deno.exe")
	if err := os.WriteFile(denoExe, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	if YtdlpSource() != SourceTools {
		t.Fatalf("builtin source = %q", YtdlpSource())
	}
	if cmd := YtdlpCmd(); len(cmd) != 1 || cmd[0] != ytExe {
		t.Fatalf("builtin cmd = %v", cmd)
	}
	if p, ok := DenoPath(); !ok || p != denoExe {
		t.Fatalf("DenoPath = %q %v", p, ok)
	}
	cmd, err := BuildYtdlpCmd("--version")
	if err != nil {
		t.Fatalf("BuildYtdlpCmd: %v", err)
	}
	want := []string{ytExe, "--js-runtimes", "deno:" + denoExe, "--version"}
	if !reflect.DeepEqual(cmd, want) {
		t.Fatalf("BuildYtdlpCmd = %v, want %v", cmd, want)
	}

	ffmpegDir := filepath.Join(toolsDir, "ffmpeg")
	if err := os.MkdirAll(ffmpegDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(ffmpegDir, "ffmpeg.exe"), []byte("x"), 0o644)
	cmd, _ = BuildYtdlpCmd("--version")
	if strings.Contains(strings.Join(cmd, " "), "--ffmpeg-location") {
		t.Fatalf("ffmpeg-location must require both ffmpeg.exe and ffprobe.exe: %v", cmd)
	}
	_ = os.WriteFile(filepath.Join(ffmpegDir, "ffprobe.exe"), []byte("x"), 0o644)
	cmd, _ = BuildYtdlpCmd("--version")
	want = []string{ytExe, "--js-runtimes", "deno:" + denoExe, "--ffmpeg-location", ffmpegDir, "--version"}
	if !reflect.DeepEqual(cmd, want) {
		t.Fatalf("BuildYtdlpCmd with ffmpeg = %v, want %v", cmd, want)
	}

	// Builtin wins over PATH (decision 42).
	pathExe := filepath.Join(pathDir, "yt-dlp.exe")
	if err := os.WriteFile(pathExe, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(pathExe, 0o755)
	if YtdlpSource() != SourceTools {
		t.Fatalf("builtin must win when both exist, source=%q", YtdlpSource())
	}
	if err := os.Remove(ytExe); err != nil {
		t.Fatal(err)
	}
	if YtdlpSource() != SourcePath {
		t.Fatalf("PATH fallback source = %q", YtdlpSource())
	}
	if c := YtdlpCmd(); len(c) != 1 || c[0] != pathExe {
		t.Fatalf("PATH cmd = %v, want %q", c, pathExe)
	}
	cmd, err = BuildYtdlpCmd("--version")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(cmd, " ")
	if strings.Contains(joined, "--js-runtimes") {
		t.Fatalf("PATH source must not inject --js-runtimes: %v", cmd)
	}
	if !strings.Contains(joined, "--ffmpeg-location") {
		t.Fatalf("complete bundled ffmpeg should still be used for PATH source: %v", cmd)
	}
}

func TestCheckToolsUpdateNeeded(t *testing.T) {
	dir := t.TempDir()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.NotFound(w, r)
	}))
	defer srv.Close()
	// Nothing installed: both states are install and no network lookup runs.
	c := CheckToolsUpdateNeeded(context.Background(), srv.Client(), ToolsOptions{
		Dir: dir, YtdlpURL: srv.URL + "/yt", DenoURL: srv.URL + "/deno",
	})
	if !c.YtdlpNeeded || !c.DenoNeeded || c.YtdlpState != StatusInstall || c.DenoState != StatusInstall {
		t.Fatalf("empty check = %+v", c)
	}
	if hits.Load() != 0 {
		t.Fatalf("install states should not query latest, hits=%d", hits.Load())
	}

	// Fake installed binaries print both a yt-dlp version and a deno version.
	copyTestBinary(t, filepath.Join(dir, "yt-dlp.exe"))
	copyTestBinary(t, filepath.Join(dir, "deno.exe"))
	t.Setenv("SOOKIT_UPDATE_TEST_VERSION_OUTPUT", "2026.10.01\ndeno 2.5.0 (stable, release)\n")

	srvOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/yt":
			http.Redirect(w, r, "/yt/releases/tag/2026.12.01", http.StatusFound)
		case "/deno":
			http.Redirect(w, r, "/deno/releases/tag/v2.5.0", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srvOK.Close()
	c = CheckToolsUpdateNeeded(context.Background(), srvOK.Client(), ToolsOptions{
		Dir: dir, YtdlpURL: srvOK.URL + "/yt", DenoURL: srvOK.URL + "/deno",
	})
	if c.YtdlpCurrent != "2026.10.01" || c.YtdlpLatest != "2026.12.01" {
		t.Fatalf("yt versions = %+v", c)
	}
	if !c.YtdlpNeeded || c.YtdlpState != StatusUpdate {
		t.Fatalf("yt should need update: %+v", c)
	}
	if c.DenoCurrent != "2.5.0" || c.DenoLatest != "2.5.0" || c.DenoNeeded || c.DenoState != StatusUpToDate {
		t.Fatalf("deno should be up to date: %+v", c)
	}

	// Installed but latest lookup fails -> check_failed, not up_to_date, and
	// no download is attempted (Needed=false).
	srvFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srvFail.Close()
	c = CheckToolsUpdateNeeded(context.Background(), srvFail.Client(), ToolsOptions{
		Dir: dir, YtdlpURL: srvFail.URL + "/yt", DenoURL: srvFail.URL + "/deno",
	})
	if c.YtdlpNeeded || c.YtdlpState != StatusCheckFailed || c.YtdlpCurrent != "2026.10.01" || c.YtdlpLatest != "" {
		t.Fatalf("yt check_failed = %+v", c)
	}
	if c.DenoNeeded || c.DenoState != StatusCheckFailed || c.DenoCurrent != "2.5.0" {
		t.Fatalf("deno check_failed = %+v", c)
	}
}

func TestCheckPathAndToolsYtdlpUpdate(t *testing.T) {
	root := t.TempDir()
	pathDir := filepath.Join(root, "pathbin")
	ytDir := filepath.Join(root, "tools", "yt-dlp")
	for _, d := range []string{pathDir, ytDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	copyTestBinary(t, filepath.Join(pathDir, "yt-dlp.exe"))
	t.Setenv("PATH", pathDir)
	t.Setenv("SOOKIT_UPDATE_TEST_VERSION_OUTPUT", "2026.10.01\ndeno 2.5.0 (stable)\n")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/yt-dlp/yt-dlp/releases/tag/2026.12.01", http.StatusFound)
	}))
	defer srv.Close()

	opts := ToolsOptions{Dir: ytDir, YtdlpURL: srv.URL + "/yt-dlp/yt-dlp/releases/latest/download/yt-dlp.exe"}
	// No builtin: PATH source is active, PATH check reports newer.
	res := CheckPathYtdlpUpdate(context.Background(), srv.Client(), opts)
	if res.Status != StatusNewer || res.Current != "2026.10.01" || res.Latest != "2026.12.01" {
		t.Fatalf("PATH check = %+v", res)
	}
	if res := CheckToolsYtdlpUpdate(context.Background(), srv.Client(), opts); res.Status != StatusSkipped {
		t.Fatalf("tools check without builtin = %+v", res)
	}

	// Builtin present: tools check runs, PATH check is skipped (mutually exclusive).
	copyTestBinary(t, filepath.Join(ytDir, "yt-dlp.exe"))
	if res := CheckPathYtdlpUpdate(context.Background(), srv.Client(), opts); res.Status != StatusSkipped {
		t.Fatalf("PATH check with builtin = %+v", res)
	}
	res = CheckToolsYtdlpUpdate(context.Background(), srv.Client(), opts)
	if res.Status != StatusNewer || res.Current != "2026.10.01" || res.Latest != "2026.12.01" {
		t.Fatalf("tools check = %+v", res)
	}

	sameSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/yt-dlp/yt-dlp/releases/tag/2026.10.01", http.StatusFound)
	}))
	defer sameSrv.Close()
	opts.YtdlpURL = sameSrv.URL + "/yt-dlp/yt-dlp/releases/latest/download/yt-dlp.exe"
	if res := CheckToolsYtdlpUpdate(context.Background(), sameSrv.Client(), opts); res.Status != StatusLatest || res.Current != "2026.10.01" || res.Latest != "2026.10.01" {
		t.Fatalf("tools latest check = %+v", res)
	}

	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer failSrv.Close()
	opts.YtdlpURL = failSrv.URL + "/yt"
	if res := CheckToolsYtdlpUpdate(context.Background(), failSrv.Client(), opts); res.Status != StatusFailed || res.Current != "2026.10.01" || res.Latest != "" {
		t.Fatalf("tools failed check = %+v", res)
	}
}
