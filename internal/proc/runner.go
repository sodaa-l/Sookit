package proc

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Command describes one external program invocation.
type Command struct {
	Path string
	Args []string
	Dir  string
	Env  []string
	// ShowWindow lets a GUI program (for example Explorer, started to reveal
	// a folder) create its window normally. Background CLI launches leave it
	// false and stay hidden with no console window.
	ShowWindow bool
	// Tee, when non-nil, receives the merged stdout/stderr lines in addition
	// to the onLine callback. Carriage-return progress segments are written
	// as separate lines so ffmpeg's live meter stays readable. Callers that
	// want task output in the launching terminal set this to os.Stderr;
	// probes and metadata captures leave it nil.
	Tee io.Writer
}

// Exit is the result of a finished process.
type Exit struct {
	Code int    // process exit code; -1 when it could not be determined
	Err  error  // non-nil only when waiting failed for a reason other than a non-zero exit
	Tail string // last lines of merged stdout/stderr for error diagnostics
}

// OK reports a zero exit.
func (e Exit) OK() bool { return e.Code == 0 && e.Err == nil }

// Running is a started process. All methods are safe for concurrent use.
type Running struct {
	cmd     *exec.Cmd
	pid     int
	mu      sync.Mutex
	done    bool
	tail    []string
	reader  io.ReadCloser
	pauseMu sync.Mutex
	pause   pauseState
}

// Start launches c with no console window and streams merged stdout+stderr
// to onLine and any c.Tee mirror. onLine runs on the reader goroutine and
// must not block on the UI thread. onStart, when non-nil, is called once the
// process exists.
func Start(c Command, onLine func(string), onStart func(*Running)) (*Running, error) {
	if strings.TrimSpace(c.Path) == "" {
		return nil, errors.New("proc: empty program path")
	}
	cmd := exec.Command(c.Path, c.Args...)
	cmd.Dir = c.Dir
	if len(c.Env) > 0 {
		cmd.Env = c.Env
	} else {
		cmd.Env = os.Environ()
	}
	cmd.SysProcAttr = platformProcAttr(c.ShowWindow)
	cmd.WaitDelay = 0
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout = pw
	cmd.Stderr = pw
	cmd.Stdin = nil
	if err := cmd.Start(); err != nil {
		pr.Close()
		pw.Close()
		return nil, err
	}
	pw.Close()
	r := &Running{cmd: cmd, pid: cmd.Process.Pid, reader: pr}
	go r.readLoop(c.Tee, onLine)
	if onStart != nil {
		onStart(r)
	}
	return r, nil
}

func (r *Running) readLoop(tee io.Writer, onLine func(string)) {
	rd := bufio.NewReaderSize(r.reader, 64*1024)
	for {
		line, err := rd.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimRight(line, "\r\n")
			r.mu.Lock()
			r.tail = append(r.tail, line)
			if len(r.tail) > 400 {
				r.tail = r.tail[len(r.tail)-400:]
			}
			r.mu.Unlock()
			if tee != nil {
				teeOutput(tee, line)
			}
			if onLine != nil {
				onLine(line)
			}
		}
		if err != nil {
			return
		}
	}
}

var teeMu sync.Mutex

// teeOutput writes one diagnostic line to the caller's console writer.
// A failed write is non-fatal: console output is a diagnostic mirror and
// must never break a running task. The lock keeps lines from concurrent
// tasks from interleaving.
func teeOutput(w io.Writer, line string) {
	teeMu.Lock()
	defer teeMu.Unlock()
	for _, part := range strings.Split(line, "\r") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		_, _ = fmt.Fprintln(w, part)
	}
}

func (r *Running) PID() int { return r.pid }

// Wait blocks until the process exits and its output has been drained.
func (r *Running) Wait() Exit {
	err := r.cmd.Wait()
	r.mu.Lock()
	r.done = true
	r.mu.Unlock()
	r.closePause()
	r.reader.Close()
	r.mu.Lock()
	tail := strings.Join(r.tail, "\n")
	r.mu.Unlock()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			return Exit{Code: -1, Err: err, Tail: tail}
		}
	}
	return Exit{Code: code, Tail: tail}
}

