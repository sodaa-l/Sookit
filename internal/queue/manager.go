package queue

import (
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"sookit/internal/paths"
	"sookit/internal/proc"
)

// ErrClosed is returned by AddTask after Close.
var ErrClosed = errors.New("queue: manager is closed")

type task struct {
	id           string
	typ          TaskType
	title        string
	metadata     map[string]any
	outputPath   string
	outputDir    string
	workspace    string
	useWorkspace bool

	status       TaskStatus
	progress     float64
	progressText string
	speed        string
	eta          string
	size         string
	errMsg       string
	outputFiles  []string

	executor Executor
	ctx      *TaskContext
	done     chan struct{}
	finished chan struct{}

	cancelRequested bool
	deleteOnCancel  bool
	process         *proc.Running
	procMu          sync.Mutex // serializes Pause/Resume/Cancel/SetProcess for this task
	totalDuration   float64
}

// Manager owns the task queue state. All exported methods are safe for
// concurrent use. State changes happen under mu; subscriber callbacks run on
// the event dispatcher goroutine and never hold mu.
type Manager struct {
	mu sync.Mutex

	active        map[string]*task
	order         []string
	completed     []*completedRecord
	completedByID map[string]*completedRecord
	workspaces    []string

	maxConcurrent        int
	completedFile        string
	activeWorkspacesFile string
	coverDir             string
	downloadsDir         func() string

	ev     *eventQueue
	closed bool
}

func defaultDownloadsDir() string {
	return paths.DownloadsDir()
}

// NewManager creates a Manager, loads completed_tasks.json, cleans stale
// workspaces recorded in active_workspaces.json and starts the event
// dispatcher. Empty Options paths use the old runtime locations from
// internal/paths; MaxConcurrent <= 0 defaults to DefaultMaxConcurrent (3).
func NewManager(opts Options) *Manager {
	if opts.MaxConcurrent <= 0 {
		opts.MaxConcurrent = DefaultMaxConcurrent
	}
	if opts.CompletedFile == "" {
		opts.CompletedFile = paths.CompletedTasksFile()
	}
	if opts.ActiveWorkspacesFile == "" {
		opts.ActiveWorkspacesFile = paths.ActiveWorkspacesFile()
	}
	if opts.CoverDir == "" {
		opts.CoverDir = paths.CoverDir()
	}
	fallbackDir := opts.DownloadsDir
	if fallbackDir == "" {
		fallbackDir = defaultDownloadsDir()
	}
	downloadsDir := func() string {
		if opts.DownloadsDirFunc != nil {
			if dir := strings.TrimSpace(opts.DownloadsDirFunc()); dir != "" {
				return dir
			}
		}
		return fallbackDir
	}
	m := &Manager{
		active:               map[string]*task{},
		completedByID:        map[string]*completedRecord{},
		maxConcurrent:        opts.MaxConcurrent,
		completedFile:        opts.CompletedFile,
		activeWorkspacesFile: opts.ActiveWorkspacesFile,
		coverDir:             opts.CoverDir,
		downloadsDir:         downloadsDir,
		ev:                   newEventQueue(),
	}
	m.mu.Lock()
	m.loadCompletedLocked()
	m.cleanupStaleWorkspacesLocked()
	m.mu.Unlock()
	return m
}

// New is a shorthand for NewManager.
func New(opts Options) *Manager { return NewManager(opts) }

// Subscribe registers fn for Manager events and returns an unsubscribe func.
// Callbacks run in event order on a dedicated dispatcher goroutine (never on
// the caller goroutine). The callback must not touch UI directly; it should
// post to the UI/main-thread queue, and should not block.
func (m *Manager) Subscribe(fn func(Event)) func() {
	return m.ev.subscribe(fn)
}

func (m *Manager) emitLocked(ev Event) {
	m.ev.enqueue(ev)
}

func (m *Manager) newTaskIDLocked() string {
	for attempts := 0; ; attempts++ {
		id, ok := randomHex(4)
		if !ok || attempts > 8 {
			id = fmt.Sprintf("%08x", uint32(time.Now().UnixNano())^uint32(attempts*2654435761))
		}
		if _, exists := m.active[id]; exists {
			continue
		}
		if _, exists := m.completedByID[id]; exists {
			continue
		}
		return id
	}
}

