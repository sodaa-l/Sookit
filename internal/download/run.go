package download

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"sookit/internal/paths"
	"sookit/internal/proc"
	"sookit/internal/sniff"
)

const (
	diagMaxLines      = 300
	diagReplayLines   = 40
	diagLineMaxRunes  = 280
	errorLineLimit    = 20
	errorLineMaxRunes = 200
	drainMaxWait      = 2 * time.Second
	drainTick         = 5 * time.Millisecond
	drainStableTicks  = 3
)

// ErrSignInRequired is returned when yt-dlp reports YouTube's login/anti-bot
// gate ("Sign in to confirm ..."). Its text matches the legacy final error
// shown instead of a generic exit code message.
var ErrSignInRequired = errors.New("YouTube 要求登录确认（未登录/被反爬拦截）：建议导入 Cookies 后重试")

// Options describes one video download. It mirrors the legacy
// Functions.download_youtube parameters, with callbacks expressed as funcs.
type Options struct {
	URL        string
	FormatSpec string
	// OutputDir is used for the output template when Workspace is empty.
	OutputDir string
	// Workspace, when non-empty, wins over OutputDir as the output directory
	// (the legacy per-task temp directory).
	Workspace        string
	RemoteComponents bool
	// ConcurrentFragments adds "-N N" only when > 1 (decision 46; 1 = off).
	ConcurrentFragments int
	UseAria2c           bool
	Aria2cConnections   int
	// ExtraArgs are inserted just before URL (after -N), e.g. --playlist-items.
	ExtraArgs []string
	Ctx       context.Context
	// Log receives human-readable UI log lines: every non-noise yt-dlp output
	// line plus generated notices (aria2c selection, 运行: ..., tolerant-exit
	// warning, diagnostics replay). When both Log and OnLine are nil, "-q" is
	// appended, reproducing the legacy no-log quiet mode. When OnLine is set
	// without Log, quiet is NOT enabled because OnLine needs progress output.
	Log func(string)
	// OnLine receives each trimmed, non-noise yt-dlp output line of this
	// process (never the generated notices), in order. Noise lines are
	// filtered only in diagnostics mode (DownloadVideo is always diagnostics,
	// matching the old download_youtube call).
	OnLine func(string)
	// OnProcess is called once after the process starts, before the first
	// Log/OnLine callback, with the handle used for pause/resume/kill.
	OnProcess func(*proc.Running)
	// OnPath receives each [download] Destination / [Merger] / [ExtractAudio]
	// path as soon as it is seen (for tracking .part files on cancellation).
	OnPath func(string)
	// ExpectedFiles is an optional list of deterministic final products. It is
	// consulted only when the after_move list and log parsing produced nothing;
	// existing files are returned and non-existent ones are skipped.
	ExpectedFiles []string
}

// Result is the outcome of a successful download. Files lists the existing
// final products (after_move list, log-parsed destination fallback, then
// ExpectedFiles / output-directory snapshot diff); an empty non-nil slice means
// the run succeeded without discoverable products (e.g. subtitle manifest mode).
type Result struct {
	Files []string
}

// RunConfig configures RunArgs, the low-level runner for an already assembled
// yt-dlp argument list (for example the subtitle download command). Args must
// NOT contain the executable or the automatic --js-runtimes/--ffmpeg-location
// arguments: RunArgs prepends those via sniff.BuildYTDLPCmdFor.
type RunConfig struct {
	Args []string
	Ctx  context.Context
	Log  func(string)
	// OnLine receives each trimmed, non-noise process line (see Options.OnLine).
	OnLine    func(string)
	OnProcess func(*proc.Running)
	OnPath    func(string)
	// Diagnostics adds -v, buffers every line (including noise, last 300) and
	// filters noise from Log/OnLine. On failure the buffered tail (last 40
	// lines) is replayed through Log.
	Diagnostics bool
	// SubtitleManifest, when non-empty, selects the legacy subtitle manifest
	// mode: --print-to-file uses after_video:%(requested_subtitles)j and writes
	// to this path; no temp list is created, exit code must be zero (no
	// tolerance), and Result.Files is always empty (the caller validates the
	// manifest).
	SubtitleManifest string
	// ScanDirs are snapshotted (top-level regular files: size + modtime) before
	// the run. If after_move and log parsing yield no products, files that are
	// new or changed after the run (excluding .part/.ytdl/.aria2/.tmp/.temp and
	// hidden files) are returned as a last-resort fallback.
	ScanDirs []string
	// ExpectedFiles are deterministic final products used as a fallback when
	// after_move/log parsing and the directory snapshot yield nothing.
	ExpectedFiles []string
}

