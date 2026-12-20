package settingspage

import (
	"context"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sookit/internal/ui/kit"
	"sookit/internal/update"
)

// selfUpdateWatchState owns the one background self-update check loop of the
// mounted page. AutoSelfUpdateChecks is enabled by desktop.setup; tests leave
// it off unless they exercise the schedule.
type selfUpdateWatchState struct {
	once   sync.Once
	cancel context.CancelFunc
}

func (p *Page) startAutoSelfUpdateWatch(c *ui.Context) {
	if !p.AutoSelfUpdateChecks || c == nil {
		return
	}
	p.selfWatch.once.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		p.selfWatch.cancel = cancel
		if p.app != nil {
			p.app.AddCleanup(cancel)
		}
		policy := update.ToolWatchPolicy
		if p.selfUpdatePolicy != nil {
			policy = *p.selfUpdatePolicy
		}
		go p.selfUpdateWatchLoop(ctx, c, policy)
	})
}

func (p *Page) selfUpdateWatchLoop(ctx context.Context, c *ui.Context, policy update.WatchPolicy) {
	delay, failures := policy.Initial, 0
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
		if p.aboutBusy.Peek() || p.selfUpdateBusy.Load() {
			// A manual check or an install owns the update state; retry on the
			// normal cadence instead of racing it.
			delay, failures = policy.NextDelay(true, failures, rand.Float64())
			continue
		}
		res := p.runSelfUpdateCheck(ctx)
		if ctx.Err() != nil {
			return
		}
		c.Post(func() { p.applySelfUpdateResult(res, true) })
		delay, failures = policy.NextDelay(res.Status != update.StatusFailed, failures, rand.Float64())
		if delay <= 0 {
			delay = time.Millisecond
		}
	}
}

func (p *Page) runSelfUpdateCheck(ctx context.Context) update.SelfUpdateResult {
	opts := update.SelfCheckOptions{Current: p.version()}
	if p.app != nil && p.app.Cfg != nil {
		opts.Ignored = p.app.Cfg.LoadIgnoredUpdateVersion()
	}
	if p.CheckSelfUpdate != nil {
		return p.CheckSelfUpdate(ctx, p.HTTPClient, opts)
	}
	return update.CheckSelfUpdate(ctx, p.HTTPClient, opts)
}

func (p *Page) startManualSelfUpdateCheck(c *ui.Context) {
	if c == nil || p.aboutBusy.Peek() || p.selfUpdateBusy.Load() {
		return
	}
	if !p.aboutCheckBusy.CompareAndSwap(false, true) {
		return
	}
	p.aboutBusy.Set(true)
	p.aboutResult.Set(notice{kit.ToneInfo, "正在检查 Sookit 的新版本…"})
	p.releaseURL.Set("")
	p.aboutLatest.Set("")
	p.aboutIgnored.Set(false)
	p.selfUpdateJob.Set(update.SelfUpdateStatus{})
	go func() {
		res := p.runSelfUpdateCheck(context.Background())
		c.Post(func() {
			p.aboutCheckBusy.Store(false)
			p.aboutBusy.Set(false)
			p.applySelfUpdateResult(res, false)
		})
	}()
}

func (p *Page) applySelfUpdateResult(res update.SelfUpdateResult, fromAuto bool) {
	p.aboutResult.Set(selfUpdateNotice(res, p.version()))
	if res.Status == update.StatusNewer || res.Status == update.StatusIgnored {
		p.aboutLatest.Set(strings.TrimSpace(res.Latest))
		p.aboutIgnored.Set(res.Status == update.StatusIgnored || res.Ignored)
		if res.ReleaseURL != "" {
			p.releaseURL.Set(res.ReleaseURL)
		}
		if fromAuto && res.Status == update.StatusNewer && res.Latest != "" && res.Latest != p.selfNotified {
			p.selfNotified = res.Latest
			if p.app != nil {
				body := fmt.Sprintf("Sookit %s 可用（当前 %s）。打开设置页查看并手动确认更新。", res.Latest, p.version())
				p.app.Notify("Sookit 有新版本", body, func() { p.app.ShowPage("settings") })
			}
		}
	}
}

