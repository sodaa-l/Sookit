package settingspage

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"sookit/internal/app"
	"sookit/internal/update"
)

func writeFakeTool(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("fake tool"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// prepareToolFiles creates the bundled yt-dlp and Deno executables so
// sniff reports the "tools" source.
func prepareToolFiles(t *testing.T, a *app.App) {
	t.Helper()
	writeFakeTool(t, filepath.Join(a.SniffOpts.YTDLPDir, "yt-dlp.exe"))
	writeFakeTool(t, filepath.Join(a.SniffOpts.YTDLPDir, "deno.exe"))
}

func TestToolsSourceVersionsAndLatestNotice(t *testing.T) {
	probed := make(chan string, 16)
	_, p := buildTestPage(t, func(a *app.App) {
		prepareToolFiles(t, a)
		makeAria2cAvailable(t, a)
	}, func(p *Page) {
		p.VersionProbe = func(tool string) (string, error) {
			probed <- tool
			switch tool {
			case "yt-dlp":
				return "2026.03.17", nil
			case "deno":
				return "2.1.4", nil
			case "ffmpeg":
				return "7.1.1", nil
			case "aria2c":
				return "1.37.0", nil
			}
			return "", fmt.Errorf("unexpected tool %q", tool)
		}
		p.CheckToolsUpdate = func(context.Context, *http.Client, update.ToolsOptions) update.ToolsUpdateCheck {
			return update.ToolsUpdateCheck{
				YtdlpState: update.StatusUpToDate, DenoState: update.StatusUpToDate,
				YtdlpCurrent: "2026.03.17", DenoCurrent: "2.1.4",
			}
		}
	})
	tt := mountTest(t, p)
	waitFor(t, tt, "tools versions and auto check", func() bool {
		return tt.HasText("yt-dlp（内置）  —  2026.03.17 / Deno  —  2.1.4") &&
			tt.HasText("FFmpeg  —  7.1.1") &&
			tt.HasText("aria2c  —  1.37.0") &&
			tt.HasText("yt-dlp 已是最新版本（2026.03.17）。")
	})
	if tt.HasText("yt-dlp  —  未安装") {
		t.Errorf("installed tools shown as missing: %q", tt.Texts())
	}
	waitFor(t, tt, "tools refresh idle", func() bool {
		info, ok := tt.AccessNamed("yt-dlp 更新操作")
		return ok && !info.Disabled
	})
	seen := map[string]bool{}
	for len(probed) > 0 {
		seen[<-probed] = true
	}
	for _, name := range []string{"yt-dlp", "deno", "ffmpeg", "aria2c"} {
		if !seen[name] {
			t.Errorf("VersionProbe(%q) was not called; seen=%v", name, seen)
		}
	}
}

func TestToolsSourceWithoutDenoShowsNotInstalled(t *testing.T) {
	_, p := buildTestPage(t, func(a *app.App) {
		writeFakeTool(t, filepath.Join(a.SniffOpts.YTDLPDir, "yt-dlp.exe"))
	}, func(p *Page) {
		p.VersionProbe = func(tool string) (string, error) {
			switch tool {
			case "yt-dlp":
				return "2026.03.17", nil
			case "ffmpeg":
				return "7.1.1", nil
			default:
				return "", errors.New("未安装")
			}
		}
		p.CheckToolsUpdate = func(context.Context, *http.Client, update.ToolsOptions) update.ToolsUpdateCheck {
			return update.ToolsUpdateCheck{
				YtdlpNeeded: false, DenoNeeded: true,
				YtdlpState: update.StatusUpToDate, DenoState: update.StatusInstall,
				YtdlpCurrent: "2026.03.17", DenoCurrent: "",
			}
		}
	})
	tt := mountTest(t, p)
	waitFor(t, tt, "bundled yt-dlp without Deno", func() bool {
		info, ok := tt.AccessNamed("yt-dlp 更新操作")
		return ok && !info.Disabled &&
			tt.HasText("yt-dlp（内置）  —  2026.03.17 / Deno  —  未安装") &&
			tt.HasText("yt-dlp 已是最新版本（2026.03.17）。") &&
			tt.HasText("下载/更新")
	})
}

func TestToolsUpdateSuccessWithProgress(t *testing.T) {
	var mu sync.Mutex
	checkCalls, ytDownloads, denoDownloads := 0, 0, 0
	downloadStarted := make(chan update.ToolsOptions, 2)
	releaseDownload := make(chan struct{})
	_, p := buildTestPage(t, func(a *app.App) {
		prepareToolFiles(t, a)
	}, func(p *Page) {
		p.VersionProbe = func(tool string) (string, error) {
			switch tool {
			case "yt-dlp":
				return "2026.03.17", nil
			case "deno":
				return "2.1.4", nil
			case "ffmpeg":
				return "7.1.1", nil
			case "aria2c":
				return "", errors.New("aria2c.exe 不存在")
			}
			return "", errors.New("unknown")
		}
		p.CheckToolsUpdate = func(context.Context, *http.Client, update.ToolsOptions) update.ToolsUpdateCheck {
			mu.Lock()
			checkCalls++
			mu.Unlock()
			return update.ToolsUpdateCheck{
				YtdlpNeeded: true, DenoNeeded: false,
				YtdlpState: update.StatusUpdate, DenoState: update.StatusUpToDate,
				YtdlpCurrent: "2026.03.17", YtdlpLatest: "2026.04.01", DenoCurrent: "2.1.4",
			}
		}
		p.DownloadYtdlp = func(_ context.Context, _ *http.Client, opts update.ToolsOptions) (update.Status, error) {
			downloadStarted <- opts
			if opts.Progress != nil {
				opts.Progress(update.Progress{Label: "下载 yt-dlp.exe", Done: 512, Total: 1024})
			}
			<-releaseDownload
			mu.Lock()
			ytDownloads++
			mu.Unlock()
			return update.StatusUpdated, nil
		}
		p.DownloadDeno = func(_ context.Context, _ *http.Client, opts update.ToolsOptions) (update.Status, error) {
			if opts.Progress == nil {
				t.Error("DownloadDeno options missing Progress callback")
			}
			mu.Lock()
			denoDownloads++
			mu.Unlock()
			return update.StatusUpToDate, nil
		}
	})
	tt := mountTest(t, p)
	waitFor(t, tt, "auto check newer", func() bool {
		info, ok := tt.AccessNamed("yt-dlp 更新操作")
		return ok && !info.Disabled &&
			tt.HasText("yt-dlp 有新版本：当前 2026.03.17，最新 2026.04.01，可点击“下载/更新”。") &&
			tt.HasText("yt-dlp（内置）  —  2026.03.17 / Deno  —  2.1.4")
	})

	clickVisible(t, tt, "yt-dlp 更新操作")
	var opts update.ToolsOptions
	select {
	case opts = <-downloadStarted:
	case <-time.After(4 * time.Second):
		t.Fatal("DownloadYtdlp never started")
	}
	if opts.Dir != p.app.SniffOpts.YTDLPDir {
		t.Errorf("DownloadYtdlp Dir = %q, want %q", opts.Dir, p.app.SniffOpts.YTDLPDir)
	}
	if !opts.UseAria2c || opts.Aria2cConnections != 16 {
		t.Errorf("DownloadYtdlp download options: useAria2c=%v conns=%d, want true/16", opts.UseAria2c, opts.Aria2cConnections)
	}
	waitText(t, tt, "下载 yt-dlp.exe — 50%")
	if info := accessNamed(t, tt, "yt-dlp 更新操作"); !info.Disabled {
		t.Error("update button must be disabled while downloading")
	}
	if !tt.HasExactText("下载中…") {
		t.Errorf("busy button text not shown: %q", tt.Texts())
	}
	if got := accessNamed(t, tt, "刷新工具版本"); !got.Disabled {
		t.Error("refresh button must be disabled while downloading")
	}
	if !tt.HasText("正在更新 yt-dlp（含 Deno 运行时）…") {
		t.Errorf("missing updating notice: %q", tt.Texts())
	}

	close(releaseDownload)
	waitText(t, tt, "完成：yt-dlp 已更新；Deno 已是最新。")
	waitFor(t, tt, "tools update finished", func() bool {
		info, ok := tt.AccessNamed("yt-dlp 更新操作")
		return ok && !info.Disabled && !tt.HasText("下载 yt-dlp.exe — 50%") && !tt.HasExactText("下载中…")
	})
	mu.Lock()
	gotYt, gotDeno, gotChecks := ytDownloads, denoDownloads, checkCalls
	mu.Unlock()
	if gotYt != 1 || gotDeno != 1 {
		t.Fatalf("downloads yt=%d deno=%d, want 1/1", gotYt, gotDeno)
	}
	if gotChecks < 2 {
		t.Fatalf("CheckToolsUpdate calls = %d, want at least 2 (auto + manual)", gotChecks)
	}
	// The manual result must survive the post-update silent refresh.
	waitFor(t, tt, "post-update refresh settles", func() bool {
		tt.Frame()
		return tt.HasText("完成：yt-dlp 已更新；Deno 已是最新。") && tt.HasText("yt-dlp（内置）  —  2026.03.17 / Deno  —  2.1.4")
	})
	if tt.HasText("检查更新失败") {
		t.Errorf("unexpected failure notice after successful update: %q", tt.Texts())
	}
}

func TestToolsCheckBranchesAndInstall(t *testing.T) {
	t.Run("already latest", func(t *testing.T) {
		var mu sync.Mutex
		downloads := 0
		_, p := buildTestPage(t, func(a *app.App) { prepareToolFiles(t, a) }, func(p *Page) {
			p.VersionProbe = func(tool string) (string, error) {
				if tool == "yt-dlp" {
					return "2026.03.17", nil
				}
				if tool == "deno" {
					return "2.1.4", nil
				}
				return "", errors.New("未安装")
			}
			p.CheckToolsUpdate = func(context.Context, *http.Client, update.ToolsOptions) update.ToolsUpdateCheck {
				return update.ToolsUpdateCheck{
					YtdlpState: update.StatusUpToDate, DenoState: update.StatusUpToDate,
					YtdlpCurrent: "2026.03.17", DenoCurrent: "2.1.4",
				}
			}
			p.DownloadYtdlp = func(context.Context, *http.Client, update.ToolsOptions) (update.Status, error) {
				mu.Lock()
				downloads++
				mu.Unlock()
				return update.StatusUpToDate, nil
			}
			p.DownloadDeno = p.DownloadYtdlp
		})
		tt := mountTest(t, p)
		waitFor(t, tt, "auto notice latest", func() bool {
			info, ok := tt.AccessNamed("yt-dlp 更新操作")
			return ok && !info.Disabled && tt.HasText("yt-dlp 已是最新版本（2026.03.17）。")
		})
		clickVisible(t, tt, "yt-dlp 更新操作")
		waitText(t, tt, "已是最新版本：yt-dlp 与 Deno 均已是最新版本，无需更新。")
		waitFor(t, tt, "idle after check", func() bool {
			info, ok := tt.AccessNamed("yt-dlp 更新操作")
			return ok && !info.Disabled
		})
		mu.Lock()
		defer mu.Unlock()
		if downloads != 0 {
			t.Fatalf("downloads = %d, want 0 when already latest", downloads)
		}
	})

	t.Run("check failed", func(t *testing.T) {
		var mu sync.Mutex
		downloads := 0
		_, p := buildTestPage(t, func(a *app.App) { prepareToolFiles(t, a) }, func(p *Page) {
			p.VersionProbe = func(tool string) (string, error) {
				if tool == "yt-dlp" {
					return "2026.03.17", nil
				}
				if tool == "deno" {
					return "2.1.4", nil
				}
				return "", errors.New("未安装")
			}
			p.CheckToolsUpdate = func(context.Context, *http.Client, update.ToolsOptions) update.ToolsUpdateCheck {
				return update.ToolsUpdateCheck{YtdlpState: update.StatusCheckFailed, DenoState: update.StatusUpToDate, YtdlpCurrent: "2026.03.17"}
			}
			p.DownloadYtdlp = func(context.Context, *http.Client, update.ToolsOptions) (update.Status, error) {
				mu.Lock()
				downloads++
				mu.Unlock()
				return update.StatusUpToDate, nil
			}
			p.DownloadDeno = p.DownloadYtdlp
		})
		tt := mountTest(t, p)
		waitFor(t, tt, "auto failure notice", func() bool {
			info, ok := tt.AccessNamed("yt-dlp 更新操作")
			return ok && !info.Disabled && tt.HasText("检查更新失败：暂时无法获取 yt-dlp 最新版本信息，请检查网络或代理。")
		})
		clickVisible(t, tt, "yt-dlp 更新操作")
		waitText(t, tt, "检查更新失败：无法从 GitHub 获取 yt-dlp/Deno 最新版本信息")
		if !tt.HasText("https://github.com/yt-dlp/yt-dlp/releases") {
			t.Errorf("missing manual download hint: %q", tt.Texts())
		}
		waitFor(t, tt, "idle after failed check", func() bool {
			info, ok := tt.AccessNamed("yt-dlp 更新操作")
			return ok && !info.Disabled
		})
		mu.Lock()
		defer mu.Unlock()
		if downloads != 0 {
			t.Fatalf("downloads = %d, want 0 after failed check without known update", downloads)
		}
	})

	t.Run("not installed downloads both", func(t *testing.T) {
		var mu sync.Mutex
		ytCalls, denoCalls := 0, 0
		_, p := buildTestPage(t, nil, func(p *Page) {
			p.VersionProbe = func(tool string) (string, error) { return "", errors.New("未安装") }
			p.DownloadYtdlp = func(context.Context, *http.Client, update.ToolsOptions) (update.Status, error) {
				mu.Lock()
				ytCalls++
				mu.Unlock()
				return update.StatusUpdated, nil
			}
			p.DownloadDeno = func(context.Context, *http.Client, update.ToolsOptions) (update.Status, error) {
				mu.Lock()
				denoCalls++
				mu.Unlock()
				return update.StatusUpdated, nil
			}
		})
		tt := mountTest(t, p)
		waitFor(t, tt, "not installed idle", func() bool {
			info, ok := tt.AccessNamed("yt-dlp 更新操作")
			return ok && !info.Disabled && tt.HasText("yt-dlp  —  未安装")
		})
		clickVisible(t, tt, "yt-dlp 更新操作")
		waitText(t, tt, "完成：yt-dlp 已更新；Deno 已更新。")
		waitFor(t, tt, "install finished", func() bool {
			info, ok := tt.AccessNamed("yt-dlp 更新操作")
			return ok && !info.Disabled
		})
		mu.Lock()
		defer mu.Unlock()
		if ytCalls != 1 || denoCalls != 1 {
			t.Fatalf("downloads yt=%d deno=%d, want 1/1 for not-installed tools", ytCalls, denoCalls)
		}
	})
}

func TestToolsUpdateNeedsElevation(t *testing.T) {
	cases := []struct {
		name      string
		ytErr     error
		denoErr   error
		ytStatus  update.Status
		denoState update.Status
	}{
		{
			name:     "yt-dlp needs elevation",
			ytErr:    fmt.Errorf("%w: 拒绝写入 %s", update.ErrNeedsElevation, "yt-dlp.exe"),
			ytStatus: update.StatusFailed, denoState: update.StatusUpToDate,
		},
		{
			name:     "Deno needs elevation",
			denoErr:  fmt.Errorf("%w: 拒绝写入 deno.exe", update.ErrNeedsElevation),
			ytStatus: update.StatusUpToDate, denoState: update.StatusFailed,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			status := update.ToolsUpdateStatus{Phase: update.ToolsPhaseStarting}
			started := make(chan struct{}, 2)
			cancelled := make(chan struct{}, 2)
			_, p := buildTestPage(t, func(a *app.App) { prepareToolFiles(t, a) }, func(p *Page) {
				p.VersionProbe = func(tool string) (string, error) {
					switch tool {
					case "yt-dlp":
						return "2026.03.17", nil
					case "deno":
						return "2.1.4", nil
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
				p.DownloadYtdlp = func(context.Context, *http.Client, update.ToolsOptions) (update.Status, error) {
					return tc.ytStatus, tc.ytErr
				}
				p.DownloadDeno = func(context.Context, *http.Client, update.ToolsOptions) (update.Status, error) {
					return tc.denoState, tc.denoErr
				}
				p.StartToolsUpdateHelper = func() error {
					started <- struct{}{}
					return nil
				}
				p.ReadToolsUpdateStatus = func() (update.ToolsUpdateStatus, error) {
					mu.Lock()
					defer mu.Unlock()
					return status, nil
				}
				p.RequestToolsUpdateCancel = func() error {
					cancelled <- struct{}{}
					return nil
				}
			})
			setStatus := func(st update.ToolsUpdateStatus) {
				mu.Lock()
				status = st
				mu.Unlock()
			}
			tt := mountTest(t, p)
			waitFor(t, tt, "auto check needs update", func() bool {
				info, ok := tt.AccessNamed("yt-dlp 更新操作")
				return ok && !info.Disabled && tt.HasText("yt-dlp 有新版本：当前 2026.03.17，最新 2026.04.01")
			})
			clickVisible(t, tt, "yt-dlp 更新操作")
			select {
			case <-started:
			case <-time.After(4 * time.Second):
				t.Fatal("elevated tools helper was not started after ErrNeedsElevation")
			}
			waitText(t, tt, "正在请求管理员权限并准备更新组件…")
			setStatus(update.ToolsUpdateStatus{Phase: update.ToolsPhaseDownloading, Component: "yt-dlp", Percent: 64})
			waitText(t, tt, "正在下载 yt-dlp：64%")
			if _, ok := tt.AccessNamed("取消组件更新"); !ok {
				t.Fatal("cancel button missing during elevated download")
			}
			clickVisible(t, tt, "取消组件更新")
			select {
			case <-cancelled:
			case <-time.After(4 * time.Second):
				t.Fatal("cancel marker request was not sent to the helper")
			}
			setStatus(update.ToolsUpdateStatus{
				Phase:       update.ToolsPhaseCancelled,
				YtdlpStatus: update.ToolResultUpdated,
				DenoStatus:  update.ToolResultCancelled,
			})
			waitText(t, tt, "已取消：yt-dlp 已更新；Deno 已取消。已完成的部分更新已保留，可重新发起更新。")
			waitFor(t, tt, "idle after canceled helper", func() bool {
				info, ok := tt.AccessNamed("yt-dlp 更新操作")
				return ok && !info.Disabled && tt.HasText("下载/更新")
			})
		})
	}
}

func TestPathSourceCheckUpdates(t *testing.T) {
	var mu sync.Mutex
	mode := "newer"
	pathChecks, downloads := 0, 0
	probed := map[string]bool{}
	_, p := buildTestPage(t, func(a *app.App) {
		fake := filepath.Join(a.SniffOpts.ToolsDir, "bin", "yt-dlp.exe")
		writeFakeTool(t, fake)
		a.SniffOpts.LookPath = func(name string) (string, error) {
			if name == "yt-dlp" {
				return fake, nil
			}
			return "", errors.New("not found")
		}
	}, func(p *Page) {
		p.VersionProbe = func(tool string) (string, error) {
			mu.Lock()
			probed[tool] = true
			mu.Unlock()
			switch tool {
			case "yt-dlp":
				return "2026.03.17", nil
			case "ffmpeg":
				return "7.1.1", nil
			default:
				return "", errors.New("aria2c.exe 不存在")
			}
		}
		p.CheckPathUpdate = func(context.Context, *http.Client, update.ToolsOptions) update.ToolVersionCheck {
			mu.Lock()
			pathChecks++
			m := mode
			mu.Unlock()
			switch m {
			case "newer":
				return update.ToolVersionCheck{Status: update.StatusNewer, Current: "2026.03.17", Latest: "2026.04.01"}
			case "latest":
				return update.ToolVersionCheck{Status: update.StatusLatest, Current: "2026.04.01", Latest: "2026.04.01"}
			case "failed":
				return update.ToolVersionCheck{Status: update.StatusFailed, Current: "2026.03.17"}
			default:
				return update.ToolVersionCheck{Status: update.StatusSkipped}
			}
		}
		noDownload := func(context.Context, *http.Client, update.ToolsOptions) (update.Status, error) {
			mu.Lock()
			downloads++
			mu.Unlock()
			return update.StatusUpToDate, nil
		}
		p.DownloadYtdlp = noDownload
		p.DownloadDeno = noDownload
	})
	tt := mountTest(t, p)
	waitFor(t, tt, "PATH source detected", func() bool {
		info, ok := tt.AccessNamed("yt-dlp 更新操作")
		return ok && !info.Disabled && tt.HasText("yt-dlp（PATH）  —  2026.03.17") && tt.HasText("FFmpeg  —  7.1.1")
	})
	if tt.HasText("yt-dlp  —  未安装") {
		t.Errorf("PATH yt-dlp shown as missing: %q", tt.Texts())
	}
	mu.Lock()
	if pathChecks != 0 {
		t.Fatalf("PATH auto check ran %d times on mount, want 0", pathChecks)
	}
	if probed["deno"] {
		t.Fatal("Deno must not be probed for PATH yt-dlp")
	}
	mu.Unlock()

	setMode := func(m string) {
		mu.Lock()
		mode = m
		mu.Unlock()
	}
	waitIdle := func() {
		waitFor(t, tt, "PATH update check idle", func() bool {
			info, ok := tt.AccessNamed("yt-dlp 更新操作")
			return ok && !info.Disabled && tt.HasText("检查更新")
		})
	}

	// newer
	clickVisible(t, tt, "yt-dlp 更新操作")
	waitText(t, tt, "yt-dlp 有新版本：当前 2026.03.17，最新 2026.04.01。PATH 中的 yt-dlp 可更新")
	waitText(t, tt, "scoop update yt-dlp")
	waitIdle()

	// latest
	setMode("latest")
	clickVisible(t, tt, "yt-dlp 更新操作")
	waitText(t, tt, "已是最新版本：PATH 中的 yt-dlp 已是最新版本（2026.04.01）。")
	waitIdle()

	// failed
	setMode("failed")
	clickVisible(t, tt, "yt-dlp 更新操作")
	waitText(t, tt, "检查更新失败：无法从 GitHub 获取 yt-dlp 最新版本信息")
	waitText(t, tt, "https://github.com/yt-dlp/yt-dlp/releases")
	waitIdle()

	// skipped / vanished
	setMode("skipped")
	clickVisible(t, tt, "yt-dlp 更新操作")
	waitText(t, tt, "提示：未检测到 PATH 中的 yt-dlp。")
	waitIdle()

	mu.Lock()
	defer mu.Unlock()
	if pathChecks != 4 {
		t.Errorf("PATH checks = %d, want 4", pathChecks)
	}
	if downloads != 0 {
		t.Errorf("PATH source must never download replacements; downloads=%d", downloads)
	}
}

func TestAboutSelfUpdateFlow(t *testing.T) {
	var mu sync.Mutex
	mode := "newer"
	optsSeen := make(chan update.SelfCheckOptions, 8)
	started := make(chan struct{}, 16)
	releaseFirst := make(chan struct{})
	_, p := buildTestPage(t, nil, func(p *Page) {
		p.CheckSelfUpdate = func(_ context.Context, _ *http.Client, opts update.SelfCheckOptions) update.SelfUpdateResult {
			optsSeen <- opts
			mu.Lock()
			m := mode
			mu.Unlock()
			started <- struct{}{}
			if m == "newer" {
				<-releaseFirst
			}
			const releaseURL = "https://github.com/sodaa-l/Sookit/releases/tag/v0.2.0"
			switch m {
			case "newer":
				return update.SelfUpdateResult{Status: update.StatusNewer, Current: opts.Current, Latest: "0.2.0", HasUpdate: true, ReleaseURL: releaseURL}
			case "ignored":
				return update.SelfUpdateResult{Status: update.StatusIgnored, Current: opts.Current, Latest: "0.2.0", HasUpdate: true, Ignored: true, ReleaseURL: releaseURL}
			case "latest":
				return update.SelfUpdateResult{Status: update.StatusLatest, Current: opts.Current}
			default:
				return update.SelfUpdateResult{Status: update.StatusFailed, Current: opts.Current, Err: errors.New("网络不可达")}
			}
		}
	})
	a := p.app
	opened := make(chan string, 4)
	openErr := error(nil)
	var openMu sync.Mutex
	a.Hooks.OpenURL = func(u string) error {
		openMu.Lock()
		defer openMu.Unlock()
		if openErr != nil {
			return openErr
		}
		opened <- u
		return nil
	}
	setMode := func(m string) {
		mu.Lock()
		mode = m
		mu.Unlock()
	}
	tt := mountTest(t, p)
	waitFor(t, tt, "about card ready", func() bool {
		info, ok := tt.AccessNamed("检查 Sookit 更新")
		return ok && !info.Disabled && tt.HasText("Sookit  —  0.1.0-mygo")
	})
	waitIdle := func() {
		waitFor(t, tt, "about check idle", func() bool {
			info, ok := tt.AccessNamed("检查 Sookit 更新")
			return ok && !info.Disabled
		})
	}

	// Newer: runs in background, disables the button while busy, offers the
	// Release page and the explicit user-confirmed UAC install action.
	clickVisible(t, tt, "检查 Sookit 更新")
	select {
	case <-started:
	case <-time.After(4 * time.Second):
		t.Fatal("CheckSelfUpdate never started")
	}
	opts := <-optsSeen
	if opts.Current != "0.1.0-mygo" {
		t.Errorf("SelfCheckOptions.Current = %q, want build version", opts.Current)
	}
	tt.Frame()
	if !tt.HasText("正在检查 Sookit 的新版本…") {
		t.Errorf("missing busy status: %q", tt.Texts())
	}
	if info := accessNamed(t, tt, "检查 Sookit 更新"); !info.Disabled {
		t.Error("about check button must be disabled while checking")
	}
	close(releaseFirst)
	waitText(t, tt, "发现新版本 0.2.0（当前 0.1.0-mygo）")
	waitText(t, tt, "请点击“下载并安装更新”；安装时会请求管理员权限。")
	waitIdle()
	waitFor(t, tt, "release button shown for newer", func() bool {
		_, ok := tt.AccessNamed("打开 Release 页面")
		return ok
	})
	if _, ok := tt.AccessNamed("下载并安装更新"); !ok {
		t.Error("install action missing for an available update")
	}
	for _, forbidden := range []string{"立即安装", "自动安装", "立即更新"} {
		if tt.HasExactText(forbidden) {
			t.Errorf("self update must not claim unconfirmed installation, found %q", forbidden)
		}
	}

	clickVisible(t, tt, "打开 Release 页面")
	select {
	case got := <-opened:
		if got != "https://github.com/sodaa-l/Sookit/releases/tag/v0.2.0" {
			t.Fatalf("OpenURL(%q), want release URL", got)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("OpenURL was not called")
	}

	// Latest clears the Release action.
	setMode("latest")
	clickVisible(t, tt, "检查 Sookit 更新")
	waitText(t, tt, "已是最新版本（当前 0.1.0-mygo）。")
	waitIdle()
	waitFor(t, tt, "release action hidden on latest", func() bool {
		_, ok := tt.AccessNamed("打开 Release 页面")
		return !ok
	})

	// Failed check reports the reason inline.
	setMode("failed")
	clickVisible(t, tt, "检查 Sookit 更新")
	waitText(t, tt, "检查更新失败：网络不可达。请检查网络或代理后重试，或手动前往 Release 页面查看。")
	waitIdle()
	if _, ok := tt.AccessNamed("打开 Release 页面"); ok {
		t.Error("failed check must not offer a Release page")
	}

	// Ignored version still reports and links to Release.
	setMode("ignored")
	clickVisible(t, tt, "检查 Sookit 更新")
	waitText(t, tt, "发现新版本 0.2.0（当前 0.1.0-mygo）（该版本此前已被忽略）")
	waitIdle()
	waitFor(t, tt, "release button shown for ignored", func() bool {
		_, ok := tt.AccessNamed("打开 Release 页面")
		return ok
	})

	// A failure to open the release URL is reported as an Alert.
	openMu.Lock()
	openErr = errors.New("浏览器不可用")
	openMu.Unlock()
	clickVisible(t, tt, "打开 Release 页面")
	waitText(t, tt, "无法打开 Release 页面：浏览器不可用")

	// OpenURL errors after a fresh check still surface; reset and verify the
	// successful path leaves no alert.
	openMu.Lock()
	openErr = nil
	openMu.Unlock()
	clickVisible(t, tt, "打开 Release 页面")
	select {
	case got := <-opened:
		if !strings.Contains(got, "/releases/tag/") {
			t.Errorf("unexpected release URL %q", got)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("OpenURL not called after error cleared")
	}
}