func (m *Manager) snapshotTaskLocked(t *task) TaskSnapshot {
	files := append([]string(nil), t.outputFiles...)
	return TaskSnapshot{
		TaskID:       t.id,
		TaskType:     t.typ,
		Title:        t.title,
		Status:       t.status,
		Progress:     t.progress,
		ProgressText: t.progressText,
		Speed:        t.speed,
		ETA:          t.eta,
		Size:         t.size,
		Error:        t.errMsg,
		OutputPath:   t.outputPath,
		OutputDir:    t.outputDir,
		Workspace:    t.workspace,
		OutputFiles:  files,
		Metadata:     cloneMetadata(t.metadata),
		Channel:      metadataString(t.metadata, "channel"),
		Duration:     metadataDuration(t.metadata),
		CoverURL:     metadataString(t.metadata, "cover_url"),
	}
}

func (m *Manager) activeLocked() []TaskSnapshot {
	out := make([]TaskSnapshot, 0, len(m.order))
	for _, id := range m.order {
		if t := m.active[id]; t != nil {
			out = append(out, m.snapshotTaskLocked(t))
		}
	}
	return out
}

func (m *Manager) completedLocked() []TaskSnapshot {
	out := make([]TaskSnapshot, 0, len(m.completed))
	for _, rec := range m.completed {
		out = append(out, completedSnapshot(rec))
	}
	return out
}

// Active returns active tasks in insertion order: waiting, running, paused
// and failed tasks all remain in this list (old task_order semantics).
func (m *Manager) Active() []TaskSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.activeLocked()
}

// Completed returns completed tasks in persisted/completion order.
func (m *Manager) Completed() []TaskSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.completedLocked()
}

// Snapshot returns both lists from one consistent state.
func (m *Manager) Snapshot() QueueSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return QueueSnapshot{Active: m.activeLocked(), Completed: m.completedLocked()}
}

// Get looks up a task in Active (including failed tasks) first, then Completed.
func (m *Manager) Get(taskID string) (TaskSnapshot, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.active[taskID]; t != nil {
		return m.snapshotTaskLocked(t), true
	}
	if rec := m.completedByID[taskID]; rec != nil {
		return completedSnapshot(rec), true
	}
	return TaskSnapshot{}, false
}

// HasRunning reports whether any task is currently RUNNING (old
// has_running_tasks, used by the close-confirm dialog).
func (m *Manager) HasRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range m.order {
		if t := m.active[id]; t != nil && t.status == TaskStatusRunning {
			return true
		}
	}
	return false
}

func (m *Manager) MaxConcurrent() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.maxConcurrent
}

// SetMaxConcurrent changes the concurrency limit immediately. Passing 0 is
// allowed and pauses new starts while existing tasks continue (old tests used
// max_concurrent = 0 this way); Options.MaxConcurrent 0 still means default 3.
func (m *Manager) SetMaxConcurrent(n int) {
	if n < 0 {
		n = 0
	}
	m.mu.Lock()
	m.maxConcurrent = n
	if !m.closed {
		m.processQueueLocked()
	}
	m.mu.Unlock()
}