// Pause suspends the process and its descendants. On Windows it snapshots
// the process tree, suspends the root first (so it cannot spawn more
// children), then suspends descendants and repeats until no new ones appear;
// the retained handles are resumed in reverse order. This is required for
// launcher chains (for example a scoop shim and PyInstaller child process)
// and for external downloaders such as aria2c. A finished process is a no-op.
func (r *Running) Pause() error {
	r.pauseMu.Lock()
	defer r.pauseMu.Unlock()
	r.mu.Lock()
	done := r.done
	r.mu.Unlock()
	if done {
		return nil
	}
	return r.pause.suspend(r.pid)
}

// Resume resumes the process tree suspended by Pause.
func (r *Running) Resume() error {
	r.pauseMu.Lock()
	defer r.pauseMu.Unlock()
	return r.pause.resume()
}

// closePause releases any handles retained by Pause. It runs after Wait so a
// later Pause cannot act on a reused PID, and never resumes a process that
// was killed while paused.
func (r *Running) closePause() {
	r.pauseMu.Lock()
	r.pause.close()
	r.pauseMu.Unlock()
}

// KillTree terminates the process and its descendants. A process that has
// already exited yields no error: the task is already accomplished.
func (r *Running) KillTree() error {
	r.mu.Lock()
	done := r.done
	r.mu.Unlock()
	if done {
		return nil
	}
	if err := killTree(r.pid); err != nil {
		if r.cmd.Process != nil {
			_ = r.cmd.Process.Kill()
		}
		return err
	}
	return nil
}

// PausePID and ResumePID act on one arbitrary pid. Queue workers use
// Running.Pause/Resume so the whole process tree is controlled.
func PausePID(pid int) error  { return setPaused(pid, false) }
func ResumePID(pid int) error { return setPaused(pid, true) }

// KillTreePID terminates an arbitrary process tree.
func KillTreePID(pid int) error { return killTree(pid) }

// Run starts c, forwards lines to onLine, waits, and returns the exit.
func Run(c Command, onLine func(string)) Exit {
	r, err := Start(c, onLine, nil)
	if err != nil {
		return Exit{Code: -1, Err: fmt.Errorf("启动进程失败: %w", err)}
	}
	return r.Wait()
}

// CaptureBytes runs c with stdout and stderr kept apart and byte-exact, for
// binary payloads such as a JPEG frame piped out of ffmpeg image2pipe. The
// process still starts with no console window.
func CaptureBytes(c Command) (stdout []byte, stderr string, ex Exit) {
	cmd := exec.Command(c.Path, c.Args...)
	cmd.Dir = c.Dir
	if len(c.Env) > 0 {
		cmd.Env = c.Env
	} else {
		cmd.Env = os.Environ()
	}
	cmd.SysProcAttr = platformProcAttr(c.ShowWindow)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			ex = Exit{Code: ee.ExitCode(), Tail: errb.String()}
		} else {
			ex = Exit{Code: -1, Err: err, Tail: errb.String()}
		}
	} else {
		ex = Exit{Tail: errb.String()}
	}
	return out.Bytes(), errb.String(), ex
}

