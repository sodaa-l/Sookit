package settingspage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"sookit/internal/app"
	"sookit/internal/ui/kit"
)

func TestRenderAllSections(t *testing.T) {
	_, p := buildTestPage(t, nil, nil)
	tt := mountTest(t, p)

	waitFor(t, tt, "initial background work", func() bool {
		return tt.HasText("扩展文件完整 · 浏览器桥接正常") &&
			tt.HasText("yt-dlp  —  未安装") &&
			tt.HasText("FFmpeg  —  7.1.1") &&
			tt.HasText("aria2c  —  aria2c.exe 不存在")
	})

	for _, want := range []string{
		"设置", "常规", "开机自启", "关闭主面板时", "任务完成后", "任务与嗅探/解析结果系统通知",
		"浏览器扩展", "Chrome 扩展", "本机组件", "扩展文件完整 · 浏览器桥接正常",
		"依赖更新", "yt-dlp 与 Deno", "yt-dlp  —  未安装",
		"下载设置", "yt-dlp 并发分片数", "使用 aria2c 加速", "aria2c 连接数",
		"个性化", "应用主题", "主题颜色", "当前主题色：薄荷绿（#3A9B8A）",
		"关于", "Sookit  —  0.1.0-mygo", "FFmpeg  —  7.1.1", "aria2c  —  aria2c.exe 不存在",
		"下载/更新", "安装引导", "重新检查", "检查更新",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing text %q; texts=%q", want, tt.Texts())
		}
	}
	if tt.HasText("暂无日志") || tt.HasText("日志") {
		t.Errorf("settings page must not render a log panel: %q", tt.Texts())
	}
	if got := tt.Untracked(); len(got) > 0 {
		t.Errorf("untracked reads in view: %v", got)
	}
	if got := tt.OwnedWrites(); len(got) > 0 {
		t.Errorf("owned writes in view: %v", got)
	}
	if got := tt.StaticEffects(); len(got) > 0 {
		t.Errorf("static effects: %v", got)
	}
	for _, x := range tt.Texts() {
		if strings.Contains(x, "日志") {
			t.Errorf("log text rendered: %q", x)
		}
	}

	// Initial values reflected by real MyGo controls.
	if tt.Checked("开机自启开关") {
		t.Error("autostart should start off")
	}
	if !tt.Checked("浏览器扩展开关") {
		t.Error("browser extension should default to enabled")
	}
	if !tt.Checked("系统通知开关") {
		t.Error("toast notifications should default to enabled")
	}
	if info := accessNamed(t, tt, "关闭行为"); info.Value != "直接退出" {
		t.Errorf("close action = %q, want 直接退出", info.Value)
	}
	if info := accessNamed(t, tt, "任务完成操作"); info.Value != "不操作" {
		t.Errorf("task complete action = %q, want 不操作", info.Value)
	}
	if info := accessNamed(t, tt, "并发分片数"); info.Value != "8" {
		t.Errorf("fragments = %q, want 8", info.Value)
	}
	if info := accessNamed(t, tt, "aria2c 加速开关"); !info.Checked || !info.Disabled {
		t.Errorf("aria2c switch checked=%v disabled=%v, want checked+disabled", info.Checked, info.Disabled)
	}
	if info := accessNamed(t, tt, "aria2c 连接数选择"); info.Value != "16" || !info.Disabled {
		t.Errorf("connections = %q disabled=%v, want 16 disabled", info.Value, info.Disabled)
	}
	if info := accessNamed(t, tt, "并发分片数"); info.Disabled {
		t.Error("yt-dlp fragments must stay enabled without aria2c")
	}
	if !tt.Checked("跟随系统") {
		t.Error("theme should default to follow-system")
	}
}

func TestCloseActionPersistenceAndRollback(t *testing.T) {
	a, p := buildTestPage(t, nil, nil)
	tt := mountTest(t, p)
	waitText(t, tt, "FFmpeg  —  7.1.1")

	chooseOption(t, tt, "关闭行为", "最小化至托盘")
	if got := a.Cfg.LoadCloseAction(); got != 0 {
		t.Fatalf("close action = %d, want 0", got)
	}
	if info := accessNamed(t, tt, "关闭行为"); info.Value != "最小化至托盘" {
		t.Fatalf("shown close action = %q", info.Value)
	}

	breakConfigPath(t, a)
	chooseOption(t, tt, "关闭行为", "直接退出")
	waitText(t, tt, "保存失败：无法保存关闭主窗口行为，已恢复原状态：")
	waitFor(t, tt, "close action rolled back", func() bool {
		info, ok := tt.AccessNamed("关闭行为")
		return ok && info.Value == "最小化至托盘"
	})
}