// AddTask inserts spec as WAITING, emits EventTaskAdded, then starts as many
// waiting tasks in FIFO order as the concurrency limit permits. It returns the
// task snapshot after scheduling (so it may already be RUNNING).
func (m *Manager) AddTask(spec TaskSpec) (TaskSnapshot, error) {
	if spec.Executor == nil {
		return TaskSnapshot{}, errors.New("queue: 任务缺少 Executor")
	}
	if spec.TaskType == "" {
		return TaskSnapshot{}, errors.New("queue: 任务缺少 TaskType")
	}
	metadata := cloneMetadata(spec.Metadata)
	outputDir := strings.TrimSpace(spec.OutputDir)
	if outputDir != "" {
		metadata["out_dir"] = outputDir
	} else {
		outputDir = metadataString(metadata, "out_dir")
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return TaskSnapshot{}, ErrClosed
	}
	id := m.newTaskIDLocked()
	t := &task{
		id:            id,
		typ:           spec.TaskType,
		title:         spec.Title,
		metadata:      metadata,
		outputPath:    spec.OutputPath,
		outputDir:     outputDir,
		useWorkspace:  spec.UseWorkspace,
		status:        TaskStatusWaiting,
		executor:      spec.Executor,
		done:          make(chan struct{}),
		finished:      make(chan struct{}),
		totalDuration: metadataDuration(metadata),
	}
	t.ctx = &TaskContext{m: m, t: t}
	m.active[id] = t
	m.order = append(m.order, id)
	m.emitLocked(Event{Type: EventTaskAdded, TaskID: id, Task: m.snapshotTaskLocked(t)})
	m.processQueueLocked()
	return m.snapshotTaskLocked(t), nil
}

func (m *Manager) removeActiveLocked(taskID string) {
	delete(m.active, taskID)
	for i, id := range m.order {
		if id == taskID {
			m.order = append(m.order[:i], m.order[i+1:]...)
			return
		}
	}
}

func (m *Manager) processQueueLocked() {
	if m.closed {
		return
	}
	running := 0
	for _, id := range m.order {
		if t := m.active[id]; t != nil && t.status == TaskStatusRunning {
			running++
		}
	}
	if running >= m.maxConcurrent {
		return
	}
	for _, id := range m.order {
		if running >= m.maxConcurrent {
			break
		}
		t := m.active[id]
		if t == nil || t.status != TaskStatusWaiting {
			continue
		}
		m.startTaskLocked(t)
		running++
	}
}

func (m *Manager) startTaskLocked(t *task) {
	if m.closed {
		return
	}
	if t.outputDir != "" && (t.typ == TaskTypeYTDLP || t.useWorkspace) {
		m.ensureWorkspaceLocked(t)
	}
	t.status = TaskStatusRunning
	m.emitLocked(Event{Type: EventTaskUpdated, TaskID: t.id, Task: m.snapshotTaskLocked(t)})
	m.emitLocked(Event{Type: EventTaskStarted, TaskID: t.id, Task: m.snapshotTaskLocked(t)})
	go m.runTask(t)
}

func (m *Manager) runTask(t *task) {
	defer close(t.finished)
	m.mu.Lock()
	cancelled := t.cancelRequested
	m.mu.Unlock()
	if cancelled {
		return
	}
	var execErr error
	func() {
		defer func() {
			if r := recover(); r != nil {
				execErr = fmt.Errorf("任务执行异常: %v", r)
			}
		}()
		execErr = t.executor(t.ctx)
	}()
	m.finishTask(t, execErr)
}

