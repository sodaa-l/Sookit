package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	DownloadLocationSystem = "system"
	DownloadLocationCustom = "custom"
)

// DownloadLocation is the saved default-download destination. Mode selects
// either the Windows Downloads known folder or CustomDir; CustomDir is kept
// while the system folder is active so switching back does not lose it.
type DownloadLocation struct {
	Mode      string
	CustomDir string
}

// NormalizeDownloadDir trims whitespace and matching surrounding quotes, then
// returns a cleaned path. Empty input stays empty.
func NormalizeDownloadDir(raw string) string {
	dir := strings.TrimSpace(raw)
	for len(dir) >= 2 {
		if (dir[0] == '"' && dir[len(dir)-1] == '"') || (dir[0] == '\'' && dir[len(dir)-1] == '\'') {
			dir = strings.TrimSpace(dir[1 : len(dir)-1])
			continue
		}
		break
	}
	if dir == "" {
		return ""
	}
	return filepath.Clean(dir)
}

func normalizeDownloadLocation(loc DownloadLocation) DownloadLocation {
	loc.Mode = strings.ToLower(strings.TrimSpace(loc.Mode))
	loc.CustomDir = NormalizeDownloadDir(loc.CustomDir)
	if loc.Mode != DownloadLocationCustom {
		loc.Mode = DownloadLocationSystem
	}
	if loc.Mode == DownloadLocationCustom && (loc.CustomDir == "" || !filepath.IsAbs(loc.CustomDir)) {
		loc.Mode = DownloadLocationSystem
	}
	return loc
}

// Resolve returns the active default directory, falling back to systemDir
// only when the saved custom location is structurally unusable (for example
// a hand-edited relative or empty path).
func (loc DownloadLocation) Resolve(systemDir string) string {
	loc = normalizeDownloadLocation(loc)
	if loc.Mode == DownloadLocationCustom {
		return loc.CustomDir
	}
	return systemDir
}

// LoadDownloadLocation reads the default-download destination from the
// download section. Missing, legacy and malformed values use the system
// Downloads folder; persisted settings remain read-only here.
func (s *Store) LoadDownloadLocation() DownloadLocation {
	s.mu.Lock()
	defer s.mu.Unlock()
	sec := s.sectionLocked("download")
	var loc DownloadLocation
	if sec != nil {
		loc.Mode, _ = sec["default_dir_mode"].(string)
		loc.CustomDir, _ = sec["custom_default_dir"].(string)
	}
	return normalizeDownloadLocation(loc)
}

func prepareCustomDownloadDir(raw string) (string, error) {
	dir := NormalizeDownloadDir(raw)
	if dir == "" {
		return "", errors.New("请选择自定义下载文件夹")
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("自定义下载路径必须是绝对路径")
	}
	info, err := os.Stat(dir)
	switch {
	case err == nil:
		if !info.IsDir() {
			return "", fmt.Errorf("自定义下载路径不是文件夹: %s", dir)
		}
	case errors.Is(err, os.ErrNotExist):
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", fmt.Errorf("无法创建自定义下载目录: %w", err)
		}
	default:
		return "", fmt.Errorf("无法访问自定义下载目录: %w", err)
	}
	probe, err := os.CreateTemp(dir, ".sookit-write-check-*")
	if err != nil {
		return "", fmt.Errorf("自定义下载目录不可写: %w", err)
	}
	probeName := probe.Name()
	closeErr := probe.Close()
	removeErr := os.Remove(probeName)
	if closeErr != nil {
		return "", fmt.Errorf("无法写入自定义下载目录: %w", closeErr)
	}
	if removeErr != nil {
		return "", fmt.Errorf("无法清理自定义下载目录的写入检测文件: %w", removeErr)
	}
	return dir, nil
}

// SaveDownloadLocation validates a custom directory (creating it when absent
// and proving it writable) before atomically storing both fields. Switching
// to the system folder preserves CustomDir. Other download settings are not
// rewritten by this call.
func (s *Store) SaveDownloadLocation(loc DownloadLocation) error {
	mode := strings.ToLower(strings.TrimSpace(loc.Mode))
	dir := NormalizeDownloadDir(loc.CustomDir)
	switch mode {
	case DownloadLocationCustom:
		prepared, err := prepareCustomDownloadDir(dir)
		if err != nil {
			return err
		}
		dir = prepared
	case DownloadLocationSystem:
		// Keep the cleaned custom folder even though it is inactive.
	default:
		return fmt.Errorf("未知的默认下载位置模式: %q", loc.Mode)
	}
	return s.UpdateSection("download", map[string]any{
		"default_dir_mode":   mode,
		"custom_default_dir": dir,
	})
}