func TestToastNotificationPersistence(t *testing.T) {
	a, p := buildTestPage(t, nil, nil)
	tt := mountTest(t, p)
	waitText(t, tt, "FFmpeg  —  7.1.1")

	clickVisible(t, tt, "系统通知开关")
	if a.Cfg.LoadToastNotificationEnabled() {
		t.Fatal("toast should be persisted as disabled")
	}
	if tt.Checked("系统通知开关") {
		t.Fatal("toast switch should be off")
	}
	clickVisible(t, tt, "系统通知开关")
	if !a.Cfg.LoadToastNotificationEnabled() {
		t.Fatal("toast should be persisted as enabled")
	}
	if !tt.Checked("系统通知开关") {
		t.Fatal("toast switch should be on")
	}
}

func TestTaskCompleteCancelShutdownAndPersistence(t *testing.T) {
	cancels := make(chan struct{}, 8)
	a, p := buildTestPage(t, nil, func(p *Page) {
		p.CancelShutdown = func() { cancels <- struct{}{} }
	})
	tt := mountTest(t, p)
	waitText(t, tt, "FFmpeg  —  7.1.1")

	chooseOption(t, tt, "任务完成操作", "关闭计算机")
	if got := a.Cfg.LoadTaskCompleteAction(); got != 2 {
		t.Fatalf("task complete action = %d, want 2", got)
	}
	select {
	case <-cancels:
		t.Fatal("switching TO shutdown computer must not cancel anything")
	default:
	}

	chooseOption(t, tt, "任务完成操作", "关闭工具箱")
	select {
	case <-cancels:
	case <-time.After(4 * time.Second):
		t.Fatal("leaving shutdown computer did not run shutdown /a")
	}
	if got := a.Cfg.LoadTaskCompleteAction(); got != 1 {
		t.Fatalf("task complete action = %d, want 1", got)
	}

	chooseOption(t, tt, "任务完成操作", "关闭计算机")
	select {
	case <-cancels:
		t.Fatal("unexpected cancel while choosing shutdown computer")
	default:
	}
	chooseOption(t, tt, "任务完成操作", "不操作")
	select {
	case <-cancels:
	case <-time.After(4 * time.Second):
		t.Fatal("second leave from shutdown computer did not cancel")
	}
	if got := a.Cfg.LoadTaskCompleteAction(); got != 0 {
		t.Fatalf("task complete action = %d, want 0", got)
	}
}

func TestAutostartTogglePersistsViaRegistryHooks(t *testing.T) {
	var mu sync.Mutex
	enabled := false
	fail := true
	calls := make(chan string, 8)
	_, p := buildTestPage(t, nil, func(p *Page) {
		p.AutostartEnabled = func() (bool, string) {
			mu.Lock()
			defer mu.Unlock()
			return enabled, ""
		}
		p.Executable = func() (string, error) { return "C:/Sookit/Sookit.exe", nil }
		p.AutostartEnable = func(exe string) error {
			calls <- "enable:" + exe
			mu.Lock()
			defer mu.Unlock()
			if fail {
				return errors.New("注册表拒绝访问")
			}
			enabled = true
			return nil
		}
		p.AutostartDisable = func() error {
			calls <- "disable"
			mu.Lock()
			defer mu.Unlock()
			if fail {
				return errors.New("注册表拒绝访问")
			}
			enabled = false
			return nil
		}
	})
	tt := mountTest(t, p)
	waitText(t, tt, "FFmpeg  —  7.1.1")
	if tt.Checked("开机自启开关") {
		t.Fatal("autostart should start off")
	}

	// Failure rolls the switch back and shows an Alert.
	clickVisible(t, tt, "开机自启开关")
	if got := recvString(t, calls); got != "enable:C:/Sookit/Sookit.exe" {
		t.Fatalf("enable called with %q", got)
	}
	waitText(t, tt, "保存失败：无法保存开机自启设置，已恢复原状态：注册表拒绝访问")
	waitFor(t, tt, "autostart rollback off", func() bool {
		info, ok := tt.AccessNamed("开机自启开关")
		return ok && !info.Checked && !info.Disabled
	})

	mu.Lock()
	fail = false
	mu.Unlock()
	clickVisible(t, tt, "开机自启开关")
	if got := recvString(t, calls); got != "enable:C:/Sookit/Sookit.exe" {
		t.Fatalf("enable retry called with %q", got)
	}
	waitFor(t, tt, "autostart on", func() bool {
		info, ok := tt.AccessNamed("开机自启开关")
		return ok && info.Checked && !info.Disabled
	})
	mu.Lock()
	if !enabled {
		mu.Unlock()
		t.Fatal("registry hook was not told to enable autostart")
	}
	fail = true
	mu.Unlock()

	// Disabling failure rolls the switch back to on.
	clickVisible(t, tt, "开机自启开关")
	if got := recvString(t, calls); got != "disable" {
		t.Fatalf("disable called with %q", got)
	}
	waitFor(t, tt, "disable rollback on", func() bool {
		info, ok := tt.AccessNamed("开机自启开关")
		return ok && info.Checked && !info.Disabled
	})

	mu.Lock()
	fail = false
	mu.Unlock()
	clickVisible(t, tt, "开机自启开关")
	if got := recvString(t, calls); got != "disable" {
		t.Fatalf("disable retry called with %q", got)
	}
	waitFor(t, tt, "autostart off", func() bool {
		info, ok := tt.AccessNamed("开机自启开关")
		return ok && !info.Checked && !info.Disabled
	})
}

