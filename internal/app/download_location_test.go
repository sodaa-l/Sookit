package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sookit/internal/config"
	"sookit/internal/paths"
	"sookit/internal/queue"
)

func TestDefaultDownloadDirFollowsConfiguredLocation(t *testing.T) {
	a := &App{Cfg: config.New(t.TempDir())}
	system := paths.DownloadsDir()
	if got := a.DefaultDownloadDir(); got != system {
		t.Fatalf("default location = %q, want system Downloads %q", got, system)
	}
	custom := filepath.Join(t.TempDir(), "custom downloads")
	if err := a.Cfg.SaveDownloadLocation(config.DownloadLocation{Mode: config.DownloadLocationCustom, CustomDir: custom}); err != nil {
		t.Fatal(err)
	}
	if got := a.DefaultDownloadDir(); got != custom {
		t.Fatalf("custom default location = %q, want %q", got, custom)
	}
	if got := a.DownloadsDir(); got != system {
		t.Fatalf("system DownloadsDir changed to %q; want %q", got, system)
	}
	if err := a.Cfg.SaveDownloadLocation(config.DownloadLocation{Mode: config.DownloadLocationSystem, CustomDir: custom}); err != nil {
		t.Fatal(err)
	}
	if got := a.DefaultDownloadDir(); got != system {
		t.Fatalf("system default location = %q, want %q", got, system)
	}
}

func TestDefaultDownloadDirWithoutConfigUsesSystemDownloads(t *testing.T) {
	if got, want := (&App{}).DefaultDownloadDir(), paths.DownloadsDir(); got != want {
		t.Fatalf("nil config default = %q, want %q", got, want)
	}
	if got, want := (*App)(nil).DefaultDownloadDir(), paths.DownloadsDir(); got != want {
		t.Fatalf("nil app default = %q, want %q", got, want)
	}
}

func TestDownloadBrowserCoverBlankOutDirUsesConfiguredDefault(t *testing.T) {
	a := &App{Cfg: config.New(t.TempDir())}
	custom := filepath.Join(t.TempDir(), "custom-cover-default")
	if err := a.Cfg.SaveDownloadLocation(config.DownloadLocation{Mode: config.DownloadLocationCustom, CustomDir: custom}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("jpeg-cover"))
	}))
	defer srv.Close()
	saved, err := a.DownloadBrowserCover([]string{srv.URL + "/cover.jpg"}, "测试封面", "fallback", "")
	if err != nil {
		t.Fatalf("DownloadBrowserCover: %v", err)
	}
	if filepath.Dir(saved) != custom {
		t.Fatalf("browser cover directory = %q, want configured default %q", filepath.Dir(saved), custom)
	}
	if b, err := os.ReadFile(saved); err != nil || string(b) != "jpeg-cover" {
		t.Fatalf("saved cover = %q, err=%v", b, err)
	}
}

func TestEnqueueYTDLPBlankOutputUsesConfiguredDefault(t *testing.T) {
	base := t.TempDir()
	a := &App{Cfg: config.New(base)}
	custom := filepath.Join(t.TempDir(), "custom-task-default")
	if err := a.Cfg.SaveDownloadLocation(config.DownloadLocation{Mode: config.DownloadLocationCustom, CustomDir: custom}); err != nil {
		t.Fatal(err)
	}
	a.Queue = queue.NewManager(queue.Options{
		MaxConcurrent:        1,
		CompletedFile:        filepath.Join(base, "completed.json"),
		ActiveWorkspacesFile: filepath.Join(base, "workspaces.json"),
		CoverDir:             filepath.Join(base, "covers"),
		DownloadsDirFunc:     a.DefaultDownloadDir,
	})
	t.Cleanup(func() { _ = a.Queue.Close() })
	started := make(chan struct{})
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	_, err := a.Queue.AddTask(queue.TaskSpec{
		TaskType:  queue.TaskTypeYTDLP,
		Title:     "occupy the only worker",
		OutputDir: t.TempDir(),
		Executor: func(tctx *queue.TaskContext) error {
			close(started)
			select {
			case <-tctx.Done():
				return context.Canceled
			case <-release:
				return nil
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("blocking task never started")
	}
	snap, err := a.EnqueueYTDLP(DownloadRequest{URL: "https://example.invalid/video"})
	if err != nil {
		t.Fatalf("EnqueueYTDLP: %v", err)
	}
	if snap.OutputDir != custom {
		t.Fatalf("queued blank output directory = %q, want configured default %q", snap.OutputDir, custom)
	}
	if got, _ := snap.Metadata["out_dir"].(string); got != custom {
		t.Fatalf("queued metadata out_dir = %q, want %q", got, custom)
	}
}
