package config

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestRejectsTrailingJSONContent(t *testing.T) {
	for _, body := range []string{
		`{"general":{"browser_extension_enabled":true}} trailing`,
		`{"general":{"browser_extension_enabled":true}}{"general":{"browser_extension_enabled":true}}`,
		`{"general":{"browser_extension_enabled":true}} 123`,
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		s := New(dir)
		enabled, err := s.BrowserExtensionEnabled()
		if err == nil || enabled {
			t.Errorf("file %q: enabled=%v err=%v, want fail-closed", body, enabled, err)
		}
	}
}

func TestLoadDownloadConfigConcurrentWithSave(t *testing.T) {
	s := New(t.TempDir())
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				_ = s.SaveDownloadConfig(DownloadConfig{ConcurrentFragments: 1 << (n % 3), UseAria2c: j%2 == 0, Aria2cConnections: 16})
			}
		}(i)
	}
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				cfg := s.LoadDownloadConfig()
				if cfg.ConcurrentFragments <= 0 || cfg.Aria2cConnections <= 0 {
					t.Errorf("invalid download config: %+v", cfg)
				}
			}
		}()
	}
	wg.Wait()
}
