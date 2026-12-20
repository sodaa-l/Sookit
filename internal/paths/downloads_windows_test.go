//go:build windows

package paths

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestDownloadsDirUsesWindowsKnownFolder(t *testing.T) {
	wantRaw, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0)
	if err != nil {
		t.Skipf("KnownFolderPath(FOLDERID_Downloads) unavailable in this environment: %v", err)
	}
	want := filepath.Clean(strings.TrimSpace(wantRaw))
	got := DownloadsDir()
	if got != want {
		t.Fatalf("DownloadsDir() = %q, want the Windows Downloads known folder %q", got, want)
	}
	// This machine redirects Downloads away from the user profile. If that is
	// the case, make sure the old home-join would have been wrong and we are
	// not returning it.
	if home, herr := os.UserHomeDir(); herr == nil {
		legacy := filepath.Join(home, "Downloads")
		if want != legacy && got == legacy {
			t.Fatalf("DownloadsDir() returned the legacy home-join %q instead of known folder %q", got, want)
		}
	}
}
