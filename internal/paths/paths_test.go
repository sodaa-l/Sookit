package paths

import (
	"path/filepath"
	"testing"
)

func TestEnvOverrides(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("VIDEOTOOLBOX_DATA_DIR", filepath.Join(tmp, "data"))
	t.Setenv("VIDEOTOOLBOX_COVER_DIR", filepath.Join(tmp, "covers"))
	t.Setenv("VIDEOTOOLBOX_LOG_DIR", filepath.Join(tmp, "log"))
	t.Setenv("VIDEOTOOLBOX_TOOLS_DIR", filepath.Join(tmp, "tools"))
	t.Setenv("VIDEOTOOLBOX_YTDLP_DIR", filepath.Join(tmp, "ytdlp"))
	if DataDir() != filepath.Join(tmp, "data") {
		t.Fatalf("DataDir = %q", DataDir())
	}
	if ConfigFile() != filepath.Join(tmp, "data", "config.json") {
		t.Fatalf("ConfigFile = %q", ConfigFile())
	}
	if LogFile() != filepath.Join(tmp, "log", "sookit.log") {
		t.Fatalf("LogFile = %q", LogFile())
	}
	if YTDLPDir() != filepath.Join(tmp, "ytdlp") {
		t.Fatalf("YTDLPDir = %q", YTDLPDir())
	}
	if err := EnsureDataDirs(); err != nil {
		t.Fatalf("EnsureDataDirs: %v", err)
	}
}

func TestDefaultDataDirMatchesLegacy(t *testing.T) {
	t.Setenv("VIDEOTOOLBOX_DATA_DIR", "")
	t.Setenv("APPDATA", "C:\\Users\\x\\AppData\\Roaming")
	if got, want := DataDir(), filepath.Join("C:\\Users\\x\\AppData\\Roaming", "Sookit"); got != want {
		t.Fatalf("DataDir = %q, want %q", got, want)
	}
}
