package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

// YTDLPLatestURL is the GitHub "latest" download URL for yt-dlp.exe.
const YTDLPLatestURL = "https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp.exe"

// DenoLatestURL is the GitHub "latest" download URL for the Deno Windows zip.
const DenoLatestURL = "https://github.com/denoland/deno/releases/latest/download/deno-x86_64-pc-windows-msvc.zip"

// UserAgent mirrors ytdlp_utils._UA, sent for GitHub requests.
const UserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64)"

const metaRequestTimeout = 20 * time.Second

// releasePathRE matches both /releases/download/<tag>/<file> and
// /releases/tag/<tag>. Group 1 is the version without an optional v prefix.
var releasePathRE = regexp.MustCompile("/releases/(?:download|tag)/(?:v|V)?([^/]+)(?:/|$)")

// ReleaseVersionFromURL extracts a release version from a GitHub release page
// or asset URL (".../releases/tag/v1.2.3" -> "1.2.3").
func ReleaseVersionFromURL(rawURL string) (string, bool) {
	target := rawURL
	if u, err := url.Parse(rawURL); err == nil && u.Path != "" {
		target = u.Path
	}
	m := releasePathRE.FindStringSubmatch(target)
	if len(m) != 2 || m[1] == "" {
		return "", false
	}
	v, err := url.PathUnescape(m[1])
	if err != nil {
		v = m[1]
	}
	return v, true
}

func httpClientOr(client *http.Client) *http.Client {
	if client == nil {
		return http.DefaultClient
	}
	return client
}

// LatestVersionFromURL follows a GitHub "latest" URL just far enough to read
// the release tag from the redirect target. It returns as soon as a redirect
// destination matches /releases/(download|tag)/<version>; the body of the
// redirected release page or asset is never consumed or downloaded.
func LatestVersionFromURL(ctx context.Context, client *http.Client, latestURL string) (string, error) {
	if strings.TrimSpace(latestURL) == "" {
		return "", errors.New("update: 最新版本查询地址为空")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, metaRequestTimeout)
	defer cancel()

	c := *httpClientOr(client)
	var version string
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if v, ok := ReleaseVersionFromURL(req.URL.String()); ok {
			version = v
			// Stop before following the redirect; Do returns this response
			// with an unread body, which is closed below without reading.
			return http.ErrUseLastResponse
		}
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestURL, nil)
	if err != nil {
		return "", fmt.Errorf("update: 最新版本查询地址无效: %w", err)
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := c.Do(req)
	if err != nil {
		return "", fmt.Errorf("update: 查询最新版本失败: %w", err)
	}
	if resp.Body != nil {
		_ = resp.Body.Close()
	}
	if version != "" {
		return version, nil
	}
	return "", fmt.Errorf("update: 未从重定向解析到版本号（HTTP %d）", resp.StatusCode)
}

// LatestSookitVersion queries Sookit's default releases/latest URL.
func LatestSookitVersion(ctx context.Context, client *http.Client) (string, error) {
	return LatestVersionFromURL(ctx, client, ReleasesURL)
}

// LatestYtdlpVersion queries yt-dlp's default latest download URL.
func LatestYtdlpVersion(ctx context.Context, client *http.Client) (string, error) {
	return LatestVersionFromURL(ctx, client, YTDLPLatestURL)
}

// LatestDenoVersion queries Deno's default latest zip URL.
func LatestDenoVersion(ctx context.Context, client *http.Client) (string, error) {
	return LatestVersionFromURL(ctx, client, DenoLatestURL)
}

// FileSHA256 returns the lowercase hex SHA-256 of path, streaming in 1 MiB chunks.
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.CopyBuffer(h, f, make([]byte, 1024*1024)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

var sha256RE = regexp.MustCompile("(?i)\\b[0-9a-f]{64}\\b")

// ParseSHA256 extracts the first 64-hex SHA256 word from text (a bare digest
// or a sha256sum-style "<digest>  <name>" line) and returns it lowercased.
// It returns "" when the text has no digest.
func ParseSHA256(text string) string {
	return strings.ToLower(sha256RE.FindString(text))
}

func fetchLimited(ctx context.Context, client *http.Client, rawURL string, limit int64) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, metaRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := httpClientOr(client).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// FetchExpectedSHA256 reads <name>.sha256 from the release asset directory,
// trying v-tag then bare tag (skipping v for build.*). It matches the old
// best-effort lookup: failure returns an error and callers degrade to no check.
func FetchExpectedSHA256(ctx context.Context, client *http.Client, baseURL, tag, name string) (string, error) {
	if tag == "" || name == "" {
		return "", errors.New("update: 缺少标签或文件名，无法获取 SHA256")
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = DownloadBaseURL
	}
	var lastErr error
	for _, prefix := range []string{"v", ""} {
		if prefix == "v" && strings.HasPrefix(strings.ToLower(tag), "build.") {
			continue
		}
		u := fmt.Sprintf("%s/%s%s/%s.sha256", base, prefix, tag, name)
		text, err := fetchLimited(ctx, client, u, 4096)
		if err != nil {
			lastErr = fmt.Errorf("%s: %w", u, err)
			continue
		}
		if sha := ParseSHA256(text); sha != "" {
			return sha, nil
		}
		lastErr = fmt.Errorf("update: sha256 文件内容无法解析（%s）", u)
	}
	if lastErr == nil {
		lastErr = errors.New("update: 未找到 sha256 文件")
	}
	return "", lastErr
}
