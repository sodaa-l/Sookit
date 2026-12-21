package settingspage

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/browser"
)

func createBrowserExtension(t *testing.T, a *app.App) string {
	t.Helper()
	dir := filepath.Join(a.Root, "browser-extension")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestBrowserExtensionSwitchAndRollback(t *testing.T) {
	a, p := buildTestPage(t, nil, nil)
	tt := mountTest(t, p)
	waitText(t, tt, "FFmpeg  —  7.1.1")

	if !tt.Checked("浏览器扩展开关") {
		t.Fatal("browser extension should default to enabled")
	}
	clickVisible(t, tt, "浏览器扩展开关")
	enabled, err := a.Cfg.BrowserExtensionEnabled()
	if err != nil || enabled {
		t.Fatalf("after toggling off: enabled=%v err=%v", enabled, err)
	}
	if tt.Checked("浏览器扩展开关") {
		t.Fatal("browser switch should show off")
	}
	clickVisible(t, tt, "浏览器扩展开关")
	if enabled, err = a.Cfg.BrowserExtensionEnabled(); err != nil || !enabled {
		t.Fatalf("after toggling back on: enabled=%v err=%v", enabled, err)
	}
	if !tt.Checked("浏览器扩展开关") {
		t.Fatal("browser switch should show on")
	}

	// Save failure rolls the switch back to on and shows the Alert.
	breakConfigPath(t, a)
	clickVisible(t, tt, "浏览器扩展开关")
	waitText(t, tt, "保存失败：无法保存浏览器扩展开关，已恢复原状态：")
	waitFor(t, tt, "browser switch rolled back on", func() bool {
		info, ok := tt.AccessNamed("浏览器扩展开关")
		return ok && info.Checked && !info.Disabled
	})
}

func TestBrowserSettingsCardsShareOneContinuousSurface(t *testing.T) {
	_, p := buildTestPage(t, nil, nil)
	tt := mountTest(t, p)
	waitText(t, tt, "FFmpeg  —  7.1.1")
	scrollIntoView(t, tt, "本机组件")
	tt.Frame()
	img := tt.Image()
	for _, heading := range []string{"Chrome 扩展", "本机组件"} {
		r, ok := tt.Find(heading)
		if !ok {
			t.Fatalf("heading %q not found", heading)
		}
		// Sample inside the card's left padding, clear of row text and dividers.
		x, y := int(r.X)-8, int(r.Y)
		if y < 28 || y-16 >= testH {
			t.Fatalf("heading %q rect %+v is not in the sampled viewport", heading, r)
		}
		// In the old three-card layout this point sat in the page background
		// gap above the next card. In the merged card it is the same surface
		// as the interior padding immediately above the heading.
		gap := img.RGBAAt(x, y-28)
		inside := img.RGBAAt(x, y-16)
		if gap != inside {
			t.Errorf("%s has a separate-card gap above it: gap=%v interior=%v", heading, gap, inside)
		}
	}
}

func TestBrowserExtensionCorruptConfigFailsClosed(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{"invalid json", "{not valid json", "配置文件损坏"},
		{"wrong type", "{\"general\":{\"browser_extension_enabled\":\"yes\"}}", "浏览器扩展开关配置值无效"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, p := buildTestPage(t, func(a *app.App) {
				if err := os.WriteFile(a.Cfg.Path(), []byte(tc.content), 0o644); err != nil {
					t.Fatal(err)
				}
			}, nil)
			tt := mountTest(t, p)
			info := accessNamed(t, tt, "浏览器扩展开关")
			if info.Checked || !info.Disabled {
				t.Fatalf("fail-closed switch checked=%v disabled=%v, want unchecked+disabled", info.Checked, info.Disabled)
			}
			if !tt.HasText("无法读取浏览器扩展开关，已按关闭处理：") {
				t.Fatalf("missing fail-closed alert: %q", tt.Texts())
			}
			if !tt.HasText(tc.want) {
				t.Fatalf("missing cause %q: %q", tc.want, tt.Texts())
			}
			if !p.browserLocked {
				t.Fatal("page should be locked after unreadable browser config")
			}
			// Mounting must not overwrite the user's file with defaults.
			got, err := os.ReadFile(a.Cfg.Path())
			if err != nil || string(got) != tc.content {
				t.Fatalf("config file rewritten on mount: %q err=%v", got, err)
			}
		})
	}
}

