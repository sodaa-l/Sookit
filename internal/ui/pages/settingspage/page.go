// Package settingspage implements the native Sookit settings page.
//
// Every section is a MyGo card inside one scrolling page. Operations that
// touch the registry, processes, the network or the browser bridge run on
// background goroutines and publish their results through the captured UI
// context. All side-effecting hooks are fields so tests can run without
// touching the real registry, network or user profile.
package settingspage

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/autostart"
	"sookit/internal/browser"
	"sookit/internal/config"
	"sookit/internal/paths"
	"sookit/internal/proc"
	"sookit/internal/sniff"
	"sookit/internal/ui/kit"
	"sookit/internal/update"
)

// Settings labels shared by the combos, the persisted config values and tests.
const (
	closeActionTray    = "最小化至托盘"
	closeActionExit    = "直接退出"
	taskActionNone     = "不操作"
	taskActionClose    = "关闭工具箱"
	taskActionShutdown = "关闭计算机"

	themeFollowSystem = "跟随系统"
	themeLight        = "浅色"
	themeDark         = "深色"

	defaultDirSystem = "系统“下载”文件夹"
	defaultDirCustom = "自定义文件夹"
)

type alertMsg struct {
	Tone string
	Text string
}

type notice struct {
	Tone string
	Text string
}

type toolState struct {
	Source     string
	YtdlpVer   string
	DenoVer    string
	FFmpegVer  string
	Aria2cVer  string
	Aria2cErr  string
	YtdlpDone  bool
	DenoDone   bool
	FFmpegDone bool
	Aria2cDone bool
	Probing    bool
}

type ytAction struct {
	Busy bool
	Kind string
}

const (
	ytKindCheckPath  = "check-path"
	ytKindCheckTools = "check-tools"
	ytKindDownload   = "download"
)

// Page is the settings page controller. Construct it with New; the exported
// hook fields may be replaced before the view is mounted (tests use the
// unexported newPage helper to set them before initial state is read).
type Page struct {
	app *app.App

	// AutoUpdateChecks starts the legacy-timed background tool update check
	// when View mounts. buildPageSet turns it on for the real app; headless
	// tests leave it off unless they exercise the watcher.
	AutoUpdateChecks bool
	toolsWatch       toolsWatchState

	// AutoSelfUpdateChecks starts the Sookit self-update check schedule
	// (2s, 4h ±15%, failure backoff). desktop.setup turns it on.
	AutoSelfUpdateChecks bool
	selfWatch            selfUpdateWatchState
	selfUpdatePolicy     *update.WatchPolicy
	selfNotified         string

	// Autostart. Nil fields use the real registry implementation.
	AutostartEnabled func() (bool, string)
	AutostartEnable  func(exe string) error
	AutostartDisable func() error
	Executable       func() (string, error)
	CancelShutdown   func()

	// Browser bridge. Nil fields use the real layout, registry and repair.
	Layout       func() browser.Layout
	ReadRegistry func() ([]browser.RegistryEntry, error)
	Diagnose     func(browser.DiagnoseOptions) browser.Diagnosis
	Repair       func(browser.RepairOptions) error

	// Shell hooks. Nil fields fall back to app.Hooks (or an error).
	OpenFolder func(path string) error
	OpenURL    func(url string) error

	// PickDownloadDir overrides the native folder picker for the default
	// download location. Nil uses mygo.Dialog.Open.
	PickDownloadDir func(defaultDir string) (string, error)

	// Dependency updates. Nil fields use internal/update and real processes.
	VersionProbe     func(tool string) (string, error)
	CheckToolsUpdate func(ctx context.Context, client *http.Client, opts update.ToolsOptions) update.ToolsUpdateCheck
	CheckToolsYtdlp  func(ctx context.Context, client *http.Client, opts update.ToolsOptions) update.ToolVersionCheck
	CheckPathUpdate  func(ctx context.Context, client *http.Client, opts update.ToolsOptions) update.ToolVersionCheck
	DownloadYtdlp    func(ctx context.Context, client *http.Client, opts update.ToolsOptions) (update.Status, error)
	DownloadDeno     func(ctx context.Context, client *http.Client, opts update.ToolsOptions) (update.Status, error)
	CheckSelfUpdate  func(ctx context.Context, client *http.Client, opts update.SelfCheckOptions) update.SelfUpdateResult
	HTTPClient       *http.Client

	// Self-update helper. Tests replace these to exercise progress without
	// UAC; nil fields use the real internal/update implementation.
	StartSelfUpdateHelper   func() error
	ReadSelfUpdateStatus    func() (update.SelfUpdateStatus, error)
	RequestSelfUpdateCancel func() error
	RelaunchApp             func()

	// Tools update helper (D-06). Nil fields use the real internal/update
	// implementation. Tests replace them to exercise UAC/helper flows without
	// network or elevation.
	StartToolsUpdateHelper   func() error
	ReadToolsUpdateStatus    func() (update.ToolsUpdateStatus, error)
	RequestToolsUpdateCancel func() error
	ProbeToolsDir            func(dir string) error

	toolsRunMu     sync.Mutex
	toolsRunCancel context.CancelFunc
	toolsActiveRun string // "inproc" or "helper" while an update/check is active

	ctx *ui.Context

	alert           *ui.Signal[alertMsg]
	autostartOn     *ui.Signal[bool]
	autostartBusy   *ui.Signal[bool]
	closeAction     *ui.Signal[string]
	taskComplete    *ui.Signal[string]
	toast           *ui.Signal[bool]
	browserEnabled  *ui.Signal[bool]
	browserLocked   bool
	guideOpen       *ui.Signal[bool]
	diagPhase       *ui.Signal[string]
	diagIssues      *ui.Signal[[]string]
	tools           *ui.Signal[toolState]
	ytAction        *ui.Signal[ytAction]
	ytNotice        *ui.Signal[notice]
	ytProgress      *ui.Signal[string]
	aboutBusy       *ui.Signal[bool]
	aboutResult     *ui.Signal[notice]
	releaseURL      *ui.Signal[string]
	aboutLatest     *ui.Signal[string]
	aboutIgnored    *ui.Signal[bool]
	selfUpdateJob   *ui.Signal[update.SelfUpdateStatus]
	fragments       *ui.Signal[string]
	useAria2c       *ui.Signal[bool]
	connections     *ui.Signal[string]
	aria2cAvailable bool
	themeMode       *ui.Signal[int]
	accent          *ui.Signal[string]

	defaultDirMode      *ui.Signal[string]
	customDownloadDir   *ui.Signal[string]
	downloadDirBusy     *ui.Signal[bool]
	systemDownloadsDir  string
	savedDefaultDirMode string

	diagBusy        atomic.Bool
	toolsRefreshing atomic.Bool
	refreshGen      atomic.Int64
	ytBusy          atomic.Bool
	ytNoticeManual  atomic.Bool
	aboutCheckBusy  atomic.Bool
	selfUpdateBusy  atomic.Bool
}

