//go:build windows

package app

import (
	"path/filepath"
	"testing"

	"sookit/internal/paths"
)

func TestAppDownloadsDirMatchesWindowsKnownFolder(t *testing.T) {
	got := (&App{}).DownloadsDir()
	if want := paths.DownloadsDir(); got != want {
		t.Fatalf("App.DownloadsDir() = %q, want %q", got, want)
	}
	if got == "" || !filepath.IsAbs(got) {
		t.Fatalf("App.DownloadsDir() = %q, want an absolute known-folder path", got)
	}
}
