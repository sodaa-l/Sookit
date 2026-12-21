// Package applog is Sookit's small process-wide logger: it echoes entries to
// the console (stderr, like the Python build's logging.StreamHandler) and
// persists them to a rotated log file, like the Python build's
// RotatingFileHandler(1MB x 3).
package applog

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	maxBytes = 1 << 20
	backups  = 3
	timeFmt  = "15:04:05"
)

type Logger struct {
	mu     sync.Mutex
	path   string
	out    io.Writer
	file   *os.File
	size   int64
	closed bool
}

// New opens (creating directories as needed) the log file and writes every
// entry to stderr as well. A failure to open the file degrades to console-only
// logging: logging must never take the app down.
func New(path string) *Logger {
	return newLogger(path, os.Stderr)
}

func newLogger(path string, out io.Writer) *Logger {
	l := &Logger{path: path, out: out}
	l.openLocked()
	return l
}

func (l *Logger) openLocked() {
	if l.file != nil || l.closed || l.path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	l.file = f
	if st, err := f.Stat(); err == nil {
		l.size = st.Size()
	}
}

func (l *Logger) rotateLocked() {
	if l.file == nil {
		return
	}
	_ = l.file.Close()
	l.file = nil
	for i := backups; i >= 1; i-- {
		src := l.path
		if i > 1 {
			src = fmt.Sprintf("%s.%d", l.path, i-1)
		}
		dst := fmt.Sprintf("%s.%d", l.path, i)
		if i == backups {
			_ = os.Remove(dst)
		}
		_ = os.Rename(src, dst)
	}
	l.size = 0
	l.openLocked()
}

// log writes one entry to the console and the log file. level is one of
// INFO/WARN/ERROR/DEBUG.
func (l *Logger) log(level, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	// Log calls may carry multi-line tool output; write each line as a
	// separate entry so rotation and timestamps stay readable.
	for _, line := range strings.Split(strings.TrimRight(msg, "\r\n"), "\n") {
		text := fmt.Sprintf("%s [%s] %s", time.Now().Format(timeFmt), level, strings.TrimRight(line, "\r"))
		l.mu.Lock()
		if !l.closed {
			if l.out != nil {
				// The console is best-effort: a closed pipe or a windowed build
				// without a console must not stop the log file from being written.
				_, _ = fmt.Fprintln(l.out, text)
			}
			l.openLocked()
			if l.file != nil {
				if b := []byte(text + "\n"); l.size+int64(len(b)) > maxBytes {
					l.rotateLocked()
					l.openLocked()
				}
				if l.file != nil {
					if n, err := l.file.Write([]byte(text + "\n")); err == nil {
						l.size += int64(n)
					}
				}
			}
		}
		l.mu.Unlock()
	}
}

func (l *Logger) Infof(format string, args ...any)  { l.log("INFO", format, args...) }
func (l *Logger) Warnf(format string, args ...any)  { l.log("WARN", format, args...) }
func (l *Logger) Errorf(format string, args ...any) { l.log("ERROR", format, args...) }
func (l *Logger) Debugf(format string, args ...any) { l.log("DEBUG", format, args...) }

// Info, Warn, Error log an already formatted message.
func (l *Logger) Info(msg string)  { l.log("INFO", "%s", msg) }
func (l *Logger) Warn(msg string)  { l.log("WARN", "%s", msg) }
func (l *Logger) Error(msg string) { l.log("ERROR", "%s", msg) }

// Close closes the log file. Logging after Close is dropped.
func (l *Logger) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
}

// Nop returns a logger that discards every entry.
func Nop() *Logger { return &Logger{} }
