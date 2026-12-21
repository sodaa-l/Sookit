// Package app holds the process-wide services shared by the native UI pages:
// the configuration store, the rotating application log, the background task
// queue and hooks into the desktop shell (tray, notifications, windows).
//
// Nothing in this package imports a UI package, so every service can be
// exercised headlessly with temporary data directories.
package app

import (
	"sync"

	"sookit/internal/applog"
	"sookit/internal/config"
	"sookit/internal/paths"
	"sookit/internal/queue"
	"sookit/internal/sniff"
)

// Hooks are the desktop-shell callbacks pages use. The root main package
// installs them before the window view runs; tests may leave them nil.
type Hooks struct {
	// Notify shows a system notification (already gated by user settings).
	Notify  func(title, body string, onClick func())
	OpenURL func(url string) error
	// OpenFile opens an existing local file with its associated desktop app.
	OpenFile   func(path string) error
	OpenFolder func(path string) error
	ShowWindow func()
	// ShowPage brings the main window forward and switches to a page ID
	// ("sniff", "monitor", "gif", "queue", "settings", ...). Used by
	// result-notification clicks that target a specific page.
	ShowPage func(pageID string)
	Quit     func()
	// SetThemeSource forwards the saved appearance ("light", "dark", or
	// "system") to the desktop shell's native chrome. Nil in headless tests.
	SetThemeSource func(source string)
}

// App is the process-wide service container.
type App struct {
	Version   string
	Root      string
	DataDir   string
	CoverDir  string
	Cfg       *config.Store
	Log       *applog.Logger
	Queue     *queue.Manager
	SniffOpts sniff.Options

	Hooks Hooks

	closeOnce sync.Once
	cleanupMu sync.Mutex
	cleanups  []func()
}

// New opens the legacy data locations (or the VIDEOTOOLBOX_* overrides),
// rotates logs, loads the task queue and returns the services.
func New(version string) (*App, error) {
	a := &App{Version: version, Root: paths.AppRoot(), DataDir: paths.DataDir(), CoverDir: paths.CoverDir()}
	_ = paths.EnsureDataDirs()
	a.Log = applog.New(paths.LogFile())
	a.Cfg = config.New(a.DataDir)
	dl := a.DownloadsDir()
	a.Queue = queue.NewManager(queue.Options{
		MaxConcurrent:        queue.DefaultMaxConcurrent,
		CompletedFile:        paths.CompletedTasksFile(),
		ActiveWorkspacesFile: paths.ActiveWorkspacesFile(),
		CoverDir:             paths.CoverDir(),
		DownloadsDir:         dl,
		DownloadsDirFunc:     a.DefaultDownloadDir,
	})
	a.Log.Infof("[app] Sookit %s 启动，数据目录 %s", version, a.DataDir)
	return a, nil
}

// DownloadsDir is the user's actual Windows Downloads known folder (which may
// be redirected to another drive). DefaultDownloadDir applies the user's
// saved default-download location on top of this system folder.
func (a *App) DownloadsDir() string {
	return paths.DownloadsDir()
}

// DefaultDownloadDir resolves the user's current default download directory.
// The system Downloads known folder is used when no valid custom folder is
// selected, so existing installations keep their previous behavior.
func (a *App) DefaultDownloadDir() string {
	system := paths.DownloadsDir()
	if a == nil || a.Cfg == nil {
		return system
	}
	return a.Cfg.LoadDownloadLocation().Resolve(system)
}

// Close stops the queue (killing running process trees) and flushes logs.
func (a *App) Close() {
	a.closeOnce.Do(func() {
		a.runCleanups()
		if a.Queue != nil {
			_ = a.Queue.Close()
		}
		if a.Log != nil {
			a.Log.Infof("[app] Sookit 退出")
			a.Log.Close()
		}
	})
}

// AddCleanup registers a fast, idempotent callback to run when the app
// closes (for example, cancelling a page's background process). Cleanups run
// in reverse registration order before the task queue is closed.
func (a *App) AddCleanup(fn func()) {
	if a == nil || fn == nil {
		return
	}
	a.cleanupMu.Lock()
	a.cleanups = append(a.cleanups, fn)
	a.cleanupMu.Unlock()
}

func (a *App) runCleanups() {
	a.cleanupMu.Lock()
	list := a.cleanups
	a.cleanups = nil
	a.cleanupMu.Unlock()
	for i := len(list) - 1; i >= 0; i-- {
		list[i]()
	}
}

// ToolStatus reports how yt-dlp will be invoked with the current config.
func (a *App) ToolStatus() sniff.Status {
	opts := a.SniffOpts
	return sniff.YTDLPStatus(&opts)
}

// Notify forwards to the shell notification hook when installed.
func (a *App) Notify(title, body string, onClick func()) {
	if a.Hooks.Notify != nil {
		a.Hooks.Notify(title, body, onClick)
	}
}

// OpenURL opens an external URL through the shell hook.
func (a *App) OpenURL(url string) {
	if a.Hooks.OpenURL != nil {
		_ = a.Hooks.OpenURL(url)
	}
}

// OpenFolder reveals a folder (or a file's parent folder) through the shell hook.
func (a *App) OpenFolder(path string) {
	if a.Hooks.OpenFolder != nil {
		_ = a.Hooks.OpenFolder(path)
	}
}

// ShowMain brings the main window back from the tray.
func (a *App) ShowMain() {
	if a.Hooks.ShowWindow != nil {
		a.Hooks.ShowWindow()
	}
}

// ShowPage brings the main window forward and switches to page id. Without
// an installed page router it falls back to showing the window.
func (a *App) ShowPage(id string) {
	if a.Hooks.ShowPage != nil {
		a.Hooks.ShowPage(id)
		return
	}
	if a.Hooks.ShowWindow != nil {
		a.Hooks.ShowWindow()
	}
}
