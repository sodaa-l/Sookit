//go:build windows

package update

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"

	"sookit/internal/config"
	"sookit/internal/paths"
)

// IsToolsUpdateHelper reports whether args asks this process to run the
// elevated yt-dlp/Deno update helper.
func IsToolsUpdateHelper(args []string) bool {
	for _, a := range args {
		if a == ToolsUpdateHelperArg {
			return true
		}
	}
	return false
}

// StartToolsUpdateHelper launches this executable with the UAC runas verb.
// Only the fixed helper flag is passed; the target directory is always the
// installed tools directory and can never be supplied by the UI or CLI.
func StartToolsUpdateHelper() error {
	if err := ClearToolsUpdateStatus(); err != nil {
		return err
	}
	if err := writeToolsUpdateStatus(ToolsUpdateStatus{Phase: ToolsPhaseStarting}); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	params, err := windows.UTF16PtrFromString(ToolsUpdateHelperArg)
	if err != nil {
		return err
	}
	if err := windows.ShellExecute(0, verb, file, params, nil, 1); err != nil {
		return fmt.Errorf("无法启动管理员组件更新器（已取消 UAC 或权限不足）: %w", err)
	}
	return nil
}

// RunToolsUpdateHelper runs in the elevated Sookit.exe instance. It derives
// the tools directory from the installed executable, reads the persisted
// download options, updates yt-dlp and Deno with a cancellable context and
// publishes progress/results to tools-update-status.json.
func RunToolsUpdateHelper() int {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	defer close(done)
	if toolsUpdateCancelRequested() {
		cancel()
	}
	go func() {
		t := time.NewTicker(200 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if toolsUpdateCancelRequested() {
					cancel()
					return
				}
			}
		}
	}()

	_ = writeToolsUpdateStatus(ToolsUpdateStatus{Phase: ToolsPhaseStarting})
	cfg := config.New(paths.DataDir()).LoadDownloadConfig()
	opts := ToolsOptions{
		Dir:               YtdlpDir(),
		UseAria2c:         cfg.UseAria2c,
		Aria2cPath:        Aria2cPath(),
		Aria2cConnections: cfg.Aria2cConnections,
	}
	final := runToolsUpdateSequence(ctx, http.DefaultClient, opts, toolsUpdateDownloaders{
		Ytdlp: DownloadYtdlp,
		Deno:  DownloadDeno,
	}, func(st ToolsUpdateStatus) {
		_ = writeToolsUpdateStatus(st)
	})
	if err := writeToolsUpdateStatus(final); err != nil {
		fmt.Fprintln(os.Stderr, "写入组件更新状态失败:", err)
		return 1
	}
	if final.Phase == ToolsPhaseFailed || final.Phase == ToolsPhaseCancelled {
		if final.Phase == ToolsPhaseFailed && final.Message != "" {
			fmt.Fprintln(os.Stderr, final.Message)
		}
		return 1
	}
	if !errors.Is(ctx.Err(), context.Canceled) && final.Phase == ToolsPhaseDone {
		return 0
	}
	return 1
}
