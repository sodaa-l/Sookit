package app

import "time"

// SelfUpdater is the UI-facing adapter for the MyGo native updater plugin.
// It is nil when the current build cannot update itself (development build,
// no update keys, or a read-only install directory); the settings page then
// keeps the manual GitHub-release check.
type SelfUpdater interface {
	CheckForUpdates()
	AutomaticChecks() bool
	SetAutomaticChecks(on bool)
	AutomaticDownloads() bool
	SetAutomaticDownloads(on bool)
	LastCheck() time.Time
	AvailableVersion() string
	// OnChange registers a callback for changed preferences, last check or
	// available version and returns a function that removes it.
	OnChange(fn func()) func()
}
