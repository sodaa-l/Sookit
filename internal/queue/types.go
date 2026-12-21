package queue

// DefaultMaxConcurrent matches the old TaskQueueManager.max_concurrent value.
const DefaultMaxConcurrent = 3

// TaskType identifies the executor family. Values match the legacy JSON
// task_type strings. Unknown non-empty values are accepted so newer records
// remain readable.
type TaskType string

const (
	TaskTypeYTDLP  TaskType = "ytdlp"
	TaskTypeFFMPEG TaskType = "ffmpeg"
	TaskTypeGIF    TaskType = "gif"
)

// Short aliases for callers that prefer TaskYTDLP over TaskTypeYTDLP.
const (
	TaskYTDLP  = TaskTypeYTDLP
	TaskFFMPEG = TaskTypeFFMPEG
	TaskGIF    = TaskTypeGIF
)

// TaskStatus mirrors the old TaskStatus enum.
type TaskStatus string

const (
	TaskStatusWaiting   TaskStatus = "waiting"
	TaskStatusRunning   TaskStatus = "running"
	TaskStatusPaused    TaskStatus = "paused"
	TaskStatusCompleted TaskStatus = "completed"
	TaskStatusFailed    TaskStatus = "failed"
	TaskStatusCancelled TaskStatus = "cancelled"
)

const (
	StatusWaiting   = TaskStatusWaiting
	StatusRunning   = TaskStatusRunning
	StatusPaused    = TaskStatusPaused
	StatusCompleted = TaskStatusCompleted
	StatusFailed    = TaskStatusFailed
	StatusCancelled = TaskStatusCancelled
)

// Executor is the task implementation injected into the queue. It must return
// promptly once ctx.Done() is closed and leave process/workspace cleanup to the
// Manager (the Manager kills the registered process tree and removes the
// workspace according to the legacy rules).
type Executor func(ctx *TaskContext) error

// TaskSpec describes a task to enqueue.
type TaskSpec struct {
	TaskType TaskType
	Title    string
	Metadata map[string]any
	// OutputPath is the legacy optional output_path passed to add_task. It is
	// only a fallback when the executor does not report outputs.
	OutputPath string
	// OutputDir is an optional convenience for metadata["out_dir"], the
	// directory where a yt-dlp task's workspace is created and its outputs are
	// placed on success.
	OutputDir string
	// UseWorkspace forces a workspace for a non-ytdlp task. yt-dlp tasks use a
	// workspace automatically whenever an output directory is available.
	UseWorkspace bool
	Executor     Executor
}

// Progress is the structured result of one progress line or SetProgress call.
// HasPercent/HasSpeed disambiguate a missing field from a zero value, matching
// the old dict semantics: progress and speed are kept when absent, while ETA is
// always replaced (an empty ETA means "currently unknown", decision 45).
type Progress struct {
	Percent    float64 `json:"progress"`
	Speed      string  `json:"speed,omitempty"`
	ETA        string  `json:"eta,omitempty"`
	Size       string  `json:"size,omitempty"`
	Text       string  `json:"text,omitempty"`
	HasPercent bool    `json:"-"`
	HasSpeed   bool    `json:"-"`
}

// TaskSnapshot is an immutable copy of a task's observable state. TaskView is
// an alias kept for consumers that prefer the view-oriented name.
type TaskSnapshot struct {
	TaskID       string         `json:"task_id"`
	TaskType     TaskType       `json:"task_type"`
	Title        string         `json:"title"`
	Status       TaskStatus     `json:"status"`
	Progress     float64        `json:"progress"`
	ProgressText string         `json:"progress_text,omitempty"`
	Speed        string         `json:"speed"`
	ETA          string         `json:"eta"`
	Size         string         `json:"size,omitempty"`
	Error        string         `json:"error"`
	OutputPath   string         `json:"output_path"`
	OutputDir    string         `json:"output_dir,omitempty"`
	Workspace    string         `json:"workspace,omitempty"`
	OutputFiles  []string       `json:"output_files,omitempty"`
	Metadata     map[string]any `json:"metadata"`
	Channel      string         `json:"channel,omitempty"`
	Duration     float64        `json:"duration,omitempty"`
	CoverURL     string         `json:"cover_url,omitempty"`
}

// TaskView is an alias of TaskSnapshot.
type TaskView = TaskSnapshot

// QueueSnapshot is a consistent snapshot of both task lists.
type QueueSnapshot struct {
	Active    []TaskSnapshot `json:"active"`
	Completed []TaskSnapshot `json:"completed"`
}

// EventType names a Manager event.
type EventType string

const (
	EventTaskAdded     EventType = "task_added"
	EventTaskUpdated   EventType = "task_updated"
	EventTaskStarted   EventType = "task_started"
	EventTaskProgress  EventType = "task_progress"
	EventTaskCompleted EventType = "task_completed"
	EventTaskFailed    EventType = "task_failed"
	EventTaskRemoved   EventType = "task_removed"
	EventTaskLog       EventType = "task_log"
)

// Event is delivered to Subscribe callbacks on the Manager's dispatcher
// goroutine. Task is populated for task lifecycle/progress events (for
// EventTaskLog it is only set for the convenience of consumers that want to
// attach the id; log consumers should read TaskID and Message).
type Event struct {
	Type    EventType
	TaskID  string
	Task    TaskSnapshot
	Message string
}

// Options configures a Manager. Empty string paths fall back to the legacy
// runtime locations in internal/paths; a zero MaxConcurrent means
// DefaultMaxConcurrent. Tests should pass explicit temporary paths.
type Options struct {
	MaxConcurrent        int
	CompletedFile        string
	ActiveWorkspacesFile string
	CoverDir             string
	DownloadsDir         string
	// DownloadsDirFunc, when set, resolves the fallback destination at
	// finalization time so runtime default-folder changes take effect. An
	// empty result falls back to DownloadsDir (or the legacy default).
	DownloadsDirFunc func() string
}