func selfUpdateProgressText(st update.SelfUpdateStatus) string {
	switch st.Phase {
	case "", update.SelfUpdatePhaseStarting:
		return "正在请求管理员权限并准备更新…"
	case update.SelfUpdatePhaseChecking:
		return "正在校验更新…"
	case update.SelfUpdatePhaseDownloading:
		return fmt.Sprintf("正在下载更新：%d%%", st.Percent)
	case update.SelfUpdatePhaseInstalling:
		return "正在安装更新…"
	case update.SelfUpdatePhaseDone:
		return "更新已安装，正在重启 Sookit…"
	case update.SelfUpdatePhaseFailed:
		if st.Message != "" {
			return "更新失败：" + st.Message
		}
		return "更新失败"
	case update.SelfUpdatePhaseCancelled:
		if st.Message != "" {
			return st.Message
		}
		return "已取消更新"
	default:
		return st.Phase
	}
}

// startSelfUpdateInstall asks for UAC once, lets the elevated helper run
// MyGo's signed updater core, and polls its fixed status document. The main
// process stays at the user's original privilege level and relaunches the new
// version after success.
func (p *Page) startSelfUpdateInstall(c *ui.Context) {
	if c == nil || !p.selfUpdateBusy.CompareAndSwap(false, true) {
		return
	}
	p.selfUpdateJob.Set(update.SelfUpdateStatus{Phase: update.SelfUpdatePhaseStarting})
	go func() {
		start := p.StartSelfUpdateHelper
		if start == nil {
			start = update.StartSelfUpdateHelper
		}
		if err := start(); err != nil {
			c.Post(func() {
				p.selfUpdateBusy.Store(false)
				p.selfUpdateJob.Set(update.SelfUpdateStatus{Phase: update.SelfUpdatePhaseFailed, Message: err.Error()})
				p.flash(kit.ToneError, "无法开始更新", err.Error())
			})
			return
		}
		deadline := time.Now().Add(40 * time.Minute)
		var last update.SelfUpdateStatus
		for {
			time.Sleep(160 * time.Millisecond)
			read := p.ReadSelfUpdateStatus
			if read == nil {
				read = update.ReadSelfUpdateStatus
			}
			st, err := read()
			if err == nil && st != last {
				last = st
				stCopy := st
				c.Post(func() { p.applySelfUpdateJobStatus(stCopy) })
				switch st.Phase {
				case update.SelfUpdatePhaseDone, update.SelfUpdatePhaseFailed, update.SelfUpdatePhaseCancelled:
					return
				}
			}
			if time.Now().After(deadline) {
				c.Post(func() {
					p.selfUpdateBusy.Store(false)
					p.selfUpdateJob.Set(update.SelfUpdateStatus{Phase: update.SelfUpdatePhaseFailed, Message: "等待管理员更新器超时"})
				})
				return
			}
		}
	}()
}

func (p *Page) applySelfUpdateJobStatus(st update.SelfUpdateStatus) {
	p.selfUpdateJob.Set(st)
	switch st.Phase {
	case update.SelfUpdatePhaseDone:
		p.selfUpdateBusy.Store(false)
		p.aboutLatest.Set("")
		p.aboutIgnored.Set(false)
		p.aboutResult.Set(notice{kit.ToneSuccess, "更新已安装，正在重启 Sookit…"})
		p.relaunchApp()
	case update.SelfUpdatePhaseFailed, update.SelfUpdatePhaseCancelled:
		p.selfUpdateBusy.Store(false)
	}
}

func (p *Page) cancelSelfUpdateInstall() {
	if !p.selfUpdateBusy.Load() {
		return
	}
	req := p.RequestSelfUpdateCancel
	if req == nil {
		req = update.RequestSelfUpdateCancel
	}
	if err := req(); err != nil {
		p.flash(kit.ToneError, "无法取消更新", err.Error())
	}
}

func (p *Page) relaunchApp() {
	if p.RelaunchApp != nil {
		p.RelaunchApp()
		return
	}
	mygo.App.Relaunch()
}
