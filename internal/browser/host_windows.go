//go:build windows

package browser

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// configureDetached gives the spawned Sookit its own process group and detaches
// it from the Chrome host's console, matching DETACHED_PROCESS |
// CREATE_NEW_PROCESS_GROUP from the old Python host. os/exec wires nil stdio to
// the null device, so the Native Messaging pipes are never inherited.
func configureDetached(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP,
		HideWindow:    true,
	}
}

// hideWindow suppresses the console window for short-lived probe processes.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NO_WINDOW,
		HideWindow:    true,
	}
}
