package sniffpage

import (
	"path/filepath"
	"testing"

	"sookit/internal/config"
)

func TestResolveOutDirUsesConfiguredDefaultAndHonorsExplicitFolder(t *testing.T) {
	env := newTestEnv(t)
	custom := filepath.Join(t.TempDir(), "custom-downloads")
	if err := env.app.Cfg.SaveDownloadLocation(config.DownloadLocation{Mode: config.DownloadLocationCustom, CustomDir: custom}); err != nil {
		t.Fatal(err)
	}
	if got := env.page.resolveOutDir(); got != custom {
		t.Fatalf("blank save directory resolved to %q, want configured default %q", got, custom)
	}
	if got, _ := env.page.BrowserDownloadSettings(); got != custom {
		t.Fatalf("browser direct download default = %q, want %q", got, custom)
	}
	explicit := filepath.Join(t.TempDir(), "explicit")
	env.page.outDir.Set(explicit)
	if got := env.page.resolveOutDir(); got != explicit {
		t.Fatalf("explicit save directory resolved to %q, want %q", got, explicit)
	}
	if got, _ := env.page.BrowserDownloadSettings(); got != explicit {
		t.Fatalf("browser direct download explicit directory = %q, want %q", got, explicit)
	}
}
