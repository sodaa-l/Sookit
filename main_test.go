package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sookit/internal/app"
	"sookit/internal/applog"
	"sookit/internal/browser"
	"sookit/internal/config"
	"sookit/internal/queue"
)

func TestCoverFilenameBase(t *testing.T) {
	cases := []struct{ in, fallback, want string }{
		{"My Video: Part 1/2?", "fallback", "My Video Part 1 2"},
		{"  .trimmed.. ", "fallback", "trimmed"},
		{"标题（中文）测试", "fallback", "标题 中文 测试"},
		{"", "videoID", "videoID"},
		{"??", "cover", "cover"},
		{"keep _-.,()[] ok", "x", "keep _-.,()[] ok"},
	}
	for _, c := range cases {
		if got := app.CoverFilenameBase(c.in, c.fallback); got != c.want {
			t.Errorf("CoverFilenameBase(%q, %q) = %q, want %q", c.in, c.fallback, got, c.want)
		}
	}
	long := strings.Repeat("a", 200)
	if got := app.CoverFilenameBase(long, "x"); len([]rune(got)) != 120 {
		t.Errorf("long title truncated to %d runes, want 120", len([]rune(got)))
	}
}

func TestNextAvailablePath(t *testing.T) {
	dir := t.TempDir()
	name := "video_cover.jpg"
	if got := app.NextAvailablePath(dir, name); got != filepath.Join(dir, name) {
		t.Fatalf("first path = %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, want := app.NextAvailablePath(dir, name), filepath.Join(dir, "video_cover_0.jpg"); got != want {
		t.Fatalf("second path = %q, want %q", got, want)
	}
	if err := os.WriteFile(filepath.Join(dir, "video_cover_0.jpg"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, want := app.NextAvailablePath(dir, name), filepath.Join(dir, "video_cover_1.jpg"); got != want {
		t.Fatalf("third path = %q, want %q", got, want)
	}
}

func TestBrowserTitle(t *testing.T) {
	if got := browserTitle("https://www.youtube.com/watch?v=dQw4w9WgXcQ", nil); got != "dQw4w9WgXcQ" {
		t.Errorf("youtube title = %q", got)
	}
	if got := browserTitle("https://x.com/u/status/123456/", nil); got != "X 视频 123456" {
		t.Errorf("x title = %q", got)
	}
	if got := browserTitle("https://www.youtube.com/watch?v=dQw4w9WgXcQ", &browser.VideoMetadata{Title: "Title"}); got != "Title" {
		t.Errorf("explicit title = %q", got)
	}
}

func TestBuildPagesWiring(t *testing.T) {
	dir := t.TempDir()
	m := queue.NewManager(queue.Options{
		CompletedFile:        filepath.Join(dir, "completed_tasks.json"),
		ActiveWorkspacesFile: filepath.Join(dir, "active_workspaces.json"),
		CoverDir:             filepath.Join(dir, "covers"),
		DownloadsDir:         filepath.Join(dir, "downloads"),
	})
	t.Cleanup(func() { _ = m.Close() })
	a := &app.App{Version: appVersion, Root: dir, DataDir: dir, Cfg: config.New(dir), Log: applog.Nop(), Queue: m}
	pages := buildPages(a)
	want := []string{"sniff", "monitor", "gif", "subtitle", "replace", "extract", "queue", "settings"}
	if len(pages) != len(want) {
		t.Fatalf("got %d pages, want %d", len(pages), len(want))
	}
	seen := map[string]bool{}
	for i, p := range pages {
		if p.ID != want[i] {
			t.Errorf("page %d id = %q, want %q", i, p.ID, want[i])
		}
		if seen[p.ID] {
			t.Errorf("duplicate page id %q", p.ID)
		}
		seen[p.ID] = true
		if p.Title == "" || p.Icon == nil || p.View == nil {
			t.Errorf("page %q incomplete: %+v", p.ID, p)
		}
	}
}
