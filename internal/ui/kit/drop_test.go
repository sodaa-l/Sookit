package kit

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/transfer"
)

func TestCleanDroppedPathAndFirst(t *testing.T) {
	want := filepath.Join("media", "clip one.mp4")
	if got := CleanDroppedPath("  \"" + want + "\"  "); got != want {
		t.Fatalf("CleanDroppedPath = %q, want %q", got, want)
	}
	if got := FirstDroppedPath([]string{"  ", "\"" + want + "\""}); got != want {
		t.Fatalf("FirstDroppedPath = %q, want %q", got, want)
	}
	for _, bad := range []string{"", "   ", "a\nb", "bad\x00name"} {
		if got := CleanDroppedPath(bad); got != "" {
			t.Errorf("CleanDroppedPath(%q) = %q, want empty", bad, got)
		}
	}
}

func TestDroppedTextPrefersWebURLAndRejectsUnsupported(t *testing.T) {
	web := transfer.New(transfer.NewItem(
		transfer.Bytes(transfer.URIList, []byte("https://x.com/demo/status/1\r\n")),
		transfer.Bytes(transfer.Text, []byte("ignored text")),
	))
	if got := DroppedText(transfer.Drop{Data: web}); got != "https://x.com/demo/status/1" {
		t.Fatalf("web URL drop = %q", got)
	}
	plain := transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte("  https://www.youtube.com/watch?v=abc  "))))
	if got := DroppedText(transfer.Drop{Data: plain}); got != "https://www.youtube.com/watch?v=abc" {
		t.Fatalf("plain text drop = %q", got)
	}
	fileOnly := transfer.New(transfer.NewItem(transfer.Bytes(transfer.FileList, []byte("file:///C:/x.mp4"))))
	if got := DroppedText(transfer.Drop{Data: fileOnly}); got != "" {
		t.Fatalf("local file URL treated as link: %q", got)
	}
	multi := transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte("line1\nline2"))))
	if got := DroppedText(transfer.Drop{Data: multi}); got != "" {
		t.Fatalf("multi-line text accepted: %q", got)
	}
	empty := transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte("   "))))
	if got := DroppedText(transfer.Drop{Data: empty}); got != "" {
		t.Fatalf("blank text accepted: %q", got)
	}
}
