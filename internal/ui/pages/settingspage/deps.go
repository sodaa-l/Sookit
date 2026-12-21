package settingspage

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/config"
	"sookit/internal/media"
	"sookit/internal/proc"
	"sookit/internal/sniff"
	"sookit/internal/ui/kit"
	"sookit/internal/update"
)

func (p *Page) viewDependencies(c *ui.Context) {
	sectionTitle("依赖更新")
	kit.Card("yt-dlp 与 Deno", func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(func() string { return p.ytLabelText() }).Style(
				s.Grow(1), s.MinWidth(0), s.FontSize(14), s.FontWeight(s.Medium), s.BreakAll(true),
			).Key("ytdlp-version-label")
			ui.PrimaryButton(func() string { return p.ytButtonText() }).Label("yt-dlp 更新操作").Key("tools-update").
				Disabled(func() bool {
					if p.ytAction.Get().Busy {
						return true
					}
					return p.tools.Get().Probing
				}).
				OnClick(func() { p.onYtButton(c) })
			ui.Button("刷新版本").Label("刷新工具版本").Key("tools-refresh").
				Disabled(func() bool {
					if p.ytAction.Get().Busy {
						return true
					}
					return p.tools.Get().Probing
				}).
				OnClick(func() { p.onRefreshTools(c) })
		})
		ui.Text("内置 tools 来源会同时维护 yt-dlp 与 Deno；PATH 来源只检查更新，不代为下载。").Style(
			s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.4), s.BreakAll(true),
		)
		ui.Show(func() bool { return p.ytProgress.Get() != "" }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return p.ytProgress.Get() }).Style(
					s.FontSize(13), s.TextColor(s.Palette.Accent), s.LineHeight(1.4), s.BreakAll(true),
					s.Grow(1), s.MinWidth(0),
				).Key("ytdlp-progress")
				ui.Button("取消更新").Label("取消组件更新").Key("tools-update-cancel").
					Disabled(func() bool { return !p.ytAction.Get().Busy }).
					OnClick(func() { p.cancelToolsUpdate() })
			})
		})
		ui.Show(func() bool { return p.ytNotice.Get().Text != "" }, func() {
			coloredAlert(func() string { return p.ytNotice.Get().Text }, func() string { return p.ytNotice.Get().Tone }, "ytdlp-notice")
		})
	})
}

func (p *Page) ytLabelText() string {
	st := p.tools.Get()
	switch st.Source {
	case "tools":
		yt := "获取中…"
		if st.YtdlpDone {
			yt = "未知"
			if st.YtdlpVer != "" {
				yt = st.YtdlpVer
			}
		}
		deno := "获取中…"
		if st.DenoDone {
			deno = "未安装"
			if st.DenoVer != "" {
				deno = st.DenoVer
			}
		}
		return fmt.Sprintf("yt-dlp（内置）  —  %s / Deno  —  %s", yt, deno)
	case "path":
		if !st.YtdlpDone {
			return "yt-dlp（PATH）  —  获取中…"
		}
		v := "未知"
		if st.YtdlpVer != "" {
			v = st.YtdlpVer
		}
		return "yt-dlp（PATH）  —  " + v
	default:
		if st.Probing {
			return "yt-dlp  —  获取中…"
		}
		return "yt-dlp  —  未安装"
	}
}

func (p *Page) ffmpegLabel() string {
	st := p.tools.Get()
	if !st.FFmpegDone {
		return "FFmpeg  —  获取中…"
	}
	if st.FFmpegVer == "" {
		return "FFmpeg  —  未安装"
	}
	return "FFmpeg  —  " + st.FFmpegVer
}

func (p *Page) aria2cLabel() string {
	st := p.tools.Get()
	if !st.Aria2cDone {
		return "aria2c  —  检测中…"
	}
	if st.Aria2cVer == "" {
		if st.Aria2cErr != "" {
			return "aria2c  —  " + st.Aria2cErr
		}
		return "aria2c  —  未安装"
	}
	return "aria2c  —  " + st.Aria2cVer
}

func (p *Page) ytButtonText() string {
	a := p.ytAction.Get()
	if a.Busy {
		if a.Kind == ytKindDownload {
			return "下载中…"
		}
		return "检查中…"
	}
	if p.tools.Get().Source == "path" {
		return "检查更新"
	}
	return "下载/更新"
}

// launchToolsRefresh starts the initial refresh from the view body. It only
// flips atomics and starts a goroutine; the worker posts signal updates.
func (p *Page) launchToolsRefresh(c *ui.Context) {
	if !p.toolsRefreshing.CompareAndSwap(false, true) {
		return
	}
	gen := p.refreshGen.Add(1)
	go p.refreshToolsWorker(c, gen)
}