// DownloadVideo is the primary video download entry point. It builds the
// command in the legacy order (diagnostics always on, aria2c only when enabled
// and the bundled executable exists, remote components, quiet when no output
// callback), executes it and returns the final product paths.
func DownloadVideo(opts Options) (res Result, err error) {
	return runVideo(opts)
}

// RunYTDLP is the generic structured entry point: it takes the same Options as
// DownloadVideo, builds the command with sniff.BuildYTDLPCmdFor and runs it
// through RunArgs. DownloadVideo and RunYTDLP share one implementation.
func RunYTDLP(opts Options) (res Result, err error) {
	return runVideo(opts)
}

// BuildArgs returns the yt-dlp arguments for opts WITHOUT the executable, the
// automatic Deno/ffmpeg arguments (added by sniff.BuildYTDLPCmdFor), and the
// --encoding/-v/--print-to-file arguments added by RunArgs. The order follows
// the legacy download_youtube exactly:
//
//	-f spec -o template --newline --no-overwrites --no-check-formats [-N n]
//	[extra_args...] URL [--downloader aria2c --downloader-args "aria2c:-x n -s n"]
//	[-q] [--remote-components ejs:github]
func BuildArgs(opts Options) []string {
	out := opts.Workspace
	if out == "" {
		out = opts.OutputDir
	}
	a2 := aria2cPath()
	return buildVideoArgs(opts, out, a2, isRegularFile(a2))
}

func runVideo(opts Options) (Result, error) {
	ctx := opts.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	out := opts.Workspace
	if out == "" {
		out = opts.OutputDir
	}
	a2 := aria2cPath()
	a2OK := isRegularFile(a2)
	args := buildVideoArgs(opts, out, a2, a2OK)

	// Legacy download_youtube notices, emitted before the 运行: line.
	if opts.UseAria2c && opts.Log != nil {
		if a2OK {
			opts.Log(fmt.Sprintf("使用 aria2c 下载（项目内置），连接数: %d", opts.Aria2cConnections))
		} else {
			opts.Log("警告: aria2c.exe 不存在，使用默认下载器")
		}
	}
	if opts.Log != nil {
		// The legacy log shows the command before run_ytdlp adds --encoding,
		// -v and --print-to-file; keep that shape.
		if display, err := sniff.BuildYTDLPCmdFor(nil, args...); err == nil {
			opts.Log("运行: " + strings.Join(display, " "))
		}
	}
	var scanDirs []string
	if out != "" {
		scanDirs = []string{out}
	}
	return RunArgs(RunConfig{
		Args:          args,
		Ctx:           ctx,
		Log:           opts.Log,
		OnLine:        opts.OnLine,
		OnProcess:     opts.OnProcess,
		OnPath:        opts.OnPath,
		Diagnostics:   true,
		ScanDirs:      scanDirs,
		ExpectedFiles: opts.ExpectedFiles,
	})
}

func outputTemplate(out string) string {
	if out == "" {
		return "%(title)s.%(ext)s"
	}
	return filepath.Join(out, "%(title)s.%(ext)s")
}

// aria2cPath is the bundled aria2c executable path (<toolsDir>/aria2c/aria2c.exe).
func aria2cPath() string {
	name := "aria2c"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(paths.ToolsDir(), "aria2c", name)
}

