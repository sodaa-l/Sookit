package settingspage

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
)

// selfUpdater returns the MyGo native updater adapter, or nil when this
// build cannot update itself and the manual Release-page check applies.
func (p *Page) selfUpdater() app.SelfUpdater {
	if p.app == nil {
		return nil
	}
	return p.app.SelfUpdate
}

// syncSelfUpdate mirrors the updater plugin's preferences (which may have
// changed in its own update window) into the settings signals. The plugin
// calls OnChange on the main thread.
func (p *Page) syncSelfUpdate() {
	su := p.selfUpdater()
	if su == nil {
		return
	}
	if p.autoChecks != nil {
		if v := su.AutomaticChecks(); p.autoChecks.Peek() != v {
			p.autoChecks.Set(v)
		}
	}
	if p.autoDownloads != nil {
		if v := su.AutomaticDownloads(); p.autoDownloads.Peek() != v {
			p.autoDownloads.Set(v)
		}
	}
	if p.selfUpdateRev != nil {
		p.selfUpdateRev.Update(func(v int) int { return v + 1 })
	}
}

func formatSelfUpdateTime(t time.Time) string {
	if t.IsZero() {
		return "尚未检查"
	}
	return t.Local().Format("2006-01-02 15:04")
}

// viewNativeSelfUpdate renders the MyGo updater controls inside the About
// card. The plugin owns the update window, schedule and download/install
// state; the page reads them through app.SelfUpdate and refreshes through
// selfUpdateRev (bumped by updater.OnChange).
func (p *Page) viewNativeSelfUpdate() {
	su := p.selfUpdater()
	if su == nil {
		return
	}
	ui.Show(func() bool {
		return p.selfUpdateRev.Get() >= 0 && strings.TrimSpace(su.AvailableVersion()) != ""
	}, func() {
		ui.Text(func() string {
			p.selfUpdateRev.Get()
			return "有新版本 " + strings.TrimSpace(su.AvailableVersion()) + " 可用"
		}).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.Accent)).
			Key("about-update-available")
	})
	ui.Show(func() bool {
		p.selfUpdateRev.Get()
		return !su.LastCheck().IsZero()
	}, func() {
		ui.Text(func() string {
			p.selfUpdateRev.Get()
			return "上次检查：" + formatSelfUpdateTime(su.LastCheck())
		}).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted)).
			Key("about-update-lastcheck")
	})
	rowDivider()
	p.settingRow("自动检查更新", "启动后约 10 秒检查，此后每天检查一次。", func() {
		ui.Switch(p.autoChecks, "").Label("自动检查更新开关").Key("update-automatic-checks")
	})
	rowDivider()
	p.settingRow("自动下载并安装", "在后台下载并安装新版本，下次启动 Sookit 时生效。", func() {
		ui.Switch(p.autoDownloads, "").Label("自动下载并安装开关").Key("update-automatic-downloads").
			Disabled(func() bool { return !p.autoChecks.Get() })
	})
}