func (p *Page) onRefreshTools(c *ui.Context) {
	if !p.toolsRefreshing.CompareAndSwap(false, true) {
		return
	}
	gen := p.refreshGen.Add(1)
	p.ytNoticeManual.Store(false)
	p.ytNotice.Set(notice{})
	p.ytProgress.Set("")
	p.tools.Update(func(st toolState) toolState {
		st.Probing = true
		st.YtdlpDone, st.DenoDone, st.FFmpegDone, st.Aria2cDone = false, false, false, false
		return st
	})
	go p.refreshToolsWorker(c, gen)
}

// probeTimeout bounds every external version probe so a wedged helper
// binary can never leave the settings page refreshing forever.
const probeTimeout = 20 * time.Second

func (p *Page) probeVersion(tool string) (string, error) {
	if p.VersionProbe != nil {
		return p.VersionProbe(tool)
	}
	return p.defaultProbeVersion(tool)
}

func (p *Page) defaultProbeVersion(tool string) (string, error) {
	switch tool {
	case "yt-dlp":
		st := p.toolStatus()
		if st.YTDLP == "" {
			return "", errors.New("未找到 yt-dlp")
		}
		argv := append(append([]string{}, st.Cmd...), "--version")
		stdout, _, ex, timedOut := proc.CaptureBytesTimeout(proc.Command{Path: argv[0], Args: argv[1:]}, probeTimeout)
		if timedOut {
			return "", errors.New("检测 yt-dlp 版本超时")
		}
		if !ex.OK() {
			if ex.Err != nil {
				return "", ex.Err
			}
			return "", fmt.Errorf("yt-dlp 退出码 %d", ex.Code)
		}
		if v := update.ParseYtdlpVersionOutput(string(stdout)); v != "" {
			return v, nil
		}
		return "", errors.New("无法解析 yt-dlp 版本")
	case "deno":
		st := p.toolStatus()
		if st.Source != "tools" {
			return "", errors.New("仅内置 yt-dlp 需要 Deno")
		}
		if st.Deno == "" {
			return "", errors.New("未安装 Deno")
		}
		stdout, _, ex, timedOut := proc.CaptureBytesTimeout(proc.Command{Path: st.Deno, Args: []string{"--version"}}, probeTimeout)
		if timedOut {
			return "", errors.New("检测 Deno 版本超时")
		}
		if !ex.OK() {
			if ex.Err != nil {
				return "", ex.Err
			}
			return "", fmt.Errorf("deno 退出码 %d", ex.Code)
		}
		out := string(stdout)
		if v := update.ParseDenoVersionOutput(out); v != "" {
			return v, nil
		}
		for _, line := range strings.Split(out, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				return line, nil
			}
		}
		return "", errors.New("无法解析 Deno 版本")
	case "ffmpeg":
		bin := media.FindBins().FFmpeg
		if strings.TrimSpace(bin) == "" {
			return "", errors.New("未安装 FFmpeg")
		}
		stdout, _, ex, timedOut := proc.CaptureBytesTimeout(proc.Command{Path: bin, Args: []string{"-version"}}, probeTimeout)
		if timedOut {
			return "", errors.New("检测 FFmpeg 版本超时")
		}
		if !ex.OK() {
			if ex.Err != nil {
				return "", ex.Err
			}
			return "", fmt.Errorf("ffmpeg 退出码 %d", ex.Code)
		}
		v := media.ParseFFmpegVersion(string(stdout))
		if v == "" {
			return "", errors.New("无法解析 FFmpeg 版本")
		}
		return v, nil
	case "aria2c":
		exe := defaultAria2cPath()
		if !fileExists(exe) {
			return "", errors.New("aria2c.exe 不存在")
		}
		stdout, _, ex, timedOut := proc.CaptureBytesTimeout(proc.Command{Path: exe, Args: []string{"--version"}}, probeTimeout)
		if timedOut {
			return "", errors.New("检测 aria2c 版本超时")
		}
		if !ex.OK() {
			return "", errors.New("无法执行 aria2c")
		}
		for _, line := range strings.Split(string(stdout), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "aria2 version") {
				fields := strings.Fields(line)
				if len(fields) >= 3 {
					return fields[2], nil
				}
				return "未知版本", nil
			}
		}
		return "未知版本", nil
	}
	return "", fmt.Errorf("未知工具：%s", tool)
}