func buildVideoArgs(opts Options, out, a2Path string, aria2cOK bool) []string {
	args := make([]string, 0, 24+len(opts.ExtraArgs))
	args = append(args, "-f", opts.FormatSpec, "-o", outputTemplate(out), "--newline", "--no-overwrites")
	args = append(args, "--no-check-formats")
	if opts.ConcurrentFragments > 1 {
		args = append(args, "-N", strconv.Itoa(opts.ConcurrentFragments))
	}
	if len(opts.ExtraArgs) > 0 {
		args = append(args, opts.ExtraArgs...)
	}
	args = append(args, opts.URL)
	if opts.UseAria2c && aria2cOK {
		args = append(args, "--downloader", a2Path)
		args = append(args, "--downloader-args", fmt.Sprintf("aria2c:-x %d -s %d", opts.Aria2cConnections, opts.Aria2cConnections))
	}
	if opts.Log == nil && opts.OnLine == nil {
		args = append(args, "-q")
	}
	if opts.RemoteComponents {
		args = append(args, "--remote-components", "ejs:github")
	}
	return args
}

// RunArgs executes yt-dlp with cfg.Args and returns the collected products.
//
// The argv is built as:
//
//	sniff.BuildYTDLPCmdFor(nil, Args..., "--print-to-file", template, target)
//
// with "--encoding utf-8" inserted right after the executable and, when
// Diagnostics is set, "-v" inserted before it (legacy run_ytdlp order).
//
// Errors: a missing yt-dlp returns sniff.ErrYTDLPNotFound unchanged; context
// cancellation kills the whole process tree and returns ctx.Err(); callback
// panics are recovered, the process is killed, and the panic value is returned
// as an error instead of being masked by diagnostics; other failures are
// wrapped as "yt-dlp 执行失败: ..." (or ErrSignInRequired).
func RunArgs(cfg RunConfig) (Result, error) {
	ctx := cfg.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	// Legacy run_ytdlp creates the after_move list with tempfile.mktemp (a
	// unique path that does not exist yet); subtitle manifest mode reuses the
	// caller's manifest path and never creates a temp list.
	var tmpPath string
	if cfg.SubtitleManifest == "" {
		f, err := os.CreateTemp("", "sookit-*.ytdlp_path")
		if err != nil {
			return Result{}, fmt.Errorf("yt-dlp 执行失败: 创建产物清单失败: %v", err)
		}
		tmpPath = f.Name()
		_ = f.Close()
		_ = os.Remove(tmpPath)
		defer os.Remove(tmpPath)
	}

	printTemplate := "after_move:filepath"
	printTarget := tmpPath
	if cfg.SubtitleManifest != "" {
		printTemplate = "after_video:%(requested_subtitles)j"
		printTarget = cfg.SubtitleManifest
	}
	args := make([]string, 0, len(cfg.Args)+3)
	args = append(args, cfg.Args...)
	args = append(args, "--print-to-file", printTemplate, printTarget)

	argv, err := sniff.BuildYTDLPCmdFor(nil, args...)
	if err != nil {
		return Result{}, err
	}
	argv = insertAfterProgram(argv, "--encoding", "utf-8")
	if cfg.Diagnostics {
		argv = insertAfterProgram(argv, "-v")
	}

	var before map[string]fileStamp
	if cfg.SubtitleManifest == "" && len(cfg.ScanDirs) > 0 {
		before = takeSnapshots(cfg.ScanDirs)
	}

	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()

	st := &runState{diagnostics: cfg.Diagnostics}
	startGate := make(chan struct{})
	var lineTotal atomic.Int64
	var activeHandlers atomic.Int64
	recordPanic := func(v any) {
		st.recordPanic(v)
		cancelRun()
	}

	lineHandler := func(raw string) {
		<-startGate
		activeHandlers.Add(1)
		defer activeHandlers.Add(-1)
		lineTotal.Add(1)
		st.handleLine(raw, cfg, recordPanic)
	}
	onStart := func(r *proc.Running) {
		defer close(startGate)
		if cfg.OnProcess != nil {
			safeInvoke(func() { cfg.OnProcess(r) }, recordPanic)
		}
	}

	running, err := proc.Start(proc.Command{Path: argv[0], Args: argv[1:], Tee: os.Stderr}, lineHandler, onStart)
	if err != nil {
		return Result{}, fmt.Errorf("yt-dlp 执行失败: %w", err)
	}

	exitCh := make(chan proc.Exit, 1)
	go func() { exitCh <- running.Wait() }()
	var exit proc.Exit
	select {
	case exit = <-exitCh:
	case <-runCtx.Done():
		// Decision 9: end only this task's process tree, then reap it.
		_ = running.KillTree()
		exit = <-exitCh
	}
	// proc.Wait closes the pipe as soon as the process exits, racing the
	// reader goroutine's final callbacks; wait for in-flight handlers and a
	// short stable interval so tail lines/error lines are not lost.
	waitForHandlers(&activeHandlers, &lineTotal, drainMaxWait)
	cancelRun()

	if p := st.panicking(); p != nil {
		return Result{}, fmt.Errorf("yt-dlp 回调失败: %v", p)
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	if cfg.SubtitleManifest != "" {
		// Legacy strict manifest mode: no exit-code tolerance, no output
		// collection; the caller validates the structured manifest.
		if exit.Code != 0 || exit.Err != nil {
			errLines := st.errorCopy()
			dumpDiagnostics(cfg.Log, st.diagCopy())
			return Result{}, exitFailure(exit.Code, errLines)
		}
		return Result{Files: []string{}}, nil
	}

	// 1) after_move product list written by "--print-to-file" (most reliable).
	files := readAfterMove(tmpPath)
	// 2) Fallback: the last destination seen in the log.
	if len(files) == 0 {
		if last := st.lastDestination(); last != "" && isRegularFile(last) {
			files = []string{last}
		}
	}
	// 3) New fallbacks, only when the legacy rules found nothing: explicitly
	// expected products, then files created/modified in the output directory.
	if len(files) == 0 && len(cfg.ExpectedFiles) > 0 {
		files = existingRegularFiles(cfg.ExpectedFiles)
	}
	if len(files) == 0 && before != nil {
		files = diffSnapshots(before, cfg.ScanDirs)
	}

	if exit.Code != 0 || exit.Err != nil {
		// Decision 6: a non-zero exit (e.g. post-merge failure) is tolerated
		// only when every collected product exists and is non-empty.
		if len(files) > 0 && allNonEmptyRegular(files) {
			if cfg.Log != nil {
				msg := fmt.Sprintf("⚠ yt-dlp 退出码: %d（但目标文件存在，视为成功）", exit.Code)
				safeInvoke(func() { cfg.Log(msg) }, recordPanic)
				if p := st.panicking(); p != nil {
					return Result{}, fmt.Errorf("yt-dlp 回调失败: %v", p)
				}
			}
			return Result{Files: files}, nil
		}
		errLines := st.errorCopy()
		dumpDiagnostics(cfg.Log, st.diagCopy())
		return Result{}, exitFailure(exit.Code, errLines)
	}
	if files == nil {
		files = []string{}
	}
	return Result{Files: files}, nil
}

func insertAfterProgram(argv []string, extra ...string) []string {
	if len(argv) == 0 {
		return argv
	}
	out := make([]string, 0, len(argv)+len(extra))
	out = append(out, argv[0])
	out = append(out, extra...)
	out = append(out, argv[1:]...)
	return out
}

func waitForHandlers(active, total *atomic.Int64, max time.Duration) {
	deadline := time.Now().Add(max)
	last := int64(-1)
	stable := 0
	for time.Now().Before(deadline) {
		cur := total.Load()
		if active.Load() == 0 && cur == last {
			stable++
			if stable >= drainStableTicks {
				return
			}
		} else {
			stable = 0
		}
		last = cur
		time.Sleep(drainTick)
	}
}

// ---------- line handling ----------

type runState struct {
	mu            sync.Mutex
	diagnostics   bool
	diag          []string
	errorLines    []string
	lastDest      string
	callbackPanic any
}

var (
	destPrefixes = []string{
		"[download] Destination: ",
		"[Merger] Merging formats into ",
		"[ExtractAudio] Destination: ",
	}
	noisePrefixes = []string{
		"frame=", "size=", "video:", "audio:", "subtitle:",
		"other streams:", "global headers:", "muxing overhead:",
	}
	ffmpegTagRe = regexp.MustCompile("^\\[[^\\]\\s]+ @ [0-9a-fA-F]+\\]")
)

// isYTDLPNoise reports lines that must not reach the UI log (they still go to
// the diagnostics buffer): [debug] lines, ffmpeg component logs such as
// [https @ 0000020874d31040] Opening ... (bare hex address, decision 34) and
// ffmpeg per-frame statistics.
func isYTDLPNoise(line string) bool {
	if strings.HasPrefix(line, "[debug]") || ffmpegTagRe.MatchString(line) {
		return true
	}
	for _, p := range noisePrefixes {
		if strings.HasPrefix(line, p) {
			return true
		}
	}
	return false
}

func (s *runState) recordPanic(v any) {
	s.mu.Lock()
	if s.callbackPanic == nil {
		s.callbackPanic = v
	}
	s.mu.Unlock()
}

func (s *runState) panicking() any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.callbackPanic
}

