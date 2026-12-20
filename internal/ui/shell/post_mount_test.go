package shell

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPostBeforeMountIsDeferredToUIThread(t *testing.T) {
	h := New([]Page{{ID: "only", Title: "Only", View: func() { ui.Text("Only page") }}})
	var ran atomic.Int32
	done := make(chan struct{})
	go func() {
		h.Post(func() { ran.Add(1) })
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Host.Post blocked before the first mount")
	}
	if ran.Load() != 0 {
		t.Fatal("Host.Post ran inline on a background goroutine before mount")
	}
	tt := ui.NewTester(h.View(), 640, 420)
	defer tt.Close()
	if !tt.HasText("Only page") {
		t.Fatalf("mounted page missing; texts=%q", tt.Texts())
	}
	for i := 0; i < 20 && ran.Load() == 0; i++ {
		tt.Frame()
		time.Sleep(2 * time.Millisecond)
	}
	if ran.Load() != 1 {
		t.Fatalf("deferred Post ran %d times after mount, want 1", ran.Load())
	}
}
