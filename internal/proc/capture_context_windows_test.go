//go:build windows

package proc

import (
	"context"
	"testing"
	"time"
)

func TestCaptureBytesContextCancelsProcessTree(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	start := time.Now()
	_, _, ex, timedOut, canceled := CaptureBytesContext(ctx, Command{Path: "cmd.exe", Args: []string{"/c", "ping", "-n", "30", "127.0.0.1"}}, 20*time.Second)
	elapsed := time.Since(start)
	if !canceled || timedOut {
		t.Fatalf("canceled=%v timedOut=%v, want context cancellation", canceled, timedOut)
	}
	if ex.Err == nil {
		t.Fatal("canceled capture must report an error")
	}
	if elapsed > 4*time.Second {
		t.Fatalf("cancel took %v, want bounded kill", elapsed)
	}
}