func (s *runState) errorCopy() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.errorLines...)
}

func (s *runState) diagCopy() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.diag...)
}

func (s *runState) lastDestination() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastDest
}

func (s *runState) handleLine(raw string, cfg RunConfig, recordPanic func(any)) {
	// Python ran the child in universal-newline text mode, so bare \r also
	// separates lines; proc.Start only splits on \n, so split here too.
	for _, part := range strings.Split(raw, "\r") {
		ls := strings.TrimSpace(part)
		if ls == "" {
			continue
		}
		if s.panicking() != nil {
			return
		}

		noise := false
		s.mu.Lock()
		if s.diagnostics {
			s.diag = append(s.diag, ls)
			if len(s.diag) > diagMaxLines {
				s.diag = s.diag[len(s.diag)-diagMaxLines:]
			}
			noise = isYTDLPNoise(ls)
		}
		s.mu.Unlock()

		// Noise is filtered from Log/OnLine only in diagnostics mode; in
		// non-diagnostic mode every trimmed line is delivered (legacy rule).
		if !noise {
			if cfg.Log != nil {
				safeInvoke(func() { cfg.Log(ls) }, recordPanic)
				if s.panicking() != nil {
					return
				}
			}
			if cfg.OnLine != nil {
				safeInvoke(func() { cfg.OnLine(ls) }, recordPanic)
				if s.panicking() != nil {
					return
				}
			}
		}

		// Collect ERROR/WARNING lines (deduplicated, tail of 20).
		lower := strings.ToLower(ls)
		if strings.HasPrefix(lower, "error") || strings.Contains(lower, ": error") || strings.HasPrefix(lower, "warning") {
			clean := strings.ReplaceAll(ls, "\r", "")
			s.mu.Lock()
			if clean != "" && !containsString(s.errorLines, clean) {
				s.errorLines = append(s.errorLines, clean)
				if len(s.errorLines) > errorLineLimit {
					s.errorLines = s.errorLines[1:]
				}
			}
			s.mu.Unlock()
		}

		// Track destination-ish paths for OnPath and the last-destination
		// fallback. The legacy loop checks every prefix (no break).
		for _, prefix := range destPrefixes {
			idx := strings.Index(ls, prefix)
			if idx < 0 {
				continue
			}
			p := strings.TrimSpace(ls[idx+len(prefix):])
			p = strings.Trim(p, "\"")
			if p == "" {
				continue
			}
			s.mu.Lock()
			s.lastDest = p
			s.mu.Unlock()
			if cfg.OnPath != nil {
				safeInvoke(func() { cfg.OnPath(p) }, recordPanic)
				if s.panicking() != nil {
					return
				}
			}
		}
	}
}

