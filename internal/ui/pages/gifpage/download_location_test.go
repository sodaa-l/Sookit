package gifpage

import (
	"path/filepath"
	"testing"

	"sookit/internal/config"
)

func TestEnqueueUsesConfiguredDefaultOutDirWhenBlank(t *testing.T) {
	h := newHarness(t)
	custom := filepath.Join(t.TempDir(), "custom-gif-default")
	if err := h.a.Cfg.SaveDownloadLocation(config.DownloadLocation{Mode: config.DownloadLocationCustom, CustomDir: custom}); err != nil {
		t.Fatal(err)
	}
	if got := h.p.defaultOutDir(); got != custom {
		t.Fatalf("defaultOutDir = %q, want configured default %q", got, custom)
	}
	// newHarness isolates the app with a temp config, so this never touches the
	// user's real data directory.
	h.parseFixture()
	h.click("下载并转 GIF")
	specs := h.specsSnapshot()
	if len(specs) != 1 {
		t.Fatalf("enqueued %d tasks, want 1", len(specs))
	}
	if specs[0].OutputDir != custom {
		t.Fatalf("blank GIF output directory = %q, want configured default %q", specs[0].OutputDir, custom)
	}
	if got, _ := specs[0].Metadata["out_dir"].(string); got != custom {
		t.Fatalf("GIF metadata out_dir = %q, want %q", got, custom)
	}
	explicit := filepath.Join(t.TempDir(), "explicit-gif")
	h.replace("输出目录输入", explicit)
	h.click("下载并转 GIF")
	specs = h.specsSnapshot()
	if len(specs) != 2 || specs[1].OutputDir != explicit {
		t.Fatalf("explicit GIF output directory = %+v, want %q", specs, explicit)
	}
}

func TestEmptyOutDirPlaceholderNamesDefaultDownloadLocation(t *testing.T) {
	h := newHarness(t)
	info, ok := h.tt.AccessNamed("输出目录输入")
	if !ok {
		t.Fatal("missing GIF output directory input")
	}
	if info.Value != "" {
		t.Fatalf("GIF output directory input defaults to %q, want empty", info.Value)
	}
	if info.Placeholder != "默认下载目录" {
		t.Fatalf("GIF empty output directory placeholder = %q, want %q", info.Placeholder, "默认下载目录")
	}
}