func makeAria2cAvailable(_ *testing.T, a *app.App) {
	path := filepath.Join(a.SniffOpts.ToolsDir, "aria2c", "aria2c.exe")
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, []byte("fake aria2c"), 0o644)
}

func TestDownloadSettingsPersistence(t *testing.T) {
	a, p := buildTestPage(t, func(a *app.App) { makeAria2cAvailable(t, a) }, nil)
	tt := mountTest(t, p)
	waitText(t, tt, "aria2c  —  1.37.0")

	if info := accessNamed(t, tt, "aria2c 加速开关"); info.Disabled {
		t.Fatal("aria2c switch must be enabled when aria2c.exe exists")
	}
	if info := accessNamed(t, tt, "aria2c 连接数选择"); info.Disabled {
		t.Fatal("connections select must be enabled when aria2c.exe exists")
	}

	chooseOption(t, tt, "并发分片数", "16")
	cfg := a.Cfg.LoadDownloadConfig()
	if cfg.ConcurrentFragments != 16 || !cfg.UseAria2c || cfg.Aria2cConnections != 16 {
		t.Fatalf("after fragments change: %+v", cfg)
	}
	clickVisible(t, tt, "aria2c 加速开关")
	cfg = a.Cfg.LoadDownloadConfig()
	if cfg.ConcurrentFragments != 16 || cfg.UseAria2c || cfg.Aria2cConnections != 16 {
		t.Fatalf("after aria2c toggle: %+v", cfg)
	}
	if tt.Checked("aria2c 加速开关") {
		t.Fatal("aria2c switch should show off")
	}
	clickVisible(t, tt, "aria2c 加速开关")
	if cfg = a.Cfg.LoadDownloadConfig(); !cfg.UseAria2c {
		t.Fatalf("after aria2c re-enable: %+v", cfg)
	}
	chooseOption(t, tt, "aria2c 连接数选择", "32")
	cfg = a.Cfg.LoadDownloadConfig()
	if cfg.ConcurrentFragments != 16 || !cfg.UseAria2c || cfg.Aria2cConnections != 32 {
		t.Fatalf("after connections change: %+v", cfg)
	}
	if info := accessNamed(t, tt, "aria2c 连接数选择"); info.Value != "32" {
		t.Fatalf("connections shown = %q", info.Value)
	}
}

