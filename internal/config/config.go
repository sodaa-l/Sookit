// Package config reads and writes the Sookit config.json shared with the old
// PyQt6 build. Unknown keys survive a read-modify-write cycle so switching
// between the two builds never drops settings.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"sookit/internal/paths"
)

const (
	FragmentDefault = 8
	DefaultTheme    = "#3A9B8A"
)

var FragmentTiers = []int{1, 2, 4, 8, 16}

type DownloadConfig struct {
	ConcurrentFragments int  `json:"concurrent_fragments"`
	UseAria2c           bool `json:"use_aria2c"`
	Aria2cConnections   int  `json:"aria2c_connections"`
}

// Store is a concurrency safe view of one config.json.
type Store struct {
	mu      sync.Mutex
	path    string
	cache   map[string]any
	loaded  bool
	loadErr error
	ioErr   error
	corrupt bool
}

func New(dataDir string) *Store {
	return &Store{path: filepath.Join(dataDir, "config.json")}
}

func Default() *Store { return New(paths.DataDir()) }

func (s *Store) Path() string { return s.path }

// toInt accepts JSON numbers (json.Number/float64/int) and numeric strings,
// mirroring Python's int() leniency where it matters.
func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i), true
		}
		if f, err := n.Float64(); err == nil {
			return int(f), true
		}
	case string:
		if i, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
			return i, true
		}
	}
	return 0, false
}

func toBool(v any, def bool) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return def
}

// loadLocked must be called with s.mu held.
func (s *Store) loadLocked() map[string]any {
	if s.loaded {
		return s.cache
	}
	s.loaded = true
	s.cache = map[string]any{}
	data, err := os.ReadFile(s.path)
	if err != nil {
		if !os.IsNotExist(err) {
			s.loadErr = err
			s.ioErr = err
		}
		return s.cache
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil || m == nil {
		if err == nil {
			err = errors.New("配置文件格式无效")
		}
		s.loadErr = fmt.Errorf("配置文件损坏，无法读取: %w", err)
		s.corrupt = true
		return s.cache
	}
	// A config file is exactly one JSON object. Trailing garbage or a second
	// concatenated object means the file is corrupt; treat it like any other
	// malformed JSON (fail closed for the browser extension switch).
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		if err == nil {
			err = errors.New("配置文件包含多余内容")
		}
		s.loadErr = fmt.Errorf("配置文件损坏，无法读取: %w", err)
		s.corrupt = true
		return s.cache
	}
	s.cache = m
	return s.cache
}

func clone(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, vv := range x {
			out[k] = clone(vv)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, vv := range x {
			out[i] = clone(vv)
		}
		return out
	default:
		return v
	}
}

// Raw returns a deep copy of the whole config document. Missing or corrupt
// files yield an empty map; read errors are reported.
func (s *Store) Raw() (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.loadLocked()
	return clone(m).(map[string]any), s.ioErr
}

func (s *Store) sectionLocked(name string) map[string]any {
	m := s.loadLocked()
	sec, ok := m[name].(map[string]any)
	if !ok || sec == nil {
		return nil
	}
	return sec
}

func (s *Store) setInSectionLocked(name, key string, value any) {
	m := s.loadLocked()
	sec, ok := m[name].(map[string]any)
	if !ok || sec == nil {
		sec = map[string]any{}
		m[name] = sec
	}
	sec[key] = value
}

// saveLocked writes the cache atomically with a temp file + rename.
func (s *Store) saveLocked() error {
	if s.ioErr != nil {
		return s.ioErr
	}
	data, err := json.MarshalIndent(s.cache, "", "    ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), "config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		os.Remove(tmpName)
		return err
	}
	s.loadErr = nil
	s.corrupt = false
	return nil
}

// Update applies fn to the live document and persists it if fn succeeds and
// changed nothing explicitly? It always persists, matching old save behavior.
func (s *Store) Update(fn func(m map[string]any) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.loadLocked()
	before := clone(m).(map[string]any)
	if err := fn(m); err != nil {
		s.cache = before
		return err
	}
	if err := s.saveLocked(); err != nil {
		s.cache = before
		return err
	}
	return nil
}

// UpdateSection merges values into a top-level section object.
func (s *Store) UpdateSection(name string, values map[string]any) error {
	return s.Update(func(m map[string]any) error {
		sec, ok := m[name].(map[string]any)
		if !ok || sec == nil {
			sec = map[string]any{}
			m[name] = sec
		}
		for k, v := range values {
			sec[k] = v
		}
		return nil
	})
}

// NormalizeFragments snaps an arbitrary fragment count down to a supported
// tier so the shown setting always equals the effective one.
func NormalizeFragments(value any) int {
	n, ok := toInt(value)
	if !ok {
		return FragmentDefault
	}
	if n <= 1 {
		return 1
	}
	for i := len(FragmentTiers) - 1; i >= 0; i-- {
		if n >= FragmentTiers[i] {
			return FragmentTiers[i]
		}
	}
	return 1
}

