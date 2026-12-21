package gifconv

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"sookit/internal/paths"
	"sookit/internal/proc"
)

// Tools holds the resolved executables. Empty YTDLP/Aria2C means unavailable.
// FFmpeg/FFprobe are never empty: when nothing is found the bare command name
// is kept, letting proc report the start failure like the Python build did.
type Tools struct {
	FFmpeg   string
	FFprobe  string
	YTDLP    string
	Aria2C   string
	ToolsDir string
	YTDLPDir string
}

func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func resolveDirs(o *Options) (toolsDir, ytdlpDir string) {
	toolsDir = o.ToolsDir
	if toolsDir == "" {
		toolsDir = paths.ToolsDir()
	}
	ytdlpDir = o.YTDLPDir
	if ytdlpDir == "" {
		if o.ToolsDir != "" {
			ytdlpDir = filepath.Join(toolsDir, "yt-dlp")
		} else {
			ytdlpDir = paths.YTDLPDir()
		}
	}
	return toolsDir, ytdlpDir
}

// LocateTools resolves ffmpeg/ffprobe/yt-dlp/aria2c with the legacy priority:
// explicit Options field, bundled tools directory, then PATH. aria2c has no
// PATH fallback (the old build only used its bundled copy).
func LocateTools(opts *Options) Tools {
	var o Options
	if opts != nil {
		o = *opts
	}
	toolsDir, ytdlpDir := resolveDirs(&o)
	t := Tools{ToolsDir: toolsDir, YTDLPDir: ytdlpDir}

	switch {
	case o.FFmpeg != "":
		t.FFmpeg = o.FFmpeg
	default:
		if p := filepath.Join(toolsDir, "ffmpeg", exeName("ffmpeg")); isFile(p) {
			t.FFmpeg = p
		} else if p, err := exec.LookPath("ffmpeg"); err == nil && strings.TrimSpace(p) != "" {
			t.FFmpeg = p
		} else {
			t.FFmpeg = "ffmpeg"
		}
	}
	switch {
	case o.FFprobe != "":
		t.FFprobe = o.FFprobe
	default:
		if p := filepath.Join(toolsDir, "ffmpeg", exeName("ffprobe")); isFile(p) {
			t.FFprobe = p
		} else if p, err := exec.LookPath("ffprobe"); err == nil && strings.TrimSpace(p) != "" {
			t.FFprobe = p
		} else {
			t.FFprobe = "ffprobe"
		}
	}
	if o.YTDLP != "" {
		t.YTDLP = o.YTDLP
	} else if p := filepath.Join(ytdlpDir, exeName("yt-dlp")); isFile(p) {
		t.YTDLP = p
	} else if p, err := exec.LookPath("yt-dlp"); err == nil && strings.TrimSpace(p) != "" {
		t.YTDLP = p
	}
	if o.Aria2C != "" {
		if isFile(o.Aria2C) {
			t.Aria2C = o.Aria2C
		}
	} else if p := filepath.Join(toolsDir, "aria2c", exeName("aria2c")); isFile(p) {
		t.Aria2C = p
	}
	return t
}

// BuildYTDLPCmd assembles the legacy build_ytdlp_cmd argv: executable,
// --js-runtimes for a bundled copy with bundled deno.exe, --ffmpeg-location
// when the bundled ffmpeg pair is complete, then args.
func BuildYTDLPCmd(opts *Options, args ...string) ([]string, error) {
	if opts == nil {
		opts = &Options{}
	}
	t := LocateTools(opts)
	if t.YTDLP == "" {
		return nil, ErrYTDLPNotFound
	}
	argv := make([]string, 0, 5+len(args))
	argv = append(argv, t.YTDLP)
	bundledYTDLP := filepath.Join(t.YTDLPDir, exeName("yt-dlp"))
	if opts.YTDLP == "" && isFile(bundledYTDLP) {
		deno := filepath.Join(t.YTDLPDir, exeName("deno"))
		if isFile(deno) {
			argv = append(argv, "--js-runtimes", "deno:"+deno)
		}
	}
	ffmpegDir := filepath.Join(t.ToolsDir, "ffmpeg")
	if isFile(filepath.Join(ffmpegDir, exeName("ffmpeg"))) && isFile(filepath.Join(ffmpegDir, exeName("ffprobe"))) {
		argv = append(argv, "--ffmpeg-location", ffmpegDir)
	}
	argv = append(argv, args...)
	return argv, nil
}

func toCommand(argv []string) proc.Command {
	return proc.Command{Path: argv[0], Args: argv[1:]}
}