func TestDownloadSettingsNormalizeAndDisabledAria2c(t *testing.T) {
	seed := []byte(`{"download":{"concurrent_fragments":7,"use_aria2c":false,"aria2c_connections":24}}`)
	a, p := buildTestPage(t, func(a *app.App) {
		if err := os.WriteFile(a.Cfg.Path(), seed, 0o644); err != nil {
			t.Fatal(err)
		}
	}, nil)
	tt := mountTest(t, p)
	waitText(t, tt, "FFmpeg  —  7.1.1")

	if info := accessNamed(t, tt, "并发分片数"); info.Value != "4" || info.Disabled {
		t.Fatalf("fragments = %q disabled=%v, want normalized 4 enabled", info.Value, info.Disabled)
	}
	sw := accessNamed(t, tt, "aria2c 加速开关")
	if sw.Checked || !sw.Disabled {
		t.Fatalf("aria2c switch checked=%v disabled=%v, want unchecked+disabled", sw.Checked, sw.Disabled)
	}
	conn := accessNamed(t, tt, "aria2c 连接数选择")
	if conn.Value != "24" || !conn.Disabled {
		t.Fatalf("connections = %q disabled=%v, want preserved 24 disabled", conn.Value, conn.Disabled)
	}
	if !tt.HasText("aria2c 相关选项已禁用，原有配置值仍会保留") {
		t.Fatalf("missing disabled hint in %q", tt.Texts())
	}

	// Changing an enabled control saves all three values, preserving the
	// disabled aria2c settings.
	chooseOption(t, tt, "并发分片数", "8")
	cfg := a.Cfg.LoadDownloadConfig()
	if cfg.ConcurrentFragments != 8 || cfg.UseAria2c || cfg.Aria2cConnections != 24 {
		t.Fatalf("saved config = %+v, want fragments 8, aria2c false, connections 24", cfg)
	}
}

func TestThemeAccentPersistenceAndRollback(t *testing.T) {
	a, p := buildTestPage(t, nil, nil)
	tt := mountTest(t, p)
	waitText(t, tt, "FFmpeg  —  7.1.1")

	if !tt.HasText("当前主题色：薄荷绿（#3A9B8A）") {
		t.Fatalf("initial accent status missing: %q", tt.Texts())
	}
	clickVisible(t, tt, "道奇蓝 #0098ff")
	if got := a.Cfg.LoadThemeColor(); got != "#0098ff" {
		t.Fatalf("saved theme color = %q, want #0098ff", got)
	}
	raw, _ := a.Cfg.Raw()
	q, _ := raw["QFluentWidgets"].(map[string]any)
	if q == nil || q["ThemeColor"] != "#ff0098ff" {
		t.Fatalf("raw QFluentWidgets = %#v, want ThemeColor #ff0098ff", q)
	}
	if got := kit.LightTheme().Accent; got != s.Hex(kit.AccentDodgeBlue) {
		t.Fatalf("light theme accent = %v, want dodge blue", got)
	}
	if got := kit.DarkTheme().Accent; got != s.Hex(kit.AccentDodgeBlue) {
		t.Fatalf("dark theme accent = %v, want dodge blue", got)
	}
	waitText(t, tt, "当前主题色：道奇蓝（#0098ff）")

	clickVisible(t, tt, "薄荷绿 #3A9B8A")
	if got := a.Cfg.LoadThemeColor(); got != "#3A9B8A" {
		t.Fatalf("saved theme color = %q, want mint", got)
	}
	if got := kit.LightTheme().Accent; got != s.Hex(kit.AccentMint) {
		t.Fatalf("light theme accent = %v, want mint", got)
	}
	waitText(t, tt, "当前主题色：薄荷绿（#3A9B8A）")

	// Save failure restores the previous accent and shows an Alert.
	breakConfigPath(t, a)
	clickVisible(t, tt, "道奇蓝 #0098ff")
	waitText(t, tt, "保存失败：无法保存主题颜色，已恢复原状态：")
	if got := kit.LightTheme().Accent; got != s.Hex(kit.AccentMint) {
		t.Fatalf("accent after failed save = %v, want mint restored", got)
	}
	if !tt.HasText("当前主题色：薄荷绿（#3A9B8A）") || tt.HasText("当前主题色：道奇蓝（#0098ff）") {
		t.Fatalf("accent status not rolled back: %q", tt.Texts())
	}
}

