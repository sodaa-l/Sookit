package update

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func emitMessage(p ProgressFunc, text string) {
	if p != nil {
		p(Progress{Message: text})
	}
}

// DownloadYtdlp installs or updates the bundled yt-dlp.exe. Unless
// SkipVersionCheck is set it first compares the local "yt-dlp --version" with
// GitHub latest: up-to-date returns StatusUpToDate; a failed latest lookup
// while an installed version exists conservatively keeps the local copy
// (old behaviour); missing/unreadable local version downloads.
func DownloadYtdlp(ctx context.Context, client *http.Client, opts ToolsOptions) (Status, error) {
	dir, ytdlpURL, _ := opts.resolved()
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	exePath := filepath.Join(dir, "yt-dlp.exe")
	need := true
	if !opts.SkipVersionCheck {
		cur := ""
		if isFile(exePath) {
			cur = ProbeYtdlpVersion(ctx, exePath)
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		latest, err := LatestVersionFromURL(ctx, client, ytdlpURL)
		if err != nil {
			latest = ""
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		switch {
		case cur != "" && latest != "":
			need = IsToolVersionNewer(cur, latest)
		case cur != "":
			need = false
		default:
			need = true
		}
	}
	if !need {
		return StatusUpToDate, nil
	}
	err := DownloadFile(ctx, client, DownloadOptions{
		URL:               ytdlpURL,
		Dest:              exePath,
		Label:             "下载 yt-dlp.exe",
		Progress:          opts.Progress,
		UseAria2c:         opts.UseAria2c,
		Aria2cPath:        opts.Aria2cPath,
		Aria2cConnections: opts.Aria2cConnections,
		OnProcess:         opts.OnProcess,
	})
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", err
	}
	CleanupYtdlpResidue(dir)
	return StatusUpdated, nil
}

// DownloadDeno installs or updates the bundled Deno runtime. Unless
// SkipVersionCheck is set it compares "deno --version" with GitHub latest,
// using the same rules as DownloadYtdlp. On update it downloads the Windows
// zip, extracts only deno.exe with archive/zip (rejecting path traversal) and
// atomically replaces deno.exe; the zip and temp files are always cleaned up.
func DownloadDeno(ctx context.Context, client *http.Client, opts ToolsOptions) (Status, error) {
	dir, _, denoURL := opts.resolved()
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	exePath := filepath.Join(dir, "deno.exe")
	need := true
	if !opts.SkipVersionCheck {
		cur := ""
		if isFile(exePath) {
			cur = ProbeDenoVersion(ctx, exePath)
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		latest, err := LatestVersionFromURL(ctx, client, denoURL)
		if err != nil {
			latest = ""
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		switch {
		case cur != "" && latest != "":
			need = IsToolVersionNewer(cur, latest)
		case cur != "":
			need = false
		default:
			need = true
		}
	}
	if !need {
		return StatusUpToDate, nil
	}
	if err := EnsureWritableDir(dir); err != nil {
		return "", err
	}
	zipPath := filepath.Join(dir, "deno.zip")
	emitMessage(opts.Progress, "正在下载 Deno 运行时…")
	err := DownloadFile(ctx, client, DownloadOptions{
		URL:               denoURL,
		Dest:              zipPath,
		Label:             "下载 Deno",
		Progress:          opts.Progress,
		UseAria2c:         opts.UseAria2c,
		Aria2cPath:        opts.Aria2cPath,
		Aria2cConnections: opts.Aria2cConnections,
		OnProcess:         opts.OnProcess,
	})
	if err == nil {
		if cerr := ctx.Err(); cerr != nil {
			err = cerr
		} else {
			emitMessage(opts.Progress, "正在解压 Deno…")
			err = ExtractDenoZip(zipPath, dir)
		}
	}
	// Always remove the zip and any temp leftovers (old finally/unlink rules).
	_ = os.Remove(zipPath)
	_ = os.Remove(zipPath + ".part")
	_ = os.Remove(zipPath + ".part.aria2")
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", err
	}
	CleanupYtdlpResidue(dir)
	return StatusUpdated, nil
}

// DownloadToolsBundle runs DownloadYtdlp then DownloadDeno with independent
// update checks and returns StatusUpdated if either changed, else StatusUpToDate.
func DownloadToolsBundle(ctx context.Context, client *http.Client, opts ToolsOptions) (Status, error) {
	yt, err := DownloadYtdlp(ctx, client, opts)
	if err != nil {
		return "", err
	}
	deno, err := DownloadDeno(ctx, client, opts)
	if err != nil {
		return "", err
	}
	if yt == StatusUpToDate && deno == StatusUpToDate {
		return StatusUpToDate, nil
	}
	return StatusUpdated, nil
}

func safeZipEntry(name string) bool {
	if name == "" {
		return false
	}
	norm := strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(norm, "/") {
		return false
	}
	// Windows drive prefix (C:...) is absolute on Windows.
	if len(norm) >= 2 && norm[1] == ':' {
		return false
	}
	for _, part := range strings.Split(norm, "/") {
		if part == ".." {
			return false
		}
	}
	return true
}

func isDenoExeEntry(f *zip.File) bool {
	if f.FileInfo().IsDir() || f.Mode()&os.ModeSymlink != 0 {
		return false
	}
	norm := strings.ReplaceAll(f.Name, "\\", "/")
	return strings.EqualFold(path.Base(norm), "deno.exe")
}

// ExtractDenoZip extracts only deno.exe from the Deno zip into dir, writing a
// temp file and renaming it over dir/deno.exe so an extraction failure never
// clobbers a working copy. Every archive entry name is validated first:
// absolute paths, drive-prefixed paths and any ".." component reject the
// whole archive with an error wrapping ErrUnsafeZipPath. Other entries are
// ignored and never written to disk.
func ExtractDenoZip(zipPath, dir string) error {
	if strings.TrimSpace(dir) == "" {
		return errors.New("解压目标目录为空")
	}
	if err := EnsureWritableDir(dir); err != nil {
		return err
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("Deno 压缩包损坏: %w", err)
	}
	defer zr.Close()

	var target *zip.File
	for _, f := range zr.File {
		if !safeZipEntry(f.Name) {
			return fmt.Errorf("%w: %s", ErrUnsafeZipPath, f.Name)
		}
		if target == nil && isDenoExeEntry(f) {
			target = f
		}
	}
	if target == nil {
		return errors.New("Deno 压缩包中未找到 deno.exe")
	}

	rc, err := target.Open()
	if err != nil {
		return fmt.Errorf("读取 Deno 压缩包失败: %w", err)
	}
	defer rc.Close()

	tmp, err := os.CreateTemp(dir, "deno.exe.*.tmp")
	if err != nil {
		if os.IsPermission(err) {
			return fmt.Errorf("%w: %v", ErrNeedsElevation, err)
		}
		return fmt.Errorf("创建 Deno 临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := io.Copy(tmp, rc); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("解压 Deno 失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("写入 Deno 失败: %w", err)
	}
	dest := filepath.Join(dir, "deno.exe")
	if err := os.Rename(tmpName, dest); err != nil {
		if os.IsPermission(err) {
			return fmt.Errorf("%w: 替换 deno.exe 失败: %v", ErrNeedsElevation, err)
		}
		return fmt.Errorf("替换 deno.exe 失败: %w", err)
	}
	success = true
	return nil
}

// CleanupUpdaterResultFiles removes stale updater handshake files from dir:
// .ytdlp_updater_result_*.json, .ytdlp_updater_result.json and
// .app_setup_result_*.json. The old reader deleted these after consuming them
// (corrupt JSON included); this cleanup covers leftovers from interrupted runs.
func CleanupUpdaterResultFiles(dir string) {
	if dir == "" {
		return
	}
	for _, pattern := range []string{".ytdlp_updater_result_*.json", ".ytdlp_updater_result.json", ".app_setup_result_*.json"} {
		matches, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			continue
		}
		for _, m := range matches {
			_ = os.Remove(m)
		}
	}
}

// CleanupYtdlpResidue removes interrupted-update leftovers: .part/.aria2
// download temps next to yt-dlp.exe/deno.exe, stray deno.zip and extraction
// temp files, plus stale updater result JSON files in the parent tools
// directory (old _try_read_updater_result / _download_file cleanup rules).
// Failures are ignored. DownloadYtdlp and DownloadDeno call this after a
// successful update; callers may also run it at startup.
func CleanupYtdlpResidue(dir string) {
	if dir == "" {
		return
	}
	for _, name := range []string{
		"yt-dlp.exe.part", "yt-dlp.exe.part.aria2",
		"deno.exe.part", "deno.exe.part.aria2",
		"deno.zip", "deno.zip.part", "deno.zip.part.aria2",
	} {
		_ = os.Remove(filepath.Join(dir, name))
	}
	if matches, err := filepath.Glob(filepath.Join(dir, "deno.exe.*.tmp")); err == nil {
		for _, m := range matches {
			_ = os.Remove(m)
		}
	}
	toolsDir := filepath.Dir(filepath.Clean(dir))
	if toolsDir != "" && toolsDir != "." && toolsDir != filepath.Clean(dir) {
		toolsDir = filepath.Join(toolsDir)
		for _, pattern := range []string{".ytdlp_updater_result_*.json", ".ytdlp_updater_result.json"} {
			matches, gerr := filepath.Glob(filepath.Join(toolsDir, pattern))
			if gerr != nil {
				continue
			}
			for _, m := range matches {
				_ = os.Remove(m)
			}
		}
	}
}