func TestBrowserGuideCopyAndOpenFolder(t *testing.T) {
	a, p := buildTestPage(t, func(a *app.App) {
		createBrowserExtension(t, a)
	}, func(p *Page) {
		p.Layout = func() browser.Layout {
			return browser.Layout{Frozen: false, Executable: "C:/Sookit/Sookit.exe", ProjectRoot: p.app.Root}
		}
	})
	extDir := filepath.Join(a.Root, "browser-extension")
	opened := make(chan string, 4)
	a.Hooks.OpenFolder = func(path string) error {
		opened <- path
		return nil
	}
	tt := mountTest(t, p)
	waitText(t, tt, "FFmpeg  —  7.1.1")

	// Collapsed by default.
	if tt.HasExactText(chromeExtensionsURL) || tt.HasText("打开扩展管理") {
		t.Fatal("guide should start collapsed")
	}
	clickVisible(t, tt, "安装引导")
	waitFor(t, tt, "guide expanded", func() bool {
		return tt.HasExactText(chromeExtensionsURL) && tt.HasText("打开扩展管理") && tt.HasText("复制路径")
	})
	for _, want := range []string{
		"开启开发者模式", "加载扩展", "返回 YouTube 验证",
		"扩展更新后，在 Chrome 扩展页重新加载并刷新视频页",
		"扩展目录", "复制地址", "打开文件夹",
		"点击“加载已解压的扩展程序”，选择扩展目录",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing guide text %q", want)
		}
	}
	if tt.HasText("未找到扩展目录") {
		t.Error("existing extension dir reported as missing")
	}
	if !tt.HasText(elideMiddle(extDir, 44)) {
		t.Errorf("missing shown extension path %q; texts=%q", elideMiddle(extDir, 44), tt.Texts())
	}

	clickVisible(t, tt, "复制地址")
	if got := tt.Clipboard(); got != chromeExtensionsURL {
		t.Fatalf("clipboard = %q, want %q", got, chromeExtensionsURL)
	}
	waitText(t, tt, "已复制：Chrome 扩展页地址已复制。")

	clickVisible(t, tt, "复制路径")
	if got := tt.Clipboard(); got != extDir {
		t.Fatalf("clipboard = %q, want %q", got, extDir)
	}
	waitText(t, tt, "已复制：扩展目录路径已复制。")

	clickVisible(t, tt, "打开文件夹")
	select {
	case got := <-opened:
		if got != extDir {
			t.Fatalf("OpenFolder(%q), want %q", got, extDir)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("OpenFolder was not called")
	}
	if tt.HasText("无法打开文件夹") {
		t.Errorf("unexpected open error alert: %q", tt.Texts())
	}

	clickVisible(t, tt, "收起引导")
	waitFor(t, tt, "guide collapsed", func() bool {
		return !tt.HasExactText(chromeExtensionsURL) && !tt.HasText("打开扩展管理")
	})
}

