package main

import (
	"context"
	_ "embed"
	"fmt"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/browser"
	"sookit/internal/config"
	"sookit/internal/proc"
	"sookit/internal/queue"
	"sookit/internal/ui/kit"
	"sookit/internal/ui/shell"
)

// trayIcon is derived from the original Sookit artwork in resources/icon.png
// (960x960.png in the old repository).
//
//go:embed resources/tray.png
var trayIcon []byte

// desktop owns the window, tray icon and lifecycle hooks of the native app.
type desktop struct {
	a      *app.App
	silent bool

	win     *mygo.Window
	host    *shell.Host
	pages   *pageSet
	tray    *mygo.Tray
	browser *browser.Server

	// Test hooks for the browser bridge. Nil uses app.EnqueueYTDLP and
	// sniff.FetchXPosterURL; production leaves them nil. themeDark reports
	// the resolved appearance for browser status (tests drive it directly).
	enqueueYTDLP func(app.DownloadRequest) (queue.TaskSnapshot, error)
	fetchXPoster func(ctx context.Context, rawURL string) string
	themeDark    func() bool
	// notifyHook, when set by tests, replaces the native notification sink but
	// keeps the same wording/click-routing logic around it.
	notifyHook func(title, body string, onClick func())

	quitting atomic.Bool
	notifyID atomic.Int64

	bgCtx    context.Context
	bgCancel context.CancelFunc

	autoMu    sync.Mutex
	autoGen   uint64
	autoTimer *time.Timer
}

func newDesktop(a *app.App, silent bool) *desktop {
	ctx, cancel := context.WithCancel(context.Background())
	return &desktop{a: a, silent: silent, bgCtx: ctx, bgCancel: cancel}
}

func (d *desktop) run() {
	d.a.Hooks = app.Hooks{
		Notify:     d.notify,
		OpenURL:    d.openURL,
		OpenFile:   d.openFile,
		OpenFolder: d.openFolder,
		ShowWindow: d.showMain,
		ShowPage:   d.showPage,
		Quit:       d.quitApp,
		SetThemeSource: func(source string) {
			mygo.Theme.SetSource(mygo.ThemeSource(source))
		},
	}
	// A tray-resident app stays alive when its last window hides or closes.
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		// quitApp already ran cancellation on a background worker before
		// asking App to quit. A system-initiated quit skips the blocking work
		// here; OnQuit -> App.Close closes/cancels the queue and flushes logs.
		if !d.quitting.Load() {
			d.quitting.Store(true)
			d.cancelAutoQuit()
		}
	})
	mygo.App.OnQuit(func() {
		d.a.Close()
	})
	mygo.App.WhenReady(d.setup)
	if err := mygo.App.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "Sookit 启动失败:", err)
		d.a.Log.Errorf("[app] 事件循环失败: %v", err)
		d.a.Close()
		os.Exit(1)
	}
}

func (d *desktop) setup() {
	// Restore the saved accent before any page is mounted; the settings page
	// itself restores the saved light/dark preference through its Effect.
	if d.a != nil && d.a.Cfg != nil {
		if color := d.a.Cfg.LoadThemeColor(); color != "" {
			if err := kit.ApplyAccent(color); err != nil {
				d.a.Log.Warnf("[ui] 已保存的主题色无效（%s），使用默认强调色", color)
			} else {
				d.a.Log.Infof("[ui] 已恢复主题色 %s", color)
			}
		}
	}
	d.pages = buildPageSet(d.a)
	d.pages.settings.AutoUpdateChecks = true
	d.pages.settings.AutoSelfUpdateChecks = true
	d.host = shell.New(d.pages.list)
	d.host.Current.Set("sniff")
	// Native chrome (caption buttons, tray menu, dialogs) follows the saved
	// in-app appearance instead of only the Windows app-mode setting.
	mygo.Theme.SetSource(savedThemeSource(d.a.Cfg))

	d.win = mygo.NewWindow(mygo.WindowOptions{
		Title:                "Sookit " + appVersion,
		Width:                1131,
		Height:               731,
		MinWidth:             966,
		MinHeight:            644,
		StateKey:             "main",
		Hidden:               d.silent,
		TitleBarStyle:        mygo.TitleBarHidden,
		TitleBarHeight:       kit.WindowTitleBarHeight,
		TrafficLightPosition: &mygo.Point{X: 20, Y: 20},
		Vibrancy:             mygo.VibrancyUnderPage,
		BackgroundColor:      "light-dark(#F3F3F3, #0F1315)",
		Content:              ui.View(d.host.View()),
	})
	d.win.OnClose(d.onClose)

	menuItems := []*mygo.MenuItem{
		{ID: "show", Label: "显示主窗口", Click: func(*mygo.MenuItem, *mygo.Window) { d.showMain() }},
		mygo.Separator(),
		&mygo.MenuItem{ID: "quit", Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { d.quitApp() }},
	}
	menu := mygo.NewMenu(menuItems)
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "sookit-tray",
		Icon:    trayIcon,
		ToolTip: "Sookit",
		Menu:    menu,
	})
	if err != nil {
		d.a.Log.Warnf("[tray] 创建系统托盘失败: %v", err)
	} else {
		d.tray = tray
	}

	if d.a.Queue != nil {
		d.a.Queue.Subscribe(d.onQueueEvent)
	}
	d.ensurePackagedBrowserManifest()
	d.startBrowserBridge()
}

