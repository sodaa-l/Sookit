package update

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"sookit/internal/paths"
	"sookit/internal/proc"
)

const (
	// SourceTools means the bundled tools/yt-dlp/yt-dlp.exe is active.
	SourceTools = "tools"
	// SourcePath means yt-dlp was found on PATH (only when no bundled copy exists).
	SourcePath = "path"
)

const versionProbeTimeout = 20 * time.Second

// YtdlpDir returns the bundled yt-dlp/Deno directory (paths.YTDLPDir,
// overridable with VIDEOTOOLBOX_YTDLP_DIR / SOOKIT_ROOT).
func YtdlpDir() string { return paths.YTDLPDir() }

// YtdlpExePath returns <YtdlpDir>/yt-dlp.exe.
func YtdlpExePath() string { return filepath.Join(YtdlpDir(), "yt-dlp.exe") }

// DenoExePath returns <YtdlpDir>/deno.exe.
func DenoExePath() string { return filepath.Join(YtdlpDir(), "deno.exe") }

// DenoPath returns the bundled deno.exe path when the file exists.
func DenoPath() (string, bool) {
	p := DenoExePath()
	if isFile(p) {
		return p, true
	}
	return "", false
}

// Aria2cPath returns the bundled aria2c location (<tools>/aria2c/aria2c.exe).
func Aria2cPath() string { return filepath.Join(paths.ToolsDir(), "aria2c", "aria2c.exe") }

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

func ytdlpSourceIn(dir string) string {
	if isFile(filepath.Join(dir, "yt-dlp.exe")) {
		return SourceTools
	}
	if _, err := exec.LookPath("yt-dlp"); err == nil {
		return SourcePath
	}
	return ""
}

// YtdlpSource resolves the active yt-dlp source: "tools" (built-in first,
// decision 42), "path" fallback, or "" when neither exists.
func YtdlpSource() string { return ytdlpSourceIn(YtdlpDir()) }

// YtdlpCmd returns the command prefix for yt-dlp ([builtin] or PATH exe), or
// nil when unavailable.
func YtdlpCmd() []string {
	p := filepath.Join(YtdlpDir(), "yt-dlp.exe")
	if isFile(p) {
		return []string{p}
	}
	if exe, err := exec.LookPath("yt-dlp"); err == nil {
		return []string{exe}
	}
	return nil
}

// IsYtdlpAvailable reports whether a bundled or PATH yt-dlp exists.
func IsYtdlpAvailable() bool { return YtdlpCmd() != nil }

// BuildYtdlpCmd assembles the yt-dlp command: [yt-dlp] + --js-runtimes
// deno:<path> (built-in source with deno.exe) + --ffmpeg-location <tools>/ffmpeg
// (only when ffmpeg.exe and ffprobe.exe both exist) + args, matching
// ytdlp_utils.build_ytdlp_cmd.
func BuildYtdlpCmd(args ...string) ([]string, error) {
	cmd := YtdlpCmd()
	if len(cmd) == 0 {
		return nil, errors.New("未找到 yt-dlp，请在设置页下载安装")
	}
	extra := make([]string, 0, 4)
	if YtdlpSource() == SourceTools {
		if deno, ok := DenoPath(); ok {
			extra = append(extra, "--js-runtimes", "deno:"+deno)
		}
	}
	ffmpegDir := filepath.Join(paths.ToolsDir(), "ffmpeg")
	if isFile(filepath.Join(ffmpegDir, "ffmpeg.exe")) && isFile(filepath.Join(ffmpegDir, "ffprobe.exe")) {
		extra = append(extra, "--ffmpeg-location", ffmpegDir)
	}
	out := make([]string, 0, len(cmd)+len(extra)+len(args))
	out = append(out, cmd...)
	out = append(out, extra...)
	out = append(out, args...)
	return out, nil
}

const denoVersionPattern = "deno\\s+([\\d.]+)"

func parseVersionLines(output, pattern string) string {
	var re *regexp.Regexp
	if pattern != "" {
		re = regexp.MustCompile(pattern)
	}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "WARNING") {
			continue
		}
		if re == nil {
			return line
		}
		if m := re.FindStringSubmatch(line); len(m) >= 2 {
			return m[1]
		}
	}
	return ""
}

