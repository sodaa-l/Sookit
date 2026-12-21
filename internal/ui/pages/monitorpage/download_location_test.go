package monitorpage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sookit/internal/app"
	"sookit/internal/config"
	"sookit/internal/queue"
	"sookit/internal/sniff"
)

func TestAutoCoverUsesConfiguredDefaultWhenTaskOutputBlank(t *testing.T) {
	h := newHarness(t)
	h.p.PollInterval = time.Hour
	custom := filepath.Join(t.TempDir(), "custom-monitor-default")
	if err := h.app.Cfg.SaveDownloadLocation(config.DownloadLocation{Mode: config.DownloadLocationCustom, CustomDir: custom}); err != nil {
		t.Fatal(err)
	}
	const title = "默认目录监控封面"
	const videoID = "dQw4w9WgXcQ"
	started := make(chan struct{})
	release := make(chan struct{})
	h.p.CheckLive = func(context.Context, string) (*sniff.LiveStatus, error) {
		return &sniff.LiveStatus{LiveStatus: "was_live", Title: title, Channel: "频道"}, nil
	}
	h.p.Enqueue = func(req app.DownloadRequest) (queue.TaskSnapshot, error) {
		if req.OutputDir != "" {
			t.Errorf("blank monitor output was rewritten before enqueue: %q", req.OutputDir)
		}
		return h.m.AddTask(queue.TaskSpec{
			TaskType:  queue.TaskTypeYTDLP,
			Title:     req.Title,
			OutputDir: req.OutputDir,
			Metadata:  map[string]any{"url": req.URL, "out_dir": req.OutputDir},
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
	}
	dests := make(chan string, 1)
	h.p.DownloadCoverFile = func(ctx context.Context, rawURL, dest string) error {
		dests <- dest
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return os.WriteFile(dest, []byte("jpeg-cover-bytes"), 0o644)
	}
	h.addURL("https://www.youtube.com/watch?v=" + videoID)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("download executor never started")
	}
	close(release)
	h.waitText("已完成")
	var dest string
	select {
	case dest = <-dests:
	case <-time.After(2 * time.Second):
		t.Fatal("automatic cover download was not started")
	}
	wantDest := filepath.Join(custom, title+"_cover.jpg")
	if dest != wantDest {
		t.Fatalf("cover destination = %q, want configured default %q", dest, wantDest)
	}
	h.waitFor("cover written under configured default", func() bool {
		b, err := os.ReadFile(wantDest)
		return err == nil && string(b) == "jpeg-cover-bytes"
	})
}

func TestMonitorOutDirPlaceholderNamesDefaultDownloadLocation(t *testing.T) {
	h := newHarness(t)
	info, ok := h.tt.AccessNamed("保存目录")
	if !ok {
		t.Fatal("missing monitor output directory input")
	}
	if info.Value != "" {
		t.Fatalf("monitor output directory input defaults to %q, want empty", info.Value)
	}
	if info.Placeholder != "默认下载目录" {
		t.Fatalf("monitor empty output directory placeholder = %q, want %q", info.Placeholder, "默认下载目录")
	}
}
