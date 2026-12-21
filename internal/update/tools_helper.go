package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"sookit/internal/paths"
)

// ToolsUpdateHelperArg runs the elevated yt-dlp/Deno update helper inside the
// same Sookit executable. Like the self-update helper it accepts no paths,
// URLs or versions from the command line: the target directory is derived
// from the installed executable's location via paths.YTDLPDir().
const ToolsUpdateHelperArg = "--sookit-tools-update-helper"

const (
	ToolsPhaseStarting    = "starting"
	ToolsPhaseChecking    = "checking"
	ToolsPhaseDownloading = "downloading"
	ToolsPhaseExtracting  = "extracting"
	ToolsPhaseDone        = "done"
	ToolsPhaseFailed      = "failed"
	ToolsPhaseCancelled   = "cancelled"
)

const (
	ToolResultUpdated   = "updated"
	ToolResultUpToDate  = "up-to-date"
	ToolResultCompleted = "completed"
	ToolResultFailed    = "failed"
	ToolResultCancelled = "cancelled"
)

// ToolsUpdateStatus is the fixed progress document the elevated helper writes
// for the normal-privilege settings page. Component results are kept even
// when only one component changed or failed.
type ToolsUpdateStatus struct {
	Phase       string `json:"phase"`
	Component   string `json:"component,omitempty"` // yt-dlp or deno while active
	Percent     int    `json:"percent,omitempty"`
	Message     string `json:"message,omitempty"`
	YtdlpStatus string `json:"ytdlpStatus,omitempty"`
	YtdlpError  string `json:"ytdlpError,omitempty"`
	DenoStatus  string `json:"denoStatus,omitempty"`
	DenoError   string `json:"denoError,omitempty"`
	UpdatedAt   string `json:"updatedAt,omitempty"`
}

// ToolsUpdateStatusPath and ToolsUpdateCancelPath live beside the self-update
// handshake files under %APPDATA%\Sookit\updates.
func ToolsUpdateStatusPath() string {
	return filepath.Join(paths.UpdatesDir(), "tools-update-status.json")
}

func ToolsUpdateCancelPath() string {
	return filepath.Join(paths.UpdatesDir(), "tools-update-cancel")
}

func ensureToolsUpdateDir() error {
	return os.MkdirAll(paths.UpdatesDir(), 0o700)
}

func writeToolsUpdateStatus(st ToolsUpdateStatus) error {
	if err := ensureToolsUpdateDir(); err != nil {
		return err
	}
	st.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	path := ToolsUpdateStatusPath()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(path)
		if err2 := os.Rename(tmp, path); err2 != nil {
			return err2
		}
	}
	return nil
}

// ReadToolsUpdateStatus lets the settings page poll the elevated helper.
func ReadToolsUpdateStatus() (ToolsUpdateStatus, error) {
	var st ToolsUpdateStatus
	b, err := os.ReadFile(ToolsUpdateStatusPath())
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, fmt.Errorf("parse tools update status: %w", err)
	}
	if st.Phase == "" {
		return st, errors.New("tools update status has no phase")
	}
	return st, nil
}

// ClearToolsUpdateStatus removes the previous run's progress and cancellation
// markers before a new elevated helper starts.
func ClearToolsUpdateStatus() error {
	var first error
	for _, p := range []string{ToolsUpdateStatusPath(), ToolsUpdateCancelPath()} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) && first == nil {
			first = err
		}
	}
	return first
}

// RequestToolsUpdateCancel asks an in-flight elevated helper to stop downloading
// and clean up its temporary files.
func RequestToolsUpdateCancel() error {
	if err := ensureToolsUpdateDir(); err != nil {
		return err
	}
	return os.WriteFile(ToolsUpdateCancelPath(), []byte(time.Now().UTC().Format(time.RFC3339Nano)), 0o600)
}

func toolsUpdateCancelRequested() bool {
	_, err := os.Stat(ToolsUpdateCancelPath())
	return err == nil
}

type toolsUpdateDownloaders struct {
	Ytdlp func(ctx context.Context, client *http.Client, opts ToolsOptions) (Status, error)
	Deno  func(ctx context.Context, client *http.Client, opts ToolsOptions) (Status, error)
}

func toolResultFromStatus(status Status) string {
	switch status {
	case StatusUpToDate:
		return ToolResultUpToDate
	case StatusUpdated:
		return ToolResultUpdated
	default:
		return ToolResultCompleted
	}
}

func toolUpdateCanceled(ctx context.Context, err error) bool {
	if ctx != nil && ctx.Err() != nil {
		return true
	}
	return errors.Is(err, context.Canceled)
}

func toolUpdateProgress(component string) ProgressFunc {
	return func(pr Progress) {
		_ = component
		_ = pr
	}
}