// ParseYtdlpVersionOutput returns the first non-empty, non-WARNING line of
// "yt-dlp --version" output (the old _run_version_cmd rule with no pattern).
func ParseYtdlpVersionOutput(output string) string { return parseVersionLines(output, "") }

// ParseDenoVersionOutput returns the deno x.y.z capture from "deno --version".
func ParseDenoVersionOutput(output string) string {
	return parseVersionLines(output, denoVersionPattern)
}

func probeVersion(ctx context.Context, exe string, deno bool) string {
	if exe == "" {
		return ""
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ""
	}
	timeout := versionProbeTimeout
	if deadline, ok := ctx.Deadline(); ok {
		if rem := time.Until(deadline); rem < timeout {
			timeout = rem
		}
	}
	if timeout <= 0 {
		return ""
	}
	// internal/proc captures stdout/stderr with a wall-clock budget and kills
	// the process tree on timeout, matching the old subprocess.run(timeout=20).
	stdout, stderr, _, timedOut := proc.CaptureBytesTimeout(proc.Command{Path: exe, Args: []string{"--version"}}, timeout)
	if timedOut || ctx.Err() != nil {
		return ""
	}
	raw := string(stdout) + "\n" + stderr
	if deno {
		return ParseDenoVersionOutput(raw)
	}
	return ParseYtdlpVersionOutput(raw)
}

// ProbeYtdlpVersion runs exe --version and parses the first usable line.
// Failures (missing executable, timeout) return "".
func ProbeYtdlpVersion(ctx context.Context, exe string) string {
	return probeVersion(ctx, exe, false)
}

// ProbeDenoVersion runs exe --version and extracts "deno x.y.z".
func ProbeDenoVersion(ctx context.Context, exe string) string {
	return probeVersion(ctx, exe, true)
}

// YtdlpCurrentVersion is the built-in yt-dlp.exe version, or "" when missing/unreadable.
func YtdlpCurrentVersion(ctx context.Context) string {
	exe := YtdlpExePath()
	if !isFile(exe) {
		return ""
	}
	return ProbeYtdlpVersion(ctx, exe)
}

// DenoCurrentVersion is the built-in deno.exe version, or "" when missing/unreadable.
func DenoCurrentVersion(ctx context.Context) string {
	exe := DenoExePath()
	if !isFile(exe) {
		return ""
	}
	return ProbeDenoVersion(ctx, exe)
}

// ToolsOptions configures the tool checks and downloads. Empty string fields
// use defaults: Dir=paths.YTDLPDir(), YtdlpURL=YTDLPLatestURL,
// DenoURL=DenoLatestURL. SkipVersionCheck=true forces a download (old
// check_latest=False / skip_check). UseAria2c enables the optional aria2c
// first attempt with pure Go HTTP fallback.
type ToolsOptions struct {
	Dir               string
	YtdlpURL          string
	DenoURL           string
	SkipVersionCheck  bool
	UseAria2c         bool
	Aria2cPath        string
	Aria2cConnections int
	Progress          ProgressFunc
	OnProcess         ProcessFunc
}

func (o ToolsOptions) resolved() (dir, ytdlpURL, denoURL string) {
	dir = o.Dir
	if dir == "" {
		dir = YtdlpDir()
	}
	ytdlpURL = o.YtdlpURL
	if ytdlpURL == "" {
		ytdlpURL = YTDLPLatestURL
	}
	denoURL = o.DenoURL
	if denoURL == "" {
		denoURL = DenoLatestURL
	}
	return dir, ytdlpURL, denoURL
}

// ToolVersionCheck is the result of check_path_ytdlp_update /
// check_tools_ytdlp_update: status newer/latest/failed/skipped plus current
// and latest versions.
type ToolVersionCheck struct {
	Status  Status
	Current string
	Latest  string
}

// ToolsUpdateCheck is the old four-value check_ytdlp_deno_update_needed
// result, as named fields. States: up_to_date / update / install / check_failed.
type ToolsUpdateCheck struct {
	YtdlpNeeded  bool
	DenoNeeded   bool
	YtdlpState   Status
	DenoState    Status
	YtdlpCurrent string
	YtdlpLatest  string
	DenoCurrent  string
	DenoLatest   string
}

