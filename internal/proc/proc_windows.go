//go:build windows

package proc

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"unsafe"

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
	if resume {
		return resumeHandle(h)
	}
	return suspendHandle(h)
}

func suspendHandle(h windows.Handle) error {
	if h == 0 {
		return errors.New("invalid process handle")
	}
	status, _, _ := ntSuspendProcessProc.Call(uintptr(h))
	if status != 0 {
		return fmt.Errorf("ntdll status 0x%x", status)
	}
	return nil
}

func resumeHandle(h windows.Handle) error {
	if h == 0 {
		return errors.New("invalid process handle")
	}
	status, _, _ := ntResumeProcessProc.Call(uintptr(h))
	if status != 0 {
		return fmt.Errorf("ntdll status 0x%x", status)
	}
	return nil
}

// pauseState owns handles for the process tree suspended by Running.Pause.
// Keeping handles instead of only PIDs prevents a PID reused after exit
// from being suspended or resumed by mistake. Running.pauseMu serializes it.
type pauseState struct {
	handles []windows.Handle
}

// suspend freezes the root first (so it cannot spawn more children), then
// freezes every descendant and repeats the snapshot until a pass finds no new
// process. Handles stay open until resume or Wait. Any failure rolls back all
// processes suspended by this call, so the caller never reports a half-paused
// download as paused.
func (s *pauseState) suspend(rootPID int) error {
	if len(s.handles) > 0 {
		return nil
	}
	if rootPID <= 0 {
		return fmt.Errorf("invalid pid %d", rootPID)
	}
	root := uint32(rootPID)
	rootHandle, err := openPauseHandle(root)
	if err != nil {
		return fmt.Errorf("暂停进程 %d: %w", rootPID, err)
	}
	if processExited(rootHandle) {
		_ = windows.CloseHandle(rootHandle)
		return fmt.Errorf("暂停进程 %d: 进程已结束", rootPID)
	}
	if err := suspendHandle(rootHandle); err != nil {
		_ = windows.CloseHandle(rootHandle)
		return fmt.Errorf("暂停进程 %d: %w", rootPID, err)
	}
	handles := []windows.Handle{rootHandle}
	suspended := map[uint32]bool{root: true}
	self := uint32(os.Getpid())
	for pass := 0; pass < 64; pass++ {
		parents, err := processParentMap()
		if err != nil {
			return abortSuspend(handles, fmt.Errorf("枚举进程树: %w", err))
		}
		added := 0
		for _, pid := range descendantPIDs(root, parents) {
			if suspended[pid] || pid == self {
				continue
			}
			h, err := openPauseHandle(pid)
			if err != nil {
				if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
					suspended[pid] = true
					continue
				}
				return abortSuspend(handles, fmt.Errorf("暂停子进程 %d: %w", pid, err))
			}
			if processExited(h) {
				_ = windows.CloseHandle(h)
				suspended[pid] = true
				continue
			}
			if err := suspendHandle(h); err != nil {
				exited := processExited(h)
				_ = windows.CloseHandle(h)
				if exited {
					suspended[pid] = true
					continue
				}
				return abortSuspend(handles, fmt.Errorf("暂停子进程 %d: %w", pid, err))
			}
			handles = append(handles, h)
			suspended[pid] = true
			added++
		}
		if added == 0 {
			s.handles = handles
			return nil
		}
	}
	return abortSuspend(handles, errors.New("进程树持续产生新子进程，无法完成暂停"))
}

// resume resumes descendants first and the root last, so the launcher does
// not observe a still-frozen worker after it starts running again.
func (s *pauseState) resume() error {
	if len(s.handles) == 0 {
		return nil
	}
	handles := s.handles
	s.handles = nil
	err := resumeHandles(handles)
	closeHandles(handles)
	return err
}

func (s *pauseState) close() {
	closeHandles(s.handles)
	s.handles = nil
}

func abortSuspend(handles []windows.Handle, cause error) error {
	if err := resumeHandles(handles); err != nil {
		cause = fmt.Errorf("%w；回滚已暂停进程失败: %v", cause, err)
	}
	closeHandles(handles)
	return cause
}

func resumeHandles(handles []windows.Handle) error {
	var firstErr error
	for i := len(handles) - 1; i >= 0; i-- {
		if processExited(handles[i]) {
			continue
		}
		if err := resumeHandle(handles[i]); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func closeHandles(handles []windows.Handle) {
	for _, h := range handles {
		_ = windows.CloseHandle(h)
	}
}

func openPauseHandle(pid uint32) (windows.Handle, error) {
	return windows.OpenProcess(windows.PROCESS_SUSPEND_RESUME|windows.SYNCHRONIZE, false, pid)
}

func processExited(h windows.Handle) bool {
	event, err := windows.WaitForSingleObject(h, 0)
	return err == nil && event == windows.WAIT_OBJECT_0
}

func processParentMap() (map[uint32][]uint32, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snapshot, &entry); err != nil {
		if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			return map[uint32][]uint32{}, nil
		}
		return nil, err
	}
	parents := make(map[uint32][]uint32)
	for {
		parents[entry.ParentProcessID] = append(parents[entry.ParentProcessID], entry.ProcessID)
		if err := windows.Process32Next(snapshot, &entry); err != nil {
			if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
				return parents, nil
			}
			return nil, err
		}
	}
}

func descendantPIDs(root uint32, parents map[uint32][]uint32) []uint32 {
	seen := map[uint32]bool{root: true}
	queue := []uint32{root}
	var out []uint32
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		for _, child := range parents[parent] {
			if child == 0 || seen[child] {
				continue
			}
			seen[child] = true
			out = append(out, child)
			queue = append(queue, child)
		}
	}
	return out
}
