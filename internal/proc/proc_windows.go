//go:build windows

package proc

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"

	"golang.org/x/sys/windows"
)

const (
	createNoWindow        = 0x08000000
	createNewProcessGroup = 0x00000200
)

var (
	ntdll                = windows.NewLazySystemDLL("ntdll.dll")
	ntSuspendProcessProc = ntdll.NewProc("NtSuspendProcess")
	ntResumeProcessProc  = ntdll.NewProc("NtResumeProcess")
)

// platformProcAttr hides background tools, except GUI shell commands that
// ask for their window to show: Explorer started with HideWindow or
// CREATE_NO_WINDOW creates an invisible folder window instead of revealing it.
func platformProcAttr(showWindow bool) *syscall.SysProcAttr {
	if showWindow {
		return &syscall.SysProcAttr{CreationFlags: createNewProcessGroup}
	}
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow | createNewProcessGroup}
}

// killTree terminates pid and every child process it started.
func killTree(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("invalid pid %d", pid)
	}
	// Resolve taskkill from the system directory instead of trusting PATH.
	taskkill := "taskkill.exe"
	if root := os.Getenv("SystemRoot"); root != "" {
		taskkill = filepath.Join(root, "System32", "taskkill.exe")
	}
	cmd := exec.Command(taskkill, "/PID", strconv.Itoa(pid), "/T", "/F")
	cmd.SysProcAttr = platformProcAttr(false)
	return cmd.Run()
}

func setPaused(pid int, resume bool) error {
	if pid <= 0 {
		return fmt.Errorf("invalid pid %d", pid)
	}
	h, err := windows.OpenProcess(windows.PROCESS_SUSPEND_RESUME, false, uint32(pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	p := ntSuspendProcessProc
	if resume {
		p = ntResumeProcessProc
	}
	status, _, _ := p.Call(uintptr(h))
	if status != 0 {
		return fmt.Errorf("ntdll status 0x%x", status)
	}
	return nil
}