// finishTask applies success/failure/cancel completion. Cancellation may have
// already removed the task; in that case only a final workspace cleanup is
// done and no terminal event is emitted.
func (m *Manager) finishTask(t *task, execErr error) {
	m.mu.Lock()
	if t.cancelRequested {
		deletePart := t.deleteOnCancel
		ws := t.workspace
		m.mu.Unlock()
		if deletePart && ws != "" {
			m.removeWorkspace(ws)
		}
		return
	}
	if m.active[t.id] != t {
		m.mu.Unlock()
		return
	}

	if execErr == nil {
		if t.workspace != "" {
			finalPaths := m.finalizeWorkspaceLocked(t)
			if len(finalPaths) > 0 {
				t.outputFiles = finalPaths
				t.outputPath = finalPaths[0]
			}
		}
		if t.outputPath == "" && len(t.outputFiles) > 0 {
			t.outputPath = t.outputFiles[0]
		}
		if t.outputPath == "" {
			t.outputPath = fallbackOutputPath(t.metadata)
		}
		t.status = TaskStatusCompleted
		t.progress = 100
		t.speed = ""
		t.eta = ""
		t.progressText = ""
		t.size = ""
		snap := m.snapshotTaskLocked(t)
		m.removeActiveLocked(t.id)
		// Keep the old signal order: task_removed first (UI drops the active
		// card), then process the queue, then task_completed (UI adds the
		// completed card).
		m.emitLocked(Event{Type: EventTaskRemoved, TaskID: t.id, Task: snap})
		m.processQueueLocked()
		rec := newCompletedRecord(snap)
		m.completed = append(m.completed, rec)
		m.completedByID[t.id] = rec
		// Persist before announcing completion so subscribers that receive
		// task_completed can immediately read the updated file.
		_ = m.saveCompletedLocked()
		m.emitLocked(Event{Type: EventTaskCompleted, TaskID: t.id, Task: snap})
		m.mu.Unlock()
		return
	}

	t.status = TaskStatusFailed
	t.errMsg = execErr.Error()
	t.speed = ""
	t.eta = ""
	t.progressText = ""
	t.size = ""
	m.emitLocked(Event{Type: EventTaskLog, TaskID: t.id, Message: "错误: " + t.errMsg})
	// Clean the workspace before announcing failure, matching old _on_finished,
	// so observers of task_failed never see a leftover temporary directory.
	if p := t.process; p != nil {
		_ = p.KillTree()
	}
	if t.workspace != "" {
		m.removeWorkspaceLocked(t.workspace)
	}
	snap := m.snapshotTaskLocked(t)
	m.emitLocked(Event{Type: EventTaskUpdated, TaskID: t.id, Task: snap})
	m.emitLocked(Event{Type: EventTaskFailed, TaskID: t.id, Task: snap})
	// Failed tasks stay in Active for manual removal, but their concurrency
	// slot is released so waiting tasks can proceed.
	m.processQueueLocked()
	m.mu.Unlock()
}

func deletePartOption(args []bool) bool {
	if len(args) > 0 {
		return args[0]
	}
	return true
}

// Pause suspends a RUNNING task's external process tree (NtSuspendProcess via
// proc.Running.Pause on Windows) and marks it PAUSED. It returns false if the
// task is not currently RUNNING. Workspace files are kept for resume.
func (m *Manager) Pause(taskID string) bool { return m.setPaused(taskID, true) }

// Resume resumes a PAUSED task's process tree and marks it RUNNING again.
// Mirroring the old queue, a resumed task is not rejected by the concurrency
// limit (paused tasks did not count as running).
func (m *Manager) Resume(taskID string) bool { return m.setPaused(taskID, false) }

func (m *Manager) setPaused(taskID string, pause bool) bool {
	m.mu.Lock()
	t := m.active[taskID]
	m.mu.Unlock()
	if t == nil {
		return false
	}
	t.procMu.Lock()
	defer t.procMu.Unlock()
	m.mu.Lock()
	if m.active[taskID] != t {
		m.mu.Unlock()
		return false
	}
	if pause {
		if t.status != TaskStatusRunning {
			m.mu.Unlock()
			return false
		}
		t.status = TaskStatusPaused
		m.emitLocked(Event{Type: EventTaskUpdated, TaskID: taskID, Task: m.snapshotTaskLocked(t)})
		p := t.process
		m.mu.Unlock()
		if p != nil {
			if err := p.Pause(); err != nil {
				m.mu.Lock()
				if m.active[taskID] == t && t.status == TaskStatusPaused {
					t.status = TaskStatusRunning
					m.emitLocked(Event{Type: EventTaskUpdated, TaskID: taskID, Task: m.snapshotTaskLocked(t)})
					m.emitLocked(Event{Type: EventTaskLog, TaskID: taskID, Message: "暂停失败: " + err.Error()})
				}
				m.mu.Unlock()
				return false
			}
		}
		return true
	}
	if t.status != TaskStatusPaused {
		m.mu.Unlock()
		return false
	}
	t.status = TaskStatusRunning
	m.emitLocked(Event{Type: EventTaskUpdated, TaskID: taskID, Task: m.snapshotTaskLocked(t)})
	p := t.process
	m.mu.Unlock()
	if p != nil {
		if err := p.Resume(); err != nil {
			m.mu.Lock()
			if m.active[taskID] == t && t.status == TaskStatusRunning {
				t.status = TaskStatusPaused
				m.emitLocked(Event{Type: EventTaskUpdated, TaskID: taskID, Task: m.snapshotTaskLocked(t)})
				m.emitLocked(Event{Type: EventTaskLog, TaskID: taskID, Message: "继续失败: " + err.Error()})
			}
			m.mu.Unlock()
			return false
		}
	}
	return true
}

