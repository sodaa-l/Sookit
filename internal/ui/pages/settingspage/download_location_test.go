package settingspage

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"sookit/internal/app"
	"sookit/internal/config"
	"sookit/internal/ui/kit"
)

func saveCustomLocation(t *testing.T, a *app.App, dir string) {
	t.Helper()
	if err := a.Cfg.SaveDownloadLocation(config.DownloadLocation{Mode: config.DownloadLocationCustom, CustomDir: dir}); err != nil {
		t.Fatalf("seed custom download location: %v", err)
	}
}

func TestSettingsSectionOrderPlacesDownloadBelowGeneral(t *testing.T) {
	_, p := buildTestPage(t, nil, nil)
	tt := mountTest(t, p)
	waitText(t, tt, "FFmpeg  —  7.1.1")
	want := []string{"常规", "下载设置", "浏览器扩展", "依赖更新", "个性化", "关于"}
	got := make([]string, 0, len(want))
	for _, text := range tt.Texts() {
		if slices.Contains(want, text) {
			got = append(got, text)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("settings section order = %v, want %v (download settings directly below general)", got, want)
	}
}

func TestDefaultDownloadLocationRendersSystemAndSavedCustom(t *testing.T) {
	a, p := buildTestPage(t, nil, nil)
	tt := mountTest(t, p)
	waitText(t, tt, "当前使用系统“下载”文件夹："+p.systemDownloadsDir)
	if info := accessNamed(t, tt, "默认下载位置选择"); info.Value != defaultDirSystem || info.Disabled {
		t.Fatalf("initial default location = %q disabled=%v, want %q enabled", info.Value, info.Disabled, defaultDirSystem)
	}
	if loc := a.Cfg.LoadDownloadLocation(); loc.Mode != config.DownloadLocationSystem || loc.CustomDir != "" {
		t.Fatalf("initial saved location = %+v, want system with no custom path", loc)
	}
	if got := a.DefaultDownloadDir(); got != p.systemDownloadsDir {
		t.Fatalf("initial effective default = %q, want system %q", got, p.systemDownloadsDir)
	}

	custom := filepath.Join(t.TempDir(), "已保存的自定义下载")
	a2, p2 := buildTestPage(t, func(a *app.App) { saveCustomLocation(t, a, custom) }, nil)
	tt2 := mountTest(t, p2)
	waitText(t, tt2, custom)
	if info := accessNamed(t, tt2, "默认下载位置选择"); info.Value != defaultDirCustom {
		t.Fatalf("loaded default location = %q, want %q", info.Value, defaultDirCustom)
	}
	if got := a2.DefaultDownloadDir(); got != custom {
		t.Fatalf("loaded effective default = %q, want %q", got, custom)
	}
}

func TestDefaultDownloadLocationPickChangeAndSwitchBack(t *testing.T) {
	a, p := buildTestPage(t, nil, nil)
	chosen := filepath.Join(t.TempDir(), "默认下载 新目录")
	next := filepath.Join(t.TempDir(), "第二个默认目录")
	picks := make(chan string, 2)
	picks <- chosen
	picks <- next
	starts := make(chan string, 4)
	var calls atomic.Int32
	p.PickDownloadDir = func(start string) (string, error) {
		calls.Add(1)
		starts <- start
		return <-picks, nil
	}
	tt := mountTest(t, p)
	waitText(t, tt, "当前使用系统“下载”文件夹："+p.systemDownloadsDir)

	chooseOption(t, tt, "默认下载位置选择", defaultDirCustom)
	waitFor(t, tt, "first custom location saved", func() bool {
		return !p.downloadDirBusy.Peek() && a.Cfg.LoadDownloadLocation().Mode == config.DownloadLocationCustom
	})
	if info := accessNamed(t, tt, "默认下载位置选择"); info.Value != defaultDirCustom {
		t.Fatalf("shown default location = %q, want %q", info.Value, defaultDirCustom)
	}
	if loc := a.Cfg.LoadDownloadLocation(); loc.CustomDir != chosen {
		t.Fatalf("saved custom location = %+v, want %q", loc, chosen)
	}
	if got := a.DefaultDownloadDir(); got != chosen {
		t.Fatalf("effective default after picking = %q, want %q", got, chosen)
	}
	if info, err := os.Stat(chosen); err != nil || !info.IsDir() {
		t.Fatalf("picked default folder was not created: %v", err)
	}
	if got := <-starts; got != p.systemDownloadsDir {
		t.Fatalf("initial picker directory = %q, want system Downloads %q", got, p.systemDownloadsDir)
	}
	waitText(t, tt, chosen)

	clickVisible(t, tt, "选择文件夹…")
	waitFor(t, tt, "changed custom location saved", func() bool {
		return !p.downloadDirBusy.Peek() && a.Cfg.LoadDownloadLocation().CustomDir == next
	})
	if got := <-starts; got != chosen {
		t.Fatalf("second picker directory = %q, want existing custom %q", got, chosen)
	}
	if got := a.DefaultDownloadDir(); got != next {
		t.Fatalf("effective default after change = %q, want %q", got, next)
	}
	waitText(t, tt, next)

	chooseOption(t, tt, "默认下载位置选择", defaultDirSystem)
	waitFor(t, tt, "switch back to system", func() bool {
		loc := a.Cfg.LoadDownloadLocation()
		return !p.downloadDirBusy.Peek() && loc.Mode == config.DownloadLocationSystem && p.defaultDirMode.Peek() == defaultDirSystem
	})
	if loc := a.Cfg.LoadDownloadLocation(); loc.CustomDir != next {
		t.Fatalf("switching to system lost custom path: %+v", loc)
	}
	if got := a.DefaultDownloadDir(); got != p.systemDownloadsDir {
		t.Fatalf("effective system default = %q, want %q", got, p.systemDownloadsDir)
	}
	waitText(t, tt, "当前使用系统“下载”文件夹："+p.systemDownloadsDir)

	chooseOption(t, tt, "默认下载位置选择", defaultDirCustom)
	waitFor(t, tt, "reuse saved custom location", func() bool {
		return !p.downloadDirBusy.Peek() && p.defaultDirMode.Peek() == defaultDirCustom && a.DefaultDownloadDir() == next
	})
	if got := calls.Load(); got != 2 {
		t.Fatalf("picker calls = %d, want 2 (switching back must reuse saved custom path)", got)
	}
	if len(starts) != 0 {
		t.Fatalf("picker unexpectedly opened %d extra times", len(starts))
	}
	if loc := a.Cfg.LoadDownloadLocation(); loc.Mode != config.DownloadLocationCustom || loc.CustomDir != next {
		t.Fatalf("reused custom location = %+v, want %q", loc, next)
	}
}

func TestDefaultDownloadLocationCancelAndPickerErrorKeepSystemMode(t *testing.T) {
	a, p := buildTestPage(t, nil, nil)
	var fail atomic.Bool
	p.PickDownloadDir = func(string) (string, error) {
		if fail.Load() {
			return "", errors.New("对话框不可用")
		}
		return "", nil
	}
	tt := mountTest(t, p)
	waitText(t, tt, "当前使用系统“下载”文件夹："+p.systemDownloadsDir)

	chooseOption(t, tt, "默认下载位置选择", defaultDirCustom)
	waitFor(t, tt, "picker cancel rollback", func() bool {
		return !p.downloadDirBusy.Peek() && p.defaultDirMode.Peek() == defaultDirSystem
	})
	if loc := a.Cfg.LoadDownloadLocation(); loc.Mode != config.DownloadLocationSystem || loc.CustomDir != "" {
		t.Fatalf("picker cancel changed config: %+v", loc)
	}
	if info := accessNamed(t, tt, "默认下载位置选择"); info.Value != defaultDirSystem {
		t.Fatalf("picker cancel left shown mode %q, want %q", info.Value, defaultDirSystem)
	}
	if alert := p.alert.Peek(); alert.Text != "" {
		t.Fatalf("picker cancel flashed an error: %+v", alert)
	}

	fail.Store(true)
	chooseOption(t, tt, "默认下载位置选择", defaultDirCustom)
	waitFor(t, tt, "picker error rollback", func() bool {
		a := p.alert.Peek()
		return !p.downloadDirBusy.Peek() && strings.Contains(a.Text, "选择文件夹失败：对话框不可用") && a.Tone == kit.ToneError
	})
	if got := p.defaultDirMode.Peek(); got != defaultDirSystem {
		t.Fatalf("picker error left shown mode %q, want %q", got, defaultDirSystem)
	}
	if loc := a.Cfg.LoadDownloadLocation(); loc.Mode != config.DownloadLocationSystem {
		t.Fatalf("picker error changed config: %+v", loc)
	}
}

func TestDefaultDownloadLocationInvalidFolderRollsBack(t *testing.T) {
	a, p := buildTestPage(t, nil, nil)
	file := filepath.Join(t.TempDir(), "不是文件夹")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	p.PickDownloadDir = func(string) (string, error) { return file, nil }
	tt := mountTest(t, p)
	waitText(t, tt, "当前使用系统“下载”文件夹："+p.systemDownloadsDir)

	chooseOption(t, tt, "默认下载位置选择", defaultDirCustom)
	waitFor(t, tt, "invalid directory rollback", func() bool {
		a := p.alert.Peek()
		return !p.downloadDirBusy.Peek() && strings.Contains(a.Text, "保存失败：无法保存默认下载位置，已恢复原状态：") && a.Tone == kit.ToneError
	})
	if !strings.Contains(p.alert.Peek().Text, "不是文件夹") {
		t.Fatalf("invalid folder error lacks reason: %q", p.alert.Peek().Text)
	}
	if got := p.defaultDirMode.Peek(); got != defaultDirSystem {
		t.Fatalf("shown mode after invalid folder = %q, want %q", got, defaultDirSystem)
	}
	if info := accessNamed(t, tt, "默认下载位置选择"); info.Value != defaultDirSystem {
		t.Fatalf("select after invalid folder = %q, want %q", info.Value, defaultDirSystem)
	}
	if loc := a.Cfg.LoadDownloadLocation(); loc.Mode != config.DownloadLocationSystem || loc.CustomDir != "" {
		t.Fatalf("invalid folder changed config: %+v", loc)
	}
	if got := a.DefaultDownloadDir(); got != p.systemDownloadsDir {
		t.Fatalf("effective default after invalid folder = %q, want system %q", got, p.systemDownloadsDir)
	}
}

func TestDefaultDownloadLocationSaveFailureRollsBack(t *testing.T) {
	a, p := buildTestPage(t, nil, nil)
	chosen := t.TempDir()
	p.PickDownloadDir = func(string) (string, error) { return chosen, nil }
	tt := mountTest(t, p)
	waitText(t, tt, "当前使用系统“下载”文件夹："+p.systemDownloadsDir)
	breakConfigPath(t, a)

	chooseOption(t, tt, "默认下载位置选择", defaultDirCustom)
	waitFor(t, tt, "config write failure rollback", func() bool {
		a := p.alert.Peek()
		return !p.downloadDirBusy.Peek() && strings.Contains(a.Text, "保存失败：无法保存默认下载位置，已恢复原状态：") && p.defaultDirMode.Peek() == defaultDirSystem
	})
	if info := accessNamed(t, tt, "默认下载位置选择"); info.Value != defaultDirSystem {
		t.Fatalf("shown mode after write failure = %q, want %q", info.Value, defaultDirSystem)
	}
	if got := p.customDownloadDir.Peek(); got != "" {
		t.Fatalf("custom path after failed first save = %q, want empty", got)
	}
	if got := a.DefaultDownloadDir(); got != p.systemDownloadsDir {
		t.Fatalf("effective default after write failure = %q, want system %q", got, p.systemDownloadsDir)
	}
	if p.alert.Peek().Tone != kit.ToneError {
		t.Fatalf("write failure tone = %q, want error", p.alert.Peek().Tone)
	}
}