func (p *Page) refreshToolsWorker(c *ui.Context, gen int64) {
	alive := func() bool { return p.refreshGen.Load() == gen }
	st := p.toolStatus()

	c.Post(func() {
		if !alive() {
			return
		}
		p.tools.Update(func(s toolState) toolState {
			s.Source = st.Source
			s.YtdlpDone = st.YTDLP == ""
			s.DenoDone = st.Source != "tools" || st.Deno == ""
			return s
		})
	})

	var wg sync.WaitGroup
	if st.YTDLP != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := p.probeVersion("yt-dlp")
			if err != nil {
				v = ""
			}
			c.Post(func() {
				if !alive() {
					return
				}
				p.tools.Update(func(s toolState) toolState {
					s.YtdlpVer = v
					s.YtdlpDone = true
					return s
				})
			})
		}()
	}
	if st.Source == "tools" && st.Deno != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := p.probeVersion("deno")
			if err != nil {
				v = ""
			}
			c.Post(func() {
				if !alive() {
					return
				}
				p.tools.Update(func(s toolState) toolState {
					s.DenoVer = v
					s.DenoDone = true
					return s
				})
			})
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		v, err := p.probeVersion("ffmpeg")
		if err != nil {
			v = ""
		}
		c.Post(func() {
			if !alive() {
				return
			}
			p.tools.Update(func(s toolState) toolState {
				s.FFmpegVer = v
				s.FFmpegDone = true
				return s
			})
		})
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		v, err := p.probeVersion("aria2c")
		reason := ""
		if err != nil {
			reason = err.Error()
			v = ""
		}
		c.Post(func() {
			if !alive() {
				return
			}
			p.tools.Update(func(s toolState) toolState {
				s.Aria2cVer = v
				s.Aria2cErr = reason
				s.Aria2cDone = true
				return s
			})
		})
	}()

	waited := make(chan struct{})
	go func() {
		wg.Wait()
		close(waited)
	}()
	select {
	case <-waited:
	case <-time.After(probeTimeout + 5*time.Second):
		// Custom probes may ignore timeouts. Never leave the refresh button
		// stuck: publish a timeout state and clear the refreshing flag; late
		// results from the default bounded probes are ignored by generation.
		c.Post(func() {
			if !alive() {
				return
			}
			p.tools.Update(func(s toolState) toolState {
				s.Probing = false
				return s
			})
		})
		p.toolsRefreshing.Store(false)
		return
	}
	if !alive() {
		return
	}
	c.Post(func() {
		if !alive() {
			return
		}
		p.tools.Update(func(s toolState) toolState {
			s.Probing = false
			return s
		})
	})
	p.toolsRefreshing.Store(false)

	if st.Source == "tools" && !p.AutoUpdateChecks {
		res := p.checkToolsYtdlpUpdate(context.Background(), update.ToolsOptions{Dir: st.YTDLPDir})
		if !alive() {
			return
		}
		c.Post(func() {
			if !alive() || p.ytBusy.Load() || p.ytNoticeManual.Load() {
				return
			}
			p.ytNotice.Set(toolsCheckNotice(res))
		})
	}
}

func toolsCheckNotice(res update.ToolVersionCheck) notice {
	switch res.Status {
	case update.StatusNewer:
		return notice{kit.ToneWarn, fmt.Sprintf("yt-dlp 有新版本：当前 %s，最新 %s，可点击“下载/更新”。", versionOrDash(res.Current), versionOrDash(res.Latest))}
	case update.StatusLatest:
		return notice{kit.ToneSuccess, fmt.Sprintf("yt-dlp 已是最新版本（%s）。", versionOrDash(res.Current))}
	case update.StatusFailed:
		return notice{kit.ToneWarn, "检查更新失败：暂时无法获取 yt-dlp 最新版本信息，请检查网络或代理。"}
	default:
		return notice{kit.ToneInfo, "提示：未检测到内置 yt-dlp。"}
	}
}

func versionOrDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "未知"
	}
	return strings.TrimSpace(v)
}

func (p *Page) checkToolsUpdate(ctx context.Context, opts update.ToolsOptions) update.ToolsUpdateCheck {
	if p.CheckToolsUpdate != nil {
		return p.CheckToolsUpdate(ctx, p.HTTPClient, opts)
	}
	return update.CheckToolsUpdateNeeded(ctx, p.HTTPClient, opts)
}

