package update

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"sookit/internal/paths"
)

// SelfUpdateHelperArg starts the elevated update helper mode in the same
// Sookit.exe. The helper uses only the update feed and public key compiled
// into the binary; it never accepts an arbitrary download URL or target path.
const SelfUpdateHelperArg = "--sookit-update-helper"

const (
	SelfUpdatePhaseStarting    = "starting"
	SelfUpdatePhaseChecking    = "checking"
	SelfUpdatePhaseDownloading = "downloading"
	SelfUpdatePhaseInstalling  = "installing"
	SelfUpdatePhaseDone        = "done"
	SelfUpdatePhaseFailed      = "failed"
	SelfUpdatePhaseCancelled   = "cancelled"
)

// SelfUpdateStatus is the small progress document the elevated helper writes
// for the normal-privilege settings page. Both processes run as the same user;
// the elevated helper writes only this fixed document, never accepts a path
// from the UI.
type SelfUpdateStatus struct {
	Phase     string `json:"phase"`
	Percent   int    `json:"percent,omitempty"`
	Message   string `json:"message,omitempty"`
	Version   string `json:"version,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

func SelfUpdateStatusPath() string {
	return filepath.Join(paths.UpdatesDir(), "self-update-status.json")
}

func SelfUpdateCancelPath() string {
	return filepath.Join(paths.UpdatesDir(), "self-update-cancel")
}

func ensureSelfUpdateDir() error {
	return os.MkdirAll(paths.UpdatesDir(), 0o700)
}

func writeSelfUpdateStatus(st SelfUpdateStatus) error {
	if err := ensureSelfUpdateDir(); err != nil {
		return err
	}
	st.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	path := SelfUpdateStatusPath()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		// Windows rename over an existing file occasionally fails when a
		// reader has it open; the state is a small replaceable document.
		_ = os.Remove(path)
		if err2 := os.Rename(tmp, path); err2 != nil {
			return err2
		}
	}
	return nil
}

func readSelfUpdateStatus() (SelfUpdateStatus, error) {
	var st SelfUpdateStatus
	b, err := os.ReadFile(SelfUpdateStatusPath())
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, fmt.Errorf("parse self update status: %w", err)
	}
	if st.Phase == "" {
		return st, errors.New("self update status has no phase")
	}
	return st, nil
}

// ReadSelfUpdateStatus lets the settings page poll the helper.
func ReadSelfUpdateStatus() (SelfUpdateStatus, error) {
	return readSelfUpdateStatus()
}

// ClearSelfUpdateStatus removes the old progress and cancellation markers
// before starting a new helper run.
func ClearSelfUpdateStatus() error {
	var first error
	for _, p := range []string{SelfUpdateStatusPath(), SelfUpdateCancelPath()} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) && first == nil {
			first = err
		}
	}
	return first
}

// RequestSelfUpdateCancel asks an in-flight helper to cancel its download.
func RequestSelfUpdateCancel() error {
	if err := ensureSelfUpdateDir(); err != nil {
		return err
	}
	return os.WriteFile(SelfUpdateCancelPath(), []byte(time.Now().UTC().Format(time.RFC3339Nano)), 0o600)
}

func selfUpdateCancelRequested() bool {
	_, err := os.Stat(SelfUpdateCancelPath())
	return err == nil
}