var errConfigUnavailable = errors.New("配置存储不可用")

// New builds the settings page and reads the persisted initial state.
func New(a *app.App) *Page { return newPage(a, nil) }

func newPage(a *app.App, configure func(*Page)) *Page {
	p := &Page{app: a}
	if configure != nil {
		configure(p)
	}
	p.initState()
	return p
}

func (p *Page) initState() {
	p.alert = ui.NewSignal(alertMsg{})

	autostartOn := false
	if p.AutostartEnabled != nil {
		autostartOn, _ = p.AutostartEnabled()
	} else {
		autostartOn, _ = autostart.Enabled()
	}
	p.autostartOn = ui.NewSignal(autostartOn)
	p.autostartBusy = ui.NewSignal(false)

	closeIdx, taskIdx := 1, 0
	toastOn := true
	fragments, connections := config.FragmentDefault, 16
	useAria2c := true
	accent := kit.DefaultAccent
	themeMode := 0
	var browserErr error
	if p.app != nil && p.app.Cfg != nil {
		closeIdx = p.app.Cfg.LoadCloseAction()
		if closeIdx != 0 && closeIdx != 1 {
			closeIdx = 1
		}
		taskIdx = p.app.Cfg.LoadTaskCompleteAction()
		if taskIdx < 0 || taskIdx > 2 {
			taskIdx = 0
		}
		toastOn = p.app.Cfg.LoadToastNotificationEnabled()
		dl := p.app.Cfg.LoadDownloadConfig()
		fragments = dl.ConcurrentFragments
		useAria2c = dl.UseAria2c
		connections = dl.Aria2cConnections
		accent = normalizeAccent(p.app.Cfg.LoadThemeColor())
		themeMode = loadThemeMode(p.app.Cfg)
	}
	p.closeAction = ui.NewSignal(closeActionLabel(closeIdx))
	p.taskComplete = ui.NewSignal(taskActionLabel(taskIdx))
	p.toast = ui.NewSignal(toastOn)

	browserOn := true
	if p.app != nil && p.app.Cfg != nil {
		browserOn, browserErr = p.app.Cfg.BrowserExtensionEnabled()
		if browserErr != nil {
			browserOn = false
			p.browserLocked = true
		}
	}
	p.browserEnabled = ui.NewSignal(browserOn)
	if browserErr != nil {
		p.alert.Set(alertMsg{Tone: kit.ToneError, Text: "无法读取浏览器扩展开关，已按关闭处理：" + browserErr.Error()})
	}

	p.guideOpen = ui.NewSignal(false)
	p.diagPhase = ui.NewSignal(diagChecking)
	p.diagIssues = ui.NewSignalFunc([]string(nil), slices.Equal)

	p.tools = ui.NewSignal(toolState{Probing: true})
	p.ytAction = ui.NewSignal(ytAction{})
	p.ytNotice = ui.NewSignal(notice{})
	p.ytProgress = ui.NewSignal("")
	p.aboutBusy = ui.NewSignal(false)
	p.aboutResult = ui.NewSignal(notice{})
	p.releaseURL = ui.NewSignal("")
	p.aboutLatest = ui.NewSignal("")
	p.aboutIgnored = ui.NewSignal(false)
	p.selfUpdateJob = ui.NewSignal(update.SelfUpdateStatus{})

	if p.app != nil {
		p.app.AddCleanup(p.cancelToolsOnCleanup)
	}

	p.fragments = ui.NewSignal(strconv.Itoa(fragmentChoice(fragments)))
	p.useAria2c = ui.NewSignal(useAria2c)
	p.connections = ui.NewSignal(connectionChoice(connections))
	p.aria2cAvailable = fileExists(defaultAria2cPath())

	p.themeMode = ui.NewSignal(themeMode)
	p.accent = ui.NewSignal(accent)

	loc := config.DownloadLocation{Mode: config.DownloadLocationSystem}
	if p.app != nil && p.app.Cfg != nil {
		loc = p.app.Cfg.LoadDownloadLocation()
	}
	p.systemDownloadsDir = paths.DownloadsDir()
	p.savedDefaultDirMode = loc.Mode
	p.defaultDirMode = ui.NewSignal(downloadLocationLabel(loc.Mode))
	p.customDownloadDir = ui.NewSignal(loc.CustomDir)
	p.downloadDirBusy = ui.NewSignal(false)
}