func checkOneToolUpdate(ctx context.Context, client *http.Client, current, latestURL string) (needed bool, state Status, latest string) {
	if current == "" {
		return true, StatusInstall, ""
	}
	l, err := LatestVersionFromURL(ctx, client, latestURL)
	if err != nil || l == "" {
		return false, StatusCheckFailed, ""
	}
	if IsToolVersionNewer(current, l) {
		return true, StatusUpdate, l
	}
	return false, StatusUpToDate, l
}

// CheckToolsUpdateNeeded checks the bundled yt-dlp and Deno against GitHub
// latest without downloading. Missing binaries report "install"; installed
// binaries whose latest lookup fails report "check_failed" (not up_to_date),
// matching decisions 16/28.
func CheckToolsUpdateNeeded(ctx context.Context, client *http.Client, opts ToolsOptions) ToolsUpdateCheck {
	dir, ytdlpURL, denoURL := opts.resolved()
	var out ToolsUpdateCheck

	ytExe := filepath.Join(dir, "yt-dlp.exe")
	curYt := ""
	if isFile(ytExe) {
		curYt = ProbeYtdlpVersion(ctx, ytExe)
	}
	out.YtdlpCurrent = curYt
	out.YtdlpNeeded, out.YtdlpState, out.YtdlpLatest = checkOneToolUpdate(ctx, client, curYt, ytdlpURL)

	denoExe := filepath.Join(dir, "deno.exe")
	curDeno := ""
	if isFile(denoExe) {
		curDeno = ProbeDenoVersion(ctx, denoExe)
	}
	out.DenoCurrent = curDeno
	out.DenoNeeded, out.DenoState, out.DenoLatest = checkOneToolUpdate(ctx, client, curDeno, denoURL)
	return out
}

// CheckPathYtdlpUpdate checks the PATH-resident yt-dlp, only when it is the
// active source (built-ins win; decision 42). It never downloads; PATH copies
// stay user-managed. Status: newer/latest/failed/skipped.
func CheckPathYtdlpUpdate(ctx context.Context, client *http.Client, opts ToolsOptions) ToolVersionCheck {
	dir, ytdlpURL, _ := opts.resolved()
	if ytdlpSourceIn(dir) != SourcePath {
		return ToolVersionCheck{Status: StatusSkipped}
	}
	exe, err := exec.LookPath("yt-dlp")
	if err != nil {
		return ToolVersionCheck{Status: StatusSkipped}
	}
	current := ProbeYtdlpVersion(ctx, exe)
	if current == "" {
		return ToolVersionCheck{Status: StatusFailed}
	}
	latest, err := LatestVersionFromURL(ctx, client, ytdlpURL)
	if err != nil || latest == "" {
		return ToolVersionCheck{Status: StatusFailed, Current: current}
	}
	if IsToolVersionNewer(current, latest) {
		return ToolVersionCheck{Status: StatusNewer, Current: current, Latest: latest}
	}
	return ToolVersionCheck{Status: StatusLatest, Current: current, Latest: latest}
}

// CheckToolsYtdlpUpdate checks the bundled yt-dlp only when it is installed
// (tools source); otherwise returns skipped. Status: newer/latest/failed/skipped.
func CheckToolsYtdlpUpdate(ctx context.Context, client *http.Client, opts ToolsOptions) ToolVersionCheck {
	dir, ytdlpURL, _ := opts.resolved()
	if ytdlpSourceIn(dir) != SourceTools {
		return ToolVersionCheck{Status: StatusSkipped}
	}
	exe := filepath.Join(dir, "yt-dlp.exe")
	if !isFile(exe) {
		return ToolVersionCheck{Status: StatusSkipped}
	}
	current := ProbeYtdlpVersion(ctx, exe)
	if current == "" {
		return ToolVersionCheck{Status: StatusFailed}
	}
	latest, err := LatestVersionFromURL(ctx, client, ytdlpURL)
	if err != nil || latest == "" {
		return ToolVersionCheck{Status: StatusFailed, Current: current}
	}
	if IsToolVersionNewer(current, latest) {
		return ToolVersionCheck{Status: StatusNewer, Current: current, Latest: latest}
	}
	return ToolVersionCheck{Status: StatusLatest, Current: current, Latest: latest}
}
