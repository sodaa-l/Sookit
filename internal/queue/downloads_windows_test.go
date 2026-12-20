//go:build windows

package queue

import (
	"testing"

	"sookit/internal/paths"
)

func TestDefaultDownloadsDirMatchesWindowsKnownFolder(t *testing.T) {
	if got, want := defaultDownloadsDir(), paths.DownloadsDir(); got != want {
		t.Fatalf("queue.defaultDownloadsDir() = %q, want %q", got, want)
	}
}