func (s *Store) LoadDownloadConfig() DownloadConfig {
	cfg := DownloadConfig{ConcurrentFragments: FragmentDefault, UseAria2c: true, Aria2cConnections: 16}
	// Read every field while holding the store lock: sectionLocked returns a
	// reference to the live cache map, and SaveDownloadConfig mutates it.
	s.mu.Lock()
	defer s.mu.Unlock()
	sec := s.sectionLocked("download")
	if sec == nil {
		return cfg
	}
	if v, ok := sec["concurrent_fragments"]; ok {
		cfg.ConcurrentFragments = NormalizeFragments(v)
	}
	cfg.UseAria2c = toBool(sec["use_aria2c"], cfg.UseAria2c)
	if v, ok := toInt(sec["aria2c_connections"]); ok {
		cfg.Aria2cConnections = v
	}
	if cfg.Aria2cConnections <= 0 {
		cfg.Aria2cConnections = 16
	}
	return cfg
}

func (s *Store) SaveDownloadConfig(d DownloadConfig) error {
	if d.ConcurrentFragments < 1 {
		d.ConcurrentFragments = NormalizeFragments(d.ConcurrentFragments)
	}
	return s.UpdateSection("download", map[string]any{
		"concurrent_fragments": d.ConcurrentFragments,
		"use_aria2c":           d.UseAria2c,
		"aria2c_connections":   d.Aria2cConnections,
	})
}

func (s *Store) generalInt(key string, def int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	sec := s.sectionLocked("general")
	if sec == nil {
		return def
	}
	if v, ok := toInt(sec[key]); ok {
		return v
	}
	return def
}

func (s *Store) generalBool(key string, def bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	sec := s.sectionLocked("general")
	if sec == nil {
		return def
	}
	if b, ok := sec[key].(bool); ok {
		return b
	}
	return def
}

func (s *Store) LoadCloseAction() int { return s.generalInt("close_action", 1) }
func (s *Store) SaveCloseAction(a int) error {
	return s.UpdateSection("general", map[string]any{"close_action": a})
}
func (s *Store) LoadTaskCompleteAction() int { return s.generalInt("task_complete_action", 0) }
func (s *Store) SaveTaskCompleteAction(a int) error {
	return s.UpdateSection("general", map[string]any{"task_complete_action": a})
}
func (s *Store) LoadToastNotificationEnabled() bool { return s.generalBool("toast_notification", true) }
func (s *Store) SaveToastNotificationEnabled(b bool) error {
	return s.UpdateSection("general", map[string]any{"toast_notification": b})
}
func (s *Store) LoadSniffView() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sec := s.sectionLocked("general"); sec != nil {
		if v, ok := sec["sniff_view"].(string); ok && (v == "default" || v == "table") {
			return v
		}
	}
	return "default"
}
func (s *Store) SaveSniffView(view string) error {
	if view != "default" && view != "table" {
		return nil
	}
	return s.UpdateSection("general", map[string]any{"sniff_view": view})
}

// BrowserExtensionEnabled fails closed: a corrupt config or wrong type is
// an error, not "enabled".
func (s *Store) BrowserExtensionEnabled() (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sectionLocked("general") // ensure loaded
	if s.ioErr != nil {
		return false, s.ioErr
	}
	if s.corrupt {
		// A corrupt file must fail closed: never silently treat it as enabled.
		return false, s.loadErr
	}
	sec := s.sectionLocked("general")
	if sec == nil {
		return true, nil
	}
	v, ok := sec["browser_extension_enabled"]
	if !ok {
		return true, nil
	}
	b, ok := v.(bool)
	if !ok {
		return false, errors.New("浏览器扩展开关配置值无效")
	}
	return b, nil
}
func (s *Store) SaveBrowserExtensionEnabled(enabled bool) error {
	return s.UpdateSection("general", map[string]any{"browser_extension_enabled": enabled})
}

func (s *Store) LoadThemeColor() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sec := s.sectionLocked("QFluentWidgets"); sec != nil {
		if v, ok := sec["ThemeColor"].(string); ok && len(v) > 0 {
			if len(v) == 9 && strings.HasPrefix(v, "#") {
				v = "#" + v[3:]
			}
			return v
		}
	}
	return DefaultTheme
}
func (s *Store) SaveThemeColor(color string) error {
	if !strings.HasPrefix(color, "#") || len(color) != 7 {
		return fmt.Errorf("invalid theme color %q", color)
	}
	for i := 1; i < len(color); i++ {
		c := color[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return fmt.Errorf("invalid theme color %q", color)
		}
	}
	return s.UpdateSection("QFluentWidgets", map[string]any{"ThemeColor": "#ff" + color[1:]})
}

func (s *Store) LoadIgnoredUpdateVersion() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sec := s.sectionLocked("update"); sec != nil {
		if v, ok := sec["ignore_version"].(string); ok {
			return v
		}
	}
	return ""
}
func (s *Store) SaveIgnoredUpdateVersion(v string) error {
	return s.UpdateSection("update", map[string]any{"ignore_version": v})
}
