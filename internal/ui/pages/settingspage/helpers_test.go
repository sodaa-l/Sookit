package settingspage

import (
	"context"
	"errors"
	"image"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/applog"
	"sookit/internal/browser"
	"sookit/internal/config"
	"sookit/internal/sniff"
	"sookit/internal/ui/kit"
	"sookit/internal/update"
)

const (
	testW = 881
	testH = 640
)

func newTestEnv(t *testing.T) *app.App {
	t.Helper()
	base := t.TempDir()
	tools := filepath.Join(base, "tools")
	ytdlp := filepath.Join(tools, "yt-dlp")
	if err := os.MkdirAll(ytdlp, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VIDEOTOOLBOX_TOOLS_DIR", tools)
	t.Setenv("VIDEOTOOLBOX_YTDLP_DIR", ytdlp)
	t.Setenv("SOOKIT_ROOT", base)
	return &app.App{
		Cfg:     config.New(base),
		Log:     applog.Nop(),
		Version: "0.1.0-mygo",
		Root:    base,
		DataDir: base,
		SniffOpts: sniff.Options{
			ToolsDir: tools,
			YTDLPDir: ytdlp,
			LookPath: func(string) (string, error) { return "", errors.New("not on PATH") },
		},
	}
}

// applyTestDefaults installs in-memory fakes for every OS or network side
// effect. Individual tests override what they exercise.
func applyTestDefaults(p *Page, a *app.App) {
	p.AutostartEnabled = func() (bool, string) { return false, "" }
	p.AutostartEnable = func(string) error { return nil }
	p.AutostartDisable = func() error { return nil }
	p.Executable = func() (string, error) { return filepath.Join(a.Root, "Sookit.exe"), nil }
	p.CancelShutdown = func() {}
	p.Diagnose = func(browser.DiagnoseOptions) browser.Diagnosis { return browser.Diagnosis{OK: true} }
	p.Repair = func(browser.RepairOptions) error { return nil }
	p.VersionProbe = func(tool string) (string, error) {
		switch tool {
		case "ffmpeg":
			return "7.1.1", nil
		case "aria2c":
			if fileExists(defaultAria2cPath()) {
				return "1.37.0", nil
			}
			return "", errors.New("aria2c.exe 不存在")
		default:
			return "", errors.New("未安装")
		}
	}
	p.CheckToolsUpdate = func(context.Context, *http.Client, update.ToolsOptions) update.ToolsUpdateCheck {
		return update.ToolsUpdateCheck{YtdlpState: update.StatusUpToDate, DenoState: update.StatusUpToDate}
	}
	p.CheckPathUpdate = func(context.Context, *http.Client, update.ToolsOptions) update.ToolVersionCheck {
		return update.ToolVersionCheck{Status: update.StatusSkipped}
	}
	p.DownloadYtdlp = func(context.Context, *http.Client, update.ToolsOptions) (update.Status, error) {
		return update.StatusUpToDate, nil
	}
	p.DownloadDeno = func(context.Context, *http.Client, update.ToolsOptions) (update.Status, error) {
		return update.StatusUpToDate, nil
	}
	p.CheckSelfUpdate = func(_ context.Context, _ *http.Client, opts update.SelfCheckOptions) update.SelfUpdateResult {
		return update.SelfUpdateResult{Status: update.StatusLatest, Current: opts.Current}
	}
}

// buildTestPage prepares an isolated app and settings page. before runs
// before config state is read; configure runs after the test defaults and
// before New's initial state is loaded.
func buildTestPage(t *testing.T, before func(*app.App), configure func(*Page)) (*app.App, *Page) {
	t.Helper()
	a := newTestEnv(t)
	if before != nil {
		before(a)
	}
	p := newPage(a, func(p *Page) {
		applyTestDefaults(p, a)
		if configure != nil {
			configure(p)
		}
	})
	t.Cleanup(func() { _ = kit.ApplyAccent(kit.DefaultAccent) })
	return a, p
}

func mountTest(t *testing.T, p *Page) *ui.Tester {
	t.Helper()
	// Mirror Host.View, which installs kit.InstallTheme before the page view
	// so accent changes re-apply the follow-system theme pair.
	tt := ui.NewTester(func() {
		kit.InstallTheme(ui.Current())
		p.View()
	}, testW, testH)
	t.Cleanup(tt.Close)
	return tt
}

func waitFor(t *testing.T, tt *ui.Tester, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		tt.Frame()
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s\ntexts: %q", what, tt.Texts())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func waitText(t *testing.T, tt *ui.Tester, sub string) {
	t.Helper()
	waitFor(t, tt, "text "+sub, func() bool { return tt.HasText(sub) })
}

func clickLabel(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %q: %v\ntexts: %q", label, err, tt.Texts())
	}
}

// scrollIntoView scrolls the page's ScrollView until the middle of the
// element labeled or showing s is inside the window.
func scrollIntoView(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	for i := 0; i < 120; i++ {
		r, ok := tt.Find(label)
		if ok && r.Y >= 6 && r.Y+r.H <= testH-6 {
			return
		}
		dy := float32(240)
		if ok && r.Y < 6 {
			dy = -240
		}
		tt.Scroll(ui.Point{X: testW / 2, Y: testH / 2}, 0, dy)
	}
	r, ok := tt.Find(label)
	t.Fatalf("could not scroll %q into view (found=%v rect=%+v)", label, ok, r)
}

func clickVisible(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	scrollIntoView(t, tt, label)
	clickLabel(t, tt, label)
}

func chooseOption(t *testing.T, tt *ui.Tester, selectLabel, option string) {
	t.Helper()
	clickVisible(t, tt, selectLabel)
	if err := tt.Click(option); err != nil {
		t.Fatalf("choose %q in %q: %v\ntexts: %q", option, selectLabel, err, tt.Texts())
	}
}

func accessNamed(t *testing.T, tt *ui.Tester, name string) ui.AccessInfo {
	t.Helper()
	info, ok := tt.AccessNamed(name)
	if !ok {
		t.Fatalf("accessible element %q not found\ntexts: %q", name, tt.Texts())
	}
	return info
}

// breakConfigPath makes every later config save fail without touching any
// real user directory: the store's target path becomes a directory.
func breakConfigPath(t *testing.T, a *app.App) {
	t.Helper()
	path := a.Cfg.Path()
	_ = os.Remove(path)
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func averageLuminance(img *image.RGBA) float64 {
	b := img.Bounds()
	var sum, n float64
	for y := b.Min.Y; y < b.Max.Y; y += 11 {
		for x := b.Min.X; x < b.Max.X; x += 11 {
			c := img.RGBAAt(x, y)
			sum += 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return sum / n
}

// recvString waits for one hook notification.
func recvString(t *testing.T, ch <-chan string) string {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(4 * time.Second):
		t.Fatalf("timeout waiting for hook call")
		return ""
	}
}
