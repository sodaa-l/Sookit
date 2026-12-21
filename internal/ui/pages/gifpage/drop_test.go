package gifpage

import (
	"testing"

	"github.com/egoist/mygo/transfer"
)

func TestGifPageDropHandlers(t *testing.T) {
	p := New(nil)
	link := "https://x.com/demo/status/123456"
	p.handleDroppedText(transfer.Drop{Data: transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte(" "+link+" "))))})
	if got := p.url.Peek(); got != link {
		t.Fatalf("dropped link = %q, want %q", got, link)
	}
	if got := p.alertText.Peek(); got != "" {
		t.Fatalf("successful drop kept alert %q", got)
	}
	p.handleDroppedFiles([]string{"C:\\media\\clip.mp4"})
	if p.url.Peek() != link {
		t.Fatalf("file drop changed URL to %q", p.url.Peek())
	}
	if p.alertText.Peek() == "" {
		t.Fatal("file drop gave no warning")
	}
	p.handleDroppedText(transfer.Drop{Data: transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte("line1\nline2"))))})
	if p.alertText.Peek() == "" {
		t.Fatal("invalid text gave no warning")
	}
}