func fragmentChoice(v int) int {
	return config.NormalizeFragments(v)
}

func connectionChoice(v int) string {
	for _, opt := range []int{4, 8, 12, 16, 20, 24, 28, 32} {
		if v == opt {
			return strconv.Itoa(v)
		}
	}
	return "16"
}

func normalizeAccent(color string) string {
	if strings.EqualFold(strings.TrimSpace(color), kit.AccentDodgeBlue) {
		return kit.AccentDodgeBlue
	}
	return kit.AccentMint
}

func accentName(color string) string {
	if color == kit.AccentDodgeBlue {
		return "道奇蓝"
	}
	return "薄荷绿"
}

func closeActionLabel(idx int) string {
	if idx == 0 {
		return closeActionTray
	}
	return closeActionExit
}

func closeActionIndex(label string) int {
	if label == closeActionTray {
		return 0
	}
	return 1
}

func taskActionLabel(idx int) string {
	switch idx {
	case 1:
		return taskActionClose
	case 2:
		return taskActionShutdown
	default:
		return taskActionNone
	}
}

func taskActionIndex(label string) int {
	switch label {
	case taskActionClose:
		return 1
	case taskActionShutdown:
		return 2
	default:
		return 0
	}
}

func loadThemeMode(store *config.Store) int {
	if store == nil {
		return 0
	}
	raw, err := store.Raw()
	if err != nil {
		return 0
	}
	sec, _ := raw["QFluentWidgets"].(map[string]any)
	v, _ := sec["ThemeMode"].(string)
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "light":
		return 1
	case "dark":
		return 2
	default:
		return 0
	}
}

func (p *Page) cfg() (*config.Store, error) {
	if p.app == nil || p.app.Cfg == nil {
		return nil, errConfigUnavailable
	}
	return p.app.Cfg, nil
}

func (p *Page) flash(tone, title, content string) {
	text := strings.TrimSpace(content)
	if title != "" {
		if text != "" {
			text = title + "：" + text
		} else {
			text = title
		}
	}
	if text == "" {
		return
	}
	p.alert.Set(alertMsg{Tone: tone, Text: text})
}

