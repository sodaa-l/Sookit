//go:build !windows

package queue

// markWorkspaceHidden is a no-op outside Windows.
func markWorkspaceHidden(path string) {}