func TestBrowserGuideMissingFolderAndOpenErrors(t *testing.T) {
	t.Run("missing folder", func(t *testing.T) {
		a, p := buildTestPage(t, nil, func(p *Page) {
			p.Layout = func() browser.Layout {
				return browser.Layout{Frozen: false, ProjectRoot: p.app.Root}
			}
		})
		extDir := filepath.Join(a.Root, "browser-extension")
		tt := mountTest(t, p)
		clickVisible(t, tt, "安装引导")
		waitText(t, tt, "未找到扩展目录")
		clickVisible(t, tt, "打开文件夹")
		waitText(t, tt, "找不到扩展目录：未找到扩展目录："+extDir)
		// Copying the missing path still tells the user where it should be.
		clickVisible(t, tt, "复制路径")
		if got := tt.Clipboard(); got != extDir {
			t.Fatalf("clipboard = %q, want %q", got, extDir)
		}
		waitText(t, tt, "已复制：扩展目录路径已复制。")
	})

	t.Run("no open folder capability", func(t *testing.T) {
		a, p := buildTestPage(t, func(a *app.App) {
			createBrowserExtension(t, a)
		}, func(p *Page) {
			p.Layout = func() browser.Layout {
				return browser.Layout{Frozen: false, ProjectRoot: p.app.Root}
			}
		})
		if a.Hooks.OpenFolder != nil {
			t.Skip("test environment has a system OpenFolder hook")
		}
		tt := mountTest(t, p)
		clickVisible(t, tt, "安装引导")
		waitText(t, tt, "扩展目录")
		clickVisible(t, tt, "打开文件夹")
		waitText(t, tt, "无法打开文件夹：系统未能打开扩展目录：")
		waitText(t, tt, "当前环境未提供打开文件夹的能力")
	})

	t.Run("open folder fails", func(t *testing.T) {
		a, p := buildTestPage(t, func(a *app.App) {
			createBrowserExtension(t, a)
		}, func(p *Page) {
			p.Layout = func() browser.Layout {
				return browser.Layout{Frozen: false, ProjectRoot: p.app.Root}
			}
		})
		a.Hooks.OpenFolder = func(string) error { return errors.New("Explorer 不可用") }
		tt := mountTest(t, p)
		clickVisible(t, tt, "安装引导")
		waitText(t, tt, "扩展目录")
		clickVisible(t, tt, "打开文件夹")
		waitText(t, tt, "无法打开文件夹：系统未能打开扩展目录：")
		waitText(t, tt, "Explorer 不可用")
	})
}

func TestBrowserDiagnoseRunsInBackgroundAndRecheck(t *testing.T) {
	var mu sync.Mutex
	next := browser.Diagnosis{OK: true}
	calls := make(chan browser.DiagnoseOptions, 16)
	releaseFirst := make(chan struct{})
	firstStarted := make(chan struct{})
	var firstOnce sync.Once
	_, p := buildTestPage(t, nil, func(p *Page) {
		p.Diagnose = func(opts browser.DiagnoseOptions) browser.Diagnosis {
			calls <- opts
			firstOnce.Do(func() {
				close(firstStarted)
				<-releaseFirst
			})
			mu.Lock()
			defer mu.Unlock()
			return next
		}
	})
	// Mounting must return while the injected Diagnose is still blocked,
	// proving it runs off the UI thread.
	tt := ui.NewTester(func() { p.View() }, testW, testH)
	t.Cleanup(tt.Close)
	select {
	case <-firstStarted:
	case <-time.After(4 * time.Second):
		t.Fatal("initial Diagnose never started")
	}
	tt.Frame()
	if tt.HasText("扩展文件完整 · 浏览器桥接正常") {
		t.Fatal("diagnosis rendered completed while hook is still blocked")
	}
	if !tt.HasText("正在检查本机组件…") {
		t.Fatalf("missing checking status: %q", tt.Texts())
	}
	if info := accessNamed(t, tt, "重新检查"); !info.Disabled {
		t.Error("recheck must be disabled while checking")
	}
	close(releaseFirst)
	waitText(t, tt, "扩展文件完整 · 浏览器桥接正常")
	got := <-calls
	if got.Layout.ProjectRoot != p.app.Root {
		t.Errorf("diagnose ProjectRoot = %q, want %q", got.Layout.ProjectRoot, p.app.Root)
	}
	if got.Layout.ExtensionDir() != filepath.Join(p.app.Root, "browser-extension") {
		t.Errorf("diagnose extension dir = %q", got.Layout.ExtensionDir())
	}
	waitFor(t, tt, "recheck enabled after diagnosis", func() bool {
		info, ok := tt.AccessNamed("重新检查")
		return ok && !info.Disabled
	})
	if tt.HasText("修复") {
		t.Errorf("repair button should not be offered when everything is OK: %q", tt.Texts())
	}

	// Recheck picks up a repairable bridge state and shows details.
	mu.Lock()
	next = browser.Diagnosis{OK: false, CanRepair: true, Issues: []string{"Chrome 本机桥接注册项缺失"}}
	mu.Unlock()
	clickVisible(t, tt, "重新检查")
	waitText(t, tt, "浏览器桥接需要修复")
	waitText(t, tt, "• Chrome 本机桥接注册项缺失")
	if got := <-calls; got.Layout.ProjectRoot != p.app.Root {
		t.Errorf("recheck ProjectRoot = %q", got.Layout.ProjectRoot)
	}
	info := accessNamed(t, tt, "修复")
	if info.Disabled {
		t.Fatal("repair button should be enabled for repairable diagnosis")
	}
	if !tt.HasExactText("修复") {
		t.Errorf("missing repair button text: %q", tt.Texts())
	}
	if got := accessNamed(t, tt, "重新检查"); got.Disabled {
		t.Fatal("recheck should stay enabled after diagnosis settles")
	}
}