func fileExists(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

func defaultAria2cPath() string {
	return filepath.Join(paths.ToolsDir(), "aria2c", "aria2c.exe")
}

func (p *Page) version() string {
	if p.app != nil && strings.TrimSpace(p.app.Version) != "" {
		return strings.TrimSpace(p.app.Version)
	}
	return "未知版本"
}

func (p *Page) toolStatus() sniff.Status {
	if p.app == nil {
		return sniff.Status{}
	}
	return p.app.ToolStatus()
}

// View mounts the page. It must run on the UI thread while a window view is
// being built.
func (p *Page) View() {
	c := ui.Current()
	p.ctx = c

	// Apply the persisted theme mode now and whenever it changes. Host.View
	// installs kit.InstallTheme whose effect follows system appearance; this
	// effect restores a locked light/dark choice after mount and after changes.
	ui.Effect(func() {
		p.applyThemeMode(c, p.themeMode.Get())
	})
	p.installWatchers(c)

	ui.ScrollView().Style(kit.PageStyle).Key("settings-page").Children(func() {
		p.viewHeader()
		p.viewAlert()
		p.viewGeneral(c)
		p.viewBrowser(c)
		p.viewDependencies(c)
		p.viewDownload(c)
		p.viewPersonalization(c)
		p.viewAbout(c)
	})

	// Initial background work: only starts goroutines, writes no signals in
	// the view body.
	p.launchDiagnose(c, false)
	p.launchToolsRefresh(c)
	p.startAutoToolsWatch(c)
	p.startAutoSelfUpdateWatch(c)
}

func (p *Page) applyThemeMode(c *ui.Context, mode int) {
	if c == nil {
		return
	}
	switch mode {
	case 1:
		c.SetTheme(kit.LightTheme())
	case 2:
		c.SetTheme(kit.DarkTheme())
	default:
		c.SetThemes(kit.LightTheme(), kit.DarkTheme())
	}
	// Keep native chrome (caption buttons, menus, dialogs) in step with the
	// in-app theme. Headless tests have no desktop hook and skip this.
	if p.app != nil && p.app.Hooks.SetThemeSource != nil {
		source := "system"
		switch mode {
		case 1:
			source = "light"
		case 2:
			source = "dark"
		}
		p.app.Hooks.SetThemeSource(source)
	}
}

func (p *Page) installWatchers(c *ui.Context) {
	// Autostart switch: write the registry off the UI thread and roll back on
	// failure.
	suppressedAuto := false
	firstAuto := true
	ui.Watch(p.autostartOn.Get, func(v, prev bool) {
		if firstAuto {
			firstAuto = false
			return
		}
		if suppressedAuto {
			suppressedAuto = false
			return
		}
		if p.autostartBusy.Peek() {
			suppressedAuto = true
			p.autostartOn.Set(prev)
			return
		}
		p.autostartBusy.Set(true)
		go func() {
			err := p.applyAutostart(v)
			c.Post(func() {
				p.autostartBusy.Set(false)
				if err == nil {
					return
				}
				suppressedAuto = true
				p.autostartOn.Set(prev)
				p.flash(kit.ToneError, "保存失败", "无法保存开机自启设置，已恢复原状态："+err.Error())
			})
		}()
	})

	watchPersist(p.closeAction, func(v string) error {
		store, err := p.cfg()
		if err != nil {
			return err
		}
		return store.SaveCloseAction(closeActionIndex(v))
	}, func(_ string, err error) {
		p.flash(kit.ToneError, "保存失败", "无法保存关闭主窗口行为，已恢复原状态："+err.Error())
	})

	suppressedTask := false
	firstTask := true
	ui.Watch(p.taskComplete.Get, func(v, prev string) {
		if firstTask {
			firstTask = false
			return
		}
		if suppressedTask {
			suppressedTask = false
			return
		}
		if prev == taskActionShutdown && v != taskActionShutdown {
			go p.cancelPendingShutdown()
		}
		store, err := p.cfg()
		if err == nil {
			err = store.SaveTaskCompleteAction(taskActionIndex(v))
		}
		if err != nil {
			suppressedTask = true
			p.taskComplete.Set(prev)
			p.flash(kit.ToneError, "保存失败", "无法保存任务完成后的操作，已恢复原状态："+err.Error())
		}
	})

	watchPersist(p.toast, func(v bool) error {
		store, err := p.cfg()
		if err != nil {
			return err
		}
		return store.SaveToastNotificationEnabled(v)
	}, func(_ bool, err error) {
		p.flash(kit.ToneError, "保存失败", "无法保存系统通知设置，已恢复原状态："+err.Error())
	})

	watchPersist(p.browserEnabled, func(v bool) error {
		if p.browserLocked {
			return errBrowserLocked
		}
		store, err := p.cfg()
		if err != nil {
			return err
		}
		return store.SaveBrowserExtensionEnabled(v)
	}, func(_ bool, err error) {
		if errors.Is(err, errBrowserLocked) {
			return
		}
		p.flash(kit.ToneError, "保存失败", "无法保存浏览器扩展开关，已恢复原状态："+err.Error())
	})

	saveDownload := func(_ string) error { return p.persistDownloadConfig() }
	watchPersist(p.fragments, saveDownload, func(_ string, err error) {
		p.flash(kit.ToneError, "保存失败", "无法保存下载设置，已恢复原状态："+err.Error())
	})
	watchPersist(p.useAria2c, func(v bool) error {
		if err := p.persistDownloadConfig(); err != nil {
			return err
		}
		return nil
	}, func(_ bool, err error) {
		p.flash(kit.ToneError, "保存失败", "无法保存下载设置，已恢复原状态："+err.Error())
	})
	watchPersist(p.connections, saveDownload, func(_ string, err error) {
		p.flash(kit.ToneError, "保存失败", "无法保存下载设置，已恢复原状态："+err.Error())
	})

	suppressedTheme := false
	firstTheme := true
	ui.Watch(p.themeMode.Get, func(v, prev int) {
		if firstTheme {
			firstTheme = false
			return
		}
		if suppressedTheme {
			suppressedTheme = false
			return
		}
		store, err := p.cfg()
		if err == nil {
			name := "Auto"
			switch v {
			case 1:
				name = "Light"
			case 2:
				name = "Dark"
			}
			err = store.UpdateSection("QFluentWidgets", map[string]any{"ThemeMode": name})
		}
		if err != nil {
			suppressedTheme = true
			p.themeMode.Set(prev)
			p.applyThemeMode(c, prev)
			p.flash(kit.ToneError, "保存失败", "无法保存主题模式，已恢复原状态："+err.Error())
		}
	})

}

// watchPersist saves every user change of sig and rolls the signal back when
// saving fails. The rollback write is swallowed once so it never loops.
func watchPersist[T comparable](sig *ui.Signal[T], save func(T) error, fail func(prev T, err error)) {
	suppressed := false
	first := true
	ui.Watch(sig.Get, func(v, prev T) {
		if first {
			first = false
			return
		}
		if suppressed {
			suppressed = false
			return
		}
		if err := save(v); err != nil {
			suppressed = true
			sig.Set(prev)
			if fail != nil {
				fail(prev, err)
			}
		}
	})
}

func (p *Page) persistDownloadConfig() error {
	store, err := p.cfg()
	if err != nil {
		return err
	}
	fragments, _ := strconv.Atoi(p.fragments.Peek())
	connections, _ := strconv.Atoi(p.connections.Peek())
	return store.SaveDownloadConfig(config.DownloadConfig{
		ConcurrentFragments: config.NormalizeFragments(fragments),
		UseAria2c:           p.useAria2c.Peek(),
		Aria2cConnections:   connections,
	})
}

func (p *Page) applyAutostart(enabled bool) error {
	if enabled {
		exeFn := p.Executable
		if exeFn == nil {
			exeFn = os.Executable
		}
		exe, err := exeFn()
		if err != nil {
			return fmt.Errorf("无法确定当前程序路径：%w", err)
		}
		enable := p.AutostartEnable
		if enable == nil {
			enable = autostart.Enable
		}
		return enable(exe)
	}
	disable := p.AutostartDisable
	if disable == nil {
		disable = autostart.Disable
	}
	return disable()
}

func (p *Page) cancelPendingShutdown() {
	fn := p.CancelShutdown
	if fn == nil {
		fn = defaultCancelShutdown
	}
	fn()
}

// defaultCancelShutdown runs "shutdown /a" through internal/proc, hidden and
// ignoring every failure: cancelling a pending shutdown is best effort.
func defaultCancelShutdown() {
	name := "shutdown.exe"
	if runtime.GOOS != "windows" {
		name = "shutdown"
	}
	args := []string{"/a"}
	if runtime.GOOS != "windows" {
		args = []string{"-c"}
	}
	proc.Run(proc.Command{Path: name, Args: args}, nil)
}

func (p *Page) onPickAccent(c *ui.Context, color string) {
	if p.accent.Peek() == color {
		return
	}
	prev := p.accent.Peek()
	if err := kit.ApplyAccent(color); err != nil {
		p.flash(kit.ToneError, "保存失败", "无法应用主题颜色："+err.Error())
		return
	}
	// Let Host.View's InstallTheme effect re-apply the accent first; then
	// restore a locked light/dark choice that ApplyTheme reset to system.
	ui.Flush()
	p.applyThemeMode(c, p.themeMode.Peek())

	store, err := p.cfg()
	if err == nil {
		err = store.SaveThemeColor(color)
	}
	if err != nil {
		_ = kit.ApplyAccent(prev)
		ui.Flush()
		p.applyThemeMode(c, p.themeMode.Peek())
		p.flash(kit.ToneError, "保存失败", "无法保存主题颜色，已恢复原状态："+err.Error())
		return
	}
	p.accent.Set(color)
}

func (p *Page) copyText(c *ui.Context, text, what string) {
	if c != nil {
		c.WriteClipboard(text)
	}
	p.flash(kit.ToneSuccess, "已复制", what)
}

// ---------- view helpers ----------

func sectionTitle(title string) ui.Element {
	return ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Padding(2, 0, 0)).Children(func() {
		ui.Box().Style(s.Width(3), s.Height(16), s.Radius(2), s.Background(s.Palette.Accent), s.NoShrink(true))
		ui.Text(title).Style(s.FontSize(16), s.FontWeight(s.Semibold))
	})
}