func (p *Page) checkToolsYtdlpUpdate(ctx context.Context, opts update.ToolsOptions) update.ToolVersionCheck {
	if p.CheckToolsYtdlp != nil {
		return p.CheckToolsYtdlp(ctx, p.HTTPClient, opts)
	}
	if p.CheckToolsUpdate != nil {
		res := p.CheckToolsUpdate(ctx, p.HTTPClient, opts)
		switch res.YtdlpState {
		case update.StatusUpdate:
			return update.ToolVersionCheck{Status: update.StatusNewer, Current: res.YtdlpCurrent, Latest: res.YtdlpLatest}
		case update.StatusUpToDate:
			return update.ToolVersionCheck{Status: update.StatusLatest, Current: res.YtdlpCurrent, Latest: res.YtdlpLatest}
		case update.StatusCheckFailed:
			return update.ToolVersionCheck{Status: update.StatusFailed, Current: res.YtdlpCurrent}
		default:
			return update.ToolVersionCheck{Status: update.StatusSkipped}
		}
	}
	return update.CheckToolsYtdlpUpdate(ctx, p.HTTPClient, opts)
}

func (p *Page) checkPathUpdate(ctx context.Context, opts update.ToolsOptions) update.ToolVersionCheck {
	if p.CheckPathUpdate != nil {
		return p.CheckPathUpdate(ctx, p.HTTPClient, opts)
	}
	return update.CheckPathYtdlpUpdate(ctx, p.HTTPClient, opts)
}

func (p *Page) readDownloadConfig() config.DownloadConfig {
	if p.app != nil && p.app.Cfg != nil {
		return p.app.Cfg.LoadDownloadConfig()
	}
	return config.DownloadConfig{ConcurrentFragments: config.FragmentDefault, UseAria2c: true, Aria2cConnections: 16}
}

func (p *Page) downloadToolsOptions(c *ui.Context, st sniff.Status) update.ToolsOptions {
	cfg := p.readDownloadConfig()
	return update.ToolsOptions{
		Dir:               st.YTDLPDir,
		UseAria2c:         cfg.UseAria2c,
		Aria2cPath:        update.Aria2cPath(),
		Aria2cConnections: cfg.Aria2cConnections,
		Progress:          p.progressFunc(c),
	}
}

func (p *Page) progressFunc(c *ui.Context) update.ProgressFunc {
	return func(pr update.Progress) {
		text := strings.TrimSpace(pr.Text())
		if text == "" {
			return
		}
		c.Post(func() { p.ytProgress.Set(text) })
	}
}

func (p *Page) onYtButton(c *ui.Context) {
	if c == nil || p.toolsRefreshing.Load() {
		return
	}
	if !p.ytBusy.CompareAndSwap(false, true) {
		return
	}
	p.ytNoticeManual.Store(true)
	p.ytProgress.Set("")
	ctx := p.beginToolsRunContext()
	st := p.toolStatus()
	switch st.Source {
	case "path":
		p.ytAction.Set(ytAction{Busy: true, Kind: ytKindCheckPath})
		p.ytNotice.Set(notice{kit.ToneInfo, "正在检查 PATH 中 yt-dlp 的新版本…"})
		go p.pathCheckWorker(ctx, c, st)
	case "tools":
		p.ytAction.Set(ytAction{Busy: true, Kind: ytKindCheckTools})
		p.ytNotice.Set(notice{kit.ToneInfo, "正在检查 yt-dlp（含 Deno 运行时）的新版本…"})
		go p.toolsCheckWorker(ctx, c, st)
	default:
		p.ytAction.Set(ytAction{Busy: true, Kind: ytKindDownload})
		p.ytNotice.Set(notice{kit.ToneInfo, "正在安装 yt-dlp（含 Deno 运行时）…"})
		p.ytProgress.Set("正在准备更新组件…")
		go p.toolsDownloadWorker(ctx, c, st)
	}
}

// beginToolsRunContext creates the cancellable context for one manual tools
// action and records it as the active in-process run.
func (p *Page) beginToolsRunContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	p.toolsRunMu.Lock()
	if p.toolsRunCancel != nil {
		p.toolsRunCancel()
	}
	p.toolsRunCancel = cancel
	p.toolsActiveRun = "inproc"
	p.toolsRunMu.Unlock()
	return ctx
}

// markToolsHelperRun switches the active run to the elevated helper. The
// in-process context is cancelled since that path is abandoned.
func (p *Page) markToolsHelperRun() {
	p.toolsRunMu.Lock()
	if p.toolsRunCancel != nil {
		p.toolsRunCancel()
		p.toolsRunCancel = nil
	}
	p.toolsActiveRun = "helper"
	p.toolsRunMu.Unlock()
}

// clearToolsRun ends the active run and releases its context.
func (p *Page) clearToolsRun() {
	p.toolsRunMu.Lock()
	if p.toolsRunCancel != nil {
		p.toolsRunCancel()
		p.toolsRunCancel = nil
	}
	p.toolsActiveRun = ""
	p.toolsRunMu.Unlock()
}