// Cancel removes an active task immediately, closes its Done channel, kills
// its current process tree and (when deletePart is true, the default) deletes
// its workspace. The executor is expected to notice Done and return promptly;
// its later return is ignored. Cancel returns false for unknown/terminal ids.
func (m *Manager) Cancel(taskID string, deletePart ...bool) bool {
	return m.cancelTask(taskID, deletePartOption(deletePart), true)
}

func (m *Manager) cancelTask(taskID string, deletePart bool, schedule bool) bool {
	m.mu.Lock()
	t := m.active[taskID]
	m.mu.Unlock()
	if t == nil {
		return false
	}
	t.procMu.Lock()
	m.mu.Lock()
	if m.active[taskID] != t {
		m.mu.Unlock()
		t.procMu.Unlock()
		return false
	}
	t.cancelRequested = true
	t.deleteOnCancel = deletePart
	t.status = TaskStatusCancelled
	close(t.done)
	m.removeActiveLocked(taskID)
	snap := m.snapshotTaskLocked(t)
	m.emitLocked(Event{Type: EventTaskRemoved, TaskID: taskID, Task: snap})
	p := t.process
	ws := t.workspace
	m.mu.Unlock()
	if p != nil {
		_ = p.KillTree()
	}
	t.procMu.Unlock()
	if deletePart && ws != "" {
		m.removeWorkspace(ws)
	}
	if schedule {
		m.mu.Lock()
		m.processQueueLocked()
		m.mu.Unlock()
	}
	return true
}

// CancelAll cancels every active task (waiting, running, paused, failed).
// deletePart defaults to true, matching old cancel_all(delete_part=True).
func (m *Manager) CancelAll(deletePart ...bool) {
	m.cancelAll(deletePartOption(deletePart), true)
}

func (m *Manager) cancelAll(deletePart bool, schedule bool) {
	m.mu.Lock()
	ids := append([]string(nil), m.order...)
	m.mu.Unlock()
	for _, id := range ids {
		m.cancelTask(id, deletePart, false)
	}
	if schedule {
		m.mu.Lock()
		m.processQueueLocked()
		m.mu.Unlock()
	}
}

// Remove deletes a completed record or a failed active task. It never deletes
// files on disk and ignores waiting/running/paused tasks (use Cancel for
// those). It returns false when nothing matched.
func (m *Manager) Remove(taskID string) bool {
	if m.RemoveCompleted(taskID) {
		return true
	}
	return m.RemoveFailed(taskID)
}

// RemoveCompleted removes a completed record (and persists the file).
func (m *Manager) RemoveCompleted(taskID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.completedByID[taskID]
	if rec == nil {
		return false
	}
	snap := completedSnapshot(rec)
	delete(m.completedByID, taskID)
	for i, r := range m.completed {
		if r == rec {
			m.completed = append(m.completed[:i], m.completed[i+1:]...)
			break
		}
	}
	m.emitLocked(Event{Type: EventTaskRemoved, TaskID: taskID, Task: snap})
	_ = m.saveCompletedLocked()
	return true
}

// RemoveFailed removes a FAILED task from the active list. Other statuses are
// ignored (the old remove_failed_task semantics).
func (m *Manager) RemoveFailed(taskID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.active[taskID]
	if t == nil || t.status != TaskStatusFailed {
		return false
	}
	snap := m.snapshotTaskLocked(t)
	m.removeActiveLocked(taskID)
	m.emitLocked(Event{Type: EventTaskRemoved, TaskID: taskID, Task: snap})
	m.processQueueLocked()
	return true
}

