//go:build !windows

package paths

// DownloadsDir is the platform Downloads folder. Only Windows has the known-
// folder redirection handled here; other platforms use the home fallback.
func DownloadsDir() string { return fallbackDownloadsDir() }
