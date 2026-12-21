package settingspage

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sookit/internal/app"
	"sookit/internal/update"
)

// toolsVersionFixtures makes the settings page report the tools source with
// known versions and an update available.
func toolsVersionFixtures(p *Page) {
	p.VersionProbe = func(tool string) (string, error) {
		switch tool {
		case "yt-dlp":
			return "2026.03.17", nil
		case "deno":
			return "2.1.4", nil
		case "ffmpeg":
			return "7.1.1", nil
		}
		return "", errors.New("未安装")
	}
	p.CheckToolsUpdate = func(context.Context, *http.Client, update.ToolsOptions) update.ToolsUpdateCheck {
		return update.ToolsUpdateCheck{
			YtdlpNeeded: true, DenoNeeded: true,
			YtdlpState: update.StatusUpdate, DenoState: update.StatusUpdate,
			YtdlpCurrent: "2026.03.17", YtdlpLatest: "2026.04.01",
			DenoCurrent: "2.1.4", DenoLatest: "2.2.0",
		}
	}
}

func TestRestrictedToolsDirUsesElevatedHelperWithoutInProcessDownload(t *testing.T) {
	var mu sync.Mutex
	status := update.ToolsUpdateStatus{Phase: update.ToolsPhaseStarting}
	var started, downloads atomic.Int32
	_, p := buildTestPage(t, func(a *app.App) { prepareToolFiles(t, a) }, func(p *Page) {
		toolsVersionFixtures(p)
		p.ProbeToolsDir = func(dir string) error {
			return fmt.Errorf("%w: 拒绝写入 %s", update.ErrNeedsElevation, dir)
		}
		p.DownloadYtdlp = func(context.Context, *http.Client, update.ToolsOptions) (update.Status, error) {
			downloads.Add(1)
			return "", errors.New("in-process download must not run in a restricted directory")
		}
		p.DownloadDeno = p.DownloadYtdlp
		p.StartToolsUpdateHelper = func() error { started.Add(1); return nil }
		p.ReadToolsUpdateStatus = func() (update.ToolsUpdateStatus, error) {
			mu.Lock()
			defer mu.Unlock()
			return status, nil
		}
		p.RequestToolsUpdateCancel = func() error { return nil }
	})
	setStatus := func(st update.ToolsUpdateStatus) {
		mu.Lock()
		status = st
		mu.Unlock()
	}
	tt := mountTest(t, p)
	waitFor(t, tt, "update button ready", func() bool {
		info, ok := tt.AccessNamed("yt-dlp 更新操作")
		return ok && !info.Disabled
	})
	clickVisible(t, tt, "yt-dlp 更新操作")
	waitFor(t, tt, "elevated helper started", func() bool { return started.Load() == 1 })
	waitText(t, tt, "正在请求管理员权限并准备更新组件…")
	if downloads.Load() != 0 {
		t.Fatalf("in-process downloads = %d, want 0 for restricted dir", downloads.Load())
	}
	setStatus(update.ToolsUpdateStatus{Phase: update.ToolsPhaseDownloading, Component: "deno", Percent: 37})
	waitText(t, tt, "正在下载 Deno：37%")
	setStatus(update.ToolsUpdateStatus{
		Phase: update.ToolsPhaseDone, Percent: 100,
		YtdlpStatus: update.ToolResultUpdated, DenoStatus: update.ToolResultUpToDate,
	})
	waitText(t, tt, "完成：yt-dlp 已更新；Deno 已是最新。")
	waitFor(t, tt, "idle after helper done", func() bool {
		info, ok := tt.AccessNamed("yt-dlp 更新操作")
		return ok && !info.Disabled
	})
	if downloads.Load() != 0 {
		t.Fatalf("in-process downloads = %d after helper completion, want 0", downloads.Load())
	}
}

