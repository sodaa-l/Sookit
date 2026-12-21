package settingspage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/browser"
	"sookit/internal/paths"
	"sookit/internal/ui/kit"
)

const chromeExtensionsURL = "chrome://extensions/"

var errBrowserLocked = errors.New("浏览器扩展开关当前不可用")

const (
	diagChecking   = "checking"
	diagRepairing  = "repairing"
	diagOK         = "ok"
	diagRepairable = "repairable"
	diagBroken     = "broken"
)

// defaultLayout derives the browser bridge layout from the running
// executable and the project root. A packaged build keeps browser-extension
// next to the executable; a source checkout keeps it at the project root and
// builds the bridge under build/browser-bridge.
func defaultLayout(a *app.App) browser.Layout {
	root := paths.AppRoot()
	if a != nil && strings.TrimSpace(a.Root) != "" {
		root = a.Root
	}
	exe, _ := os.Executable()
	return deriveLayout(exe, root)
}

// deriveLayout decides packaged (Frozen) versus source layout. App.Root is
// paths.AppRoot(), which itself resolves to the executable directory when a
// packaged tools directory sits beside the executable, so "executable dir !=
// root" alone cannot tell the two apart. A source checkout next to the
// executable (go.mod / internal/browser / .git) always stays in source mode;
// otherwise an executable directory holding the packaged tools or extension
// is treated as a packaged install. This remains correct in both layouts if
// a packaged install is missing its browser-extension and needs reinstall.
func deriveLayout(exe, root string) browser.Layout {
	frozen := false
	if strings.TrimSpace(exe) != "" && strings.TrimSpace(root) != "" {
		exeDir := filepath.Dir(exe)
		if samePath(exeDir, root) {
			frozen = (dirExists(filepath.Join(exeDir, "tools")) || dirExists(filepath.Join(exeDir, "browser-extension"))) && !sourceCheckoutDir(exeDir)
		} else {
			frozen = !sourceCheckoutDir(exeDir) &&
				(dirExists(filepath.Join(exeDir, "tools")) || dirExists(filepath.Join(exeDir, "browser-extension")))
		}
	}
	return browser.Layout{Frozen: frozen, Executable: exe, ProjectRoot: root}
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func sourceCheckoutDir(dir string) bool {
	for _, marker := range []string{"go.mod", "internal" + string(filepath.Separator) + "browser", ".git"} {
		if pathExists(filepath.Join(dir, marker)) {
			return true
		}
	}
	return false
}

func samePath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return false
	}
	return strings.EqualFold(filepath.Clean(absA), filepath.Clean(absB))
}

func (p *Page) currentLayout() browser.Layout {
	if p.Layout != nil {
		return p.Layout()
	}
	return defaultLayout(p.app)
}

// elideMiddle shortens a long path in the middle while keeping the final
// directory name intact, so the user still sees which folder to select.
func elideMiddle(path string, max int) string {
	r := []rune(path)
	if max < 8 || len(r) <= max {
		return path
	}
	tail := max / 2
	if idx := strings.LastIndexAny(path, "\\/"); idx >= 0 {
		seg := []rune(path[idx:])
		if len(seg) <= max-6 {
			tail = len(seg)
		}
	}
	if tail > max-5 {
		tail = max - 5
	}
	if tail < 1 {
		tail = 1
	}
	head := max - tail - 1
	if head < 3 {
		head = 3
	}
	return string(r[:head]) + "…" + string(r[len(r)-tail:])
}

func (p *Page) viewBrowser(c *ui.Context) {
	sectionTitle("浏览器扩展")
	kit.Card("", func() {
		p.viewBrowserToggle()
		rowDivider()
		p.viewBrowserGuide(c)
		rowDivider()
		p.viewBrowserDiagnose(c)
	}).Key("browser-settings-card")
}

func (p *Page) viewBrowserToggle() {
	p.settingRow("允许浏览器扩展调用 Sookit", "扩展页面上的 Sookit 按钮通过本机桥接调用桌面端；关闭后所有浏览器请求都会被拒绝。", func() {
		ui.Switch(p.browserEnabled, "").Label("浏览器扩展开关").Key("browser-enabled").
			Disabled(func() bool { return p.browserLocked }).
			Tooltip("此开关只控制 Sookit 是否接收请求；扩展自身启停由 Chrome 管理。")
	})
}

func (p *Page) viewBrowserGuide(c *ui.Context) {
	ui.Text("Chrome 扩展").Style(kit.CardTitleStyle)
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Text("扩展已随安装包提供，首次使用需在 Chrome 中手动加载").Style(
			s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.BreakAll(true),
		)
		ui.Show(func() bool { return !p.guideOpen.Get() }, func() {
			ui.PrimaryButton("安装引导").Key("browser-guide-toggle").OnClick(func() { p.guideOpen.Set(true) })
		}, func() {
			ui.Button("收起引导").Key("browser-guide-toggle").OnClick(func() { p.guideOpen.Set(false) })
		})
	})
	ui.Show(p.guideOpen.Get, func() { p.viewGuideBody(c) }, nil)
}

