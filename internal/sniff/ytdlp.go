package sniff

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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

// DefaultTimeout bounds a single yt-dlp JSON invocation, matching the old
// _run_ytdlp_json timeout.
const DefaultTimeout = 180 * time.Second

// ErrYTDLPNotFound mirrors the old error raised when no yt-dlp executable can
// be found either in the bundled tools directory or on PATH.
var ErrYTDLPNotFound = errors.New("未找到 yt-dlp，请在设置页下载安装")

// Options overrides yt-dlp discovery locations and limits. A nil *Options, or
// zero fields, uses the old defaults: paths.ToolsDir()/paths.YTDLPDir(),
// exec.LookPath and DefaultTimeout. Tests point these at temporary trees.
type Options struct {
	// ToolsDir overrides the directory holding tools/ffmpeg and tools/yt-dlp.
	ToolsDir string
	// YTDLPDir overrides the directory holding yt-dlp.exe and deno.exe.
	YTDLPDir string
	// LookPath overrides the PATH lookup for yt-dlp; nil uses exec.LookPath.
	LookPath func(string) (string, error)
	// Timeout bounds one yt-dlp invocation; zero uses DefaultTimeout.
	Timeout time.Duration
}

// Status describes how yt-dlp will be invoked (the old get_ytdlp_source /
// get_ytdlp_cmd / build_ytdlp_cmd() result). Source is "tools" for the bundled
// copy, "path" for a PATH copy, or "" when none is available.
type Status struct {
	Source string
	// YTDLP is the executable path, empty when yt-dlp is unavailable.
	YTDLP string
	// Cmd is the base argv (executable plus automatic --js-runtimes and
	// --ffmpeg-location arguments) without any per-call arguments.
	Cmd []string
	// Deno is the bundled deno.exe path when it was attached, else "".
	Deno string
	// FFmpegDir is the bundled tools/ffmpeg directory when complete, else "".
	FFmpegDir string
	ToolsDir  string
	YTDLPDir  string
}

func normalized(opts *Options) Options {
	var o Options
	if opts != nil {
		o = *opts
	}
	if o.ToolsDir == "" {
		o.ToolsDir = paths.ToolsDir()
	}
	if o.YTDLPDir == "" {
		o.YTDLPDir = paths.YTDLPDir()
	}
	if o.LookPath == nil {
		o.LookPath = exec.LookPath
	}
	if o.Timeout <= 0 {
		o.Timeout = DefaultTimeout
	}
	return o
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

// YTDLPStatus resolves the active yt-dlp and the automatic arguments exactly
// like the Python get_ytdlp_source/get_ytdlp_cmd/build_ytdlp_cmd: bundled
// tools/yt-dlp/yt-dlp.exe wins, PATH is the fallback; --js-runtimes only for
// the bundled copy when deno.exe sits next to it; --ffmpeg-location whenever
// tools/ffmpeg has both ffmpeg and ffprobe (for every yt-dlp source).
func YTDLPStatus(opts *Options) Status {
	o := normalized(opts)
	st := Status{ToolsDir: o.ToolsDir, YTDLPDir: o.YTDLPDir}
	bundled := filepath.Join(o.YTDLPDir, exeName("yt-dlp"))
	if isFile(bundled) {
		st.Source = "tools"
		st.YTDLP = bundled
	} else if p, err := o.LookPath("yt-dlp"); err == nil && strings.TrimSpace(p) != "" {
		st.Source = "path"
		st.YTDLP = p
	} else {
		return st
	}
	cmd := []string{st.YTDLP}
	if st.Source == "tools" {
		deno := filepath.Join(o.YTDLPDir, exeName("deno"))
		if isFile(deno) {
			st.Deno = deno
			cmd = append(cmd, "--js-runtimes", "deno:"+deno)
		}
	}
	ffmpegDir := filepath.Join(o.ToolsDir, "ffmpeg")
	if isFile(filepath.Join(ffmpegDir, exeName("ffmpeg"))) && isFile(filepath.Join(ffmpegDir, exeName("ffprobe"))) {
		st.FFmpegDir = ffmpegDir
		cmd = append(cmd, "--ffmpeg-location", ffmpegDir)
	}
	st.Cmd = cmd
	return st
}

// FindYTDLP returns the active yt-dlp executable path, or "" when unavailable.
func FindYTDLP(opts *Options) string {
	return YTDLPStatus(opts).YTDLP
}

// BuildYTDLPCmd assembles the yt-dlp argv with default options.
func BuildYTDLPCmd(args ...string) ([]string, error) {
	return BuildYTDLPCmdFor(nil, args...)
}

// BuildYTDLPCmdFor assembles argv as base command + automatic arguments + args.
func BuildYTDLPCmdFor(opts *Options, args ...string) ([]string, error) {
	st := YTDLPStatus(opts)
	if st.YTDLP == "" {
		return nil, ErrYTDLPNotFound
	}
	cmd := make([]string, 0, len(st.Cmd)+len(args))
	cmd = append(cmd, st.Cmd...)
	cmd = append(cmd, args...)
	return cmd, nil
}

// processResult is the outcome of one command started for JSON capture.
type processResult struct {
	Output   string
	Code     int
	StartErr error
	WaitErr  error
}

// runCommand is swapped by tests to avoid launching a real executable.
var runCommand = runProcCommand

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *lockedBuffer) WriteString(s string) {
	b.mu.Lock()
	b.b.WriteString(s)
	b.mu.Unlock()
}

