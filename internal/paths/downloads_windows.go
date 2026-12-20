//go:build windows

package paths

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// DownloadsDir returns the real Windows Downloads known folder.
//
// Its location is user-configurable (Properties > Location, or a folder
// redirection policy) and can be on another drive. Joining os.UserHomeDir
// with "Downloads" only works when the user never moved it, so ask the shell
// through SHGetKnownFolderPath and fall back to the legacy path only if the
// API itself fails.
func DownloadsDir() string {
	if dir, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0); err == nil {
		if dir = strings.TrimSpace(dir); dir != "" {
			return filepath.Clean(dir)
		}
	}
	return fallbackDownloadsDir()
}
