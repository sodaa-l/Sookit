package gifconv

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"sookit/internal/proc"
)

// fixtureDir survives for the whole test binary so generated lavfi videos are
// reused across tests; it is removed after m.Run.
var fixtureDir string

var (
	fixtureMu    sync.Mutex
	fixturePaths = map[string]string{}
)

func TestMain(m *testing.M) {
	if mode := os.Getenv("GIFCONV_HELPER"); mode != "" {
		os.Exit(runHelper(mode))
	}
	dir, err := os.MkdirTemp("", "gifconv_fixtures_")
	if err == nil {
		fixtureDir = dir
	}
	code := m.Run()
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
	os.Exit(code)
}

func runHelper(mode string) int {
	switch mode {
	case "ytdlp":
		return fakeYTDLP()
	case "ffmpeg-sleep":
		return fakeFFmpegSleep()
	}
	fmt.Fprintf(os.Stderr, "unknown helper mode %q\n", mode)
	return 2
}

func helperEnvInt(key string) int {
	n, _ := strconv.Atoi(os.Getenv(key))
	return n
}

// fakeYTDLP is the test binary re-executed through Options.YTDLP. It records
// its argv, replays a JSON fixture for -J, or copies a source file to the -o
// template and writes the after_move path when --print-to-file is present.
func fakeYTDLP() int {
	args := os.Args[1:]
	if p := os.Getenv("GIFCONV_FAKE_ARGV_LOG"); p != "" {
		if data, err := json.Marshal(args); err == nil {
			if f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
				_, _ = f.Write(append(data, '\n'))
				_ = f.Close()
			}
		}
	}
	isJSON := false
	for _, a := range args {
		if a == "-J" {
			isJSON = true
		}
	}
	if isJSON {
		if os.Getenv("GIFCONV_FAKE_FAIL_JSON") == "1" {
			fmt.Fprintln(os.Stderr, "ERROR: fake json failure")
			return 1
		}
		infoPath := os.Getenv("GIFCONV_FAKE_INFO")
		data, err := os.ReadFile(infoPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		_, _ = os.Stdout.Write(data)
		return 0
	}
	if os.Getenv("GIFCONV_FAKE_FAIL_DOWNLOAD") == "1" {
		fmt.Fprintln(os.Stderr, "ERROR: fake download failure")
		return 1
	}
	if ms := helperEnvInt("GIFCONV_FAKE_SLEEP_MS"); ms > 0 {
		fmt.Fprintln(os.Stdout, "[download] fake download sleeping")
		time.Sleep(time.Duration(ms) * time.Millisecond)
	}
	var template, printPath string
	for i := 0; i < len(args); i++ {
		if args[i] == "-o" && i+1 < len(args) {
			template = args[i+1]
		}
		if args[i] == "--print-to-file" && i+2 < len(args) {
			printPath = args[i+2]
		}
	}
	if template == "" {
		fmt.Fprintln(os.Stderr, "ERROR: fake yt-dlp: no -o template")
		return 2
	}
	source := os.Getenv("GIFCONV_FAKE_SOURCE")
	payload, err := os.ReadFile(source)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ERROR: fake yt-dlp: source:", err)
		return 1
	}
	titles := os.Getenv("GIFCONV_FAKE_TITLES")
	if titles == "" {
		titles = "fake gif"
	}
	for _, title := range strings.Split(titles, "|") {
		out := strings.ReplaceAll(template, "%(title)s", title)
		out = strings.ReplaceAll(out, "%(ext)s", "mp4")
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := os.WriteFile(out, payload, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Fprintf(os.Stdout, "[download] Destination: %s\n", out)
		fmt.Fprintln(os.Stdout, "[download] 100% of fake file")
		if printPath != "" {
			if f, err := os.OpenFile(printPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
				fmt.Fprintln(f, out)
				_ = f.Close()
			}
		}
	}
	return 0
}

func fakeFFmpegSleep() int {
	ms := helperEnvInt("GIFCONV_HELPER_SLEEP_MS")
	if ms <= 0 {
		ms = 15000
	}
	fmt.Fprintln(os.Stdout, "fake ffmpeg sleeping")
	time.Sleep(time.Duration(ms) * time.Millisecond)
	if p := os.Getenv("GIFCONV_HELPER_MARKER"); p != "" {
		_ = os.WriteFile(p, []byte("finished"), 0o644)
	}
	return 0
}

func selfExecutable(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	return exe
}

// realVideo generates a synthetic 25fps testsrc2 MP4 once per key with the
// system ffmpeg (through internal/proc) and caches it for the test binary.
// realVideo generates a synthetic 25fps testsrc2 MP4 once per key with the
// system ffmpeg (through internal/proc) and caches it for the test binary.
func realVideo(t *testing.T, key string, width, height, rate int, duration float64, noisy bool) string {
	t.Helper()
	filter := fmt.Sprintf("testsrc2=size=%dx%d:rate=%d:duration=%.3f", width, height, rate, duration)
	crf := "28"
	if noisy {
		filter += ",noise=alls=25:allf=t+u"
		crf = "20"
	}
	return generateFixture(t, key, filter, crf)
}

// generateFixture encodes a lavfi filter once per key with the system ffmpeg
// (through internal/proc) and caches it for the test binary.
func generateFixture(t *testing.T, key, filter, crf string) string {
	t.Helper()
	fixtureMu.Lock()
	defer fixtureMu.Unlock()
	if p := fixturePaths[key]; p != "" {
		return p
	}
	if fixtureDir == "" {
		t.Fatal("fixtureDir is not initialised")
	}
	out := filepath.Join(fixtureDir, key+".mp4")
	tools := LocateTools(nil)
	argv := []string{tools.FFmpeg, "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", filter,
		"-pix_fmt", "yuv420p", "-c:v", "libx264", "-preset", "ultrafast", "-crf", crf, out}
	ex := proc.Run(proc.Command{Path: argv[0], Args: argv[1:]}, nil)
	if !ex.OK() {
		t.Fatalf("generate fixture %s failed: %s", key, ex.Tail)
	}
	fixturePaths[key] = out
	return out
}

func barsVideo(t *testing.T) string {
	// Static colour bars give exact palettes: the colour MAE is near zero, so a
	// preset starts at the lowest colour candidate and the upgrade loop is exercised.
	return generateFixture(t, "bars_320x180_25fps", "smptebars=size=320x180:rate=25:duration=0.8", "28")
}

func baseVideo(t *testing.T) string {
	return realVideo(t, "base_320x180_25fps", 320, 180, 25, 0.8, false)
}

func noisyVideo(t *testing.T) string {
	return realVideo(t, "noisy_320x180_25fps", 320, 180, 25, 0.8, true)
}

func assertGIFHeader(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read gif %s: %v", path, err)
	}
	if len(data) < 6 || string(data[:6]) != "GIF89a" {
		t.Fatalf("%s header = %q, want GIF89a", path, string(data[:min(6, len(data))]))
	}
}

func assertMonotonicProgress(t *testing.T, ps []float64) {
	t.Helper()
	if len(ps) == 0 {
		t.Fatal("no progress callbacks")
	}
	for i, p := range ps {
		if p < 0 || p > 100 {
			t.Fatalf("progress[%d] = %v out of range", i, p)
		}
		if i > 0 && p < ps[i-1] {
			t.Fatalf("progress not monotonic at %d: %v -> %v (all=%v)", i, ps[i-1], p, ps)
		}
	}
	if ps[len(ps)-1] != 100 {
		t.Fatalf("final progress = %v, want 100 (all=%v)", ps[len(ps)-1], ps)
	}
}
