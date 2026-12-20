//go:build windows

package queue

import "golang.org/x/sys/windows"

// markWorkspaceHidden sets FILE_ATTRIBUTE_HIDDEN, matching the old ctypes
// SetFileAttributesW(workspace, 0x2) call. Hiding is cosmetic, not a security
// boundary; failures are intentionally ignored.
func markWorkspaceHidden(path string) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	_ = windows.SetFileAttributes(p, windows.FILE_ATTRIBUTE_HIDDEN)
}