func rowDivider() ui.Element {
	return ui.Divider().Style(s.Width(s.Fill))
}

func (p *Page) settingRow(title, desc string, control func()) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(title).Style(s.FontSize(14), s.FontWeight(s.Medium))
			if desc != "" {
				ui.Text(desc).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.4), s.BreakAll(true))
			}
		})
		ui.Box().Style(s.NoShrink(true)).Children(control)
	})
}

func (p *Page) viewHeader() {
	ui.Row().Style(s.Width(s.Fill), s.Gap(14), s.Align(s.Center), s.Padding(0, 0, 6)).Children(func() {
		ui.Box().Style(
			s.Width(46), s.Height(46), s.Radius(12), s.NoShrink(true),
			s.Background(s.Palette.Accent.Alpha(0.14)), s.Align(s.Center), s.Justify(s.Center),
		).Children(func() {
			ui.Icon(kit.Get("settings")).Style(s.Width(24), s.Height(24), s.TextColor(s.Palette.Accent))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text("设置").Style(s.FontSize(26), s.FontWeight(s.Bold)).Key("settings-title")
			ui.Text("管理常规行为、浏览器扩展、依赖更新、下载与个性化选项").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.BreakAll(true))
		})
	})
}

func (p *Page) viewAlert() {
	ui.Show(func() bool { return p.alert.Get().Text != "" }, func() {
		coloredAlert(func() string { return p.alert.Get().Text }, func() string { return p.alert.Get().Tone }, "settings-alert")
	})
}

func (p *Page) viewGeneral(c *ui.Context) {
	sectionTitle("常规")
	kit.Card("", func() {
		p.settingRow("开机自启", "登录 Windows 后自动在后台启动 Sookit，不显示主窗口。", func() {
			ui.Switch(p.autostartOn, "").Label("开机自启开关").Key("settings-autostart").
				Disabled(func() bool { return p.autostartBusy.Get() }).
				Tooltip("写入当前用户的启动项，不会修改系统级设置。")
		})
		rowDivider()
		p.settingRow("关闭主面板时", "关闭主窗口或点击托盘退出时执行的操作。", func() {
			ui.Select(p.closeAction, []string{closeActionTray, closeActionExit}).
				Label("关闭行为").Key("settings-close-action")
		})
		rowDivider()
		p.settingRow("任务完成后", "全部任务结束后的动作；从“关闭计算机”切回其他选项会取消待定关机。", func() {
			ui.Select(p.taskComplete, []string{taskActionNone, taskActionClose, taskActionShutdown}).
				Label("任务完成操作").Key("settings-complete-action")
		})
		rowDivider()
		p.settingRow("任务与嗅探/解析结果系统通知", "主窗口不在焦点时，任务完成、失败以及嗅探/解析结果会以系统通知提醒。", func() {
			ui.Switch(p.toast, "").Label("系统通知开关").Key("settings-toast")
		})
	})
}

