// Package media locates ffmpeg/ffprobe and reproduces the legacy Sookit
// media operations: subtitle burn-in, audio replacement, audio extraction,
// video duration probing and thumbnail frame capture.
//
// External programs are always launched through internal/proc so they stay
// windowless and can be paused, resumed and killed as a process tree.
package media

import (
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"sookit/internal/paths"
	"sookit/internal/proc"
)

const (
	probeTimeout = 30 * time.Second
	frameTimeout = 30 * time.Second
)

// Bins holds the resolved ffmpeg and ffprobe executables.
type Bins struct {
	FFmpeg  string
	FFprobe string
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// bundledBin mirrors Python's get_ffmpeg_path()/get_ffprobe_path() followed
// by `if not os.path.exists(path): path = "ffmpeg"`: use the bundled tool
// when present, otherwise resolve the bare name on PATH (falling back to the
// bare name so the failure surfaces through the usual ffmpeg error).
func bundledBin(file, bare string) string {
	if p := filepath.Join(paths.ToolsDir(), "ffmpeg", file); exists(p) {
		return p
	}
	if p, err := exec.LookPath(bare); err == nil {
		return p
	}
	return bare
}

// FindBins resolves ffmpeg/ffprobe: bundled <tools>/ffmpeg/*.exe first,
// then PATH, then the bare command name. Each binary is resolved
// independently, matching the legacy per-function fallback.
func FindBins() Bins {
	return Bins{
		FFmpeg:  bundledBin("ffmpeg.exe", "ffmpeg"),
		FFprobe: bundledBin("ffprobe.exe", "ffprobe"),
	}
}

// FFmpegPath returns the ffmpeg executable that media operations will use.
func FFmpegPath() string { return FindBins().FFmpeg }

// FFprobePath returns the ffprobe executable that media operations will use.
func FFprobePath() string { return FindBins().FFprobe }

// Check mirrors check_ffmpeg(): both bundled binaries exist, or both ffmpeg
// and ffprobe are available on PATH.
func Check() bool {
	if exists(filepath.Join(paths.ToolsDir(), "ffmpeg", "ffmpeg.exe")) &&
		exists(filepath.Join(paths.ToolsDir(), "ffmpeg", "ffprobe.exe")) {
		return true
	}
	_, errF := exec.LookPath("ffmpeg")
	_, errP := exec.LookPath("ffprobe")
	return errF == nil && errP == nil
}

var ffmpegVersionRe = regexp.MustCompile(`(?i)ffmpeg\s+version\s+(\S+)`)

// ParseFFmpegVersion extracts the version token from `ffmpeg -version`
// output (`ffmpeg version X.Y.Z ...`), or "" when it is absent.
func ParseFFmpegVersion(text string) string {
	m := ffmpegVersionRe.FindStringSubmatch(text)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

// FFmpegVersion runs `ffmpeg -version` and returns the parsed version token.
// The merged output is scanned because ffmpeg prints version information on
// stderr. An empty bin uses FindBins().FFmpeg.
func FFmpegVersion(bin string) (string, error) {
	if bin == "" {
		bin = FindBins().FFmpeg
	}
	out, err := RunFFmpegCaptured(bin, []string{"-version"}, Callbacks{})
	if err != nil {
		return "", err
	}
	return ParseFFmpegVersion(out), nil
}

// pythonFloatString formats a float like Python's str(float): the shortest
// round-trip representation, keeping a `.0` suffix for integral values.
func pythonFloatString(f float64) string {
	if math.IsNaN(f) {
		return "nan"
	}
	if math.IsInf(f, 1) {
		return "inf"
	}
	if math.IsInf(f, -1) {
		return "-inf"
	}
	s := strconv.FormatFloat(f, 'g', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return s
}

// ProbeDuration runs ffprobe with the legacy arguments and returns the
// container duration in seconds. An empty ffprobe uses FindBins().FFprobe.
func ProbeDuration(ffprobe, video string) (float64, error) {
	if ffprobe == "" {
		ffprobe = FindBins().FFprobe
	}
	args := []string{
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		video,
	}
	stdout, _, err := captureBytes("ffprobe", ffprobe, args, probeTimeout)
	if err != nil {
		return 0, err
	}
	text := strings.TrimSpace(string(stdout))
	if text == "" {
		return 0, errors.New("获取视频时长失败: ffprobe 未返回时长")
	}
	d, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, fmt.Errorf("获取视频时长失败: 无法解析时长 %q: %w", text, err)
	}
	return d, nil
}

// VideoDuration mirrors get_video_duration(video, log): it returns the
// duration and true, or logs `获取视频时长失败: ...` (when log is non-nil)
// and returns 0, false for every failure.
func VideoDuration(video string, log func(string)) (float64, bool) {
	d, err := ProbeDuration("", video)
	if err != nil {
		if log != nil {
			log(fmt.Sprintf("获取视频时长失败: %v", err))
		}
		return 0, false
	}
	return d, true
}

// FormatDuration formats seconds as HH:MM:SS (truncating fractional
// seconds), matching format_duration in the Python build.
func FormatDuration(seconds float64) string {
	h := int(math.Floor(seconds / 3600))
	m := int(math.Floor(math.Mod(seconds, 3600) / 60))
	s := int(math.Mod(seconds, 60))
	return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
}

// FormatFilesize mirrors format_filesize: empty for zero, otherwise one
// decimal place with B/KB/MB/GB (and TB beyond GB), no space before unit.
func FormatFilesize(bytesVal int64) string {
	if bytesVal == 0 {
		return ""
	}
	v := float64(bytesVal)
	for _, unit := range []string{"B", "KB", "MB", "GB"} {
		if v < 1024 {
			return fmt.Sprintf("%.1f%s", v, unit)
		}
		v /= 1024
	}
	return fmt.Sprintf("%.1fTB", v)
}

// captureBytes runs a helper through proc and reports the usual legacy error
// text (`<name> 执行失败: ...`) on timeout, start failure or non-zero exit.
func captureBytes(name, bin string, args []string, timeout time.Duration) ([]byte, string, error) {
	if strings.TrimSpace(bin) == "" {
		return nil, "", fmt.Errorf("%s 执行失败: 未指定程序", name)
	}
	stdout, stderr, ex, timedOut := proc.CaptureBytesTimeout(proc.Command{Path: bin, Args: args}, timeout)
	if timedOut {
		return stdout, stderr, fmt.Errorf("%s 执行失败: 超时（%s）", name, timeout)
	}
	if ex.Err != nil && ex.Code == -1 {
		return stdout, stderr, fmt.Errorf("%s 执行失败: %v", name, ex.Err)
	}
	if ex.Code != 0 {
		detail := fmt.Sprintf("退出码 %d", ex.Code)
		if tail := lastNonEmptyLine(stderr); tail != "" {
			detail += ": " + clipLine(tail, 300)
		}
		return stdout, stderr, fmt.Errorf("%s 执行失败: %s", name, detail)
	}
	return stdout, stderr, nil
}

func exitDetail(ex proc.Exit) string {
	detail := fmt.Sprintf("退出码 %d", ex.Code)
	if ex.Err != nil && ex.Code == -1 {
		detail += ": " + ex.Err.Error()
	}
	if tail := lastNonEmptyLine(ex.Tail); tail != "" {
		detail += ": " + clipLine(tail, 300)
	}
	return detail
}

func lastNonEmptyLine(text string) string {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(lines[i]); s != "" {
			return s
		}
	}
	return ""
}

func clipLine(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