func TestBrowserRepairSuccess(t *testing.T) {
	var mu sync.Mutex
	stage := 0
	repairStarted := make(chan struct{}, 1)
	releaseRepair := make(chan struct{})
	repairCalls := make(chan browser.RepairOptions, 4)
	_, p := buildTestPage(t, nil, func(p *Page) {
		p.Diagnose = func(browser.DiagnoseOptions) browser.Diagnosis {
			mu.Lock()
			defer mu.Unlock()
			if stage == 0 {
				return browser.Diagnosis{OK: false, CanRepair: true, Issues: []string{"Chrome 本机桥接注册项缺失"}}
			}
			return browser.Diagnosis{OK: true}
		}
		p.Repair = func(opts browser.RepairOptions) error {
			repairCalls <- opts
			repairStarted <- struct{}{}
			<-releaseRepair
			return nil
		}
	})
	tt := mountTest(t, p)
	waitText(t, tt, "浏览器桥接需要修复")
	clickVisible(t, tt, "修复")
	select {
	case <-repairStarted:
	case <-time.After(4 * time.Second):
		t.Fatal("Repair never started")
	}
	tt.Frame()
	waitText(t, tt, "修复中…")
	waitText(t, tt, "正在修复浏览器桥接…")
	repairing := accessNamed(t, tt, "修复中…")
	if !repairing.Disabled {
		t.Fatal("repair button must be disabled while repairing")
	}
	if got := accessNamed(t, tt, "重新检查"); !got.Disabled {
		t.Fatal("recheck must be disabled while repairing")
	}

	mu.Lock()
	stage = 1
	mu.Unlock()
	close(releaseRepair)
	waitText(t, tt, "扩展文件完整 · 浏览器桥接正常")
	waitText(t, tt, "修复成功：浏览器桥接已修复。")
	got := <-repairCalls
	if got.Layout.ProjectRoot != p.app.Root {
		t.Errorf("repair ProjectRoot = %q, want %q", got.Layout.ProjectRoot, p.app.Root)
	}
	waitFor(t, tt, "repair finished", func() bool {
		info, ok := tt.AccessNamed("重新检查")
		return ok && !info.Disabled && !tt.HasText("修复中…")
	})
	if _, ok := tt.AccessNamed("修复"); ok {
		t.Error("repair button should disappear after a successful repair")
	}
	if tt.HasText("修复失败") {
		t.Errorf("unexpected failure alert: %q", tt.Texts())
	}
}

