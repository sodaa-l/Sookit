package download

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"sookit/internal/sniff"
)

// thumbnailTimeout is the whole-request timeout for DownloadThumbnail (15s in
// the legacy build). It is a variable so tests can shorten it.
var thumbnailTimeout = 15 * time.Second

const thumbnailChunkSize = 64 * 1024

// DownloadThumbnail streams rawURL into dest using User-Agent "Mozilla/5.0",
// a 15 second timeout and 64 KiB reads, matching the old download_thumbnail.
// A non-2xx response, transport failure or filesystem error is returned as
// `封面下载失败: ...`; a partially written dest is removed on failure.
func DownloadThumbnail(rawURL, dest string, log func(string)) error {
	if log != nil {
		log("下载封面: " + rawURL)
	}
	if err := downloadThumbnail(rawURL, dest); err != nil {
		return fmt.Errorf("封面下载失败: %w", err)
	}
	if log != nil {
		log("封面已保存: " + dest)
	}
	return nil
}

func downloadThumbnail(rawURL, dest string) error {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	client := &http.Client{Timeout: thumbnailTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %s", resp.Status)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		_ = f.Close()
		if !ok {
			_ = os.Remove(dest)
		}
	}()
	buf := make([]byte, thumbnailChunkSize)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	ok = true
	return nil
}

// GetThumbnailsList mirrors the old Functions.get_thumbnails_list: the five
// fixed YouTube cover tiers for a recognisable YouTube URL, or an empty slice.
// log, when non-nil, receives the same two status messages as the old build.
func GetThumbnailsList(rawURL string, log func(string)) []sniff.Thumbnail {
	list := sniff.GetThumbnailsList(rawURL)
	if log != nil {
		if len(list) == 0 {
			log("无法从 URL 提取 video_id: " + rawURL)
		} else {
			log(fmt.Sprintf("找到 %d 个封面分辨率", len(list)))
		}
	}
	return list
}