// cancelToolsUpdate is the "取消更新" button handler. In-process updates
// cancel their context (killing aria2c and removing .part files); elevated
// helper runs receive the shared cancellation marker file.
func (p *Page) cancelToolsUpdate() {
	p.toolsRunMu.Lock()
	kind := p.toolsActiveRun
	cancel := p.toolsRunCancel
	p.toolsRunMu.Unlock()
	if kind == "helper" {
		req := p.RequestToolsUpdateCancel
		if req == nil {
			req = update.RequestToolsUpdateCancel
		}
		if err := req(); err != nil {
			p.flash(kit.ToneError, "无法取消组件更新", err.Error())
			return
		}
		p.ytProgress.Set("正在取消更新…")
		return
	}
	if cancel != nil {
		cancel()
		p.ytProgress.Set("正在取消更新…")
	}
}

// cancelToolsOnCleanup stops in-process downloads and asks an elevated helper
// to cancel when the application exits.
func (p *Page) cancelToolsOnCleanup() {
	p.toolsRunMu.Lock()
	kind := p.toolsActiveRun
	cancel := p.toolsRunCancel
	p.toolsRunMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if kind == "helper" {
		req := p.RequestToolsUpdateCancel
		if req == nil {
			req = update.RequestToolsUpdateCancel
		}
		_ = req()
	}
}

func (p *Page) probeToolsDir(dir string) error {
	if p.ProbeToolsDir != nil {
		return p.ProbeToolsDir(dir)
	}
	return update.EnsureWritableDir(dir)
}

// toolsHelperProgressText renders a helper status document for the settings
// progress line, keeping component names and percentages readable.
func toolsHelperProgressText(st update.ToolsUpdateStatus) string {
	component := "yt-dlp"
	if st.Component == "deno" {
		component = "Deno"
	}
	switch st.Phase {
	case "", update.ToolsPhaseStarting:
		return "正在请求管理员权限并准备更新组件…"
	case update.ToolsPhaseChecking:
		return "正在检查 yt-dlp / Deno 更新…"
	case update.ToolsPhaseDownloading:
		if st.Percent > 0 {
			return fmt.Sprintf("正在下载 %s：%d%%", component, st.Percent)
		}
		if strings.TrimSpace(st.Message) != "" {
			return st.Message
		}
		return "正在下载 " + component + "…"
	case update.ToolsPhaseExtracting:
		if strings.TrimSpace(st.Message) != "" {
			return st.Message
		}
		return "正在解压 Deno…"
	case update.ToolsPhaseDone:
		return "组件更新完成"
	case update.ToolsPhaseFailed:
		if strings.TrimSpace(st.Message) != "" {
			return "组件更新失败：" + st.Message
		}
		return "组件更新失败"
	case update.ToolsPhaseCancelled:
		return "已取消组件更新"
	default:
		return st.Phase
	}
}

func toolsHelperResultStatus(result string) update.Status {
	switch result {
	case update.ToolResultUpdated:
		return update.StatusUpdated
	case update.ToolResultUpToDate:
		return update.StatusUpToDate
	case update.ToolResultCompleted:
		return update.StatusUpdated
	default:
		return ""
	}
}

func toolsHelperResultError(result, msg string) error {
	switch result {
	case update.ToolResultFailed:
		if strings.TrimSpace(msg) != "" {
			return errors.New(strings.TrimSpace(msg))
		}
		return errors.New("未知错误")
	case update.ToolResultCancelled:
		return context.Canceled
	default:
		return nil
	}
}

func (p *Page) finishToolsHelperStartError(c *ui.Context, err error) {
	c.Post(func() {
		p.clearToolsRun()
		p.ytBusy.Store(false)
		p.ytAction.Set(ytAction{})
		p.ytProgress.Set("")
		p.ytNotice.Set(notice{kit.ToneError, "无法启动管理员组件更新器：" + err.Error()})
	})
}