// showMain can be reached from background goroutines (browser bridge
// activate, single-instance callback). Window methods marshal to the UI
// thread synchronously, so hop through the shell's Context.Post first: the
// UI thread must never block inside browser.Server.Close waiting for a
// handler that is itself waiting for the UI thread.
func (d *desktop) showMain() {
	if d.host != nil {
		d.host.Post(d.showMainOnUI)
		return
	}
	d.showMainOnUI()
}

func (d *desktop) showMainOnUI() {
	if d.win == nil {
		return
	}
	d.win.Show()
	if d.win.IsMinimized() {
		d.win.Restore()
	}
	d.win.Focus()
}

// showPage switches the shell to id and brings the main window forward. It is
// the target-page route for result-notification clicks; both calls are safe
// from the notification callback's goroutine.
func (d *desktop) showPage(id string) {
	if d.host != nil {
		d.host.Go(id)
	}
	d.showMain()
}

// savedThemeSource maps the persisted QFluentWidgets.ThemeMode value to the
// MyGo appearance override. Unknown or missing values follow the system.
func savedThemeSource(cfg *config.Store) mygo.ThemeSource {
	if cfg == nil {
		return mygo.ThemeSystem
	}
	raw, err := cfg.Raw()
	if err != nil {
		return mygo.ThemeSystem
	}
	sec, _ := raw["QFluentWidgets"].(map[string]any)
	mode, _ := sec["ThemeMode"].(string)
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "light":
		return mygo.ThemeLight
	case "dark":
		return mygo.ThemeDark
	default:
		return mygo.ThemeSystem
	}
}

// onClose implements general.close_action:
// 0 = hide to tray; 1 = quit directly (confirm first when tasks are running).
func (d *desktop) onClose(e *mygo.CloseEvent) {
	if d.quitting.Load() || e.Quitting {
		return
	}
	action := 1
	if d.a.Cfg != nil {
		action = d.a.Cfg.LoadCloseAction()
	}
	if action == 0 {
		e.PreventDefault()
		d.win.Hide()
		return
	}
	e.PreventDefault()
	if d.hasRunningTasks() {
		win := d.win
		go func() {
			res, err := mygo.Dialog.Message(mygo.MessageOptions{
				Parent:  win,
				Type:    mygo.MessageQuestion,
				Title:   "关闭 Sookit",
				Message: "关闭 Sookit 会取消所有进行中或等待中的任务，是否关闭？",
				Buttons: []string{"关闭", "取消"},
			})
			if err == nil && res.Button == 0 {
				d.quitApp()
			}
		}()
		return
	}
	d.quitApp()
}

// pendingTaskCount counts tasks that quitting would interrupt: RUNNING,
// WAITING and PAUSED. FAILED cards stay in the queue's active list until the
// user removes them, but they are not pending work.
func pendingTaskCount(tasks []queue.TaskSnapshot) int {
	n := 0
	for _, t := range tasks {
		switch t.Status {
		case queue.TaskStatusRunning, queue.TaskStatusWaiting, queue.TaskStatusPaused:
			n++
		}
	}
	return n
}

