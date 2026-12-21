package applog

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var linePattern = regexp.MustCompile(`^[0-9]{2}:[0-9]{2}:[0-9]{2} \[(INFO|WARN|ERROR|DEBUG)\] `)

func TestWritesToConsoleAndFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "log", "sookit.log")
	var console bytes.Buffer
	l := newLogger(path, &console)
	defer l.Close()
	l.Infof("hello %s", "world")
	l.Error("multi\nline")
	l.Warnf("warn %d", 1)

	want := []string{"[INFO] hello world", "[ERROR] multi", "[ERROR] line", "[WARN] warn 1"}
	consoleLines := strings.Split(strings.TrimRight(console.String(), "\n"), "\n")
	if len(consoleLines) != len(want) {
		t.Fatalf("console lines = %q, want %d entries", consoleLines, len(want))
	}
	for i, w := range want {
		if !linePattern.MatchString(consoleLines[i]) || !strings.HasSuffix(consoleLines[i], w) {
			t.Errorf("console line %d = %q, want prefix and suffix %q", i, consoleLines[i], w)
		}
	}

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	fileLines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(fileLines) != len(consoleLines) {
		t.Fatalf("file lines = %q, console lines = %q", fileLines, consoleLines)
	}
	for i := range consoleLines {
		if fileLines[i] != consoleLines[i] {
			t.Errorf("line %d differs: file %q, console %q", i, fileLines[i], consoleLines[i])
		}
	}
}

func TestConsoleOnlyWhenFileUnavailable(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var console bytes.Buffer
	l := newLogger(filepath.Join(blocker, "sookit.log"), &console)
	defer l.Close()
	l.Info("console survives")
	if got := console.String(); !linePattern.MatchString(got) || !strings.HasSuffix(got, "[INFO] console survives\n") {
		t.Fatalf("console = %q, want formatted line despite unwritable log file", got)
	}
}

func TestClosedLoggerIsSilent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sookit.log")
	var console bytes.Buffer
	l := newLogger(path, &console)
	l.Info("before close")
	written := console.Len()
	l.Close()
	l.Info("after close")
	if console.Len() != written {
		t.Errorf("console changed after Close: %q", console.String())
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	if strings.Contains(string(b), "after close") {
		t.Errorf("file log written after Close: %q", string(b))
	}
}

func TestNopIsSilent(t *testing.T) {
	l := Nop()
	l.Infof("discarded %d", 1)
	l.Close()
}

func TestRotatesAtOneMegabyte(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sookit.log")
	l := newLogger(path, io.Discard)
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