func (p *Page) finishToolsHelperStatus(c *ui.Context, st update.ToolsUpdateStatus) {
	if st.Phase == update.ToolsPhaseFailed && st.YtdlpStatus == "" && st.DenoStatus == "" {
		msg := strings.TrimSpace(st.Message)
		if msg == "" {
			msg = "未知错误"
		}
		c.Post(func() {
			p.clearToolsRun()
			p.ytBusy.Store(false)
			p.ytAction.Set(ytAction{})
			p.ytProgress.Set("")
			p.ytNotice.Set(notice{kit.ToneError, "组件更新失败：" + msg})
		})
		return
	}
	if st.Phase == update.ToolsPhaseCancelled && st.YtdlpStatus == "" && st.DenoStatus == "" {
		c.Post(func() {
			p.clearToolsRun()
			p.ytBusy.Store(false)
			p.ytAction.Set(ytAction{})
			p.ytProgress.Set("")
			p.ytNotice.Set(notice{kit.ToneInfo, "已取消：本次组件更新已取消，可随时重新发起。"})
		})
		return
	}
	ytStatus := toolsHelperResultStatus(st.YtdlpStatus)
	denoStatus := toolsHelperResultStatus(st.DenoStatus)
	ytErr := toolsHelperResultError(st.YtdlpStatus, st.YtdlpError)
	denoErr := toolsHelperResultError(st.DenoStatus, st.DenoError)
	c.Post(func() { p.finishToolsDownload(c, ytStatus, ytErr, denoStatus, denoErr) })
}

// runToolsHelper starts the elevated helper and polls its fixed status file
// until done/failed/cancelled or timeout, mirroring the self-update flow.
func (p *Page) runToolsHelper(c *ui.Context) {
	p.markToolsHelperRun()
	c.Post(func() { p.ytProgress.Set("正在请求管理员权限并准备更新组件…") })
	start := p.StartToolsUpdateHelper
	if start == nil {
		start = update.StartToolsUpdateHelper
	}
	if err := start(); err != nil {
		p.finishToolsHelperStartError(c, err)
		return
	}
	deadline := time.Now().Add(40 * time.Minute)
	var last update.ToolsUpdateStatus
	for {
		time.Sleep(160 * time.Millisecond)
		read := p.ReadToolsUpdateStatus
		if read == nil {
			read = update.ReadToolsUpdateStatus
		}
		st, err := read()
		if err == nil && st != last {
			last = st
			stCopy := st
			c.Post(func() { p.ytProgress.Set(toolsHelperProgressText(stCopy)) })
			switch st.Phase {
			case update.ToolsPhaseDone, update.ToolsPhaseFailed, update.ToolsPhaseCancelled:
				p.finishToolsHelperStatus(c, st)
				return
			}
		}
		if time.Now().After(deadline) {
			c.Post(func() {
				p.clearToolsRun()
				p.ytBusy.Store(false)
				p.ytAction.Set(ytAction{})
				p.ytProgress.Set("")
				p.ytNotice.Set(notice{kit.ToneError, "组件更新失败：等待管理员更新器超时"})
			})
			return
		}
	}
}

// finishToolsCanceledCheck ends a canceled version check without downloading.
func (p *Page) finishToolsCanceledCheck(c *ui.Context) {
	c.Post(func() {
		p.clearToolsRun()
		p.ytBusy.Store(false)
		p.ytAction.Set(ytAction{})
		p.ytProgress.Set("")
		p.ytNotice.Set(notice{kit.ToneInfo, "已取消：本次更新检查已取消，可随时重新发起。"})
	})
}

func (p *Page) pathCheckWorker(ctx context.Context, c *ui.Context, st sniff.Status) {
	res := p.checkPathUpdate(ctx, update.ToolsOptions{Dir: st.YTDLPDir})
	if ctx.Err() != nil {
		p.finishToolsCanceledCheck(c)
		return
	}
	var n notice
	switch res.Status {
	case update.StatusNewer:
		n = notice{kit.ToneWarn, fmt.Sprintf("yt-dlp 有新版本：当前 %s，最新 %s。PATH 中的 yt-dlp 可更新：该副本由系统 PATH 管理，请自行更新（如 scoop update yt-dlp）。", versionOrDash(res.Current), versionOrDash(res.Latest))}
	case update.StatusLatest:
		n = notice{kit.ToneSuccess, fmt.Sprintf("已是最新版本：PATH 中的 yt-dlp 已是最新版本（%s）。", versionOrDash(res.Current))}
	case update.StatusSkipped:
		n = notice{kit.ToneInfo, "提示：未检测到 PATH 中的 yt-dlp。"}
	default:
		n = notice{kit.ToneError, "检查更新失败：无法从 GitHub 获取 yt-dlp 最新版本信息，请检查网络或代理后重试；也可前往 https://github.com/yt-dlp/yt-dlp/releases 手动更新 PATH 中的 yt-dlp。"}
	}
	c.Post(func() {
		p.clearToolsRun()
		p.ytBusy.Store(false)
		p.ytAction.Set(ytAction{})
		p.ytProgress.Set("")
		p.ytNotice.Set(n)
	})
}

