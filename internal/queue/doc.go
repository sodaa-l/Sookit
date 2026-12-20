// Package queue implements Sookit's background task queue without any UI
// dependency. A Manager owns the waiting/running/paused task set, runs
// injected executors on goroutines, enforces the concurrency limit, controls
// each task's external process tree through internal/proc, manages per-task
// workspaces and persists completed task records in the legacy JSON shape.
//
// The package intentionally exposes immutable snapshots (TaskSnapshot /
// TaskView) and a subscription hook (Subscribe) so the UI layer can marshal
// every change onto its own main-thread signal instead of touching widgets
// from worker goroutines.
package queue
