package kit

import (
	"slices"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func cleanTester(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("static effects: %v", e)
	}
}

func TestIcons(t *testing.T) {
	required := []string{
		"sniff", "monitor", "gif", "subtitle", "replace", "extract", "queue", "settings",
		"folder", "play", "pause", "cancel", "delete", "refresh", "copy", "download",
		"bell", "check", "close", "search", "info", "warning", "error", "success",
	}
	for _, name := range required {
		ic := Get(name)
		if ic == nil {
			t.Fatalf("Get(%q) = nil", name)
		}
		if w, h := ic.Size(); w != 24 || h != 24 {
			t.Errorf("%s size = %vx%v, want 24x24", name, w, h)
		}
	}
	if Get("does-not-exist") != nil {
		t.Error("unknown icon should be nil")
	}
}

func TestSharedComponents(t *testing.T) {
	clicks := 0
	tt := ui.NewTester(func() {
		ui.ScrollView().Style(PageStyle).Children(func() {
			Card("卡片标题", func() { ui.Text("卡片内容") })
			Section("分区标题", "分区说明", func() { ui.Text("分区内容") })
			Labeled("标签", func() { ui.Text("标签控件") })
			Field("字段", func() { ui.Text("字段控件") })
			Field("仅标签").Children(func() { ui.Text("后加控件") })
			DropHint("拖放提示")
			EmptyState("空标题", "空说明")
			Alert("信息提示", ToneInfo, "alert-info")
			Alert("警告提示", ToneWarn, "alert-warn")
			Alert("错误提示", ToneError, "alert-error")
			Alert("成功提示", ToneSuccess, "alert-success")
			Badge("徽标")
			Dot(ToneSuccess)
			PrimaryButton("主要操作").OnClick(func() { clicks++ })
			SecondaryButton("次要操作")
			LogView([]string{"第一行", "第二行"}, "log-static")
		})
	}, 800, 1200)
	t.Cleanup(tt.Close)
	for _, text := range []string{
		"卡片标题", "卡片内容", "分区标题", "分区说明", "分区内容",
		"标签", "标签控件", "字段", "字段控件", "仅标签", "后加控件",
		"拖放提示", "空标题", "空说明",
		"信息提示", "警告提示", "错误提示", "成功提示",
		"徽标", "主要操作", "次要操作", "第一行", "第二行",
	} {
		if !tt.HasText(text) {
			t.Errorf("missing text %q; texts=%q", text, tt.Texts())
		}
	}
	if err := tt.Click("主要操作"); err != nil {
		t.Fatal(err)
	}
	if clicks != 1 {
		t.Errorf("primary button clicks = %d, want 1", clicks)
	}
	cleanTester(t, tt)
}

func TestLogViewSignalAndEmpty(t *testing.T) {
	logs := ui.NewSignalFunc([]string(nil), slices.Equal[[]string])
	tt := ui.NewTester(func() {
		LogView(logs, "log-test")
	}, 500, 300)
	t.Cleanup(tt.Close)
	if !tt.HasText("暂无日志") {
		t.Fatalf("empty log placeholder missing; texts=%q", tt.Texts())
	}
	logs.Set([]string{"alpha"})
	tt.Frame()
	if tt.HasText("暂无日志") {
		t.Error("placeholder still visible after adding a log line")
	}
	if !tt.HasText("alpha") {
		t.Errorf("log line missing; texts=%q", tt.Texts())
	}
	logs.Set([]string{"alpha", "beta"})
	tt.Frame()
	if !tt.HasText("alpha") || !tt.HasText("beta") {
		t.Errorf("updated log lines missing; texts=%q", tt.Texts())
	}
	logs.Set(nil)
	tt.Frame()
	if !tt.HasText("暂无日志") {
		t.Error("placeholder missing after clearing logs")
	}
	cleanTester(t, tt)
}

func TestThemeAccent(t *testing.T) {
	t.Cleanup(func() { _ = ApplyAccent(DefaultAccent) })
	if err := ApplyAccent(AccentMint); err != nil {
		t.Fatal(err)
	}
	light, dark := LightTheme(), DarkTheme()
	if light.Font != FontFamily || dark.Font != FontFamily {
		t.Errorf("font = %q / %q, want %q", light.Font, dark.Font, FontFamily)
	}
	if light.Accent != s.Hex(AccentMint) || dark.Accent != s.Hex(AccentMint) {
		t.Errorf("mint accent not applied: light=%v dark=%v", light.Accent, dark.Accent)
	}
	if err := ApplyAccent(AccentDodgeBlue); err != nil {
		t.Fatal(err)
	}
	if got := LightTheme().Accent; got != s.Hex(AccentDodgeBlue) {
		t.Errorf("dodge blue accent = %v, want %v", got, s.Hex(AccentDodgeBlue))
	}
	if err := ApplyAccent("not-a-color"); err == nil {
		t.Error("invalid accent returned nil error")
	}
	if got := LightTheme().Accent; got != s.Hex(AccentDodgeBlue) {
		t.Errorf("invalid accent changed current accent to %v", got)
	}
}

func TestSurfacePressedFollowsAccentHue(t *testing.T) {
	t.Cleanup(func() { _ = ApplyAccent(DefaultAccent) })
	if err := ApplyAccent(AccentMint); err != nil {
		t.Fatal(err)
	}
	if got := LightTheme().SurfacePressed; got != s.Hex("#DCEDE8") {
		t.Errorf("mint light SurfacePressed = %v, want #DCEDE8", got)
	}
	if got := DarkTheme().SurfacePressed; got != s.Hex("#1D3A35") {
		t.Errorf("mint dark SurfacePressed = %v, want #1D3A35", got)
	}
	if err := ApplyAccent(AccentDodgeBlue); err != nil {
		t.Fatal(err)
	}
	light, dark := LightTheme(), DarkTheme()
	if light.SurfacePressed != s.Hex(dodgeBlueSurfacePressedLight) {
		t.Errorf("Dodge Blue light SurfacePressed = %v, want %v", light.SurfacePressed, s.Hex(dodgeBlueSurfacePressedLight))
	}
	if dark.SurfacePressed != s.Hex(dodgeBlueSurfacePressedDark) {
		t.Errorf("Dodge Blue dark SurfacePressed = %v, want %v", dark.SurfacePressed, s.Hex(dodgeBlueSurfacePressedDark))
	}
	if c := light.SurfacePressed; !(c.B > c.G && c.G > c.R) {
		t.Errorf("Dodge Blue light SurfacePressed %v is not blue-tinted", c)
	}
	if c := dark.SurfacePressed; !(c.B > c.G && c.G > c.R) {
		t.Errorf("Dodge Blue dark SurfacePressed %v is not blue-tinted", c)
	}
}

func TestInstallThemeFollowsAccent(t *testing.T) {
	t.Cleanup(func() { _ = ApplyAccent(DefaultAccent) })
	if err := ApplyAccent(AccentMint); err != nil {
		t.Fatal(err)
	}
	var got s.Color
	tt := ui.NewTester(func() {
		c := ui.Current()
		InstallTheme(c)
		ui.Text(func() string {
			got = c.Theme().Accent
			return "主题"
		})
	}, 200, 80)
	t.Cleanup(tt.Close)
	if got != s.Hex(AccentMint) {
		t.Errorf("initial theme accent = %v, want mint", got)
	}
	if err := ApplyAccent(AccentDodgeBlue); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got != s.Hex(AccentDodgeBlue) {
		t.Errorf("theme did not follow accent; got %v", got)
	}
	cleanTester(t, tt)
}