func (p *Page) toolsCheckWorker(ctx context.Context, c *ui.Context, st sniff.Status) {
	res := p.checkToolsUpdate(ctx, update.ToolsOptions{Dir: st.YTDLPDir})
	if ctx.Err() != nil {
		p.finishToolsCanceledCheck(c)
		return
	}
	anyFailed := res.YtdlpState == update.StatusCheckFailed || res.DenoState == update.StatusCheckFailed
	needed := res.YtdlpNeeded || res.DenoNeeded
	if anyFailed && !needed {
		c.Post(func() {
			p.clearToolsRun()
			p.ytBusy.Store(false)
			p.ytAction.Set(ytAction{})
			p.ytProgress.Set("")
			p.ytNotice.Set(notice{kit.ToneError, "检查更新失败：无法从 GitHub 获取 yt-dlp/Deno 最新版本信息，请检查网络或代理后重试；也可前往 https://github.com/yt-dlp/yt-dlp/releases 手动下载，覆盖程序目录 tools\\yt-dlp\\ 下的 yt-dlp.exe。"})
		})
		return
	}
	if !needed {
		c.Post(func() {
			p.clearToolsRun()
			p.ytBusy.Store(false)
			p.ytAction.Set(ytAction{})
			p.ytProgress.Set("")
			p.ytNotice.Set(notice{kit.ToneSuccess, "已是最新版本：yt-dlp 与 Deno 均已是最新版本，无需更新。"})
		})
		return
	}
	c.Post(func() {
		p.ytAction.Set(ytAction{Busy: true, Kind: ytKindDownload})
		p.ytNotice.Set(notice{kit.ToneInfo, "正在更新 yt-dlp（含 Deno 运行时）…"})
		p.ytProgress.Set("正在准备更新组件…")
	})
	p.toolsDownloadWorker(ctx, c, st)
}

func (p *Page) toolsDownloadWorker(ctx context.Context, c *ui.Context, st sniff.Status) {
	// A restricted install directory (for example Program Files) cannot be
	// written by the normal-privilege process. Use the elevated tools helper
	// immediately, before wasting a download; the in-process path is kept for
	// writable portable installs.
	if err := p.probeToolsDir(st.YTDLPDir); errors.Is(err, update.ErrNeedsElevation) {
		p.runToolsHelper(c)
		return
	}
	if ctx.Err() != nil {
		c.Post(func() { p.finishToolsDownload(c, "", ctx.Err(), "", ctx.Err()) })
		return
	}
	ytStatus, ytErr := p.runDownloadYtdlp(ctx, c, st)
	if errors.Is(ytErr, update.ErrNeedsElevation) && ctx.Err() == nil {
		p.runToolsHelper(c)
		return
	}
	var denoStatus update.Status
	var denoErr error
	if ctx.Err() != nil {
		denoErr = ctx.Err()
	} else {
		denoStatus, denoErr = p.runDownloadDeno(ctx, c, st)
		if errors.Is(denoErr, update.ErrNeedsElevation) && ctx.Err() == nil {
			p.runToolsHelper(c)
			return
		}
	}
	c.Post(func() { p.finishToolsDownload(c, ytStatus, ytErr, denoStatus, denoErr) })
}

func (p *Page) runDownloadYtdlp(ctx context.Context, c *ui.Context, st sniff.Status) (update.Status, error) {
	opts := p.downloadToolsOptions(c, st)
	if p.DownloadYtdlp != nil {
		return p.DownloadYtdlp(ctx, p.HTTPClient, opts)
	}
	return update.DownloadYtdlp(ctx, p.HTTPClient, opts)
}

func (p *Page) runDownloadDeno(ctx context.Context, c *ui.Context, st sniff.Status) (update.Status, error) {
	opts := p.downloadToolsOptions(c, st)
	if p.DownloadDeno != nil {
		return p.DownloadDeno(ctx, p.HTTPClient, opts)
	}
	return update.DownloadDeno(ctx, p.HTTPClient, opts)
}

func componentState(name string, status update.Status, err error) string {
	if errors.Is(err, context.Canceled) {
		return name + " 已取消"
	}
	if err != nil {
		return name + " 失败"
	}
	switch status {
	case update.StatusUpdated:
		return name + " 已更新"
	case update.StatusUpToDate:
		return name + " 已是最新"
	default:
		return name + " 已完成"
	}
}