func (p *Page) viewDownload(c *ui.Context) {
	sectionTitle("下载设置")
	aria2cDesc := "使用 aria2c 多连接下载大文件；不可用时自动回退到内置下载器。"
	kit.Card("", func() {
		p.settingRow("默认下载位置", "用于未自行指定保存目录的下载；各页面填写的保存目录／输出目录仍优先。", func() {
			ui.Select(p.defaultDirMode, []string{defaultDirSystem, defaultDirCustom}).
				Label("默认下载位置选择").Key("download-default-location").
				Disabled(func() bool { return p.downloadDirBusy.Get() }).
				OnChange(func() { p.onDefaultDirSelection(c) })
		})
		ui.Show(func() bool { return p.defaultDirMode.Get() == defaultDirSystem }, func() {
			ui.Text(func() string { return "当前使用系统“下载”文件夹：" + p.systemDownloadsDir }).Style(
				s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.4), s.BreakAll(true),
			).Key("download-system-dir")
		})
		ui.Show(func() bool { return p.defaultDirMode.Get() == defaultDirCustom }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.Text("当前自定义文件夹").Style(s.FontSize(13), s.FontWeight(s.Medium))
					ui.Text(func() string { return p.customDownloadDir.Get() }).Style(
						s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.4), s.BreakAll(true),
					).Key("download-custom-dir")
				})
				ui.Button("选择文件夹…").Key("download-custom-pick").
					Disabled(func() bool { return p.downloadDirBusy.Get() }).
					OnClick(func() { p.pickDefaultDownloadDir(c, false) })
			})
		})
		rowDivider()
		p.settingRow("yt-dlp 并发分片数", "HLS/DASH 分片流的并发下载数（yt-dlp -N），默认 8。", func() {
			ui.Select(p.fragments, []string{"1", "2", "4", "8", "16"}).
				Label("并发分片数").Key("download-fragments")
		})
		rowDivider()
		p.settingRow("使用 aria2c 加速", aria2cDesc, func() {
			ui.Switch(p.useAria2c, "").Label("aria2c 加速开关").Key("download-aria2c").
				Disabled(func() bool { return !p.aria2cAvailable })
		})
		rowDivider()
		p.settingRow("aria2c 连接数", "传给 aria2c 的最大连接数，默认 16。", func() {
			ui.Select(p.connections, []string{"4", "8", "12", "16", "20", "24", "28", "32"}).
				Label("aria2c 连接数选择").Key("download-connections").
				Disabled(func() bool { return !p.aria2cAvailable })
		})
		if !p.aria2cAvailable {
			ui.Text("未检测到 tools/aria2c/aria2c.exe：aria2c 相关选项已禁用，原有配置值仍会保留。").Style(
				s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.4), s.BreakAll(true),
			)
		}
	})
}

func downloadLocationLabel(mode string) string {
	if mode == config.DownloadLocationCustom {
		return defaultDirCustom
	}
	return defaultDirSystem
}

func downloadLocationMode(label string) string {
	if label == defaultDirCustom {
		return config.DownloadLocationCustom
	}
	return config.DownloadLocationSystem
}

// onDefaultDirSelection runs only for a user change of the Select. Programmatic
// rollback writes do not re-enter this handler.
func (p *Page) onDefaultDirSelection(c *ui.Context) {
	if c == nil || p.downloadDirBusy.Peek() {
		return
	}
	rollback := p.savedDefaultDirMode
	mode := downloadLocationMode(p.defaultDirMode.Peek())
	dir := p.customDownloadDir.Peek()
	if mode == config.DownloadLocationCustom && strings.TrimSpace(dir) == "" {
		p.pickDefaultDownloadDir(c, true)
		return
	}
	p.persistDefaultDownloadLocation(c, mode, dir, rollback)
}

func (p *Page) restoreDefaultDirMode(mode string) {
	p.defaultDirMode.Set(downloadLocationLabel(mode))
}

func (p *Page) persistDefaultDownloadLocation(c *ui.Context, mode, customDir, rollbackMode string) {
	store, err := p.cfg()
	if err != nil {
		p.restoreDefaultDirMode(rollbackMode)
		p.flash(kit.ToneError, "保存失败", "无法保存默认下载位置，已恢复原状态："+err.Error())
		return
	}
	p.downloadDirBusy.Set(true)
	go func() {
		err := store.SaveDownloadLocation(config.DownloadLocation{Mode: mode, CustomDir: customDir})
		c.Post(func() {
			p.downloadDirBusy.Set(false)
			if err != nil {
				p.restoreDefaultDirMode(rollbackMode)
				p.flash(kit.ToneError, "保存失败", "无法保存默认下载位置，已恢复原状态："+err.Error())
				return
			}
			p.savedDefaultDirMode = mode
			p.customDownloadDir.Set(config.NormalizeDownloadDir(customDir))
			p.restoreDefaultDirMode(mode)
		})
	}()
}