func TestBrowserRepairFailureRefreshesAndBrokenState(t *testing.T) {
	var mu sync.Mutex
	state := "repairable"
	repairCalls := 0
	_, p := buildTestPage(t, nil, func(p *Page) {
		p.Diagnose = func(browser.DiagnoseOptions) browser.Diagnosis {
			mu.Lock()
			defer mu.Unlock()
			if state == "repairable" {
				return browser.Diagnosis{OK: false, CanRepair: true, Issues: []string{"Chrome 本机桥接注册项缺失"}}
			}
			return browser.Diagnosis{
				OK:        false,
				CanRepair: false,
				Issues:    []string{"扩展文件不完整：manifest.json 缺失", "桥接程序缺失"},
			}
		}
		p.Repair = func(browser.RepairOptions) error {
			mu.Lock()
			repairCalls++
			mu.Unlock()
			return errors.New("访问被拒绝")
		}
	})
	tt := mountTest(t, p)
	waitText(t, tt, "浏览器桥接需要修复")
	clickVisible(t, tt, "修复")
	waitText(t, tt, "修复失败：访问被拒绝")
	waitFor(t, tt, "diagnosis refreshed after failure", func() bool {
		return tt.HasText("浏览器桥接需要修复") && tt.HasText("• Chrome 本机桥接注册项缺失")
	})
	waitFor(t, tt, "repair available again", func() bool {
		info, ok := tt.AccessNamed("修复")
		return ok && !info.Disabled && tt.HasExactText("修复")
	})
	if got := accessNamed(t, tt, "重新检查"); got.Disabled {
		t.Fatal("recheck should be enabled after failed repair")
	}
	if got := accessNamed(t, tt, "修复"); got.Disabled {
		t.Fatal("repair button should be enabled again after failed repair")
	}
	if !tt.HasText("修复失败：访问被拒绝") {
		t.Errorf("failure alert lost: %q", tt.Texts())
	}

	// A broken diagnosis shows the non-repairable message and details, with
	// no repair button.
	mu.Lock()
	state = "broken"
	mu.Unlock()
	clickVisible(t, tt, "重新检查")
	waitText(t, tt, "本机组件需要处理")
	waitFor(t, tt, "broken details", func() bool {
		return tt.HasText("• 扩展文件不完整：manifest.json 缺失") &&
			tt.HasText("• 桥接程序缺失") &&
			tt.HasText("组件文件不完整或检查失败，请尝试重新安装 Sookit。")
	})
	if _, ok := tt.AccessNamed("修复"); ok {
		t.Error("repair button must be hidden in broken state")
	}
	if tt.HasExactText("修复") || tt.HasExactText("修复中…") {
		t.Errorf("repair text still shown in broken state: %q", tt.Texts())
	}
	waitFor(t, tt, "recheck enabled after broken diagnosis", func() bool {
		info, ok := tt.AccessNamed("重新检查")
		return ok && !info.Disabled
	})
	mu.Lock()
	if repairCalls != 1 {
		t.Errorf("Repair called %d times, want 1", repairCalls)
	}
	mu.Unlock()
}

func TestBrowserDefaultDiagnoseUsesInjectedRegistryOnly(t *testing.T) {
	var mu sync.Mutex
	readCalls := 0
	_, p := buildTestPage(t, nil, func(p *Page) {
		p.Diagnose = nil
		p.Repair = nil
		p.ReadRegistry = func() ([]browser.RegistryEntry, error) {
			mu.Lock()
			readCalls++
			mu.Unlock()
			return nil, errors.New("注册表拒绝访问")
		}
	})
	tt := mountTest(t, p)
	waitText(t, tt, "本机组件需要处理")
	waitText(t, tt, "无法读取 Chrome 本机桥接注册项：注册表拒绝访问")
	waitFor(t, tt, "diagnosis done", func() bool {
		info, ok := tt.AccessNamed("重新检查")
		return ok && !info.Disabled
	})
	mu.Lock()
	got := readCalls
	mu.Unlock()
	if got != 1 {
		t.Fatalf("ReadRegistry called %d times, want 1", got)
	}
	// The temp root has no browser-extension, so local issues must show too.
	if !tt.HasText("扩展文件不完整") && !tt.HasText("browser-extension") {
		t.Errorf("missing local component issues: %q", tt.Texts())
	}
}

