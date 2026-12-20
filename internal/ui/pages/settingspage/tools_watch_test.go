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

type toolsWatchNote struct {
	title, body string
	click       func()
}

func nextToolsWatchNote(t *testing.T, ch <-chan toolsWatchNote) toolsWatchNote {
	t.Helper()
	select {
	case n := <-ch:
		return n
	case <-time.After(4 * time.Second):
		t.Fatal("timeout waiting for tools update notification")
		return toolsWatchNote{}
	}
}

func expectNoToolsWatchNote(t *testing.T, tt interface{ Frame() }, ch <-chan toolsWatchNote, frames int) {
	t.Helper()
	for i := 0; i < frames; i++ {
		tt.Frame()
		select {
		case n := <-ch:
			t.Fatalf("unexpected extra tools notification: %q / %q", n.title, n.body)
		default:
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestToolsAutoWatchToolsSource(t *testing.T) {
	var calls atomic.Int32
	var mu sync.Mutex
	latest := "2026.04.01"
	notes := make(chan toolsWatchNote, 8)
	var routed []string

	policy := update.WatchPolicy{
		Initial: 10 * time.Millisecond, Interval: 15 * time.Millisecond,
		Jitter: 0, BackoffBase: time.Second, BackoffCap: time.Minute,
	}
	_, p := buildTestPage(t, func(a *app.App) {
		prepareToolFiles(t, a)
		a.Hooks.Notify = func(title, body string, onClick func()) {
			notes <- toolsWatchNote{title: title, body: body, click: onClick}
		}
		a.Hooks.ShowPage = func(id string) { routed = append(routed, id) }
	}, func(p *Page) {
		p.AutoUpdateChecks = true
		p.toolsWatch.policy = &policy
		p.CheckToolsUpdate = func(context.Context, *http.Client, update.ToolsOptions) update.ToolsUpdateCheck {
			calls.Add(1)
			mu.Lock()
			v := latest
			mu.Unlock()
			res := update.ToolsUpdateCheck{
				YtdlpState: update.StatusUpToDate, DenoState: update.StatusUpToDate,
				YtdlpCurrent: "2026.03.17", DenoCurrent: "2.1.4",
				YtdlpLatest: "2026.03.17", DenoLatest: "2.1.4",
			}
			if v != "" {
				res.YtdlpNeeded = true
				res.YtdlpState = update.StatusUpdate
				res.YtdlpLatest = v
			}
			return res
		}
	})
	tt := mountTest(t, p)
	waitFor(t, tt, "auto tools notice", func() bool {
		return calls.Load() >= 1 && tt.HasText("自动检查：yt-dlp 有新版本：当前 2026.03.17，最新 2026.04.01")
	})
	first := nextToolsWatchNote(t, notes)
	if first.title != "yt-dlp 有新版本" || !strings.Contains(first.body, "最新 2026.04.01") || !strings.Contains(first.body, "设置 → 依赖更新") {
		t.Fatalf("first tools notification = %q / %q", first.title, first.body)
	}
	if first.click == nil {
		t.Fatal("tools notification has no click handler")
	}
	first.click()
	if len(routed) != 1 || routed[0] != "settings" {
		t.Fatalf("tools notification click routed to %v", routed)
	}

	// Further rounds with the same available version update the state but do
	// not toast again in the same session.
	waitFor(t, tt, "second automatic tools check", func() bool { return calls.Load() >= 2 })
	expectNoToolsWatchNote(t, tt, notes, 10)

	mu.Lock()
	latest = "2026.05.01"
	mu.Unlock()
	waitFor(t, tt, "newer tools version notice", func() bool {
		return tt.HasText("最新 2026.05.01")
	})
	second := nextToolsWatchNote(t, notes)
	if !strings.Contains(second.body, "最新 2026.05.01") {
		t.Fatalf("second tools notification body = %q", second.body)
	}

	// Stopping the page/app context ends the schedule without another call.
	p.toolsWatch.cancel()
	time.Sleep(60 * time.Millisecond)
	before := calls.Load()
	time.Sleep(80 * time.Millisecond)
	if after := calls.Load(); after != before {
		t.Fatalf("watcher kept checking after cancel: %d -> %d", before, after)
	}
}

func TestToolsWatchPathSourceNotificationAndDedupe(t *testing.T) {
	notes := make(chan toolsWatchNote, 4)
	var routed []string
	var pathCalls atomic.Int32
	_, p := buildTestPage(t, func(a *app.App) {
		a.SniffOpts.LookPath = func(string) (string, error) { return "C:/fake/yt-dlp.exe", nil }
		a.Hooks.Notify = func(title, body string, onClick func()) {
			notes <- toolsWatchNote{title: title, body: body, click: onClick}
		}
		a.Hooks.ShowPage = func(id string) { routed = append(routed, id) }
	}, func(p *Page) {
		p.CheckPathUpdate = func(context.Context, *http.Client, update.ToolsOptions) update.ToolVersionCheck {
			pathCalls.Add(1)
			return update.ToolVersionCheck{Status: update.StatusNewer, Current: "2026.03.17", Latest: "2026.04.01"}
		}
	})
	tt := mountTest(t, p)
	waitFor(t, tt, "path tools source refreshed", func() bool {
		info, ok := tt.AccessNamed("yt-dlp 更新操作")
		return ok && !info.Disabled
	})
	res := p.runToolsWatchOnce(context.Background())
	if res.source != "path" || !res.ok || res.path.Status != update.StatusNewer {
		t.Fatalf("runToolsWatchOnce(path) = %+v", res)
	}
	p.ctx.Post(func() { p.applyToolsWatchResult(res) })
	waitFor(t, tt, "path auto notice", func() bool {
		return tt.HasText("自动检查：PATH 中的 yt-dlp 可更新：当前 2026.03.17，最新 2026.04.01")
	})
	n := nextToolsWatchNote(t, notes)
	if n.title != "yt-dlp 有新版本" || !strings.Contains(n.body, "PATH 中的 yt-dlp 可更新") {
		t.Fatalf("path notification = %q / %q", n.title, n.body)
	}
	n.click()
	if len(routed) != 1 || routed[0] != "settings" {
		t.Fatalf("path notification click routed to %v", routed)
	}
	// Same finding reported again: UI stays, the toast does not repeat.
	p.ctx.Post(func() { p.applyToolsWatchResult(res) })
	expectNoToolsWatchNote(t, tt, notes, 6)
	if pathCalls.Load() != 1 {
		t.Fatalf("path checks = %d, want 1", pathCalls.Load())
	}
}
func TestToolsDownloadCompleteNotification(t *testing.T) {
	notes := make(chan toolsWatchNote, 2)
	routed := make(chan string, 2)
	_, p := buildTestPage(t, func(a *app.App) {
		a.Hooks.Notify = func(title, body string, onClick func()) {
			notes <- toolsWatchNote{title: title, body: body, click: onClick}
		}
		a.Hooks.ShowPage = func(id string) { routed <- id }
	}, nil)
	tt := mountTest(t, p)
	waitFor(t, tt, "tools section ready", func() bool {
		info, ok := tt.AccessNamed("yt-dlp 更新操作")
		return ok && !info.Disabled
	})
	p.ctx.Post(func() {
		p.finishToolsDownload(p.ctx, update.StatusUpdated, nil, update.StatusUpToDate, nil)
	})
	waitFor(t, tt, "tools update success notice", func() bool {
		return tt.HasText("完成：yt-dlp 已更新；Deno 已是最新。")
	})
	n := nextToolsWatchNote(t, notes)
	if n.title != "组件更新完成" || !strings.Contains(n.body, "yt-dlp 已更新") || !strings.Contains(n.body, "Deno 已是最新") {
		t.Fatalf("tools completion notification = %q / %q", n.title, n.body)
	}
	n.click()
	select {
	case id := <-routed:
		if id != "settings" {
			t.Fatalf("completion notification routed to %q", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("completion notification click did not route")
	}
}
