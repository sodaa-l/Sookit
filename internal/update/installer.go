package update

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"sookit/internal/paths"
)

// InstallerOptions selects the Sookit installer asset to download. Tag is
// required unless URL is set. URL overrides the release-derived address; Name
// overrides the local/asset filename (default Sookit-Setup-<ver>.exe for a
// tag, or the URL basename). ExpectedSHA256 is optional: when empty the code
// looks for <Name>.sha256 in the release and degrades to no verification when
// unavailable, exactly like the old download_installer. Dir defaults to
// paths.UpdatesDir().
type InstallerOptions struct {
	Tag               string
	URL               string
	Name              string
	Dir               string
	BaseURL           string
	ExpectedSHA256    string
	Progress          ProgressFunc
	UseAria2c         bool
	Aria2cPath        string
	Aria2cConnections int
	OnProcess         ProcessFunc
}

// InstallerResult describes the finished download. SHA256 is the verified
// digest, empty when no checksum was available. Reused is true when an
// existing installer already passed verification (skip-if-exists).
type InstallerResult struct {
	Path   string
	Name   string
	SHA256 string
	Reused bool
}

func installerFileMatches(dest, expected string) bool {
	st, err := os.Stat(dest)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	if expected == "" {
		return st.Size() > 0
	}
	got, err := FileSHA256(dest)
	return err == nil && strings.EqualFold(got, expected)
}

// CleanupOldInstallers removes other Sookit-Setup-*.exe installers in dir,
// keeping the freshly downloaded one. Failures are ignored (best effort), as
// in the old updater worker.
func CleanupOldInstallers(dir, keep string) {
	keepAbs, err := filepath.Abs(keep)
	if err != nil {
		keepAbs = filepath.Clean(keep)
	}
	matches, err := filepath.Glob(filepath.Join(dir, InstallerPrefix+"*.exe"))
	if err != nil {
		return
	}
	for _, m := range matches {
		abs, aerr := filepath.Abs(m)
		if aerr != nil {
			abs = filepath.Clean(m)
		}
		if abs == keepAbs || (runtime.GOOS == "windows" && strings.EqualFold(abs, keepAbs)) {
			continue
		}
		_ = os.Remove(m)
	}
}

// DownloadInstaller downloads the Sookit installer for Tag into Dir, verifies
// its SHA256 (caller-provided or fetched from the release's .sha256 asset),
// reuses an already-valid file (skip-if-exists), and removes other old
// installer .exe files after success. A checksum mismatch removes the bad
// file and returns an error wrapping ErrChecksumMismatch. Cancellation via ctx
// removes the .part temp and returns context.Canceled.
func DownloadInstaller(ctx context.Context, client *http.Client, opts InstallerOptions) (InstallerResult, error) {
	var result InstallerResult
	if ctx == nil {
		ctx = context.Background()
	}
	tag := strings.TrimSpace(opts.Tag)
	direct := strings.TrimSpace(opts.URL)
	if tag == "" && direct == "" {
		return result, errors.New("版本号为空，无法下载安装器")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}

	name := strings.TrimSpace(opts.Name)
	if name == "" && tag != "" {
		name = SetupAssetName(tag)
	}
	if name == "" {
		u, err := url.Parse(direct)
		if err != nil {
			return result, fmt.Errorf("无效的下载地址: %w", err)
		}
		name = path.Base(u.Path)
		if name == "" || name == "." || name == "/" {
			return result, errors.New("安装包名为空，无法下载安装器")
		}
	}

	dir := opts.Dir
	if dir == "" {
		dir = paths.UpdatesDir()
	}
	base := strings.TrimSpace(opts.BaseURL)
	if base == "" {
		base = DownloadBaseURL
	}
	dest := filepath.Join(dir, name)

	expected := ""
	if strings.TrimSpace(opts.ExpectedSHA256) != "" {
		expected = ParseSHA256(opts.ExpectedSHA256)
		if expected == "" {
			return result, fmt.Errorf("无效的期望 SHA256: %q", opts.ExpectedSHA256)
		}
	} else if tag != "" {
		// Old behaviour: best-effort fetch of <name>.sha256 from the release;
		// a missing/unreadable checksum file degrades to no verification.
		if sha, err := FetchExpectedSHA256(ctx, client, base, tag, name); err == nil && sha != "" {
			expected = sha
		}
		if err := ctx.Err(); err != nil {
			return result, err
		}
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}

	// skip-if-exists: reuse a previously downloaded installer only when it
	// still matches the expected hash (or, without a hash, is non-empty).
	if st, err := os.Stat(dest); err == nil {
		if st.IsDir() {
			return result, fmt.Errorf("安装器目标路径是目录: %s", dest)
		}
		if installerFileMatches(dest, expected) {
			res := InstallerResult{Path: dest, Name: name, SHA256: expected, Reused: true}
			CleanupOldInstallers(dir, dest)
			return res, nil
		}
		// Same tag re-published with different bytes: remove and re-download.
		_ = os.Remove(dest)
	}

	if err := EnsureWritableDir(dir); err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}

	urls := SetupAssetURLs(tag, base)
	if direct != "" {
		urls = []string{direct}
	}
	label := "下载安装器"
	if tag != "" {
		label += " " + tag
	}

	var lastErr error
	for _, u := range urls {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		err := DownloadFile(ctx, client, DownloadOptions{
			URL:               u,
			Dest:              dest,
			Label:             label,
			ExpectedSHA256:    expected,
			Progress:          opts.Progress,
			UseAria2c:         opts.UseAria2c,
			Aria2cPath:        opts.Aria2cPath,
			Aria2cConnections: opts.Aria2cConnections,
			OnProcess:         opts.OnProcess,
		})
		if err == nil {
			CleanupOldInstallers(dir, dest)
			return InstallerResult{Path: dest, Name: name, SHA256: expected}, nil
		}
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		if errors.Is(err, ErrChecksumMismatch) {
			_ = os.Remove(dest)
			return result, fmt.Errorf("安装器 sha256 校验失败，已删除损坏文件: %w", err)
		}
		if errors.Is(err, ErrNeedsElevation) {
			return result, err
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("未生成有效文件")
	}
	return result, fmt.Errorf("安装器下载失败: %w", lastErr)
}
