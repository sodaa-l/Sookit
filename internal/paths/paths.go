// Package paths centralizes Sookit's runtime locations.
//
// Runtime data stays compatible with the old PyQt6 build:
// %APPDATA%\\Sookit for config/task records, %LOCALAPPDATA%\\Sookit for cover
// cache and logs, and <app root>/tools for bundled binaries. Every location
// can be redirected with the same VIDEOTOOLBOX_* environment variables the
// Python version honoured, which is also how tests stay away from real user
// data.
package paths

import (
	"os"
	"path/filepath"
)

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func userHome() string {
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return h
	}
	return "."
}

// AppRoot is the directory that holds tools/. In a packaged build it is the
// directory of the executable; in development it is the working directory
// unless SOOKIT_ROOT overrides it.
func AppRoot() string {
	if v := os.Getenv("SOOKIT_ROOT"); v != "" {
		return v
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		if st, err := os.Stat(filepath.Join(dir, "tools")); err == nil && st.IsDir() {
			return dir
		}
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

func DataDir() string {
	return envOr("VIDEOTOOLBOX_DATA_DIR", filepath.Join(envOr("APPDATA", userHome()), "Sookit"))
}

func CoverDir() string {
	return envOr("VIDEOTOOLBOX_COVER_DIR", filepath.Join(envOr("LOCALAPPDATA", userHome()), "Sookit", "covers"))
}

func LogDir() string {
	return envOr("VIDEOTOOLBOX_LOG_DIR", filepath.Join(envOr("LOCALAPPDATA", userHome()), "Sookit", "log"))
}

func LogFile() string { return filepath.Join(LogDir(), "sookit.log") }

func ToolsDir() string {
	return envOr("VIDEOTOOLBOX_TOOLS_DIR", filepath.Join(AppRoot(), "tools"))
}

func YTDLPDir() string {
	return envOr("VIDEOTOOLBOX_YTDLP_DIR", filepath.Join(ToolsDir(), "yt-dlp"))
}

func ConfigFile() string           { return filepath.Join(DataDir(), "config.json") }
func CompletedTasksFile() string   { return filepath.Join(DataDir(), "completed_tasks.json") }
func ActiveWorkspacesFile() string { return filepath.Join(DataDir(), "active_workspaces.json") }
func UpdatesDir() string           { return filepath.Join(DataDir(), "updates") }

// EnsureDataDirs creates the writable runtime directories.
func EnsureDataDirs() error {
	for _, d := range []string{DataDir(), CoverDir(), LogDir()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}
