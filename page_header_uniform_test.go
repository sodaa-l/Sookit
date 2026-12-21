package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"sookit/internal/app"
	"sookit/internal/applog"
	"sookit/internal/config"
	"sookit/internal/queue"
	"sookit/internal/sniff"
	"sookit/internal/ui/shell"
)

// TestAllPageHeadersUseShared44DIPTileAndAlignWithSidebar renders every real
// page in the shell and checks that each header comes from kit.PageHeader
// (the single shared 44 DIP icon tile), that removed badges stay gone, and
// that every title's first dark ink row is flush with the top of the sidebar
// navigation (the 视频嗅探 row at 54 DIP).
func TestAllPageHeadersUseShared44DIPTileAndAlignWithSidebar(t *testing.T) {
	dir := t.TempDir()
	m := queue.NewManager(queue.Options{
		CompletedFile:        filepath.Join(dir, "completed_tasks.json"),
		ActiveWorkspacesFile: filepath.Join(dir, "active_workspaces.json"),
		CoverDir:             filepath.Join(dir, "covers"),
		DownloadsDir:         filepath.Join(dir, "downloads"),
	})
	t.Cleanup(func() { _ = m.Close() })
	a := &app.App{Version: appVersion, Root: dir, DataDir: dir, Cfg: config.New(dir), Log: applog.Nop(), Queue: m}
	a.SniffOpts = sniff.Options{
		ToolsDir: filepath.Join(dir, "tools"),
		YTDLPDir: filepath.Join(dir, "tools", "yt-dlp"),
		LookPath: func(string) (string, error) { return "", errors.New("not on PATH") },
	}
	ps := buildPageSet(a)
	ps.monitor.FetchCover = func(context.Context, string) ([]byte, error) { return nil, errors.New("off") }
	ps.monitor.DownloadCoverFile = func(context.Context, string, string) error { return errors.New("off") }
	h := shell.New(ps.list)
	tt := ui.NewTester(h.View(), 1131, 731)
	t.Cleanup(func() {
		tt.Close()
		ps.gif.Stop()
		a.Close()
	})
	tt.SetDark(false)
	tt.SetTitleBar(ui.TitleBar{Height: 46, Right: 138})
	tt.Frame()
	sidebarTop, ok := tt.Find("视频嗅探")
	if !ok {
		t.Fatal("top sidebar navigation row not found")
	}
	if sidebarTop.Y < 53.99 || sidebarTop.Y > 54.01 {
		t.Fatalf("top sidebar navigation row Y = %.2f, want 54 DIP", sidebarTop.Y)
	}

	for _, p := range ps.list {
		h.Go(p.ID)
		tt.Frame()
		tile, ok := tt.Find("页头图标")
		if !ok {
			t.Fatalf("%s page header is not the shared kit.PageHeader (missing 页头图标); texts=%q", p.ID, tt.Texts())
		}
		if tile.W < 43.99 || tile.W > 44.01 || tile.H < 43.99 || tile.H > 44.01 {
			t.Errorf("%s header icon tile = %.2fx%.2f, want 44x44 DIP", p.ID, tile.W, tile.H)
		}
		if tile.X < 223.99 || tile.X > 224.01 {
			t.Errorf("%s header icon tile X = %.2f, want sidebar 200 + 24 DIP page padding = 224", p.ID, tile.X)
		}
		titleTop := -1
		img := tt.Image()
		for y := 0; y < 96 && titleTop < 0; y++ {
			for x := 201; x < 900; x++ {
				c := img.RGBAAt(x, y)
				if c.R < 90 && c.G < 110 && c.B < 110 {
					titleTop = y
					break
				}
			}
		}
		if titleTop < 0 {
			t.Fatalf("%s title ink not found in the header", p.ID)
		}
		if titleTop != int(sidebarTop.Y) {
			t.Errorf("%s title ink top Y = %d, sidebar navigation top Y = %.2f, want flush", p.ID, titleTop, sidebarTop.Y)
		}
		switch p.ID {
		case "gif", "subtitle", "replace", "extract":
			for _, txt := range tt.Texts() {
				if txt == "GIF" || txt == "FFmpeg" {
					t.Errorf("%s still renders removed header badge text %q", p.ID, txt)
				}
			}
		}
	}

	// Wide window: every page centers the same 1000 DIP content column inside
	// 24 DIP page padding. Main pane = 1440-200 = 1240; padded = 1192;
	// centered 1000 column starts at 200 + 24 + (1192-1000)/2 = 320 DIP.
	tt.Resize(1440, 900)
	tt.Frame()
	for _, p := range ps.list {
		h.Go(p.ID)
		tt.Frame()
		tile, ok := tt.Find("页头图标")
		if !ok {
			t.Fatalf("%s header icon tile missing at 1440 wide", p.ID)
		}
		if tile.X < 319.99 || tile.X > 320.01 {
			t.Errorf("%s header icon tile X at 1440 = %.2f, want centered 1000 DIP column at 320", p.ID, tile.X)
		}
	}
}