func TestDeriveLayoutPackagedVersusSource(t *testing.T) {
	mkdirs := func(t *testing.T, dirs ...string) {
		t.Helper()
		for _, d := range dirs {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	writeFile := func(t *testing.T, path string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("packaged install beside tools", func(t *testing.T) {
		dir := t.TempDir()
		mkdirs(t, filepath.Join(dir, "tools"), filepath.Join(dir, "browser-extension"))
		exe := filepath.Join(dir, "Sookit.exe")
		l := deriveLayout(exe, dir)
		if !l.Frozen {
			t.Fatal("packaged install with tools beside the executable must be Frozen")
		}
		if got, want := l.ExtensionDir(), filepath.Join(dir, "browser-extension"); got != want {
			t.Errorf("ExtensionDir = %q, want packaged %q", got, want)
		}
		if got, want := l.HostManifestPath(), filepath.Join(dir, "com.sookit.browser.json"); got != want {
			t.Errorf("HostManifestPath = %q, want packaged %q", got, want)
		}
	})

	t.Run("packaged install missing extension still frozen", func(t *testing.T) {
		dir := t.TempDir()
		mkdirs(t, filepath.Join(dir, "tools"))
		l := deriveLayout(filepath.Join(dir, "Sookit.exe"), dir)
		if !l.Frozen {
			t.Fatal("packaged install missing browser-extension must stay Frozen so diagnose reports reinstall")
		}
	})

	t.Run("packaged install with root elsewhere", func(t *testing.T) {
		dir := t.TempDir()
		mkdirs(t, filepath.Join(dir, "tools"))
		l := deriveLayout(filepath.Join(dir, "Sookit.exe"), t.TempDir())
		if !l.Frozen {
			t.Fatal("executable beside tools must be packaged even when root differs")
		}
	})

	t.Run("source checkout binary inside repo root", func(t *testing.T) {
		dir := t.TempDir()
		mkdirs(t, filepath.Join(dir, "tools"), filepath.Join(dir, "browser-extension"))
		writeFile(t, filepath.Join(dir, "go.mod"))
		l := deriveLayout(filepath.Join(dir, "sookit.exe"), dir)
		if l.Frozen {
			t.Fatal("source checkout with go.mod must use source layout even with a tools directory")
		}
		if got, want := l.ExtensionDir(), filepath.Join(dir, "browser-extension"); got != want {
			t.Errorf("ExtensionDir = %q, want source %q", got, want)
		}
		if got, want := l.HostManifestPath(), filepath.Join(dir, "build", "browser-bridge", "com.sookit.browser.json"); got != want {
			t.Errorf("HostManifestPath = %q, want source %q", got, want)
		}
	})

	t.Run("source checkout binary outside repo", func(t *testing.T) {
		root := t.TempDir()
		mkdirs(t, filepath.Join(root, "browser-extension"))
		writeFile(t, filepath.Join(root, "go.mod"))
		exeDir := t.TempDir()
		l := deriveLayout(filepath.Join(exeDir, "sookit.exe"), root)
		if l.Frozen {
			t.Fatal("source checkout must not be frozen when the binary lives outside the repo")
		}
		if got, want := l.ExtensionDir(), filepath.Join(root, "browser-extension"); got != want {
			t.Errorf("ExtensionDir = %q, want source %q", got, want)
		}
	})

	t.Run("packaged binary beside extension", func(t *testing.T) {
		dir := t.TempDir()
		mkdirs(t, filepath.Join(dir, "browser-extension"))
		l := deriveLayout(filepath.Join(dir, "Sookit.exe"), dir)
		if !l.Frozen {
			t.Fatal("executable beside browser-extension must be packaged")
		}
	})

	t.Run("isolated test binary uses source layout at root", func(t *testing.T) {
		root := t.TempDir()
		emptyExeDir := t.TempDir()
		l := deriveLayout(filepath.Join(emptyExeDir, "settingspage.test.exe"), root)
		if l.Frozen {
			t.Fatal("plain test binary directory must use source layout")
		}
		if got, want := l.ProjectRoot, root; got != want {
			t.Errorf("ProjectRoot = %q, want %q", got, want)
		}
	})
}
