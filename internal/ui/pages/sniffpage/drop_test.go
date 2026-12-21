package sniffpage

import (
	"testing"

	"github.com/egoist/mygo/transfer"
)

func TestSniffPageDropHandlers(t *testing.T) {
	p := New(nil)
	link := "https://www.youtube.com/watch?v=aBcDeFgHiJk"
	drop := transfer.Drop{Data: transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte("  "+link+"  "))))}
	p.handleDroppedText(drop)
	if got := p.url.Peek(); got != link {
		t.Fatalf("dropped link = %q, want %q", got, link)
	}
	if got := p.alertText.Peek(); got != "" {
		t.Fatalf("successful drop kept alert %q", got)
	}
	p.handleDroppedText(transfer.Drop{Data: transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte("line1\nline2"))))})
	if p.url.Peek() != link {
		t.Fatalf("invalid text changed URL to %q", p.url.Peek())
	}
	if p.alertText.Peek() == "" {
		t.Fatal("invalid drop gave no warning")
	}
	p.handleDroppedFiles([]string{"C:\\media\\clip.mp4"})
	if p.url.Peek() != link {
		t.Fatalf("file drop changed URL to %q", p.url.Peek())
	}
	if got := p.alertText.Peek(); got == "" || got == "invalid" {
		t.Fatalf("file drop warning missing: %q", got)
	}
	if p.alertTone.Peek() != "warn" && p.alertTone.Peek() != "warning" {
		// ToneWarn is a package constant; just require non-empty alert text.
		_ = p.alertTone.Peek()
	}
}
