package settingspage

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sookit/internal/app"
	"sookit/internal/update"
)

func TestSelfUpdateManualFlowOffersInstallAndTracksProgress(t *testing.T) {
	var mu sync.Mutex
	status := update.SelfUpdateStatus{Phase: update.SelfUpdatePhaseStarting}
	started := make(chan struct{}, 4)
	cancelled := make(chan struct{}, 4)
	relaunched := make(chan struct{}, 4)

	_, p := buildTestPage(t, nil, func(p *Page) {
		p.CheckSelfUpdate = func(_ context.Context, _ *http.Client, opts update.SelfCheckOptions) update.SelfUpdateResult {
			return update.SelfUpdateResult{
				Status: update.StatusNewer, Current: opts.Current, Latest: "0.2.0",
				HasUpdate: true, ReleaseURL: "https://github.com/example/repo/releases/tag/build.261221.1",
			}
		}
		p.StartSelfUpdateHelper = func() error { started <- struct{}{}; return nil }
		p.ReadSelfUpdateStatus = func() (update.SelfUpdateStatus, error) {
			mu.Lock()
			defer mu.Unlock()
			return status, nil
		}
		p.RequestSelfUpdateCancel = func() error { cancelled <- struct{}{}; return nil }
		p.RelaunchApp = func() { relaunched <- struct{}{} }
	})
	setStatus := func(st update.SelfUpdateStatus) {
		mu.Lock()
		status = st
		mu.Unlock()
	}
	tt := mountTest(t, p)
	waitFor(t, tt, "about check ready", func() bool {
		info, ok := tt.AccessNamed("检查 Sookit 更新")
		return ok && !info.Disabled
	})
	clickVisible(t, tt, "检查 Sookit 更新")
	waitText(t, tt, "发现新版本 0.2.0")
	if _, ok := tt.AccessNamed("下载并安装更新"); !ok {
		t.Fatalf("update install button missing, texts: %q", tt.Texts())
	}
	clickVisible(t, tt, "下载并安装更新")
	select {
	case <-started:
	case <-time.After(4 * time.Second):
		t.Fatal("StartSelfUpdateHelper was not called")
	}
	waitText(t, tt, "正在请求管理员权限并准备更新…")
	setStatus(update.SelfUpdateStatus{Phase: update.SelfUpdatePhaseDownloading, Percent: 42})
	waitText(t, tt, "正在下载更新：42%")
	if _, ok := tt.AccessNamed("取消更新"); !ok {
		t.Fatal("cancel button missing during download")
	}
	clickVisible(t, tt, "取消更新")
	select {
	case <-cancelled:
	case <-time.After(4 * time.Second):
		t.Fatal("cancel request was not sent")
	}
	setStatus(update.SelfUpdateStatus{Phase: update.SelfUpdatePhaseCancelled, Message: "已取消更新"})
	waitText(t, tt, "已取消更新")
	waitFor(t, tt, "install retry after cancellation", func() bool {
		_, ok := tt.AccessNamed("下载并安装更新")
		return ok
	})

	setStatus(update.SelfUpdateStatus{Phase: update.SelfUpdatePhaseStarting})
	clickVisible(t, tt, "下载并安装更新")
	select {
	case <-started:
	case <-time.After(4 * time.Second):
		t.Fatal("second helper start was not called")
	}
	setStatus(update.SelfUpdateStatus{Phase: update.SelfUpdatePhaseInstalling, Percent: 100})
	waitText(t, tt, "正在安装更新…")
	setStatus(update.SelfUpdateStatus{Phase: update.SelfUpdatePhaseDone, Percent: 100, Version: "0.2.0"})
	waitFor(t, tt, "normal-privilege relaunch after helper success", func() bool {
		select {
		case <-relaunched:
			return true
		default:
			return false
		}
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
	waitFor(t, tt, "manual about ready", func() bool {
		info, ok := tt.AccessNamed("检查 Sookit 更新")
		return ok && !info.Disabled
	})
	clickVisible(t, tt, "检查 Sookit 更新")
	waitText(t, tt, "发现新版本 0.2.0")
	if _, ok := tt.AccessNamed("忽略此版本"); !ok {
		t.Fatal("ignore-this-version button missing for a manual update result")
	}
	if _, ok := tt.AccessNamed("下载并安装更新"); !ok {
		t.Fatal("install button missing before ignoring")
	}
	clickVisible(t, tt, "忽略此版本")
	waitFor(t, tt, "ignored version persisted", func() bool {
		return a.Cfg.LoadIgnoredUpdateVersion() == "0.2.0"
	})
	waitFor(t, tt, "ignore button hidden after choice", func() bool {
		_, ok := tt.AccessNamed("忽略此版本")
		if ok {
			return false
		}
		_, install := tt.AccessNamed("下载并安装更新")
		return !install
	})
	waitText(t, tt, "已忽略版本 0.2.0")
	// A new manual check still reports the ignored version, but it stays muted.
	clickVisible(t, tt, "检查 Sookit 更新")
	waitText(t, tt, "该版本此前已被忽略")
	mu.Lock()
	n := checks
	mu.Unlock()
	if n != 2 {
		t.Fatalf("self checks = %d, want 2", n)
	}
}

func TestSelfUpdateAutoWatchNotifiesOncePerVersion(t *testing.T) {
	var calls atomic.Int32
	var mu sync.Mutex
	latest := "0.2.0"
	notes := make(chan toolsWatchNote, 8)
	var routed []string
	policy := update.WatchPolicy{
		Initial: 10 * time.Millisecond, Interval: 15 * time.Millisecond,
		Jitter: 0, BackoffBase: time.Second, BackoffCap: time.Minute,
	}
	_, p := buildTestPage(t, func(a *app.App) {
		a.Hooks.Notify = func(title, body string, onClick func()) {
			notes <- toolsWatchNote{title: title, body: body, click: onClick}
		}
		a.Hooks.ShowPage = func(id string) { routed = append(routed, id) }
	}, func(p *Page) {
		p.AutoSelfUpdateChecks = true
		p.selfUpdatePolicy = &policy
		p.CheckSelfUpdate = func(_ context.Context, _ *http.Client, opts update.SelfCheckOptions) update.SelfUpdateResult {
			calls.Add(1)
			mu.Lock()
			v := latest
			mu.Unlock()
			return update.SelfUpdateResult{Status: update.StatusNewer, Current: opts.Current, Latest: v, HasUpdate: true}
		}
	})
	tt := mountTest(t, p)
	waitFor(t, tt, "auto self update notice", func() bool { return calls.Load() >= 1 && tt.HasText("发现新版本 0.2.0") })
	first := nextToolsWatchNote(t, notes)
	if first.title != "Sookit 有新版本" || !strings.Contains(first.body, "0.2.0") {
		t.Fatalf("self update notification = %q / %q", first.title, first.body)
	}
	if first.click == nil {
		t.Fatal("self update notification has no click handler")
	}
	first.click()
	if len(routed) != 1 || routed[0] != "settings" {
		t.Fatalf("click routed to %v", routed)
	}
	waitFor(t, tt, "second automatic self check", func() bool { return calls.Load() >= 2 })
	expectNoToolsWatchNote(t, tt, notes, 10)

	mu.Lock()
	latest = "0.2.1"
	mu.Unlock()
	waitFor(t, tt, "newer self update notice", func() bool { return tt.HasText("发现新版本 0.2.1") })
	second := nextToolsWatchNote(t, notes)
	if !strings.Contains(second.body, "0.2.1") {
		t.Fatalf("second self update notification = %q", second.body)
	}

	if p.selfWatch.cancel == nil {
		t.Fatal("self watch cancel is nil")
	}
	p.selfWatch.cancel()
	time.Sleep(60 * time.Millisecond)
	before := calls.Load()
	time.Sleep(80 * time.Millisecond)
	if after := calls.Load(); after != before {
		t.Fatalf("self watcher kept checking after cancel: %d -> %d", before, after)
	}
}
