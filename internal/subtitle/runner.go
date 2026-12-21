package subtitle

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"sookit/internal/paths"
	"sookit/internal/proc"
)

// Runner executes an external command with merged stdout/stderr streamed to
// onLine. Returning a non-nil error from onLine cancels the process; the same
// error is returned by the wrapper functions (cancellation is never wrapped).
// onStart, when non-nil, receives the process PID once the process exists.
// The zero value is not usable: omit Options.Runner to use the real process runner.
type Runner interface {
	Run(ctx context.Context, cmd []string, onLine func(string) error, onStart func(pid int)) (exitCode int, tail string, err error)
}

type procRunner struct{}

// Run launches cmd through internal/proc (CREATE_NO_WINDOW on Windows).
func (procRunner) Run(ctx context.Context, cmd []string, onLine func(string) error, onStart func(pid int)) (int, string, error) {
	if len(cmd) == 0 {
		return -1, "", errors.New("空命令")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return -1, "", err
	}
	var mu sync.Mutex
	var cancelErr error
	cancelCh := make(chan struct{})
	var cancelOnce sync.Once
	line := func(s string) {
		if onLine == nil {
			return
		}
		mu.Lock()
		stopped := cancelErr != nil
		mu.Unlock()
		if stopped {
			return
		}
		if err := onLine(s); err != nil {
			mu.Lock()
			if cancelErr == nil {
				cancelErr = err
			}
			mu.Unlock()
			cancelOnce.Do(func() { close(cancelCh) })
		}
	}
	r, err := proc.Start(proc.Command{Path: cmd[0], Args: cmd[1:], Tee: os.Stderr}, line, func(r *proc.Running) {
		if onStart != nil {
			onStart(r.PID())
		}
	})
	if err != nil {
		return -1, "", err
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-cancelCh:
			_ = r.KillTree()
		case <-ctx.Done():
			_ = r.KillTree()
		case <-done:
		}
	}()
	exit := r.Wait()
	close(done)
	mu.Lock()
	ce := cancelErr
	mu.Unlock()
	if ce != nil {
		return exit.Code, exit.Tail, ce
	}
	if err := ctx.Err(); err != nil {
		return exit.Code, exit.Tail, err
	}
	return exit.Code, exit.Tail, exit.Err
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// FindYtDlp resolves the yt-dlp executable: bundled tools/yt-dlp/yt-dlp.exe
// first, then PATH. bundled reports whether the tools copy was selected.
func FindYtDlp() (path string, bundled bool) {
	p := filepath.Join(paths.YTDLPDir(), "yt-dlp.exe")
	if isRegularFile(p) {
		return p, true
	}
	if found, err := exec.LookPath("yt-dlp"); err == nil {
		return found, false
	}
	return "", false
}

// findFFmpeg returns the bundled ffmpeg when present, otherwise the bare name
// so the process runner resolves it from PATH.
func findFFmpeg() string {
	p := filepath.Join(paths.ToolsDir(), "ffmpeg", "ffmpeg.exe")
	if isRegularFile(p) {
		return p
	}
	return "ffmpeg"
}

// buildYtDlpCmd mirrors old build_ytdlp_cmd: bundled yt-dlp adds the bundled
// deno JS runtime when present; a complete bundled ffmpeg pair adds
// --ffmpeg-location for every yt-dlp source. Extra options precede args.
func buildYtDlpCmd(args []string) ([]string, error) {
	exe, bundled := FindYtDlp()
	if exe == "" {
		return nil, errors.New("未找到 yt-dlp，请在设置页下载安装")
	}
	cmd := []string{exe}
	if bundled {
		deno := filepath.Join(paths.YTDLPDir(), "deno.exe")
		if isRegularFile(deno) {
			cmd = append(cmd, "--js-runtimes", "deno:"+deno)
		}
	}
	ffmpegDir := filepath.Join(paths.ToolsDir(), "ffmpeg")
	if isRegularFile(filepath.Join(ffmpegDir, "ffmpeg.exe")) && isRegularFile(filepath.Join(ffmpegDir, "ffprobe.exe")) {
		cmd = append(cmd, "--ffmpeg-location", ffmpegDir)
	}
	cmd = append(cmd, args...)
	return cmd, nil
}

// pythonRegexSpecial is the set Python 3.7+ re.escape escapes.
const pythonRegexSpecial = "()[]{}?*+-|^$\\.&~# \t\n\r\x0b\x0c"

func pythonRegexEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(pythonRegexSpecial, r) {
			b.WriteByte(92) // backslash
		}
		b.WriteRune(r)
	}
	return b.String()
}

var ffmpegTagRe = regexp.MustCompile(`^\[[^\]\s]+ @ (?:0x)?[0-9a-fA-F]+\]`)

func isYtDlpNoise(line string) bool {
	if strings.HasPrefix(line, "[debug]") || ffmpegTagRe.MatchString(line) {
		return true
	}
	for _, prefix := range []string{"frame=", "size=", "video:", "audio:", "subtitle:", "other streams:", "global headers:", "muxing overhead:"} {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

func truncateRunes(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit])
}

func containsSignIn(lines []string) bool {
	for _, line := range lines {
		if strings.Contains(strings.ToLower(line), "sign in to confirm") {
			return true
		}
	}
	return false
}

func buildYtDlpError(returncode int, errorLines []string) string {
	joined := strings.ToLower(strings.Join(errorLines, " "))
	if strings.Contains(joined, "sign in to confirm") {
		return fmt.Sprintf("YouTube 要求登录确认（未登录/被反爬拦截）：建议导入 Cookies 后重试。yt-dlp 退出码: %d", returncode)
	}
	detail := ""
	for _, line := range errorLines {
		if strings.HasPrefix(strings.ToLower(line), "error") {
			detail = " 错误: " + truncateRunes(line, 200)
			break
		}
	}
	return fmt.Sprintf("yt-dlp 退出码: %d，目标文件不存在或不完整%s", returncode, detail)
}

func dumpDiagnostics(log func(string) error, diag []string) {
	if log == nil || len(diag) == 0 {
		return
	}
	_ = log("↓ yt-dlp 详细输出尾部（诊断）：")
	start := 0
	if len(diag) > 40 {
		start = len(diag) - 40
	}
	for _, line := range diag[start:] {
		_ = log("  " + truncateRunes(line, 280))
	}
}