func (p *Page) pickDefaultDownloadDir(c *ui.Context, switching bool) {
	if c == nil || p.downloadDirBusy.Peek() {
		return
	}
	store, cfgErr := p.cfg()
	if cfgErr != nil {
		if switching {
			p.restoreDefaultDirMode(p.savedDefaultDirMode)
		}
		p.flash(kit.ToneError, "保存失败", "无法保存默认下载位置，已恢复原状态："+cfgErr.Error())
		return
	}
	start := strings.TrimSpace(p.customDownloadDir.Peek())
	if start == "" {
		start = p.systemDownloadsDir
	}
	rollback := p.savedDefaultDirMode
	p.downloadDirBusy.Set(true)
	go func() {
		var chosen string
		var err error
		if p.PickDownloadDir != nil {
			chosen, err = p.PickDownloadDir(start)
		} else {
			var dirs []string
			dirs, err = mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "选择默认下载文件夹", DefaultPath: start, Directory: true})
			if err == nil && len(dirs) > 0 {
				chosen = dirs[0]
			}
		}
		chosen = strings.TrimSpace(chosen)
		stage := "pick"
		if err == nil && chosen != "" {
			stage = "save"
			err = store.SaveDownloadLocation(config.DownloadLocation{Mode: config.DownloadLocationCustom, CustomDir: chosen})
		}
		c.Post(func() {
			p.downloadDirBusy.Set(false)
			if err != nil {
				if switching {
					p.restoreDefaultDirMode(rollback)
				}
				if stage == "pick" {
					p.flash(kit.ToneError, "选择文件夹失败", err.Error())
				} else {
					p.flash(kit.ToneError, "保存失败", "无法保存默认下载位置，已恢复原状态："+err.Error())
				}
				return
			}
			if chosen == "" {
				// Cancelling the first custom selection keeps the previous mode.
				if switching {
					p.restoreDefaultDirMode(rollback)
				}
				return
			}
			p.savedDefaultDirMode = config.DownloadLocationCustom
			p.customDownloadDir.Set(config.NormalizeDownloadDir(chosen))
			p.restoreDefaultDirMode(config.DownloadLocationCustom)
		})
	}()
}

func (p *Page) accentButton(c *ui.Context, color, label, key string) {
	option := s.Hex(color)
	optionSelected := kit.AccentSurfacePressed(color)
	// Selected and hovered use a selected sidebar row's fill: SurfacePressed
	// with ordinary Palette.Text text, plus a 1px border in the option's own
	// colour. Hover uses the hovered option's own accent surface (not the
	// active accent's). Pressed stays on the hover colours to avoid a flash.
	hover := s.Hover(
		s.Background(optionSelected),
		s.TextColor(s.Palette.Text),
		s.BorderColor(option),
	)
	pressed := s.Pressed(
		s.Background(optionSelected),
		s.TextColor(s.Palette.Text),
		s.BorderColor(option),
	)
	ui.Button(label).Key(key).OnClick(func() { p.onPickAccent(c, color) }).Style(
		s.Padding(8, 14), s.FontWeight(s.Medium),
		s.Dynamic(func() s.Attr {
			if p.accent.Get() == color {
				return s.Of(
					s.Background(s.Palette.SurfacePressed), s.TextColor(s.Palette.Text),
					s.BorderWidth(1), s.BorderColor(option),
					hover, pressed,
				)
			}
			// Unselected uses the option's own solid colour with white text.
			return s.Of(
				s.Background(option), s.TextColor(s.Palette.AccentText),
				s.BorderWidth(1), s.BorderColor(option),
				hover, pressed,
			)
		}),
	)
}
func (p *Page) viewPersonalization(c *ui.Context) {
	sectionTitle("个性化")
	kit.Card("外观", func() {
		p.settingRow("应用主题", "选择浅色、深色，或跟随系统外观。", func() {
			ui.Segmented(p.themeMode, themeFollowSystem, themeLight, themeDark).
				Label("主题模式").Key("theme-mode")
		})
		rowDivider()
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Text("主题颜色").Style(s.FontSize(14), s.FontWeight(s.Medium))
			ui.Text(func() string {
				color := p.accent.Get()
				return fmt.Sprintf("当前主题色：%s（%s）", accentName(color), color)
			}).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted)).Key("theme-color-status")
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Key("theme-color").Children(func() {
				p.accentButton(c, kit.AccentMint, "薄荷绿 #3A9B8A", "theme-color-mint")
				p.accentButton(c, kit.AccentDodgeBlue, "道奇蓝 #0098ff", "theme-color-blue")
			})
		})
	})
}

