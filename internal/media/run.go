package media

import (
	"fmt"
	"os"
	"strings"
	"sync"

	"sookit/internal/proc"
)

// Callbacks carries the legacy run_ffmpeg callbacks. Log receives each
// trimmed output line (stderr is merged into stdout, like the Python build).
// OnProcess is called once the process exists so the caller can keep the
// *proc.Running for pause/resume/kill; it runs on the caller's goroutine.
type Callbacks struct {
	Log       func(string)
	OnProcess func(*proc.Running)
}

// RunFFmpeg starts bin with args through internal/proc, forwards every
// trimmed output line to cb.Log (splitting carriage-return progress updates
// as Python universal newlines did), waits for exit and returns nil on exit
// code 0. Failures are reported as `ffmpeg 执行失败: ...`.
func RunFFmpeg(bin string, args []string, cb Callbacks) error {
	return runFFmpegCommand(proc.Command{Path: bin, Args: args, Tee: os.Stderr}, cb)
}

func runFFmpegCommand(cmd proc.Command, cb Callbacks) error {
	if strings.TrimSpace(cmd.Path) == "" {
		return fmt.Errorf("ffmpeg 执行失败: 未指定程序")
	}
	r, err := proc.Start(cmd, lineForwarder(cb.Log), cb.OnProcess)
	if err != nil {
		return fmt.Errorf("ffmpeg 执行失败: %v", err)
	}
	ex := r.Wait()
	if ex.Err != nil || ex.Code != 0 {
		return fmt.Errorf("ffmpeg 执行失败: %s", exitDetail(ex))
	}
	return nil
}

// lineForwarder mimics Python's universal-newline readline plus strip(): the
// ffmpeg progress meter uses bare carriage returns, so embedded \r segments
// are emitted as separate trimmed lines.
func lineForwarder(log func(string)) func(string) {
	if log == nil {
		return nil
	}
	return func(line string) {
		for _, part := range strings.Split(line, "\r") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				log(trimmed)
			}
		}
	}
}

// RunFFmpegCaptured behaves like RunFFmpeg without the console mirror and
// additionally returns the merged output (at most the last 400 trimmed lines),
// even when the command fails. cb.Log, when non-nil, still receives every line.
func RunFFmpegCaptured(bin string, args []string, cb Callbacks) (string, error) {
	var (
		mu       sync.Mutex
		lines    []string
		finished bool
	)
	userLog := cb.Log
	capCB := cb
	capCB.Log = func(line string) {
		mu.Lock()
		if !finished {
			lines = append(lines, line)
			if len(lines) > 400 {
				lines = lines[len(lines)-400:]
			}
		}
		mu.Unlock()
		if userLog != nil {
			userLog(line)
		}
	}
	err := runFFmpegCommand(proc.Command{Path: bin, Args: args}, capCB)
	mu.Lock()
	finished = true
	out := strings.Join(lines, "\n")
	mu.Unlock()
	return out, err
}
