package queue

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type testPaths struct {
	Completed  string
	Workspaces string
	Covers     string
	Downloads  string
}

func newTestManager(t *testing.T, maxConcurrent int) (*Manager, testPaths) {
	t.Helper()
	dir := t.TempDir()
	p := testPaths{
		Completed:  filepath.Join(dir, "data", "completed_tasks.json"),
		Workspaces: filepath.Join(dir, "data", "active_workspaces.json"),
		Covers:     filepath.Join(dir, "covers"),
		Downloads:  filepath.Join(dir, "downloads"),
	}
	if err := os.MkdirAll(p.Downloads, 0o755); err != nil {
		t.Fatal(err)
	}
	m := NewManager(Options{
		MaxConcurrent:        maxConcurrent,
		CompletedFile:        p.Completed,
		ActiveWorkspacesFile: p.Workspaces,
		CoverDir:             p.Covers,
		DownloadsDir:         p.Downloads,
	})
	t.Cleanup(func() { _ = m.Close() })
	return m, p
}

func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func taskByID(t *testing.T, snaps []TaskSnapshot, id string) TaskSnapshot {
	t.Helper()
	for _, s := range snaps {
		if s.TaskID == id {
			return s
		}
	}
	t.Fatalf("task %s not found in %d snapshots", id, len(snaps))
	return TaskSnapshot{}
}

type eventCollector struct {
	mu     sync.Mutex
	events []Event
	ch     chan Event
	unsub  func()
}

func collectEvents(m *Manager) *eventCollector {
	c := &eventCollector{ch: make(chan Event, 2048)}
	c.unsub = m.Subscribe(func(ev Event) {
		c.mu.Lock()
		c.events = append(c.events, ev)
		c.mu.Unlock()
		select {
		case c.ch <- ev:
		default:
		}
	})
	return c
}

func (c *eventCollector) stop() {
	if c.unsub != nil {
		c.unsub()
	}
}

func (c *eventCollector) snapshot() []Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Event, len(c.events))
	copy(out, c.events)
	return out
}

func (c *eventCollector) wait(t *testing.T, timeout time.Duration, what string, match func(Event) bool) Event {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case ev := <-c.ch:
			if match(ev) {
				return ev
			}
		case <-timer.C:
			t.Fatalf("timeout waiting for event %s; collected=%d", what, len(c.snapshot()))
			return Event{}
		}
	}
}

func waitCompletedEvent(t *testing.T, c *eventCollector, taskID string) Event {
	t.Helper()
	return c.wait(t, 8*time.Second, "completed "+taskID, func(ev Event) bool {
		return ev.Type == EventTaskCompleted && ev.TaskID == taskID
	})
}

func waitFailedEvent(t *testing.T, c *eventCollector, taskID string) Event {
	t.Helper()
	return c.wait(t, 8*time.Second, "failed "+taskID, func(ev Event) bool {
		return ev.Type == EventTaskFailed && ev.TaskID == taskID
	})
}

func closeWithin(t *testing.T, d time.Duration, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(d):
		t.Fatalf("timeout waiting for %s", what)
	}
}