// UpdateCoverURL sets metadata["cover_url"] on an active or completed task and
// emits task_updated. Late covers on completed tasks are persisted immediately.
// Empty/whitespace URLs and unchanged values return false.
func (m *Manager) UpdateCoverURL(taskID, coverURL string) bool {
	coverURL = strings.TrimSpace(coverURL)
	if coverURL == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.active[taskID]; t != nil {
		if metadataString(t.metadata, "cover_url") == coverURL {
			return false
		}
		t.metadata["cover_url"] = coverURL
		m.emitLocked(Event{Type: EventTaskUpdated, TaskID: taskID, Task: m.snapshotTaskLocked(t)})
		return true
	}
	if rec := m.completedByID[taskID]; rec != nil {
		if metadataString(rec.metadata, "cover_url") == coverURL {
			return false
		}
		rec.metadata["cover_url"] = coverURL
		_ = m.saveCompletedLocked()
		m.emitLocked(Event{Type: EventTaskUpdated, TaskID: taskID, Task: completedSnapshot(rec)})
		return true
	}
	return false
}

// UpdateTaskCoverURL is an alias of UpdateCoverURL using the old method name.
func (m *Manager) UpdateTaskCoverURL(taskID, coverURL string) bool {
	return m.UpdateCoverURL(taskID, coverURL)
}

// Close mirrors quitting Sookit: mark closed (AddTask returns ErrClosed),
// cancel all active tasks with deletePart=true, delete every remaining
// registered workspace and reset active_workspaces.json, then stop the event
// dispatcher. It does not wait forever for misbehaving executors; the Done
// channel is closed and process trees are killed during CancelAll.
func (m *Manager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		m.ev.close()
		return nil
	}
	m.closed = true
	m.mu.Unlock()
	m.cancelAll(true, false)

	m.mu.Lock()
	for _, ws := range append([]string(nil), m.workspaces...) {
		_ = os.RemoveAll(ws)
	}
	m.workspaces = []string{}
	err := m.saveWorkspacesLocked()
	m.mu.Unlock()
	m.ev.close()
	return err
}

func (m *Manager) isTaskLiveLocked(t *task) bool {
	if m.active[t.id] != t || t.cancelRequested {
		return false
	}
	return t.status != TaskStatusCompleted && t.status != TaskStatusFailed
}

func (m *Manager) enqueueProgressLocked(t *task) {
	snap := m.snapshotTaskLocked(t)
	m.emitLocked(Event{Type: EventTaskUpdated, TaskID: t.id, Task: snap})
	m.emitLocked(Event{Type: EventTaskProgress, TaskID: t.id, Task: snap})
}

// applyParsedProgressLocked applies parsed fields using the old _on_progress
// rules: progress/speed are replaced only when present; ETA is always replaced
// by the parsed value (empty when unknown), so a stale ETA never sticks.
func (m *Manager) applyParsedProgressLocked(t *task, p Progress) {
	if p.HasPercent {
		t.progress = p.Percent
	}
	if p.HasSpeed {
		t.speed = p.Speed
	}
	t.eta = p.ETA
	if p.Size != "" {
		t.size = p.Size
	}
	if p.Text != "" {
		t.progressText = p.Text
	}
	m.enqueueProgressLocked(t)
}

// TaskContext is passed to an Executor. It is only valid while that task is
// running; all methods are safe for concurrent use.
type TaskContext struct {
	m *Manager
	t *task
}

// TaskID returns the id of the task this context belongs to.
func (c *TaskContext) TaskID() string { return c.t.id }

// Done is closed when the task is cancelled (or the manager is closed).
// Executors must select on it and return promptly after cancellation; returning
// an error is optional because a cancelled task never emits failure events.
func (c *TaskContext) Done() <-chan struct{} { return c.t.done }

// WorkspaceDir returns the task's private workspace directory, or "" when no
// workspace is in use (e.g. ffmpeg/gif tasks or a yt-dlp task without out_dir).
func (c *TaskContext) WorkspaceDir() string {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	return c.t.workspace
}

