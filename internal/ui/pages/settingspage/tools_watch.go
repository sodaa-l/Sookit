package settingspage

import (
	"context"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"sookit/internal/ui/kit"
	"sookit/internal/update"
)

// toolsWatchState is the lifecycle of the legacy-timed background check for
// the active yt-dlp/Deno source. The last*Key fields are UI-thread only and
// suppress repeated notifications for the same found version.
type toolsWatchState struct {
	once         sync.Once
	cancel       context.CancelFunc
	lastToolsKey string
	lastPathKey  string
	// policy overrides update.ToolWatchPolicy for deterministic tests.
	policy *update.WatchPolicy
}

type toolsWatchResult struct {
	source string // "tools", "path" or "" when no yt-dlp is installed
	ok     bool
	tools  update.ToolsUpdateCheck
	path   update.ToolVersionCheck
}

// startAutoToolsWatch starts the background component update check once,
// after View mounted with its UI context. buildPageSet turns AutoUpdateChecks
// on for the real app; headless tests leave it off unless they test it.
func (p *Page) startAutoToolsWatch(c *ui.Context) {
	if !p.AutoUpdateChecks || c == nil {
		return
	}
	p.toolsWatch.once.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		p.toolsWatch.cancel = cancel
		if p.app != nil {
			p.app.AddCleanup(cancel)
		}
		policy := update.ToolWatchPolicy
		if p.toolsWatch.policy != nil {
			policy = *p.toolsWatch.policy
		}
		go p.toolsWatchLoop(ctx, c, policy)
	})
}

// toolsWatchLoop checks the active yt-dlp/Deno source, then waits for the
// next check: 2s after launch, 4h ±15% after success, 5m doubling to 1h
// after failure (the old PyQt6 policy).
func (p *Page) toolsWatchLoop(ctx context.Context, c *ui.Context, policy update.WatchPolicy) {
	delay := policy.Initial
	failures := 0
	for {
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if ctx.Err() != nil {
			return
		}
		res := p.runToolsWatchOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if c != nil {
			c.Post(func() {
				if ctx.Err() != nil {
					return
				}
				p.applyToolsWatchResult(res)
			})
		}
		delay, failures = policy.NextDelay(res.ok, failures, rand.Float64())
		if delay <= 0 {
			delay = time.Millisecond
		}
	}
}

// runToolsWatchOnce checks whichever yt-dlp source is active. Sources never
// overlap: built-in tools win, PATH is only checked when no built-in copy
// exists. A missing tool is an idle success (nothing to update yet), while
// an actual lookup failure drives the backoff.
func (p *Page) runToolsWatchOnce(ctx context.Context) toolsWatchResult {
	st := p.toolStatus()
	opts := update.ToolsOptions{Dir: st.YTDLPDir}
	switch st.Source {
	case "tools":
		res := p.checkToolsUpdate(ctx, opts)
		ok := res.YtdlpState != update.StatusCheckFailed && res.DenoState != update.StatusCheckFailed
		return toolsWatchResult{source: "tools", ok: ok, tools: res}
	case "path":
		res := p.checkPathUpdate(ctx, opts)
		return toolsWatchResult{source: "path", ok: res.Status != update.StatusFailed, path: res}
	default:
		return toolsWatchResult{ok: true}
	}
}

func toolNeedPhrase(name, current, latest string, state update.Status) string {
	if state == update.StatusInstall {
		return name + " 未安装"
	}
	return fmt.Sprintf("%s 有新版本：当前 %s，最新 %s", name, versionOrDash(current), versionOrDash(latest))
}

func toolsNeedPhrases(res update.ToolsUpdateCheck) []string {
	var parts []string
	if res.YtdlpNeeded {
		parts = append(parts, toolNeedPhrase("yt-dlp", res.YtdlpCurrent, res.YtdlpLatest, res.YtdlpState))
	}
	if res.DenoNeeded {
		parts = append(parts, toolNeedPhrase("Deno", res.DenoCurrent, res.DenoLatest, res.DenoState))
	}
	return parts
}

func toolsAutoNotice(res update.ToolsUpdateCheck) string {
	parts := toolsNeedPhrases(res)
	if len(parts) == 0 {
		return ""
	}
	return "自动检查：" + strings.Join(parts, "；") + "。可点击“下载/更新”。"
}

func (p *Page) applyToolsWatchResult(res toolsWatchResult) {
	switch res.source {
	case "tools":
		if text := toolsAutoNotice(res.tools); text != "" {
			if !p.ytBusy.Load() && !p.ytNoticeManual.Load() {
				p.ytNotice.Set(notice{kit.ToneWarn, text})
			}
		} else if res.ok && !p.ytBusy.Load() && !p.ytNoticeManual.Load() {
			p.ytNotice.Set(notice{})
		}
		p.notifyToolsWatch(res)
	case "path":
		if res.path.Status == update.StatusNewer {
			if !p.ytBusy.Load() && !p.ytNoticeManual.Load() {
				p.ytNotice.Set(notice{kit.ToneWarn, fmt.Sprintf("自动检查：PATH 中的 yt-dlp 可更新：当前 %s，最新 %s。请自行更新（该副本由系统 PATH 管理）。", versionOrDash(res.path.Current), versionOrDash(res.path.Latest))})
			}
			p.notifyToolsWatch(res)
		} else if res.ok && !p.ytBusy.Load() && !p.ytNoticeManual.Load() {
			p.ytNotice.Set(notice{})
		}
	}
}

// notifyToolsWatch sends the one-per-session toast for a newly found version
// and routes its click to the settings page. app.Notify applies the existing
// toast switch and foreground-window gate.
func (p *Page) notifyToolsWatch(res toolsWatchResult) {
	if p.app == nil {
		return
	}
	var key, title, body string
	switch res.source {
	case "tools":
		parts := toolsNeedPhrases(res.tools)
		if len(parts) == 0 {
			return
		}
		key = fmt.Sprintf("%v|%s|%s|%s|%s|%s|%s", parts, res.tools.YtdlpState, res.tools.YtdlpLatest, res.tools.DenoState, res.tools.DenoLatest, res.tools.YtdlpCurrent, res.tools.DenoCurrent)
		if key == p.toolsWatch.lastToolsKey {
			return
		}
		p.toolsWatch.lastToolsKey = key
		if res.tools.YtdlpNeeded && res.tools.DenoNeeded {
			title = "yt-dlp / Deno 有更新"
		} else if res.tools.YtdlpNeeded {
			title = "yt-dlp 有新版本"
		} else {
			title = "Deno 有新版本"
		}
		body = strings.Join(parts, "；") + "。请前往设置 → 依赖更新 下载/更新。"
	case "path":
		if res.path.Status != update.StatusNewer {
			return
		}
		key = res.path.Current + "->" + res.path.Latest
		if key == p.toolsWatch.lastPathKey {
			return
		}
		p.toolsWatch.lastPathKey = key
		title = "yt-dlp 有新版本"
		body = fmt.Sprintf("PATH 中的 yt-dlp 可更新：当前 %s，最新 %s。请自行更新（该副本由系统 PATH 管理）。", versionOrDash(res.path.Current), versionOrDash(res.path.Latest))
	default:
		return
	}
	p.app.Notify(title, body, func() { p.app.ShowPage("settings") })
}