// runToolsUpdateSequence updates yt-dlp then Deno with independent per-component
// results. A failure in one component still attempts the other unless the user
// canceled, so partial updates remain readable; cancellation marks the current
// and unstarted components as cancelled. report receives complete snapshots.
func runToolsUpdateSequence(ctx context.Context, client *http.Client, opts ToolsOptions, dl toolsUpdateDownloaders, report func(ToolsUpdateStatus)) ToolsUpdateStatus {
	if ctx == nil {
		ctx = context.Background()
	}
	if dl.Ytdlp == nil {
		dl.Ytdlp = DownloadYtdlp
	}
	if dl.Deno == nil {
		dl.Deno = DownloadDeno
	}
	var mu sync.Mutex
	st := ToolsUpdateStatus{Phase: ToolsPhaseChecking}
	emit := func() {
		if report != nil {
			cp := st
			report(cp)
		}
	}
	mu.Lock()
	emit()
	mu.Unlock()

	ytOpts := opts
	ytOpts.Progress = func(pr Progress) {
		mu.Lock()
		defer mu.Unlock()
		st.Phase = ToolsPhaseDownloading
		st.Component = "yt-dlp"
		st.UpdatedAt = ""
		if pr.Message != "" {
			st.Message = pr.Message
		} else {
			st.Message = ""
		}
		if pr.Total > 0 {
			pct := int(float64(pr.Done) * 100 / float64(pr.Total))
			if pct < 0 {
				pct = 0
			}
			if pct > 100 {
				pct = 100
			}
			st.Percent = pct
		}
		emit()
	}
	yStatus, yErr := dl.Ytdlp(ctx, client, ytOpts)
	mu.Lock()
	st.Percent = 0
	st.Message = ""
	switch {
	case yErr == nil:
		st.YtdlpStatus = toolResultFromStatus(yStatus)
	case toolUpdateCanceled(ctx, yErr):
		st.YtdlpStatus = ToolResultCancelled
	default:
		st.YtdlpStatus = ToolResultFailed
		st.YtdlpError = yErr.Error()
	}
	ytCanceled := st.YtdlpStatus == ToolResultCancelled
	emit()
	mu.Unlock()

	if ytCanceled || ctx.Err() != nil {
		mu.Lock()
		st.DenoStatus = ToolResultCancelled
		st.Phase = ToolsPhaseCancelled
		st.Component = ""
		st.Message = ""
		emit()
		final := st
		mu.Unlock()
		return final
	}

	denoOpts := opts
	denoOpts.Progress = func(pr Progress) {
		mu.Lock()
		defer mu.Unlock()
		st.Component = "deno"
		st.Message = pr.Message
		if strings.Contains(pr.Message, "解压") {
			st.Phase = ToolsPhaseExtracting
			st.Percent = 0
			emit()
			return
		}
		st.Phase = ToolsPhaseDownloading
		if pr.Total > 0 {
			pct := int(float64(pr.Done) * 100 / float64(pr.Total))
			if pct < 0 {
				pct = 0
			}
			if pct > 100 {
				pct = 100
			}
			st.Percent = pct
		}
		emit()
	}
	dStatus, dErr := dl.Deno(ctx, client, denoOpts)
	mu.Lock()
	st.Percent = 0
	st.Message = ""
	switch {
	case dErr == nil:
		st.DenoStatus = toolResultFromStatus(dStatus)
	case toolUpdateCanceled(ctx, dErr):
		st.DenoStatus = ToolResultCancelled
	default:
		st.DenoStatus = ToolResultFailed
		st.DenoError = dErr.Error()
	}
	anyCancel := st.YtdlpStatus == ToolResultCancelled || st.DenoStatus == ToolResultCancelled
	anyFailed := st.YtdlpStatus == ToolResultFailed || st.DenoStatus == ToolResultFailed
	switch {
	case anyCancel:
		st.Phase = ToolsPhaseCancelled
	case anyFailed:
		st.Phase = ToolsPhaseFailed
		var parts []string
		if st.YtdlpStatus == ToolResultFailed {
			parts = append(parts, "yt-dlp: "+orUnknownToolError(st.YtdlpError))
		}
		if st.DenoStatus == ToolResultFailed {
			parts = append(parts, "Deno: "+orUnknownToolError(st.DenoError))
		}
		st.Message = strings.Join(parts, "; ")
	default:
		st.Phase = ToolsPhaseDone
		st.Percent = 100
	}
	st.Component = ""
	emit()
	final := st
	mu.Unlock()
	return final
}

func orUnknownToolError(msg string) string {
	if strings.TrimSpace(msg) == "" {
		return "未知错误"
	}
	return strings.TrimSpace(msg)
}
