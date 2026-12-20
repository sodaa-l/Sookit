package applog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWritesAndSubscribes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "log", "sookit.log")
	l := New(path)
	defer l.Close()
	ch := make(chan Entry, 4)
	unsub := l.Subscribe(func(e Entry) { ch <- e })
	defer unsub()
	l.Infof("hello %s", "world")
	l.Error("multi\nline")
	// Subscriber callbacks run on their own goroutines, so entries may arrive
	// in a different order than they were logged; Recent() and the file keep
	// the original order.
	seen := map[string]bool{}
	timeout := time.After(2 * time.Second)
	for len(seen) < 3 {
		select {
		case e := <-ch:
			seen[e.Level+"|"+e.Msg] = true
		case <-timeout:
			t.Fatalf("subscriber entries = %v; want INFO hello world and both ERROR lines", seen)
		}
	}
	for _, want := range []string{"INFO|hello world", "ERROR|multi", "ERROR|line"} {
		if !seen[want] {
			t.Fatalf("subscriber entries = %v; missing %s", seen, want)
		}
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		b, _ := os.ReadFile(path)
		if strings.Contains(string(b), "hello world") && strings.Contains(string(b), "[ERROR] line") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("log file missing entries: %q", string(b))
		}
		time.Sleep(10 * time.Millisecond)
	}
	if r := l.Recent(); len(r) != 3 || !strings.HasSuffix(r[1], "multi") || !strings.HasSuffix(r[2], "line") {
		t.Fatalf("recent = %v", r)
	}
}

func TestRotatesAtOneMegabyte(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sookit.log")
	l := New(path)
	defer l.Close()
	big := strings.Repeat("x", 40000)
	for i := 0; i < 80; i++ { // 3.2MB total
		l.Info(big)
	}
	for _, p := range []string{path + ".1", path + ".2", path + ".3"} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("missing rotated file %s: %v", p, err)
		}
	}
	st, _ := os.Stat(path)
	if st.Size() > maxBytes {
		t.Errorf("current log %d bytes exceeds cap", st.Size())
	}
}
