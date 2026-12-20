package download

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDownloadThumbnailStreamsAndSetsUserAgent(t *testing.T) {
	payload := bytes.Repeat([]byte("0123456789abcdef"), 20*1024) // 320 KiB, > 64 KiB chunks
	var gotUA, gotMethod, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		gotMethod = r.Method
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "封面 图片.jpg")
	if err := os.WriteFile(dest, bytes.Repeat([]byte("x"), len(payload)+2048), 0o644); err != nil {
		t.Fatal(err)
	}
	var logs []string
	url := srv.URL + "/cover.jpg"
	if err := DownloadThumbnail(url, dest, func(s string) { logs = append(logs, s) }); err != nil {
		t.Fatalf("DownloadThumbnail: %v", err)
	}
	if gotUA != "Mozilla/5.0" {
		t.Errorf("User-Agent = %q, want Mozilla/5.0", gotUA)
	}
	if gotMethod != http.MethodGet || gotPath != "/cover.jpg" {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}
	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, payload) {
		t.Fatalf("downloaded %d bytes, want %d identical bytes", len(data), len(payload))
	}
	expectArgsEqual(t, logs, []string{"下载封面: " + url, "封面已保存: " + dest})
}

func TestDownloadThumbnailErrors(t *testing.T) {
	t.Run("http_404", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.NotFound(w, r)
		}))
		defer srv.Close()
		dest := filepath.Join(t.TempDir(), "missing.jpg")
		var logs []string
		err := DownloadThumbnail(srv.URL+"/none.jpg", dest, func(s string) { logs = append(logs, s) })
		if err == nil {
			t.Fatal("expected error for HTTP 404")
		}
		if !strings.Contains(err.Error(), "封面下载失败") || !strings.Contains(err.Error(), "404") {
			t.Fatalf("err = %q, want 封面下载失败 + 404", err.Error())
		}
		if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
			t.Fatalf("dest exists after 404 (stat err=%v)", statErr)
		}
		expectArgsEqual(t, logs, []string{"下载封面: " + srv.URL + "/none.jpg"})
	})

	t.Run("invalid_url_and_missing_directory", func(t *testing.T) {
		if err := DownloadThumbnail("://bad", filepath.Join(t.TempDir(), "x.jpg"), nil); err == nil || !strings.Contains(err.Error(), "封面下载失败") {
			t.Fatalf("invalid URL err = %v", err)
		}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("ok"))
		}))
		defer srv.Close()
		dest := filepath.Join(t.TempDir(), "no-such-dir", "x.jpg")
		if err := DownloadThumbnail(srv.URL, dest, nil); err == nil || !strings.Contains(err.Error(), "封面下载失败") {
			t.Fatalf("missing dir err = %v", err)
		}
	})

	t.Run("truncated_body_removes_partial_file", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "1000")
			_, _ = w.Write([]byte("short"))
		}))
		defer srv.Close()
		dest := filepath.Join(t.TempDir(), "partial.jpg")
		err := DownloadThumbnail(srv.URL, dest, nil)
		if err == nil {
			t.Fatal("expected error for truncated body")
		}
		if !strings.Contains(err.Error(), "封面下载失败") {
			t.Fatalf("err = %q", err.Error())
		}
		if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
			t.Fatalf("partial dest was not removed (stat err=%v)", statErr)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		old := thumbnailTimeout
		thumbnailTimeout = 120 * time.Millisecond
		defer func() { thumbnailTimeout = old }()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(2 * time.Second):
			case <-r.Context().Done():
			}
		}))
		defer srv.Close()
		dest := filepath.Join(t.TempDir(), "slow.jpg")
		start := time.Now()
		err := DownloadThumbnail(srv.URL, dest, nil)
		if err == nil {
			t.Fatal("expected timeout error")
		}
		if !strings.Contains(err.Error(), "封面下载失败") {
			t.Fatalf("err = %q", err.Error())
		}
		if elapsed := time.Since(start); elapsed > 1500*time.Millisecond {
			t.Fatalf("timeout took %v, want ~120ms", elapsed)
		}
	})

	// Ensure io is used on all build configurations (Read is exercised in the
	// streaming loop above).
	_ = io.EOF
}

func TestGetThumbnailsList(t *testing.T) {
	var logs []string
	list := GetThumbnailsList("https://www.youtube.com/watch?v=dQw4w9WgXcQ", func(s string) { logs = append(logs, s) })
	if len(list) != 5 {
		t.Fatalf("len(list) = %d, want 5", len(list))
	}
	if list[0].URL != "https://i.ytimg.com/vi/dQw4w9WgXcQ/maxresdefault.jpg" {
		t.Fatalf("list[0].URL = %q", list[0].URL)
	}
	expectArgsEqual(t, logs, []string{"找到 5 个封面分辨率"})

	logs = nil
	list = GetThumbnailsList("https://example.com/video", func(s string) { logs = append(logs, s) })
	if len(list) != 0 {
		t.Fatalf("non-YouTube list = %v, want empty", list)
	}
	expectArgsEqual(t, logs, []string{"无法从 URL 提取 video_id: https://example.com/video"})

	if list = GetThumbnailsList("https://youtu.be/dQw4w9WgXcQ", nil); len(list) != 5 {
		t.Fatalf("youtu.be list len = %d, want 5", len(list))
	}
}