func safeInvoke(fn func(), onPanic func(any)) {
	defer func() {
		if r := recover(); r != nil {
			onPanic(r)
		}
	}()
	fn()
}

func containsString(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// ---------- failure reporting ----------

// buildYTDLPErrorMessage is the legacy _build_ytdlp_error text builder.
func buildYTDLPErrorMessage(returncode int, errorLines []string) string {
	joined := strings.ToLower(strings.Join(errorLines, " "))
	if strings.Contains(joined, "sign in to confirm") {
		return fmt.Sprintf("YouTube 要求登录确认（未登录/被反爬拦截）：建议导入 Cookies 后重试。yt-dlp 退出码: %d", returncode)
	}
	detail := ""
	for _, el := range errorLines {
		if strings.HasPrefix(strings.ToLower(el), "error") {
			detail = " 错误: " + truncateRunes(el, errorLineMaxRunes)
			break
		}
	}
	return fmt.Sprintf("yt-dlp 退出码: %d，目标文件不存在或不完整%s", returncode, detail)
}

// exitFailure mirrors the legacy two-stage failure: the inner exit-code error
// is caught by the outer handler, which turns a sign-in hint into the dedicated
// message and otherwise prefixes "yt-dlp 执行失败: ".
func exitFailure(returncode int, errorLines []string) error {
	for _, el := range errorLines {
		if strings.Contains(strings.ToLower(el), "sign in to confirm") {
			return ErrSignInRequired
		}
	}
	return errors.New("yt-dlp 执行失败: " + buildYTDLPErrorMessage(returncode, errorLines))
}

// dumpDiagnostics replays the last 40 buffered diagnostic lines through log.
// It is best effort and never lets a log callback panic escape (legacy:
// _dump_diagnostics swallows exceptions).
func dumpDiagnostics(log func(string), diag []string) {
	if log == nil || len(diag) == 0 {
		return
	}
	tryLog(log, "↓ yt-dlp 详细输出尾部（诊断）：")
	tail := diag
	if len(tail) > diagReplayLines {
		tail = tail[len(tail)-diagReplayLines:]
	}
	for _, ln := range tail {
		tryLog(log, "  "+truncateRunes(ln, diagLineMaxRunes))
	}
}

func tryLog(log func(string), text string) {
	if log == nil {
		return
	}
	defer func() { _ = recover() }()
	log(text)
}

func truncateRunes(s string, n int) string {
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// ---------- artifact collection ----------

func readAfterMove(path string) []string {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil || !utf8.Valid(data) {
		return nil
	}
	var out []string
	for _, raw := range strings.FieldsFunc(string(data), func(r rune) bool { return r == '\n' || r == '\r' }) {
		p := strings.TrimSpace(raw)
		if p != "" && isRegularFile(p) {
			out = append(out, p)
		}
	}
	return out
}

func existingRegularFiles(paths []string) []string {
	var out []string
	seen := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		if p == "" {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		if isRegularFile(p) {
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	return out
}

func allNonEmptyRegular(paths []string) bool {
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 {
			return false
		}
	}
	return true
}

func isRegularFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

type fileStamp struct {
	size    int64
	modTime time.Time
}

// takeSnapshots records the top-level regular files (size + modtime) of each
// directory. Missing/unreadable directories yield no entries.
func takeSnapshots(dirs []string) map[string]fileStamp {
	snap := make(map[string]fileStamp)
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			info, err := entry.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			snap[filepath.Join(dir, entry.Name())] = fileStamp{size: info.Size(), modTime: info.ModTime()}
		}
	}
	return snap
}

// diffSnapshots returns files that are new or whose size/modtime changed,
// excluding in-progress temp artifacts. The result is sorted for determinism.
func diffSnapshots(before map[string]fileStamp, dirs []string) []string {
	after := takeSnapshots(dirs)
	var out []string
	for p, st := range after {
		if isTemporaryArtifact(filepath.Base(p)) {
			continue
		}
		if old, seen := before[p]; seen && old.size == st.size && old.modTime.Equal(st.modTime) {
			continue
		}
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func isTemporaryArtifact(name string) bool {
	lower := strings.ToLower(name)
	if strings.HasPrefix(lower, ".") {
		return true
	}
	for _, suffix := range []string{".part", ".ytdl", ".aria2", ".tmp", ".temp"} {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	return strings.Contains(lower, ".part-frag") || strings.Contains(lower, ".temp.")
}
