package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeFragments(t *testing.T) {
	cases := []struct {
		in   any
		want int
	}{
		{1, 1}, {2, 2}, {3, 2}, {4, 4}, {7, 4}, {8, 8}, {10, 8}, {15, 8}, {16, 16}, {64, 16},
		{0, 1}, {-5, 1}, {"12", 8}, {"4", 4}, {"bad", 8}, {nil, 8}, {8.0, 8}, {2.9, 2},
	}
	for _, c := range cases {
		if got := NormalizeFragments(c.in); got != c.want {
			t.Errorf("NormalizeFragments(%v) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestDefaultsOnMissingFile(t *testing.T) {
	s := New(t.TempDir())
	d := s.LoadDownloadConfig()
	if d.ConcurrentFragments != 8 || !d.UseAria2c || d.Aria2cConnections != 16 {
		t.Fatalf("download defaults = %+v", d)
	}
	if s.LoadCloseAction() != 1 || s.LoadTaskCompleteAction() != 0 || !s.LoadToastNotificationEnabled() {
		t.Fatal("general defaults wrong")
	}
	if s.LoadSniffView() != "default" || s.LoadThemeColor() != DefaultTheme || s.LoadIgnoredUpdateVersion() != "" {
		t.Fatal("other defaults wrong")
	}
	if ok, err := s.BrowserExtensionEnabled(); err != nil || !ok {
		t.Fatalf("browser ext default = %v, %v", ok, err)
	}
}

func TestPreserveUnknownKeysAndLegacyShape(t *testing.T) {
	dir := t.TempDir()
	legacy := `{"download":{"concurrent_fragments":10,"use_aria2c":false,"aria2c_connections":6,"extra":1},"QFluentWidgets":{"ThemeColor":"#ff0098ff","Other":"keep"},"general":{"sniff_view":"table","browser_extension_enabled":false,"window":"x"},"future":{"a":[1,2,3]}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	s := New(dir)
	d := s.LoadDownloadConfig()
	if d.ConcurrentFragments != 8 || d.UseAria2c || d.Aria2cConnections != 6 {
		t.Fatalf("legacy download = %+v", d)
	}
	if s.LoadThemeColor() != "#0098ff" {
		t.Fatalf("theme = %q", s.LoadThemeColor())
	}
	if s.LoadSniffView() != "table" {
		t.Fatal("sniff view")
	}
	if ok, err := s.BrowserExtensionEnabled(); err != nil || ok {
		t.Fatalf("browser ext = %v %v", ok, err)
	}
	if err := s.SaveThemeColor("#3A9B8A"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveCloseAction(0); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	text := string(raw)
	for _, want := range []string{`"extra": 1`, `"Other": "keep"`, `"window": "x"`, `"future"`, `"ThemeColor": "#ff3A9B8A"`, `"close_action": 0`, `"sniff_view": "table"`} {
		if !contains(text, want) {
			t.Errorf("saved config lost %s\n%s", want, text)
		}
	}
	// reload with a fresh store sees the writes
	s2 := New(dir)
	if s2.LoadThemeColor() != "#3A9B8A" || s2.LoadCloseAction() != 0 {
		t.Fatal("fresh store does not see writes")
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOf(s, sub) >= 0)
}
func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestCorruptConfigFailsClosedForBrowser(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := New(dir)
	if ok, err := s.BrowserExtensionEnabled(); err == nil || ok {
		t.Fatalf("corrupt config browser enabled = %v, err=%v", ok, err)
	}
	if s.LoadDownloadConfig().ConcurrentFragments != 8 {
		t.Fatal("corrupt config should read defaults")
	}
	if err := s.SaveCloseAction(1); err != nil {
		t.Fatalf("save after corrupt: %v", err)
	}
	if ok, err := New(dir).BrowserExtensionEnabled(); err != nil || !ok {
		t.Fatalf("after rewrite: %v %v", ok, err)
	}
}

func TestSniffViewInvalidIgnored(t *testing.T) {
	s := New(t.TempDir())
	if err := s.SaveSniffView("bogus"); err != nil {
		t.Fatal(err)
	}
	if s.LoadSniffView() != "default" {
		t.Fatal("invalid view persisted")
	}
}
