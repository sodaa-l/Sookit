// Package applog is Sookit's small process-wide logger: it fans entries out
// to live subscribers (the UI log panel) and persists them to a rotated log
// file, like the Python build's RotatingFileHandler(1MB x 3).
package applog

import (
	"fmt"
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

type Entry struct {
	Time  time.Time
	Level string
	Msg   string
}

func (e Entry) String() string {
	return fmt.Sprintf("%s [%s] %s", e.Time.Format(timeFmt), e.Level, e.Msg)
}

type Logger struct {
	mu     sync.Mutex
	path   string
	file   *os.File
	size   int64
	closed bool
	subs   map[int]func(Entry)
	nextID int
	recent []string
}

// New opens (creating directories as needed) the log file. A failure to open
// the file degrades to memory-only logging: logging must never take the app
// down.
func New(path string) *Logger {
	l := &Logger{path: path, subs: map[int]func(Entry){}}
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

// log writes one entry. level is one of INFO/WARN/ERROR/DEBUG.
func (l *Logger) log(level, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	// Log calls may carry multi-line tool output; persist each line as a
	// separate entry so rotation and timestamps stay readable.
	for _, line := range strings.Split(strings.TrimRight(msg, "\r\n"), "\n") {
		now := time.Now()
		e := Entry{Time: now, Level: level, Msg: strings.TrimRight(line, "\r")}
		text := e.String()
		l.mu.Lock()
		l.recent = append(l.recent, text)
		if len(l.recent) > 500 {
			l.recent = l.recent[len(l.recent)-500:]
		}
		if !l.closed {
			for _, fn := range l.subs {
				// subscribers must be fast and must not call back into Logger
				go fn(e)
			}
			l.openLocked()
		}
		if l.file != nil && !l.closed {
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

// Subscribe registers fn to receive entries as they are logged. It returns an
// unsubscribe function. Callbacks are invoked on their own goroutine.
func (l *Logger) Subscribe(fn func(Entry)) func() {
	l.mu.Lock()
	defer l.mu.Unlock()
	id := l.nextID
	l.nextID++
	l.subs[id] = fn
	return func() {
		l.mu.Lock()
		delete(l.subs, id)
		l.mu.Unlock()
	}
}

// Recent returns up to the last 500 formatted lines.
func (l *Logger) Recent() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, len(l.recent))
	copy(out, l.recent)
	return out
}

// Close closes the log file. Logging after Close is memory-only.
func (l *Logger) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	l.subs = map[int]func(Entry){}
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
}

// Nop returns a logger that only keeps recent lines in memory.
func Nop() *Logger { return &Logger{subs: map[int]func(Entry){}, path: ""} }