func (d *desktop) hasRunningTasks() bool {
	if d.a == nil || d.a.Queue == nil {
		return false
	}
	return pendingTaskCount(d.a.Queue.Active()) > 0
}

// quitApp marks quitting immediately, then cancels browser handlers and every
// active task on a background goroutine. Process-tree termination and
// workspace removal can take seconds; they must never run on the UI thread.
// App.Quit is posted back to the main loop once cleanup has finished; OnQuit
// then closes the queue and flushes the log.
func (d *desktop) quitApp() {
	if !d.quitting.CompareAndSwap(false, true) {
		return
	}
	d.cancelAutoQuit()
	if d.a.Log != nil {
		d.a.Log.Infof("[app] 退出请求：取消全部任务")
	}
	go func() {
		d.closeBrowserBridge()
		if d.a.Queue != nil {
			d.a.Queue.CancelAll(true)
		}
		mygo.App.Quit()
	}()
}

func (d *desktop) postQuit() {
	if d.win != nil {
		d.win.Update(func() { d.quitApp() })
		return
	}
	d.quitApp()
}

// toastGateOpen mirrors the legacy notify gate: toasts follow the user's
// toast_notification switch and are only shown while the main window is not
// in the foreground.
func toastGateOpen(toastEnabled, focused, visible bool) bool {
	return toastEnabled && !(focused && visible)
}

func (d *desktop) notify(title, body string, onClick func()) {
	if d.notifyHook != nil {
		d.notifyHook(title, body, onClick)
		return
	}
	toastEnabled := d.a.Cfg == nil || d.a.Cfg.LoadToastNotificationEnabled()
	if !toastEnabled {
		return
	}
	if d.win == nil {
		return
	}
	id := fmt.Sprintf("sookit-%d", d.notifyID.Add(1))
	d.win.Update(func() {
		// Only notify while the main window is not in the foreground.
		if !toastGateOpen(toastEnabled, d.win.IsFocused(), d.win.IsVisible()) {
			return
		}
		n := mygo.NewNotification(mygo.NotificationOptions{ID: id, Title: title, Body: body})
		n.OnClick(func() {
			d.showMain()
			if onClick != nil {
				onClick()
			}
		})
		if err := n.Show(); err != nil {
			d.a.Log.Warnf("[notify] 显示系统通知失败: %v", err)
		}
	})
}

func (d *desktop) openURL(url string) error {
	u := strings.TrimSpace(url)
	parsed, err := neturl.Parse(u)
	if err != nil || parsed.Host == "" || (!strings.EqualFold(parsed.Scheme, "http") && !strings.EqualFold(parsed.Scheme, "https")) {
		return fmt.Errorf("不支持的链接: %s", url)
	}
	rundll := "rundll32.exe"
	if root := os.Getenv("SystemRoot"); root != "" {
		rundll = filepath.Join(root, "System32", "rundll32.exe")
	}
	go func() {
		ex := proc.Run(proc.Command{Path: rundll, Args: []string{"url.dll,FileProtocolHandler", u}}, nil)
		if !ex.OK() {
			d.a.Log.Warnf("[open] 打开链接失败: %s (%v)", u, ex.Err)
		}
	}()
	return nil
}

func (d *desktop) openFolder(path string) error {
	p := strings.TrimSpace(path)
	if p == "" {
		return fmt.Errorf("路径为空")
	}
	go func() {
		ex := proc.Run(openFolderCommand(p), nil)
		if ex.Err != nil || ex.Code > 1 { // explorer.exe returns 1 for a successful open
			d.a.Log.Warnf("[open] 打开文件夹失败: %s (%v, 退出码 %d)", p, ex.Err, ex.Code)
		}
	}()
	return nil
}

// openFolderCommand builds the Explorer launch for a folder, or selects a
// file inside its parent folder. ShowWindow is required: the shared hidden
// process attributes make Explorer create an invisible folder window.
func openFolderCommand(p string) proc.Command {
	if info, err := os.Stat(p); err == nil && !info.IsDir() {
		return proc.Command{Path: "explorer.exe", Args: []string{"/select," + filepath.Clean(p)}, ShowWindow: true}
	}
	return proc.Command{Path: "explorer.exe", Args: []string{filepath.Clean(p)}, ShowWindow: true}
}

