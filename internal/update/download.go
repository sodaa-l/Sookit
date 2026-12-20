package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

var (
	// ErrCanceled is returned (wrapped or directly) when the caller's context
	// is canceled. It aliases context.Canceled so errors.Is works with both.
	ErrCanceled = context.Canceled
	// ErrNeedsElevation marks a target directory that cannot be written. The
	// caller (UI) may offer relaying the download through an elevated helper;
	// this package never changes permissions or elevates by itself.
	ErrNeedsElevation = errors.New("update: 目标目录不可写（需要管理员权限）")
	// ErrChecksumMismatch marks a downloaded file whose SHA256 differs from
	// the expected digest. The temporary file has already been removed.
	ErrChecksumMismatch = errors.New("update: SHA256 校验失败")
	// ErrUnsafeZipPath marks a zip archive containing a path traversal entry
	// (absolute path, drive prefix or a ".." component).
	ErrUnsafeZipPath = errors.New("update: 压缩包条目路径越界")
)

// Progress is one download progress notification. Total is 0 when the server
// did not report a Content-Length (or for aria2c byte polling); Percent then
// returns -1. Message carries a non-numeric status line (for example an aria2c
// fallback notice or the Deno extraction phase).
type Progress struct {
	Label   string
	Done    int64
	Total   int64
	Message string
}

// Percent returns the integer percentage 0..100, or -1 when Total is unknown.
func (p Progress) Percent() int {
	if p.Total <= 0 {
		return -1
	}
	pct := int(float64(p.Done) / float64(p.Total) * 100)
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

// Text formats progress in the old UI style:
// "下载 yt-dlp.exe — 23% (4.0 MB / 17.3 MB)".
func (p Progress) Text() string {
	if p.Message != "" {
		return p.Message
	}
	label := p.Label
	if p.Total > 0 {
		body := fmt.Sprintf("%d%% (%s / %s)", p.Percent(), FormatSize(p.Done), FormatSize(p.Total))
		if label != "" {
			return label + " — " + body
		}
		return body
	}
	if p.Done > 0 {
		if label != "" {
			return label + " — " + FormatSize(p.Done)
		}
		return FormatSize(p.Done)
	}
	return label
}

// FormatSize formats a byte count like the old _format_size helper.
func FormatSize(n int64) string {
	f := float64(n)
	for _, unit := range []string{"B", "KB", "MB", "GB"} {
		if f < 1024 {
			return fmt.Sprintf("%.1f %s", f, unit)
		}
		f /= 1024
	}
	return fmt.Sprintf("%.1f TB", f)
}

// ProgressFunc receives throttled progress notifications.
type ProgressFunc func(Progress)

// ProcessFunc receives the PID of a helper process (currently aria2c) so the
// caller can kill it as a last resort; cancellation itself is context-driven.
type ProcessFunc func(pid int)

// ProbeWriteDir checks whether dir is writable by creating and removing a
// small temporary probe file. It never creates dir, never changes permissions
// and never elevates. Any failure (missing or read-only directory) is wrapped
// so errors.Is(err, ErrNeedsElevation) is true.
func ProbeWriteDir(dir string) error {
	f, err := os.CreateTemp(dir, ".sookit-update-write-probe-*")
	if err != nil {
		return fmt.Errorf("%w: %s: %v", ErrNeedsElevation, dir, err)
	}
	name := f.Name()
	if cerr := f.Close(); cerr != nil {
		_ = os.Remove(name)
		return fmt.Errorf("%w: %s: %v", ErrNeedsElevation, dir, cerr)
	}
	if err := os.Remove(name); err != nil {
		return fmt.Errorf("%w: %s: %v", ErrNeedsElevation, dir, err)
	}
	return nil
}

// IsDirWritable reports whether dir currently accepts a probe file.
func IsDirWritable(dir string) bool { return ProbeWriteDir(dir) == nil }

// EnsureWritableDir creates dir (and parents) if needed and then verifies it
// is writable with ProbeWriteDir. Failure wraps ErrNeedsElevation.
func EnsureWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("%w: 创建目录 %s 失败: %v", ErrNeedsElevation, dir, err)
	}
	return ProbeWriteDir(dir)
}

// DownloadOptions describes one file download to Dest.
type DownloadOptions struct {
	URL               string
	Dest              string
	Label             string
	ExpectedSHA256    string // optional; verified on the temp file before replace
	Progress          ProgressFunc
	UseAria2c         bool
	Aria2cPath        string // optional; default Aria2cPath()
	Aria2cConnections int
	OnProcess         ProcessFunc
}

