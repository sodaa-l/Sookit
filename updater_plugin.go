package main

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

	"sookit/internal/app"
)

// nativeSelfUpdater adapts the MyGo updater plugin to app.SelfUpdater. The
// plugin owns the update window, its check schedule and updater.json; Sookit
// only wires the settings controls to it.
type nativeSelfUpdater struct{}

func (nativeSelfUpdater) CheckForUpdates()              { updater.CheckForUpdates() }
func (nativeSelfUpdater) AutomaticChecks() bool         { return updater.AutomaticChecks() }
func (nativeSelfUpdater) SetAutomaticChecks(on bool)    { updater.SetAutomaticChecks(on) }
func (nativeSelfUpdater) AutomaticDownloads() bool      { return updater.AutomaticDownloads() }
func (nativeSelfUpdater) SetAutomaticDownloads(on bool) { updater.SetAutomaticDownloads(on) }
func (nativeSelfUpdater) LastCheck() time.Time          { return updater.LastCheck() }
func (nativeSelfUpdater) AvailableVersion() string      { return updater.AvailableVersion() }
func (nativeSelfUpdater) OnChange(fn func()) func()     { return updater.OnChange(fn) }

// installNativeUpdater registers the MyGo updater plugin before App.Run when
// this build can update itself. The plugin's own start checks Enabled again.
// Without update keys or a writable install folder it returns nil, keeping
// the settings page's manual Release-page fallback.
func installNativeUpdater() app.SelfUpdater {
	if !mygo.Updater.Enabled() {
		return nil
	}
	mygo.Use(updater.New(updater.Options{Language: "zh-Hans"}))
	return nativeSelfUpdater{}
}