// openFile opens an existing local file with its default desktop application,
// matching the legacy completed-task command bar's "打开文件" action. The
// shell hand-off runs on its own goroutine and never blocks the UI thread.
func (d *desktop) openFile(path string) error {
	p := strings.TrimSpace(path)
	if p == "" {
		return fmt.Errorf("路径为空")
	}
	info, err := os.Stat(p)
	if err != nil {
		return fmt.Errorf("文件不存在: %w", err)
	}
	if info.IsDir() {
		return d.openFolder(p)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return fmt.Errorf("解析文件路径失败: %w", err)
	}
	rundll := "rundll32.exe"
	if root := os.Getenv("SystemRoot"); root != "" {
		rundll = filepath.Join(root, "System32", "rundll32.exe")
	}
	go func() {
		ex := proc.Run(proc.Command{Path: rundll, Args: []string{"url.dll,FileProtocolHandler", abs}}, nil)
		if !ex.OK() {
			d.a.Log.Warnf("[open] 打开文件失败: %s (%v)", abs, ex.Err)
		}
	}()
	return nil
}

// onQueueEvent runs on the queue dispatcher goroutine. It only updates
// thread-safe shell state and posts notifications/dialogs to the UI thread.
func (d *desktop) onQueueEvent(ev queue.Event) {
	if d.a.Queue == nil {
		return
	}
	active := d.a.Queue.Active()
	if d.host != nil {
		if n := len(active); n > 0 {
			d.host.SetBadge(fmt.Sprintf("%d", n))
		} else {
			d.host.SetBadge("")
		}
	}
	showQueueTab := func(completed bool) {
		if d.host != nil {
			d.host.Go("queue")
		}
		if d.pages != nil && d.pages.queue != nil {
			d.pages.queue.SelectTab(completed)
		}
	}
	switch ev.Type {
	case queue.EventTaskStarted:
		// A new task must never race a pending "quit 2 seconds after the
		// previous batch" timer; starting work cancels it.
		d.cancelAutoQuit()
		if ev.Task.Metadata != nil {
			if act, _ := ev.Task.Metadata["browser_action"].(string); act == "download_best" {
				body := "最佳画质视频已开始下载"
				if ch, _ := ev.Task.Metadata["channel"].(string); ch != "" {
					body += " · " + ch
				}
				d.notify("下载已开始", ev.Task.Title+"："+body, func() { showQueueTab(false) })
			}
		}
	case queue.EventTaskCompleted:
		snap := ev.Task
		// The legacy completion toast had a separate "打开文件夹" button and
		// its body routed to the completed tab. MyGo beta.14 notifications have
		// no action buttons, so the click does both: show the completed list
		// and reveal the output directory when one exists.
		d.notify("任务完成", snap.Title+" 已完成", func() {
			showQueueTab(true)
			if dir := resolveTaskOpenDir(snap); dir != "" {
				_ = d.openFolder(dir)
			}
		})
		d.scheduleAutoAction(pendingTaskCount(active))
	case queue.EventTaskFailed:
		msg := ev.Task.Error
		if r := []rune(msg); len(r) > 200 {
			msg = string(r[:200]) + "…"
		}
		body := ev.Task.Title + " 失败"
		if msg != "" {
			body += "：" + msg
		}
		d.notify("任务失败", body, func() { showQueueTab(false) })
		d.scheduleAutoAction(pendingTaskCount(active))
	}
}

// resolveTaskOpenDir mirrors the legacy notifier._resolve_open_dir: the
// output directory when it exists, else the directory of a reported output
// file, else the directory of output_path (which may itself be a directory).
func resolveTaskOpenDir(snap queue.TaskSnapshot) string {
	isDir := func(p string) bool {
		if strings.TrimSpace(p) == "" {
			return false
		}
		info, err := os.Stat(p)
		return err == nil && info.IsDir()
	}
	if outDir, _ := snap.Metadata["out_dir"].(string); isDir(outDir) {
		return outDir
	}
	if snap.OutputDir != "" && isDir(snap.OutputDir) {
		return snap.OutputDir
	}
	for _, f := range snap.OutputFiles {
		if dir := filepath.Dir(f); isDir(dir) {
			return dir
		}
	}
	if snap.OutputPath != "" {
		if isDir(snap.OutputPath) {
			return snap.OutputPath
		}
		if dir := filepath.Dir(snap.OutputPath); isDir(dir) {
			return dir
		}
	}
	return ""
}