// DownloadFile downloads URL into Dest through Dest+".part" and atomically
// renames it into place after (optional) SHA256 verification. On error or
// cancellation the temp file and any .aria2 control file are removed; an
// existing Dest is left untouched by checksum failures. When UseAria2c is set
// and aria2c exists it is tried first, falling back to a pure Go HTTP stream.
func DownloadFile(ctx context.Context, client *http.Client, opts DownloadOptions) error {
	if strings.TrimSpace(opts.URL) == "" {
		return errors.New("update: 下载地址为空")
	}
	if strings.TrimSpace(opts.Dest) == "" {
		return errors.New("update: 下载目标为空")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	expected := ""
	if strings.TrimSpace(opts.ExpectedSHA256) != "" {
		expected = ParseSHA256(opts.ExpectedSHA256)
		if expected == "" {
			return fmt.Errorf("update: 无效的期望 SHA256 %q", opts.ExpectedSHA256)
		}
	}

	label := opts.Label
	if label == "" {
		label = "下载 " + filepath.Base(opts.Dest)
	}
	if err := EnsureWritableDir(filepath.Dir(opts.Dest)); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	tmp := opts.Dest + ".part"
	cleanup := func() {
		_ = os.Remove(tmp)
		_ = os.Remove(tmp + ".aria2")
	}
	cleanup() // drop stale leftovers from an interrupted earlier attempt

	if opts.UseAria2c {
		aria2 := opts.Aria2cPath
		if aria2 == "" {
			aria2 = Aria2cPath()
		}
		if aria2 != "" && isFile(aria2) {
			err := downloadWithAria2c(ctx, aria2, opts.URL, tmp, label, opts.Aria2cConnections, opts.Progress, opts.OnProcess)
			if err == nil {
				// aria2c finished: a checksum/rename failure is final and must
				// not retry the same bytes over HTTP.
				ferr := finalizeDownload(tmp, opts.Dest, expected, label)
				if ferr == nil {
					_ = os.Remove(tmp + ".aria2")
					return nil
				}
				cleanup()
				return ferr
			}
			cleanup()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			if opts.Progress != nil {
				opts.Progress(Progress{Label: label, Message: label + " — aria2c 下载失败，改用单线程重试…"})
			}
		}
	}

	if err := downloadWithHTTP(ctx, client, opts.URL, tmp, label, opts.Progress); err != nil {
		cleanup()
		return err
	}
	if err := finalizeDownload(tmp, opts.Dest, expected, label); err != nil {
		cleanup()
		return err
	}
	_ = os.Remove(tmp + ".aria2")
	return nil
}

func downloadWithHTTP(ctx context.Context, client *http.Client, rawURL, tmp, label string, progress ProgressFunc) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return fmt.Errorf("%s: 下载地址无效: %w", label, err)
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := httpClientOr(client).Do(req)
	if err != nil {
		return fmt.Errorf("%s: 网络下载失败: %w", label, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s: 下载失败: HTTP %s", label, resp.Status)
	}

	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o666)
	if err != nil {
		if os.IsPermission(err) {
			return fmt.Errorf("%w: %s: %v", ErrNeedsElevation, label, err)
		}
		return fmt.Errorf("%s: 创建临时文件失败: %w", label, err)
	}

	total := resp.ContentLength
	if total < 0 {
		total = 0
	}
	if progress != nil {
		progress(Progress{Label: label, Done: 0, Total: total})
	}
	buf := make([]byte, 64*1024)
	var done int64
	for {
		if cerr := ctx.Err(); cerr != nil {
			_ = f.Close()
			return fmt.Errorf("%s: %w", label, cerr)
		}
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				_ = f.Close()
				return fmt.Errorf("%s: 写入临时文件失败: %w", label, werr)
			}
			done += int64(n)
			if progress != nil {
				progress(Progress{Label: label, Done: done, Total: total})
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = f.Close()
			if cerr := ctx.Err(); cerr != nil {
				return fmt.Errorf("%s: %w", label, cerr)
			}
			return fmt.Errorf("%s: 下载中断: %w", label, rerr)
		}
	}
	if cerr := ctx.Err(); cerr != nil {
		_ = f.Close()
		return fmt.Errorf("%s: %w", label, cerr)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("%s: 关闭临时文件失败: %w", label, err)
	}
	return nil
}

func finalizeDownload(tmp, dest, expected, label string) error {
	st, err := os.Stat(tmp)
	if err != nil {
		return fmt.Errorf("%s: 下载未生成文件: %w", label, err)
	}
	if st.Size() <= 0 {
		return fmt.Errorf("%s: 下载内容为空", label)
	}
	if expected != "" {
		actual, err := FileSHA256(tmp)
		if err != nil {
			return fmt.Errorf("%s: 计算 SHA256 失败: %w", label, err)
		}
		if !strings.EqualFold(actual, expected) {
			return fmt.Errorf("%w: %s 期望 %s，实际 %s", ErrChecksumMismatch, label, expected, actual)
		}
	}
	if err := os.Rename(tmp, dest); err != nil {
		if os.IsPermission(err) {
			return fmt.Errorf("%w: 替换 %s 失败: %v", ErrNeedsElevation, dest, err)
		}
		return fmt.Errorf("%s: 替换 %s 失败: %w", label, dest, err)
	}
	return nil
}