func TestThemeModesApplyAndPersist(t *testing.T) {
	a, p := buildTestPage(t, nil, nil)
	tt := mountTest(t, p)
	waitText(t, tt, "FFmpeg  —  7.1.1")

	lightAvg := averageLuminance(tt.Image())
	if lightAvg < 150 {
		t.Fatalf("initial light theme unexpectedly dark: avg=%v", lightAvg)
	}
	// Follow system reacts to the desktop appearance.
	tt.SetDark(true)
	darkAvg := averageLuminance(tt.Image())
	if lightAvg-darkAvg < 60 {
		t.Fatalf("follow-system did not darken: light=%v dark=%v", lightAvg, darkAvg)
	}
	tt.SetDark(false)
	if got := averageLuminance(tt.Image()); got < lightAvg-20 {
		t.Fatalf("follow-system did not return to light: got=%v want ~%v", got, lightAvg)
	}

	// Lock dark.
	clickVisible(t, tt, "深色")
	waitFor(t, tt, "dark locked", func() bool { return averageLuminance(tt.Image()) < lightAvg-60 })
	if !tt.Checked("深色") || tt.HasText("保存失败") {
		t.Fatalf("dark theme not selected/saved: %q", tt.Texts())
	}
	raw, _ := a.Cfg.Raw()
	q, _ := raw["QFluentWidgets"].(map[string]any)
	if q == nil || q["ThemeMode"] != "Dark" {
		t.Fatalf("persisted ThemeMode = %#v, want Dark", q)
	}

	// Changing the accent must not unlock the fixed dark theme even though
	// Host.View reapplies the follow-system theme on accent changes.
	clickVisible(t, tt, "道奇蓝 #0098ff")
	waitText(t, tt, "当前主题色：道奇蓝（#0098ff）")
	if avg := averageLuminance(tt.Image()); avg > lightAvg-60 {
		t.Fatalf("accent change lost dark lock: avg=%v light=%v", avg, lightAvg)
	}

	// Back to follow-system: system appearance drives it again.
	clickVisible(t, tt, "跟随系统")
	waitFor(t, tt, "follow system light", func() bool { return averageLuminance(tt.Image()) > lightAvg-25 })
	tt.SetDark(true)
	waitFor(t, tt, "follow system dark", func() bool { return averageLuminance(tt.Image()) < lightAvg-60 })
	tt.SetDark(false)
	waitFor(t, tt, "follow system light again", func() bool { return averageLuminance(tt.Image()) > lightAvg-25 })
	raw, _ = a.Cfg.Raw()
	q, _ = raw["QFluentWidgets"].(map[string]any)
	if q == nil || q["ThemeMode"] != "Auto" {
		t.Fatalf("persisted ThemeMode = %#v, want Auto", q)
	}

	// Lock light persists too.
	clickVisible(t, tt, "浅色")
	raw, _ = a.Cfg.Raw()
	q, _ = raw["QFluentWidgets"].(map[string]any)
	if q == nil || q["ThemeMode"] != "Light" {
		t.Fatalf("persisted ThemeMode = %#v, want Light", q)
	}
	if avg := averageLuminance(tt.Image()); avg < lightAvg-20 {
		t.Fatalf("explicit light theme not applied: avg=%v", avg)
	}
}

func TestThemeModeSaveFailureRollsBack(t *testing.T) {
	a, p := buildTestPage(t, nil, nil)
	tt := mountTest(t, p)
	waitText(t, tt, "FFmpeg  —  7.1.1")
	lightAvg := averageLuminance(tt.Image())

	clickVisible(t, tt, "深色")
	waitFor(t, tt, "dark locked", func() bool { return averageLuminance(tt.Image()) < lightAvg-60 })

	breakConfigPath(t, a)
	clickVisible(t, tt, "浅色")
	waitText(t, tt, "保存失败：无法保存主题模式，已恢复原状态：")
	waitFor(t, tt, "theme rolled back to dark", func() bool {
		return averageLuminance(tt.Image()) < lightAvg-60 && tt.Checked("深色") && !tt.Checked("浅色")
	})
}

func TestThemeModeLoadedFromConfigAtStartup(t *testing.T) {
	_, p := buildTestPage(t, func(a *app.App) {
		seed := []byte(`{"QFluentWidgets":{"ThemeMode":"Dark","ThemeColor":"#ff0098ff"}}`)
		if err := os.WriteFile(a.Cfg.Path(), seed, 0o644); err != nil {
			t.Fatal(err)
		}
	}, nil)
	tt := mountTest(t, p)
	waitFor(t, tt, "persisted dark applied", func() bool {
		return tt.HasText("FFmpeg  —  7.1.1") && averageLuminance(tt.Image()) < 130 && tt.Checked("深色")
	})
	if !tt.HasText("当前主题色：道奇蓝（#0098ff）") {
		t.Fatalf("accent not loaded: %q", tt.Texts())
	}
}