// Log emits a task_log event and, for yt-dlp/ffmpeg tasks, feeds the line to
// the legacy progress parser, updating progress/speed/eta/size accordingly.
// Calls after cancellation (or after the task is terminal) are ignored.
func (c *TaskContext) Log(msg string) {
	m, t := c.m, c.t
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.isTaskLiveLocked(t) {
		return
	}
	m.emitLocked(Event{Type: EventTaskLog, TaskID: t.id, Message: msg})
	switch t.typ {
	case TaskTypeYTDLP:
		if p, ok := ParseYTDLPOutput(msg); ok {
			m.applyParsedProgressLocked(t, p)
		}
	case TaskTypeFFMPEG:
		if t.totalDuration <= 0 {
			if d, ok := ParseFFmpegDuration(msg); ok {
				t.totalDuration = d
			}
		}
		if p, ok := ParseFFmpegOutput(msg, t.totalDuration); ok {
			m.applyParsedProgressLocked(t, p)
		}
	}
}

// Logf is a formatted convenience wrapper around Log.
func (c *TaskContext) Logf(format string, args ...any) {
	c.Log(fmt.Sprintf(format, args...))
}

// SetProgress reports generic progress (0..100) and optional human-readable
// text. Percent is clamped to [0,100]; missing ETA semantics from the old
// queue apply, so any previous ETA is cleared while speed is retained.
func (c *TaskContext) SetProgress(percent float64, text string) {
	if math.IsNaN(percent) || math.IsInf(percent, 0) {
		return
	}
	if percent < 0 {
		percent = 0
	} else if percent > 100 {
		percent = 100
	}
	m, t := c.m, c.t
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.isTaskLiveLocked(t) {
		return
	}
	t.progress = percent
	t.progressText = text
	t.eta = ""
	m.enqueueProgressLocked(t)
}

// SetProgressDetails reports a structured progress update (used when an
// executor parses a tool's output itself). Percent is clamped to [0,100] when
// present; ETA is always replaced by p.ETA (empty clears it).
func (c *TaskContext) SetProgressDetails(p Progress) {
	m, t := c.m, c.t
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.isTaskLiveLocked(t) {
		return
	}
	if p.HasPercent {
		v := p.Percent
		if math.IsNaN(v) || math.IsInf(v, 0) {
			v = 0
		}
		if v < 0 {
			v = 0
		} else if v > 100 {
			v = 100
		}
		t.progress = v
	}
	if p.HasSpeed {
		t.speed = p.Speed
	}
	t.eta = p.ETA
	if p.Size != "" {
		t.size = p.Size
	}
	if p.Text != "" {
		t.progressText = p.Text
	}
	m.enqueueProgressLocked(t)
}

// SetProcess registers the current external process (from internal/proc) so
// Pause/Resume/Cancel can suspend/resume/kill its whole tree. Call it again
// whenever a task starts a new phase/process; pass nil to forget the current
// one. If the task is already paused the new process is suspended immediately;
// if it was cancelled the new process is killed immediately. Calls are
// serialized with Pause/Resume/Cancel to avoid ordering races.
func (c *TaskContext) SetProcess(p *proc.Running) {
	m, t := c.m, c.t
	t.procMu.Lock()
	m.mu.Lock()
	t.process = p
	cancelled := t.cancelRequested
	paused := t.status == TaskStatusPaused
	terminal := t.status == TaskStatusFailed || t.status == TaskStatusCompleted
	m.mu.Unlock()
	if p != nil {
		if cancelled || terminal {
			_ = p.KillTree()
		} else if paused {
			_ = p.Pause()
		}
	}
	t.procMu.Unlock()
}

// SetOutputs replaces the list of final output files reported by the executor.
// Empty entries and duplicates are dropped; order is preserved. On success a
// workspace task's files are moved to its output directory and the snapshot's
// OutputFiles becomes the final destinations.
func (c *TaskContext) SetOutputs(paths []string) {
	m, t := c.m, c.t
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.isTaskLiveLocked(t) {
		return
	}
	seen := make(map[string]struct{}, len(paths))
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if p == "" {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	t.outputFiles = out
}
