package settingspage

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"sookit/internal/app"
	"sookit/internal/update"
)

type fakeSelfUpdater struct {
	mu            sync.Mutex
	checkCalls    int
	autoChecks    bool
	autoDownloads bool
	lastCheck     time.Time
	available     string
	changes       []func()
}

func (f *fakeSelfUpdater) CheckForUpdates() {
	f.mu.Lock()
	f.checkCalls++
	f.mu.Unlock()
}
func (f *fakeSelfUpdater) AutomaticChecks() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.autoChecks
}
func (f *fakeSelfUpdater) SetAutomaticChecks(on bool) {
	f.mu.Lock()
	f.autoChecks = on
	f.mu.Unlock()
}
func (f *fakeSelfUpdater) AutomaticDownloads() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.autoDownloads
}
func (f *fakeSelfUpdater) SetAutomaticDownloads(on bool) {
	f.mu.Lock()
	f.autoDownloads = on
	f.mu.Unlock()
}
func (f *fakeSelfUpdater) LastCheck() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastCheck
}
func (f *fakeSelfUpdater) AvailableVersion() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.available
}
func (f *fakeSelfUpdater) OnChange(fn func()) func() {
	f.mu.Lock()
	f.changes = append(f.changes, fn)
	f.mu.Unlock()
	return nil
}
func (f *fakeSelfUpdater) setState(available string, last time.Time) {
	f.mu.Lock()
	f.available = available
	f.lastCheck = last
	f.mu.Unlock()
}
func (f *fakeSelfUpdater) fireChange() {
	f.mu.Lock()
	changes := append([]func(){}, f.changes...)
	f.mu.Unlock()
	for _, fn := range changes {
		fn()
	}
}

func TestNativeUpdaterSettingsControls(t *testing.T) {
	fake := &fakeSelfUpdater{
		autoChecks: true,
		lastCheck:  time.Date(2026, 12, 20, 10, 0, 0, 0, time.Local),
	}
	_, p := buildTestPage(t, func(a *app.App) { a.SelfUpdate = fake }, nil)
	tt := mountTest(t, p)
	waitFor(t, tt, "native update controls", func() bool {
		return tt.HasText("使用 MyGo 原生更新") &&
			tt.HasText("上次检查：2026-12-20 10:00") &&
			tt.HasText("Sookit  —  0.1.0-mygo")
	})
	if accessNamed(t, tt, "自动检查更新开关").Checked != true {
		t.Fatal("auto-check switch should start on")
	}
	if dl := accessNamed(t, tt, "自动下载并安装开关"); dl.Disabled || dl.Checked {
		t.Fatalf("auto-download switch initial state: %+v", dl)
	}

	clickVisible(t, tt, "自动下载并安装开关")
	waitFor(t, tt, "set automatic downloads", func() bool { return fake.AutomaticDownloads() })
	clickVisible(t, tt, "自动检查更新开关")
	waitFor(t, tt, "clear automatic checks", func() bool { return !fake.AutomaticChecks() })
	waitFor(t, tt, "downloads disabled without checks", func() bool {
		return accessNamed(t, tt, "自动下载并安装开关").Disabled
	})

	clickVisible(t, tt, "检查 Sookit 更新")
	waitFor(t, tt, "native check called", func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return fake.checkCalls == 1
	})
	// The plugin's own change callback publishes a newly found version and
	// refreshes the last-check line.
	newLast := time.Date(2026, 12, 21, 11, 30, 0, 0, time.Local)
	fake.setState("9.9.9", newLast)
	p.ctx.Post(fake.fireChange)
	waitFor(t, tt, "plugin availability change shown", func() bool {
		return tt.HasText("有新版本 9.9.9 可用") && tt.HasText("上次检查：2026-12-21 11:30")
	})
}

func TestManualFallbackIgnoreVersion(t *testing.T) {
	var mu sync.Mutex
	checks := 0
	_, p := buildTestPage(t, nil, func(p *Page) {
		p.CheckSelfUpdate = func(_ context.Context, _ *http.Client, opts update.SelfCheckOptions) update.SelfUpdateResult {
			mu.Lock()
			checks++
			mu.Unlock()
			const releaseURL = "https://github.com/example/repo/releases/tag/build.261221.1"
			if opts.Ignored == "0.2.0" {
				return update.SelfUpdateResult{Status: update.StatusIgnored, Current: opts.Current, Latest: "0.2.0", HasUpdate: true, Ignored: true, ReleaseURL: releaseURL}
			}
			return update.SelfUpdateResult{Status: update.StatusNewer, Current: opts.Current, Latest: "0.2.0", HasUpdate: true, ReleaseURL: releaseURL}
		}
	})
	a := p.app
	tt := mountTest(t, p)
	waitFor(t, tt, "manual fallback about ready", func() bool {
		info, ok := tt.AccessNamed("检查 Sookit 更新")
		return ok && !info.Disabled
	})
	clickVisible(t, tt, "检查 Sookit 更新")
	waitText(t, tt, "发现新版本 0.2.0")
	if _, ok := tt.AccessNamed("忽略此版本"); !ok {
		t.Fatal("ignore-this-version button missing for a manual update result")
	}
	clickVisible(t, tt, "忽略此版本")
	waitFor(t, tt, "ignored version persisted", func() bool {
		return a.Cfg.LoadIgnoredUpdateVersion() == "0.2.0"
	})
	waitFor(t, tt, "ignore button hidden after choice", func() bool {
		_, ok := tt.AccessNamed("忽略此版本")
		return !ok
	})
	waitText(t, tt, "已忽略版本 0.2.0")
	// The next manual check reads the persisted ignore value and says so.
	clickVisible(t, tt, "检查 Sookit 更新")
	waitText(t, tt, "该版本此前已被忽略")
	mu.Lock()
	n := checks
	mu.Unlock()
	if n != 2 {
		t.Fatalf("self checks = %d, want 2", n)
	}
}