// scheduleAutoAction implements general.task_complete_action once no active
// task remains (so a batch of downloads cannot shut the machine down between
// tasks): 1 = close Sookit after 2 s, 2 = ask then run shutdown /s /t 20.
func (d *desktop) scheduleAutoAction(activeCount int) {
	if d.a == nil || d.a.Cfg == nil {
		return
	}
	if activeCount > 0 {
		d.cancelAutoQuit()
		return
	}
	switch d.a.Cfg.LoadTaskCompleteAction() {
	case 1:
		d.a.Log.Infof("[auto] 所有任务已完成，2 秒后关闭工具箱")
		d.scheduleAutoQuit(2*time.Second, func() {
			// The user may have changed the setting or started a new task
			// while this timer was pending; re-check before quitting.
			if d.a.Cfg == nil || d.a.Cfg.LoadTaskCompleteAction() != 1 {
				return
			}
			if d.a.Queue != nil && pendingTaskCount(d.a.Queue.Active()) > 0 {
				return
			}
			d.postQuit()
		})
	case 2:
		d.cancelAutoQuit()
		win := d.win
		go func() {
			res, err := mygo.Dialog.Message(mygo.MessageOptions{
				Parent:  win,
				Type:    mygo.MessageQuestion,
				Title:   "关机确认",
				Message: "所有任务已完成。\n20 秒后将关闭计算机，点击「取消」可中止关机。",
				Buttons: []string{"确定关机", "取消"},
			})
			if err != nil || res.Button != 0 {
				d.a.Log.Infof("[auto] 已取消关机")
				return
			}
			// The dialog may have been open while a new task started or the
			// setting changed; never shut down on a stale confirmation.
			if d.quitting.Load() || d.a.Cfg == nil || d.a.Cfg.LoadTaskCompleteAction() != 2 || (d.a.Queue != nil && pendingTaskCount(d.a.Queue.Active()) > 0) {
				d.a.Log.Infof("[auto] 任务或设置已变化，取消关机")
				return
			}
			shutdown := "shutdown.exe"
			if root := os.Getenv("SystemRoot"); root != "" {
				shutdown = filepath.Join(root, "System32", "shutdown.exe")
			}
			ex := proc.Run(proc.Command{Path: shutdown, Args: []string{"/s", "/t", "20"}}, nil)
			if ex.OK() {
				d.a.Log.Infof("[auto] 已执行关机命令（20 秒倒计时），可在设置页改选「不操作」取消")
			} else {
				d.a.Log.Errorf("[auto] 执行关机命令失败: %v", ex.Err)
			}
		}()
	default:
		d.cancelAutoQuit()
	}
}

// scheduleAutoQuit replaces any pending auto-quit timer. The generation check
// guarantees a stopped or superseded timer callback can never quit the app.
func (d *desktop) scheduleAutoQuit(after time.Duration, fn func()) {
	d.autoMu.Lock()
	if d.autoTimer != nil {
		d.autoTimer.Stop()
		d.autoTimer = nil
	}
	d.autoGen++
	gen := d.autoGen
	d.autoTimer = time.AfterFunc(after, func() {
		d.autoMu.Lock()
		if d.autoGen != gen {
			d.autoMu.Unlock()
			return
		}
		d.autoTimer = nil
		d.autoMu.Unlock()
		fn()
	})
	d.autoMu.Unlock()
}

// cancelAutoQuit stops a pending automatic exit (new task, setting change,
// or shutdown).
func (d *desktop) cancelAutoQuit() {
	d.autoMu.Lock()
	if d.autoTimer != nil {
		d.autoTimer.Stop()
		d.autoTimer = nil
	}
	d.autoGen++
	d.autoMu.Unlock()
}
