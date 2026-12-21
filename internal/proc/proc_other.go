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

var _ = os.Getpid