// runStreaming starts argv through proc.Start, forwards trimmed lines to log,
// keeps a bounded tail, registers onProcess, and kills the whole tree when ctx
// ends first. canceled reports whether ctx ended the process.
func runStreaming(ctx context.Context, argv []string, log func(string), onProcess func(*proc.Running)) (exit proc.Exit, tail string, canceled bool, err error) {
	ctx = normalizeCtx(ctx)
	if cerr := ctx.Err(); cerr != nil {
		return proc.Exit{Code: -1}, "", true, cerr
	}
	if len(argv) == 0 {
		return proc.Exit{Code: -1}, "", false, fmt.Errorf("空命令")
	}
	var mu sync.Mutex
	var tailLines []string
	forward := func(line string) {
		for _, part := range strings.Split(line, "\r") {
			t := strings.TrimSpace(part)
			if t == "" {
				continue
			}
			mu.Lock()
			tailLines = append(tailLines, t)
			if len(tailLines) > 400 {
				tailLines = tailLines[len(tailLines)-400:]
			}
			mu.Unlock()
			if log != nil {
				log(t)
			}
		}
	}
	cmd := toCommand(argv)
	cmd.Tee = os.Stderr
	r, serr := proc.Start(cmd, forward, onProcess)
	if serr != nil {
		return proc.Exit{Code: -1, Err: serr}, "", false, serr
	}
	done := make(chan proc.Exit, 1)
	go func() { done <- r.Wait() }()
	select {
	case exit = <-done:
		if cerr := ctx.Err(); cerr != nil {
			canceled, err = true, cerr
		}
	case <-ctx.Done():
		_ = r.KillTree()
		exit = <-done
		canceled, err = true, ctx.Err()
	}
	mu.Lock()
	tail = strings.Join(tailLines, "\n")
	mu.Unlock()
	if tail == "" {
		tail = strings.TrimSpace(exit.Tail)
	}
	return exit, tail, canceled, err
}

// captureText is like runStreaming but accumulates all merged output (used for
// ffprobe key=value output and yt-dlp -J). proc.Start merges stdout/stderr; the
// old _run_ytdlp_json/ffprobe calls also accepted merged diagnostics on error.
func captureText(ctx context.Context, argv []string, log func(string), onProcess func(*proc.Running)) (out string, exit proc.Exit, canceled bool, err error) {
	ctx = normalizeCtx(ctx)
	if cerr := ctx.Err(); cerr != nil {
		return "", proc.Exit{Code: -1}, true, cerr
	}
	if len(argv) == 0 {
		return "", proc.Exit{Code: -1}, false, fmt.Errorf("空命令")
	}
	var mu sync.Mutex
	var b strings.Builder
	forward := func(line string) {
		line = strings.TrimRight(line, "\r")
		mu.Lock()
		b.WriteString(line)
		b.WriteByte('\n')
		mu.Unlock()
		if log != nil {
			if t := strings.TrimSpace(line); t != "" {
				log(t)
			}
		}
	}
	r, serr := proc.Start(toCommand(argv), forward, onProcess)
	if serr != nil {
		return "", proc.Exit{Code: -1, Err: serr}, false, serr
	}
	done := make(chan proc.Exit, 1)
	go func() { done <- r.Wait() }()
	select {
	case exit = <-done:
	case <-ctx.Done():
		_ = r.KillTree()
		exit = <-done
		canceled, err = true, ctx.Err()
	}
	// proc.Wait closes the reader right after the process exits; give the
	// reader goroutine a brief moment to deliver its final buffered lines.
	last, stable := -1, 0
	deadline := time.Now().Add(250 * time.Millisecond)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := b.Len()
		mu.Unlock()
		if n == last {
			stable++
			if stable >= 3 {
				break
			}
		} else {
			last, stable = n, 0
		}
		time.Sleep(3 * time.Millisecond)
	}
	mu.Lock()
	out = b.String()
	mu.Unlock()
	return out, exit, canceled, err
}

// captureBytesTimeout runs rawvideo capture with real cancellation: the
// process tree is killed when ctx ends (task cancel, card removal, quit) or
// the bounded read times out. Binary stdout cannot go through proc.Start's
// line reader.
func captureBytesTimeout(ctx context.Context, argv []string, timeout time.Duration) (stdout []byte, stderr string, exit proc.Exit, timedOut bool, err error) {
	ctx = normalizeCtx(ctx)
	if cerr := ctx.Err(); cerr != nil {
		return nil, "", proc.Exit{Code: -1}, false, cerr
	}
	if len(argv) == 0 {
		return nil, "", proc.Exit{Code: -1}, false, fmt.Errorf("空命令")
	}
	stdout, stderr, exit, timedOut, canceled := proc.CaptureBytesContext(ctx, toCommand(argv), timeout)
	if canceled {
		cerr := ctx.Err()
		if cerr == nil {
			cerr = exit.Err
		}
		return stdout, stderr, exit, timedOut, cerr
	}
	return stdout, stderr, exit, timedOut, nil
}

func normalizeCtx(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func clampPct(p float64) float64 {
	if math.IsNaN(p) {
		return 0
	}
	if p < 0 {
		return 0
	}
	if p > 100 {
		return 100
	}
	return p
}