func TestToolsUpdateInProcessCancelStopsBeforeDeno(t *testing.T) {
	var denoCalls, helperCalls atomic.Int32
	ytStarted := make(chan struct{})
	ytCanceled := make(chan struct{})
	_, p := buildTestPage(t, func(a *app.App) { prepareToolFiles(t, a) }, func(p *Page) {
		toolsVersionFixtures(p)
		p.DownloadYtdlp = func(ctx context.Context, _ *http.Client, opts update.ToolsOptions) (update.Status, error) {
			if opts.Progress != nil {
				opts.Progress(update.Progress{Label: "下载 yt-dlp.exe", Done: 512, Total: 1024})
			}
			close(ytStarted)
			<-ctx.Done()
			close(ytCanceled)
			return "", ctx.Err()
		}
		p.DownloadDeno = func(ctx context.Context, _ *http.Client, opts update.ToolsOptions) (update.Status, error) {
			denoCalls.Add(1)
			return update.StatusUpdated, nil
		}
		p.StartToolsUpdateHelper = func() error {
			helperCalls.Add(1)
			return errors.New("unexpected helper start")
		}
	})
	tt := mountTest(t, p)
	waitFor(t, tt, "update button ready", func() bool {
		info, ok := tt.AccessNamed("yt-dlp 更新操作")
		return ok && !info.Disabled
	})
	clickVisible(t, tt, "yt-dlp 更新操作")
	select {
	case <-ytStarted:
	case <-time.After(4 * time.Second):
		t.Fatal("in-process DownloadYtdlp never started")
	}
	waitText(t, tt, "下载 yt-dlp.exe — 50%")
	if _, ok := tt.AccessNamed("取消组件更新"); !ok {
		t.Fatal("cancel button missing during in-process download")
	}
	clickVisible(t, tt, "取消组件更新")
	select {
	case <-ytCanceled:
	case <-time.After(4 * time.Second):
		t.Fatal("cancel button did not cancel the in-process download context")
	}
	waitText(t, tt, "已取消：yt-dlp 已取消；Deno 已取消。可随时重新发起更新。")
	waitFor(t, tt, "idle after in-process cancel", func() bool {
		info, ok := tt.AccessNamed("yt-dlp 更新操作")
		return ok && !info.Disabled && !tt.HasText("正在取消更新…")
	})
	if denoCalls.Load() != 0 {
		t.Fatalf("DownloadDeno calls = %d after cancel, want 0", denoCalls.Load())
	}
	if helperCalls.Load() != 0 {
		t.Fatalf("elevated helper started %d times on a user cancellation, want 0", helperCalls.Load())
	}
}

func TestToolsUpdateHelperPartialFailureIsReadable(t *testing.T) {
	_, p := buildTestPage(t, func(a *app.App) { prepareToolFiles(t, a) }, func(p *Page) {
		toolsVersionFixtures(p)
		p.ProbeToolsDir = func(string) error {
			return fmt.Errorf("%w: 拒绝访问", update.ErrNeedsElevation)
		}
		p.StartToolsUpdateHelper = func() error { return nil }
		p.ReadToolsUpdateStatus = func() (update.ToolsUpdateStatus, error) {
			return update.ToolsUpdateStatus{
				Phase:       update.ToolsPhaseFailed,
				YtdlpStatus: update.ToolResultUpdated,
				DenoStatus:  update.ToolResultFailed,
				DenoError:   "解压失败",
				Message:     "Deno: 解压失败",
			}, nil
		}
		p.RequestToolsUpdateCancel = func() error { return nil }
	})
	tt := mountTest(t, p)
	waitFor(t, tt, "update button ready", func() bool {
		info, ok := tt.AccessNamed("yt-dlp 更新操作")
		return ok && !info.Disabled
	})
	clickVisible(t, tt, "yt-dlp 更新操作")
	waitText(t, tt, "部分更新失败：yt-dlp：yt-dlp 已更新；Deno：Deno 失败。")
	waitText(t, tt, "Deno 错误：解压失败")
	waitFor(t, tt, "idle after partial failure", func() bool {
		info, ok := tt.AccessNamed("yt-dlp 更新操作")
		return ok && !info.Disabled
	})
}

func TestToolsUpdateHelperStartErrorIsReported(t *testing.T) {
	_, p := buildTestPage(t, func(a *app.App) { prepareToolFiles(t, a) }, func(p *Page) {
		toolsVersionFixtures(p)
		p.ProbeToolsDir = func(string) error {
			return fmt.Errorf("%w: 拒绝访问", update.ErrNeedsElevation)
		}
		p.StartToolsUpdateHelper = func() error { return errors.New("已取消 UAC") }
	})
	tt := mountTest(t, p)
	waitFor(t, tt, "update button ready", func() bool {
		info, ok := tt.AccessNamed("yt-dlp 更新操作")
		return ok && !info.Disabled
	})
	clickVisible(t, tt, "yt-dlp 更新操作")
	waitText(t, tt, "无法启动管理员组件更新器：已取消 UAC")
	waitFor(t, tt, "idle after helper start error", func() bool {
		info, ok := tt.AccessNamed("yt-dlp 更新操作")
		return ok && !info.Disabled
	})
}
