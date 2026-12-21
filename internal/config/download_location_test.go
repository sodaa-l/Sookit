package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadLocationDefaultsAndLegacyConfig(t *testing.T) {
	s := New(t.TempDir())
	loc := s.LoadDownloadLocation()
	if loc.Mode != DownloadLocationSystem || loc.CustomDir != "" {
		t.Fatalf("missing config location = %+v, want system", loc)
	}
	system := filepath.Join(t.TempDir(), "Downloads")
	if got := loc.Resolve(system); got != system {
		t.Fatalf("default resolve = %q, want %q", got, system)
	}
	legacy := `{"download":{"use_aria2c":false,"default_dir_mode":"broken","custom_default_dir":"relative\\dir"}}`
	if err := os.WriteFile(s.Path(), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	legacyLoc := New(filepath.Dir(s.Path())).LoadDownloadLocation()
	if legacyLoc.Mode != DownloadLocationSystem {
		t.Fatalf("malformed location mode = %q, want system", legacyLoc.Mode)
	}
}

func TestSaveDownloadLocationCustomCreatesDirectoryAndKeepsOtherSettings(t *testing.T) {
	s := New(t.TempDir())
	if err := s.SaveDownloadConfig(DownloadConfig{ConcurrentFragments: 4, UseAria2c: false, Aria2cConnections: 12}); err != nil {
		t.Fatal(err)
	}
	custom := filepath.Join(t.TempDir(), "new", "downloads")
	if err := s.SaveDownloadLocation(DownloadLocation{Mode: DownloadLocationCustom, CustomDir: "  \"" + custom + "\"  "}); err != nil {
		t.Fatalf("save custom location: %v", err)
	}
	if info, err := os.Stat(custom); err != nil || !info.IsDir() {
		t.Fatalf("custom directory was not created: %v", err)
	}
	loc := New(filepath.Dir(s.Path())).LoadDownloadLocation()
	if loc.Mode != DownloadLocationCustom || loc.CustomDir != custom {
		t.Fatalf("loaded custom location = %+v, want mode custom dir %q", loc, custom)
	}
	system := filepath.Join(t.TempDir(), "system-downloads")
	if got := loc.Resolve(system); got != custom {
		t.Fatalf("resolved custom = %q, want %q", got, custom)
	}
	dl := s.LoadDownloadConfig()
	if dl.ConcurrentFragments != 4 || dl.UseAria2c || dl.Aria2cConnections != 12 {
		t.Fatalf("download throughput config changed: %+v", dl)
	}
	// Saving throughput settings must not erase the new location fields.
	if err := s.SaveDownloadConfig(DownloadConfig{ConcurrentFragments: 8, UseAria2c: true, Aria2cConnections: 16}); err != nil {
		t.Fatal(err)
	}
	if got := s.LoadDownloadLocation(); got.Mode != DownloadLocationCustom || got.CustomDir != custom {
		t.Fatalf("SaveDownloadConfig erased location: %+v", got)
	}
}

func TestDownloadLocationSystemKeepsCustomPathForLater(t *testing.T) {
	s := New(t.TempDir())
	custom := t.TempDir()
	if err := s.SaveDownloadLocation(DownloadLocation{Mode: DownloadLocationCustom, CustomDir: custom}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDownloadLocation(DownloadLocation{Mode: DownloadLocationSystem, CustomDir: custom}); err != nil {
		t.Fatalf("switch to system: %v", err)
	}
	loc := New(filepath.Dir(s.Path())).LoadDownloadLocation()
	if loc.Mode != DownloadLocationSystem || loc.CustomDir != custom {
		t.Fatalf("saved system location = %+v, want mode system and preserved %q", loc, custom)
	}
	system := filepath.Join(t.TempDir(), "system")
	if got := loc.Resolve(system); got != system {
		t.Fatalf("resolved system = %q, want %q", got, system)
	}
	if err := s.SaveDownloadLocation(DownloadLocation{Mode: DownloadLocationCustom, CustomDir: loc.CustomDir}); err != nil {
		t.Fatalf("switch back to custom: %v", err)
	}
	if got := s.LoadDownloadLocation().Resolve(system); got != custom {
		t.Fatalf("resolved custom after switching back = %q, want %q", got, custom)
	}
}

func TestSaveDownloadLocationRejectsInvalidDirectoriesWithoutChangingConfig(t *testing.T) {
	s := New(t.TempDir())
	custom := t.TempDir()
	if err := s.SaveDownloadLocation(DownloadLocation{Mode: DownloadLocationCustom, CustomDir: custom}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []DownloadLocation{
		{Mode: DownloadLocationCustom, CustomDir: ""},
		{Mode: DownloadLocationCustom, CustomDir: "relative\\dir"},
		{Mode: DownloadLocationCustom, CustomDir: file},
		{Mode: DownloadLocationCustom, CustomDir: filepath.Join(file, "child")},
		{Mode: "bogus", CustomDir: custom},
	}
	for _, c := range cases {
		if err := s.SaveDownloadLocation(c); err == nil {
			t.Errorf("SaveDownloadLocation(%+v) unexpectedly succeeded", c)
		}
		loc := s.LoadDownloadLocation()
		if loc.Mode != DownloadLocationCustom || loc.CustomDir != custom {
			t.Fatalf("failed save changed location to %+v", loc)
		}
	}
}

func TestSaveDownloadLocationWriteFailureRestoresCachedLocation(t *testing.T) {
	s := New(t.TempDir())
	custom := t.TempDir()
	if err := s.SaveDownloadLocation(DownloadLocation{Mode: DownloadLocationCustom, CustomDir: custom}); err != nil {
		t.Fatal(err)
	}
	// Replace config.json with a directory so atomic rename must fail.
	if err := os.Remove(s.Path()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(s.Path(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDownloadLocation(DownloadLocation{Mode: DownloadLocationSystem, CustomDir: custom}); err == nil {
		t.Fatal("SaveDownloadLocation unexpectedly succeeded despite config write failure")
	}
	if loc := s.LoadDownloadLocation(); loc.Mode != DownloadLocationCustom || loc.CustomDir != custom {
		t.Fatalf("failed write leaked into config cache: %+v, want custom %q", loc, custom)
	}
}
