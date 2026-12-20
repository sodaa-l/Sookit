package paths

import (
	"os"
	"path/filepath"
)

// fallbackDownloadsDir is the legacy/default candidate used only when the
// platform cannot report its Downloads known folder.
func fallbackDownloadsDir() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, "Downloads")
	}
	return filepath.Join(".", "Downloads")
}
