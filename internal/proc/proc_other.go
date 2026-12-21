//go:build !windows

package proc

import (
	"errors"
	"os"
	"syscall"
)

func platformProcAttr(_ bool) *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }

func killTree(pid int) error {
	if pid <= 0 {
		return errors.New("invalid pid")
	}
	return syscall.Kill(-pid, syscall.SIGKILL)
}

func setPaused(pid int, resume bool) error {
	if pid <= 0 {
		return errors.New("invalid pid")
	}
	sig := syscall.SIGSTOP
	if resume {
		sig = syscall.SIGCONT
	}
	return syscall.Kill(pid, sig)
}

// pauseState keeps the non-Windows single-process behavior behind the same
// interface as Running.Pause/Resume on Windows.
type pauseState struct {
	pid    int
	paused bool
}

func (s *pauseState) suspend(pid int) error {
	if s.paused {
		return nil
	}
	if err := setPaused(pid, false); err != nil {
		return err
	}
	s.pid = pid
	s.paused = true
	return nil
}

func (s *pauseState) resume() error {
	if !s.paused {
		return nil
	}
	if err := setPaused(s.pid, true); err != nil {
		return err
	}
	s.paused = false
	return nil
}

func (s *pauseState) close() {
	s.paused = false
}

var _ = os.Getpid