func (p *Page) viewAbout(c *ui.Context) {
	sectionTitle("关于")
	kit.Card("", func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Text("Sookit  —  "+p.version()).Style(s.FontSize(15), s.FontWeight(s.Semibold)).Key("about-version")
				ui.Text("发现新版本时会提示；由你确认后通过管理员更新器下载并安装，主界面始终以普通权限运行。").Style(
					s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.4), s.BreakAll(true),
				).Key("about-update-description")
			})
			ui.PrimaryButton("检查更新").Label("检查 Sookit 更新").Key("about-check-update").
				Disabled(func() bool { return p.aboutBusy.Get() || p.selfUpdateBusy.Load() }).
				OnClick(func() { p.onCheckSelfUpdate(c) })
		})
		ui.Show(func() bool { return p.aboutResult.Get().Text != "" }, func() {
			coloredAlert(func() string { return p.aboutResult.Get().Text }, func() string { return p.aboutResult.Get().Tone }, "about-update-result")
		})
		ui.Show(func() bool { return p.releaseURL.Get() != "" }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Button("打开 Release 页面").Key("about-open-release").OnClick(func() { p.onOpenRelease() })
				ui.Show(func() bool {
					return p.aboutLatest.Get() != "" && !p.aboutIgnored.Get()
				}, func() {
					ui.Button("忽略此版本").Key("about-ignore-update").OnClick(func() { p.onIgnoreSelfUpdate() })
				})
			})
		})
		ui.Show(func() bool {
			phase := p.selfUpdateJob.Get().Phase
			return p.aboutLatest.Get() != "" && !p.aboutIgnored.Get() &&
				(phase == "" || phase == update.SelfUpdatePhaseFailed || phase == update.SelfUpdatePhaseCancelled)
		}, func() {
			ui.PrimaryButton("下载并安装更新").Label("下载并安装更新").Key("about-install-update").
				Disabled(func() bool { return p.aboutBusy.Get() || p.selfUpdateBusy.Load() }).
				OnClick(func() { p.startSelfUpdateInstall(c) })
		})
		ui.Show(func() bool { return p.selfUpdateJob.Get().Phase != "" }, func() {
			ui.Text(func() string { return selfUpdateProgressText(p.selfUpdateJob.Get()) }).Style(
				s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.BreakAll(true),
			).Key("about-update-progress")
			ui.Show(func() bool {
				ph := p.selfUpdateJob.Get().Phase
				return ph == update.SelfUpdatePhaseStarting || ph == update.SelfUpdatePhaseChecking ||
					ph == update.SelfUpdatePhaseDownloading || ph == update.SelfUpdatePhaseInstalling
			}, func() {
				ui.Button("取消更新").Label("取消更新").Key("about-cancel-update").OnClick(func() { p.cancelSelfUpdateInstall() })
			})
		})
		rowDivider()
		ui.Text(func() string { return p.ffmpegLabel() }).Style(s.FontSize(13), s.FontWeight(s.Medium)).Key("about-ffmpeg")
		rowDivider()
		ui.Text(func() string { return p.aria2cLabel() }).Style(s.FontSize(13), s.FontWeight(s.Medium)).Key("about-aria2c")
	})
}

// onIgnoreSelfUpdate persists the user's explicit choice to skip the version
// the last manual check found. Nothing else writes update.ignore_version.
func (p *Page) onIgnoreSelfUpdate() {
	latest := strings.TrimSpace(p.aboutLatest.Peek())
	if latest == "" {
		return
	}
	if p.app == nil || p.app.Cfg == nil {
		p.flash(kit.ToneError, "无法忽略此版本", "配置存储不可用")
		return
	}
	if err := p.app.Cfg.SaveIgnoredUpdateVersion(latest); err != nil {
		p.flash(kit.ToneError, "无法忽略此版本", "无法保存忽略设置："+err.Error())
		return
	}
	p.aboutIgnored.Set(true)
	p.aboutResult.Set(notice{kit.ToneInfo, fmt.Sprintf("已忽略版本 %s；再次检查仍可打开 Release 页面手动更新。", latest)})
	p.flash(kit.ToneSuccess, "已忽略此版本", latest)
}

func (p *Page) onOpenRelease() {
	raw := p.releaseURL.Peek()
	if raw == "" {
		return
	}
	if err := p.openURL(raw); err != nil {
		p.flash(kit.ToneError, "无法打开 Release 页面", err.Error())
	}
}

func (p *Page) openURL(raw string) error {
	if p.OpenURL != nil {
		return p.OpenURL(raw)
	}
	if p.app == nil || p.app.Hooks.OpenURL == nil {
		return errors.New("当前环境无法打开浏览器")
	}
	return p.app.Hooks.OpenURL(raw)
}

// coloredAlert is a tinted, reactive alert bar whose tone can change at
// runtime (kit.Alert takes a static tone string).
func coloredAlert(text func() string, tone func() string, key string) ui.Element {
	toneColor := func(t string) s.Color {
		switch strings.ToLower(strings.TrimSpace(t)) {
		case kit.ToneWarn, "warning":
			return s.Palette.Warning
		case kit.ToneError, "danger":
			return s.Palette.Danger
		case kit.ToneSuccess, "ok":
			return s.Palette.Success
		default:
			return s.Palette.Accent
		}
	}
	return ui.Row().Style(
		s.Width(s.Fill), s.Padding(10, 12), s.Gap(8), s.Align(s.Start), s.Radius(8),
		s.Dynamic(func() s.Attr {
			fg := toneColor(tone())
			return s.Of(s.Background(fg.Alpha(0.12)), s.BorderWidth(1), s.BorderColor(fg.Alpha(0.42)))
		}),
	).Key(key).Children(func() {
		ui.Icon(kit.Get("info")).Style(
			s.Width(16), s.Height(16), s.NoShrink(true),
			s.Dynamic(func() s.Attr { return s.TextColor(toneColor(tone())) }),
		)
		ui.Text(text).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.LineHeight(1.35), s.BreakAll(true))
	})
}
