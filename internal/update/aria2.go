package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"sookit/internal/proc"
)

// downloadWithAria2c runs the optional aria2c multi-connection downloader to
// tmp. Progress is polled from the growing temp file (aria2c writes \r-only
// progress lines that a line reader may not deliver promptly). Cancellation
// kills the whole aria2c process tree via internal/proc.
func downloadWithAria2c(ctx context.Context, aria2, rawURL, tmp, label string, connections int, progress ProgressFunc, onProcess ProcessFunc) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if connections <= 0 {
		connections = 16
	}
	args := []string{
		"-x", strconv.Itoa(connections),
		"-s", strconv.Itoa(connections),
		"-k", "1M",
		"--summary-interval", "1",
		"--console-log-level", "notice",
		"--file-allocation", "none",
		"--allow-overwrite=true",
		"--auto-file-renaming=false",
		"--dir", filepath.Dir(tmp),
		"--out", filepath.Base(tmp),
		rawURL,
	}
	r, err := proc.Start(proc.Command{Path: aria2, Args: args}, nil, nil)
	if err != nil {
		return fmt.Errorf("aria2c 启动失败: %w", err)
	}
	if onProcess != nil {
		onProcess(r.PID())
	}
	done := make(chan proc.Exit, 1)
	go func() { done <- r.Wait() }()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	var lastSize int64 = -1
	for {
		select {
		case <-ctx.Done():
			_ = r.KillTree()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
			}
			return ctx.Err()
		case ex := <-done:
			if !ex.OK() {
				detail := strings.TrimSpace(ex.Tail)
				if detail == "" && ex.Err != nil {
					detail = ex.Err.Error()
				}
				return fmt.Errorf("aria2c 退出码 %d：%s", ex.Code, detail)
			}
			st, serr := os.Stat(tmp)
			if serr != nil || st.Size() <= 0 {
				return errors.New("aria2c 未生成有效文件")
			}
			if progress != nil {
				progress(Progress{Label: label, Done: st.Size(), Total: 0})
			}
			return nil
		case <-ticker.C:
			if st, serr := os.Stat(tmp); serr == nil && st.Size() > 0 && st.Size() != lastSize {
				lastSize = st.Size()
				if progress != nil {
					progress(Progress{Label: label, Done: lastSize, Total: 0})
				}
			}
		}
	}
}