func (p *Page) viewGuideBody(c *ui.Context) {
	dir := p.currentLayout().ExtensionDir()
	found := dirExists(dir)
	prefix := "未找到扩展目录"
	if found {
		prefix = "扩展目录"
	}
	rowDivider()
	p.guideStep(1, "打开扩展管理", "在 Chrome 地址栏输入下方地址", func() {
		guideChip(func() {
			ui.Text(chromeExtensionsURL).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.Font("monospace"), s.SingleLine(true))
			ui.Button("复制地址").Key("browser-copy-url").OnClick(func() {
				p.copyText(c, chromeExtensionsURL, "Chrome 扩展页地址已复制。")
			})
		})
	})
	p.guideStep(2, "开启开发者模式", "打开页面右上角的开发者模式开关", nil)
	p.guideStep(3, "加载扩展", "点击“加载已解压的扩展程序”，选择扩展目录", func() {
		guideChip(func() {
			ui.Text(prefix).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.Text(elideMiddle(dir, 44)).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.SingleLine(true)).Tooltip(dir).Key("browser-extension-path")
			ui.Button("复制路径").Key("browser-copy-path").OnClick(func() {
				p.copyText(c, dir, "扩展目录路径已复制。")
			})
			ui.Button("打开文件夹").Key("browser-open-extension").OnClick(func() {
				p.openExtensionFolder(dir)
			})
		})
	})
	p.guideStep(4, "返回 YouTube 验证", "刷新 YouTube 视频页并点击 Sookit", nil)
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Start), s.Padding(36, 0, 0, 0)).Children(func() {
		ui.Icon(kit.Get("info")).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Text("扩展更新后，在 Chrome 扩展页重新加载并刷新视频页").Style(
			s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.4), s.BreakAll(true),
		)
	})
}

func (p *Page) guideStep(n int, title, detail string, extra func()) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Start)).Children(func() {
		ui.Box().Style(
			s.Width(24), s.Height(24), s.Radius(12), s.NoShrink(true),
			s.Background(s.Palette.Accent.Alpha(0.14)), s.Align(s.Center), s.Justify(s.Center),
		).Children(func() {
			ui.Text(fmt.Sprintf("%d", n)).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
			ui.Text(title).Style(s.FontSize(14), s.FontWeight(s.Semibold))
			ui.Text(detail).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.4), s.BreakAll(true))
			if extra != nil {
				extra()
			}
		})
	})
}

func guideChip(body func()) {
	ui.Row().Style(
		s.Width(s.Fill), s.Gap(8), s.Padding(6, 10), s.Radius(8),
		s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Align(s.Center),
	).Children(body)
}

func (p *Page) openExtensionFolder(dir string) {
	if !dirExists(dir) {
		p.flash(kit.ToneError, "找不到扩展目录", "未找到扩展目录："+dir)
		return
	}
	if err := p.openFolder(dir); err != nil {
		p.flash(kit.ToneError, "无法打开文件夹", fmt.Sprintf("系统未能打开扩展目录：%s（%v）", dir, err))
	}
}

func (p *Page) openFolder(path string) error {
	if p.OpenFolder != nil {
		return p.OpenFolder(path)
	}
	if p.app == nil || p.app.Hooks.OpenFolder == nil {
		return errors.New("当前环境未提供打开文件夹的能力")
	}
	return p.app.Hooks.OpenFolder(path)
}