func (p *Page) finishToolsDownload(c *ui.Context, ytStatus update.Status, ytErr error, denoStatus update.Status, denoErr error) {
	p.clearToolsRun()
	p.ytBusy.Store(false)
	p.ytAction.Set(ytAction{})
	p.ytProgress.Set("")

	ytState := componentState("yt-dlp", ytStatus, ytErr)
	denoState := componentState("Deno", denoStatus, denoErr)
	ytFailed := ytErr != nil && !errors.Is(ytErr, context.Canceled)
	denoFailed := denoErr != nil && !errors.Is(denoErr, context.Canceled)
	allUpToDate := ytErr == nil && denoErr == nil && ytStatus == update.StatusUpToDate && denoStatus == update.StatusUpToDate
	anyUpdated := (ytErr == nil && ytStatus == update.StatusUpdated) || (denoErr == nil && denoStatus == update.StatusUpdated)
	ytCanceled := errors.Is(ytErr, context.Canceled)
	denoCanceled := errors.Is(denoErr, context.Canceled)

	var n notice
	switch {
	case allUpToDate:
		n = notice{kit.ToneSuccess, "已是最新版本：yt-dlp 与 Deno 均已是最新版本，无需更新。"}
	case ytFailed || denoFailed:
		if errors.Is(ytErr, update.ErrNeedsElevation) || errors.Is(denoErr, update.ErrNeedsElevation) {
			n = notice{kit.ToneError, fmt.Sprintf("更新失败：目标目录不可写，需要管理员权限。请以管理员身份运行 Sookit 后重试，或手动前往 https://github.com/yt-dlp/yt-dlp/releases 下载更新。\nyt-dlp：%s\nDeno：%s", ytState, denoState)}
		} else {
			var b strings.Builder
			fmt.Fprintf(&b, "部分更新失败：yt-dlp：%s；Deno：%s。", ytState, denoState)
			if ytFailed {
				fmt.Fprintf(&b, "\nyt-dlp 错误：%v", ytErr)
			}
			if denoFailed {
				fmt.Fprintf(&b, "\nDeno 错误：%v", denoErr)
			}
			n = notice{kit.ToneError, b.String()}
		}
	case ytErr != nil || denoErr != nil:
		// Only user cancellations remain: neutral, not an error.
		if anyUpdated {
			n = notice{kit.ToneInfo, fmt.Sprintf("已取消：%s；%s。已完成的部分更新已保留，可重新发起更新。", ytState, denoState)}
		} else {
			n = notice{kit.ToneInfo, fmt.Sprintf("已取消：%s；%s。可随时重新发起更新。", ytState, denoState)}
		}
	case anyUpdated:
		n = notice{kit.ToneSuccess, fmt.Sprintf("完成：%s；%s。", ytState, denoState)}
	default:
		n = notice{kit.ToneInfo, fmt.Sprintf("%s；%s。", ytState, denoState)}
	}
	p.ytNotice.Set(n)
	if anyUpdated && !ytCanceled && !denoCanceled && p.app != nil {
		p.app.Notify("组件更新完成", fmt.Sprintf("yt-dlp：%s；Deno：%s。", ytState, denoState), func() { p.app.ShowPage("settings") })
	}

	if anyUpdated && p.toolsRefreshing.CompareAndSwap(false, true) {
		gen := p.refreshGen.Add(1)
		p.tools.Update(func(s toolState) toolState {
			s.Probing = true
			s.YtdlpDone = false
			s.DenoDone = false
			return s
		})
		go p.refreshToolsWorker(c, gen)
	}
}

// ---------- Sookit self update ----------

func (p *Page) onCheckSelfUpdate(c *ui.Context) {
	p.startManualSelfUpdateCheck(c)
}

func selfUpdateNotice(res update.SelfUpdateResult, fallbackCurrent string) notice {
	current := strings.TrimSpace(res.Current)
	if current == "" {
		current = fallbackCurrent
	}
	switch res.Status {
	case update.StatusNewer, update.StatusIgnored:
		extra := ""
		if res.Status == update.StatusIgnored {
			extra = "（该版本此前已被忽略）"
		}
		return notice{kit.ToneWarn, fmt.Sprintf("发现新版本 %s（当前 %s）%s。请点击“下载并安装更新”；安装时会请求管理员权限。也可以打开 Release 页面手动下载。", versionOrDash(res.Latest), current, extra)}
	case update.StatusLatest:
		return notice{kit.ToneSuccess, fmt.Sprintf("已是最新版本（当前 %s）。", current)}
	default:
		reason := "未知错误"
		if res.Err != nil && res.Err.Error() != "" {
			reason = res.Err.Error()
		}
		return notice{kit.ToneError, "检查更新失败：" + reason + "。请检查网络或代理后重试，或手动前往 Release 页面查看。"}
	}
}