// CaptureBytesTimeout is CaptureBytes with a wall-clock budget. On expiry the
// entire process tree is terminated and timedOut is true. A non-positive
// timeout means no limit.
func CaptureBytesTimeout(c Command, timeout time.Duration) (stdout []byte, stderr string, ex Exit, timedOut bool) {
	cmd := exec.Command(c.Path, c.Args...)
	cmd.Dir = c.Dir
	if len(c.Env) > 0 {
		cmd.Env = c.Env
	} else {
		cmd.Env = os.Environ()
	}
	cmd.SysProcAttr = platformProcAttr(c.ShowWindow)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Start(); err != nil {
		return nil, "", Exit{Code: -1, Err: err}, false
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var timer *time.Timer
	var tick <-chan time.Time
	if timeout > 0 {
		timer = time.NewTimer(timeout)
		defer timer.Stop()
		tick = timer.C
	}
	var err error
	select {
	case err = <-done:
	case <-tick:
		timedOut = true
		_ = killTree(cmd.Process.Pid)
		_ = cmd.Process.Kill()
		err = <-done
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			ex = Exit{Code: ee.ExitCode(), Tail: errb.String()}
		} else {
			ex = Exit{Code: -1, Err: err, Tail: errb.String()}
		}
	} else {
		ex = Exit{Tail: errb.String()}
	}
	if timedOut {
		ex.Err = errors.New("process timed out")
		ex.Code = -1
	}
	return out.Bytes(), errb.String(), ex, timedOut
}

// Capture runs c and returns its merged output and exit status without
// streaming.
func Capture(c Command) (string, Exit) {
	r, err := Start(c, nil, nil)
	if err != nil {
		return "", Exit{Code: -1, Err: err}
	}
	// Tail keeps only 400 lines; Capture is meant for short commands. To be
	// safe for longer output, rely on the returned tail, which is enough for
	// version probes and ffprobe.
	ex := r.Wait()
	r.mu.Lock()
	out := strings.Join(r.tail, "\n")
	r.mu.Unlock()
	return out, ex
}

// CaptureBytesContext is CaptureBytesTimeout with cooperative cancellation.
// It kills the whole process tree when ctx ends or the timeout elapses, and
// waits at most five seconds for the killed process to exit so a wedged child
// cannot block shutdown or a task cancel indefinitely. When canceled is true
// the returned Exit.Err wraps ctx.Err().
func CaptureBytesContext(ctx context.Context, c Command, timeout time.Duration) (stdout []byte, stderr string, ex Exit, timedOut bool, canceled bool) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, "", Exit{Code: -1, Err: err}, false, true
	}
	cmd := exec.Command(c.Path, c.Args...)
	cmd.Dir = c.Dir
	if len(c.Env) > 0 {
		cmd.Env = c.Env
	} else {
		cmd.Env = os.Environ()
	}
	cmd.SysProcAttr = platformProcAttr(c.ShowWindow)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Start(); err != nil {
		return nil, "", Exit{Code: -1, Err: err}, false, false
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var timer *time.Timer
	var tick <-chan time.Time
	if timeout > 0 {
		timer = time.NewTimer(timeout)
		defer timer.Stop()
		tick = timer.C
	}
	var err error
	exited := false
	select {
	case err = <-done:
		exited = true
	case <-ctx.Done():
		canceled = true
		_ = killTree(cmd.Process.Pid)
		_ = cmd.Process.Kill()
		select {
		case err = <-done:
			exited = true
		case <-time.After(5 * time.Second):
			return nil, "", Exit{Code: -1, Err: fmt.Errorf("process did not exit after cancel: %w", ctx.Err())}, false, true
		}
	case <-tick:
		timedOut = true
		_ = killTree(cmd.Process.Pid)
		_ = cmd.Process.Kill()
		select {
		case err = <-done:
			exited = true
		case <-time.After(5 * time.Second):
			return nil, "", Exit{Code: -1, Err: errors.New("process timed out and did not exit after kill")}, true, false
		}
	}
	if !exited {
		return nil, "", Exit{Code: -1, Err: errors.New("process did not exit")}, timedOut, canceled
	}
	if canceled {
		ex = Exit{Code: -1, Err: ctx.Err(), Tail: errb.String()}
		return out.Bytes(), errb.String(), ex, false, true
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			ex = Exit{Code: ee.ExitCode(), Tail: errb.String()}
		} else {
			ex = Exit{Code: -1, Err: err, Tail: errb.String()}
		}
	} else {
		ex = Exit{Tail: errb.String()}
	}
	if timedOut {
		ex.Err = errors.New("process timed out")
		ex.Code = -1
	}
	return out.Bytes(), errb.String(), ex, timedOut, false
}