func (b *lockedBuffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Len()
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// runProcCommand starts argv through internal/proc (hidden console window),
// collects its merged output line by line, and kills the whole process tree
// when ctx ends. proc.Capture only keeps the last 400 lines, which is far too
// little for a -J document, so the stream is accumulated here instead.
func runProcCommand(ctx context.Context, argv []string) processResult {
	if len(argv) == 0 {
		return processResult{StartErr: errors.New("空命令")}
	}
	buf := &lockedBuffer{}
	running, err := proc.Start(proc.Command{Path: argv[0], Args: argv[1:]}, func(line string) {
		buf.WriteString(line)
		buf.WriteString("\n")
	}, nil)
	if err != nil {
		return processResult{StartErr: err}
	}
	exitCh := make(chan proc.Exit, 1)
	go func() { exitCh <- running.Wait() }()
	var exit proc.Exit
	select {
	case exit = <-exitCh:
	case <-ctx.Done():
		_ = running.KillTree()
		exit = <-exitCh
	}
	// Wait may return before the reader goroutine has handed over its final
	// lines; wait for the accumulated size to settle (bounded).
	deadline := time.Now().Add(2 * time.Second)
	last, stable := -1, 0
	for time.Now().Before(deadline) {
		time.Sleep(4 * time.Millisecond)
		n := buf.Len()
		if n == last {
			stable++
			if stable >= 4 {
				break
			}
		} else {
			last, stable = n, 0
		}
	}
	return processResult{Output: buf.String(), Code: exit.Code, WaitErr: exit.Err}
}

// callJSON runs yt-dlp with the old _run_ytdlp_json argument prefix and
// returns its raw stdout. extraArgs sit between the fixed prefix and the URL.
func callJSON(ctx context.Context, opts *Options, extraArgs []string, url string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	o := normalized(opts)
	args := make([]string, 0, 5+len(extraArgs))
	args = append(args, "-J", "--no-warnings", "--encoding", "utf-8")
	args = append(args, extraArgs...)
	args = append(args, url)
	argv, err := BuildYTDLPCmdFor(&o, args...)
	if err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	if err := cctx.Err(); err != nil {
		return nil, err
	}
	res := runCommand(cctx, argv)
	if res.StartErr != nil {
		if errors.Is(res.StartErr, os.ErrNotExist) {
			return nil, ErrYTDLPNotFound
		}
		return nil, res.StartErr
	}
	if err := cctx.Err(); err != nil {
		return nil, err
	}
	if res.WaitErr != nil {
		return nil, res.WaitErr
	}
	if res.Code != 0 {
		msg := strings.TrimSpace(res.Output)
		if msg == "" {
			msg = fmt.Sprintf("yt-dlp 退出码: %d", res.Code)
		}
		return nil, errors.New(msg)
	}
	return []byte(res.Output), nil
}