func (p *Page) viewBrowserDiagnose(c *ui.Context) {
	ui.Text("本机组件").Style(kit.CardTitleStyle)
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(func() string { return diagStatusText(p.diagPhase.Get()) }).Style(
			s.Grow(1), s.MinWidth(0), s.FontSize(14), s.FontWeight(s.Medium), s.BreakAll(true),
			s.Dynamic(func() s.Attr {
				switch p.diagPhase.Get() {
				case diagOK:
					return s.TextColor(s.Palette.Success)
				case diagRepairable:
					return s.TextColor(s.Palette.Warning)
				case diagBroken:
					return s.TextColor(s.Palette.Danger)
				default:
					return s.TextColor(s.Palette.TextMuted)
				}
			}),
		).Key("browser-components-status")
		ui.Button("重新检查").Key("browser-recheck").
			Disabled(func() bool {
				ph := p.diagPhase.Get()
				return ph == diagChecking || ph == diagRepairing
			}).OnClick(func() { p.onRecheck(c) })
		ui.Show(func() bool {
			ph := p.diagPhase.Get()
			return ph == diagRepairable || ph == diagRepairing
		}, func() {
			ui.PrimaryButton(func() string {
				if p.diagPhase.Get() == diagRepairing {
					return "修复中…"
				}
				return "修复"
			}).Key("browser-repair").
				Disabled(func() bool { return p.diagPhase.Get() == diagRepairing }).
				OnClick(func() { p.onRepair(c) })
		})
	})
	ui.Show(func() bool {
		ph := p.diagPhase.Get()
		return (ph == diagRepairable || ph == diagBroken) && len(p.diagIssues.Get()) > 0
	}, func() {
		ui.Column().Style(
			s.Width(s.Fill), s.Gap(4), s.Padding(10, 12), s.Radius(8),
			s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Show(func() bool { return p.diagPhase.Get() == diagBroken }, func() {
				ui.Text("组件文件不完整或检查失败，请尝试重新安装 Sookit。").Style(
					s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.BreakAll(true),
				)
			})
			ui.Text(func() string { return "• " + strings.Join(p.diagIssues.Get(), "\n• ") }).Style(
				s.FontSize(13), s.LineHeight(1.5), s.TextColor(s.Palette.TextMuted), s.BreakAll(true),
			).Selectable().Key("browser-diagnose-details")
		})
	})
}

func diagStatusText(phase string) string {
	switch phase {
	case diagChecking:
		return "正在检查本机组件…"
	case diagRepairing:
		return "正在修复浏览器桥接…"
	case diagOK:
		return "扩展文件完整 · 浏览器桥接正常"
	case diagRepairable:
		return "浏览器桥接需要修复"
	default:
		return "本机组件需要处理"
	}
}

func (p *Page) diagnoseNow() browser.Diagnosis {
	layout := p.currentLayout()
	if p.Diagnose != nil {
		return p.Diagnose(browser.DiagnoseOptions{Layout: layout})
	}
	read := p.ReadRegistry
	if read == nil {
		read = browser.ReadRegistryEntries
	}
	entries, err := read()
	if err != nil {
		entries = []browser.RegistryEntry{{Error: "无法读取 Chrome 本机桥接注册项：" + err.Error()}}
	} else if entries == nil {
		// A non-nil empty slice tells browser.Diagnose the registry really is
		// empty, instead of letting it enumerate the live registry again.
		entries = []browser.RegistryEntry{}
	}
	return browser.Diagnose(browser.DiagnoseOptions{Layout: layout, RegistryEntries: entries})
}

func (p *Page) applyDiagnosis(d browser.Diagnosis) {
	issues := append([]string(nil), d.Issues...)
	p.diagIssues.Set(issues)
	switch {
	case d.OK:
		p.diagPhase.Set(diagOK)
	case d.CanRepair:
		p.diagPhase.Set(diagRepairable)
	default:
		p.diagPhase.Set(diagBroken)
	}
}

// launchDiagnose runs browser.Diagnose in the background. claimed says the
// caller already holds diagBusy. It never writes signals on the UI thread.
func (p *Page) launchDiagnose(c *ui.Context, claimed bool) {
	if !claimed && !p.diagBusy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		d := p.diagnoseNow()
		c.Post(func() {
			p.diagBusy.Store(false)
			p.applyDiagnosis(d)
		})
	}()
}

func (p *Page) onRecheck(c *ui.Context) {
	if !p.diagBusy.CompareAndSwap(false, true) {
		return
	}
	p.diagPhase.Set(diagChecking)
	p.launchDiagnose(c, true)
}

func (p *Page) runRepair() error {
	layout := p.currentLayout()
	if p.Repair != nil {
		return p.Repair(browser.RepairOptions{Layout: layout})
	}
	return browser.Repair(browser.RepairOptions{Layout: layout})
}

func (p *Page) onRepair(c *ui.Context) {
	if !p.diagBusy.CompareAndSwap(false, true) {
		return
	}
	p.diagPhase.Set(diagRepairing)
	go func() {
		repairErr := p.runRepair()
		d := p.diagnoseNow()
		c.Post(func() {
			p.diagBusy.Store(false)
			p.applyDiagnosis(d)
			if repairErr == nil && d.OK {
				p.flash(kit.ToneSuccess, "修复成功", "浏览器桥接已修复。")
				return
			}
			reason := ""
			if repairErr != nil {
				reason = repairErr.Error()
			} else if len(d.Issues) > 0 {
				reason = strings.Join(d.Issues, "；")
			}
			if reason == "" {
				reason = "请重试，仍无法修复时请重新安装 Sookit。"
			}
			p.flash(kit.ToneError, "修复失败", reason)
		})
	}()
}
