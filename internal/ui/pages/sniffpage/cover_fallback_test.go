package sniffpage

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCoverCacheKeyMatchesLegacySHA1(t *testing.T) {
	if got := coverCacheKey("https://example.invalid/best.jpg"); got != "c55eb19b0612b76a" {
		t.Fatalf("cache key = %q, want c55eb19b0612b76a", got)
	}
}

func TestCoverFallbackCacheHitSkipsDownloadAndYTDLP(t *testing.T) {
	cache := t.TempDir()
	url := "https://example.invalid/best.jpg"
	png := testPNG(t)
	if err := os.WriteFile(filepath.Join(cache, "fallback_"+coverCacheKey(url)+".webp"), png, 0o644); err != nil {
		t.Fatal(err)
	}
	res := runCoverFallback(context.Background(), coverFallbackConfig{
		CacheDir: cache, URL: url,
		Download: func(string, string) error { t.Fatal("download must not run on cache hit"); return nil },
		RunYTDLP: func(context.Context, []string) error { t.Fatal("yt-dlp must not run on cache hit"); return nil },
	})
	if !res.OK || res.Message != "缓存命中，加载成功" {
		t.Fatalf("result = %+v", res)
	}
	if !bytes.Equal(res.Data, png) {
		t.Fatal("cache hit data differs from cached product")
	}
}

func TestCoverFallbackDiskDownloadSuccess(t *testing.T) {
	cache := t.TempDir()
	url := "https://example.invalid/best.jpg"
	png := testPNG(t)
	var destGot string
	res := runCoverFallback(context.Background(), coverFallbackConfig{
		CacheDir: cache, URL: url,
		Download: func(rawURL, dest string) error {
			if rawURL != url {
				t.Fatalf("download url = %q", rawURL)
			}
			destGot = dest
			return os.WriteFile(dest, png, 0o644)
		},
		RunYTDLP: func(context.Context, []string) error {
			t.Fatal("yt-dlp must not run after disk download success")
			return nil
		},
	})
	if !res.OK || res.Message != "落盘后直接加载成功" {
		t.Fatalf("result = %+v", res)
	}
	want := filepath.Join(cache, "fallback_"+coverCacheKey(url)+".img")
	if destGot != want {
		t.Fatalf("download dest = %q, want %q", destGot, want)
	}
	if _, err := os.Stat(want); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("intermediate .img should be cleaned up, stat err=%v", err)
	}
}

func TestCoverFallbackDefaultDownloaderUsesDiskStream(t *testing.T) {
	png := testPNG(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("User-Agent") != "Mozilla/5.0" {
			t.Errorf("User-Agent = %q, want Mozilla/5.0", req.Header.Get("User-Agent"))
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	}))
	defer server.Close()
	res := runCoverFallback(context.Background(), coverFallbackConfig{
		CacheDir: t.TempDir(), URL: server.URL + "/best.jpg",
		RunYTDLP: func(context.Context, []string) error {
			t.Fatal("yt-dlp must not run when the default disk download decodes")
			return nil
		},
	})
	if !res.OK || res.Message != "落盘后直接加载成功" {
		t.Fatalf("result = %+v", res)
	}
	if !bytes.Equal(res.Data, png) {
		t.Fatal("downloaded bytes differ from server PNG")
	}
}

func TestCoverFallbackIgnoresImgInCacheAndScansYTDLPProduct(t *testing.T) {
	cache := t.TempDir()
	url := "https://example.invalid/best.jpg"
	name := coverCacheKey(url)
	png := testPNG(t)
	// A valid .img is an intermediate file, never a cache hit.
	if err := os.WriteFile(filepath.Join(cache, "fallback_"+name+".img"), png, 0o644); err != nil {
		t.Fatal(err)
	}
	// A non-decodable product before the valid one must be skipped.
	if err := os.WriteFile(filepath.Join(cache, "fallback_"+name+".aaa"), []byte("not an image"), 0o644); err != nil {
		t.Fatal(err)
	}
	var gotArgs []string
	res := runCoverFallback(context.Background(), coverFallbackConfig{
		CacheDir: cache, URL: url,
		Download: func(rawURL, dest string) error {
			return os.WriteFile(dest, []byte("download did not decode"), 0o644)
		},
		RunYTDLP: func(ctx context.Context, args []string) error {
			gotArgs = append([]string(nil), args...)
			return os.WriteFile(filepath.Join(cache, "fallback_"+name+".jpg"), png, 0o644)
		},
	})
	if !res.OK || res.Message != "yt-dlp 兜底加载成功" {
		t.Fatalf("result = %+v", res)
	}
	wantArgs := []string{
		"--skip-download", "--no-playlist", "--no-warnings", "--write-thumbnail",
		"--socket-timeout", "20", "--retries", "1",
		"-o", filepath.Join(cache, "fallback_"+name+".%(ext)s"), url,
	}
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Fatalf("args = %#v, want %#v", gotArgs, wantArgs)
	}
	if !bytes.Equal(res.Data, png) {
		t.Fatal("yt-dlp product bytes were not returned")
	}
}

func TestCoverFallbackFailureMessages(t *testing.T) {
	url := "https://example.invalid/best.jpg"
	cases := []struct {
		name    string
		ytdlp   func(context.Context, []string) error
		wantMsg string
	}{
		{
			name:    "yt-dlp process error",
			ytdlp:   func(context.Context, []string) error { return errors.New("simulated failure") },
			wantMsg: "yt-dlp 兜底失败: simulated failure",
		},
		{
			name:    "no yt-dlp product",
			ytdlp:   func(context.Context, []string) error { return nil },
			wantMsg: "yt-dlp 兜底未产出可用封面",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := runCoverFallback(context.Background(), coverFallbackConfig{
				CacheDir: t.TempDir(), URL: url,
				Download: func(string, string) error { return errors.New("HTTP 403") },
				RunYTDLP: tc.ytdlp,
			})
			if res.OK || res.Message != tc.wantMsg {
				t.Fatalf("result = %+v, want message %q", res, tc.wantMsg)
			}
		})
	}
}

func TestCoverFallbackUndecodableProductReportsActualFormat(t *testing.T) {
	cache := t.TempDir()
	url := "https://example.invalid/best.jpg"
	name := coverCacheKey(url)
	avif := []byte{0x00, 0x00, 0x00, 0x18, 0x66, 0x74, 0x79, 0x70, 0x61, 0x76, 0x69, 0x66, 0, 0, 0, 0}
	res := runCoverFallback(context.Background(), coverFallbackConfig{
		CacheDir: cache, URL: url,
		Download: func(string, string) error { return errors.New("HTTP 403") },
		RunYTDLP: func(ctx context.Context, args []string) error {
			return os.WriteFile(filepath.Join(cache, "fallback_"+name+".avif"), avif, 0o644)
		},
	})
	if res.OK || res.Message != "yt-dlp 产物无法解码（AVIF）" {
		t.Fatalf("result = %+v", res)
	}
}

func TestCoverFallbackCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	res := runCoverFallback(ctx, coverFallbackConfig{
		CacheDir: t.TempDir(), URL: "https://example.invalid/best.jpg",
		Download: func(string, string) error { called = true; return nil },
		RunYTDLP: func(context.Context, []string) error { called = true; return nil },
	})
	if !res.Canceled || called {
		t.Fatalf("result=%+v called=%v, want canceled without work", res, called)
	}
}

func TestSniffImageFormatMagicBytes(t *testing.T) {
	jxlContainer := []byte{0x00, 0x00, 0x00, 0x0c, 0x4a, 0x58, 0x4c, 0x20, 0x0d, 0x0a, 0x87, 0x0a, 0x61}
	cases := []struct {
		name string
		head []byte
		want string
	}{
		{"jpeg", []byte{0xff, 0xd8, 0xff, 0xe0}, "JPEG"},
		{"png", []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}, "PNG"},
		{"webp", []byte{0x52, 0x49, 0x46, 0x46, 0x10, 0x00, 0x00, 0x00, 0x57, 0x45, 0x42, 0x50}, "WEBP"},
		{"avif", []byte{0x00, 0x00, 0x00, 0x18, 0x66, 0x74, 0x79, 0x70, 0x61, 0x76, 0x69, 0x66}, "AVIF"},
		{"heic", []byte{0x00, 0x00, 0x00, 0x18, 0x66, 0x74, 0x79, 0x70, 0x68, 0x65, 0x69, 0x63}, "HEIF/HEIC"},
		{"other brand", []byte{0x00, 0x00, 0x00, 0x18, 0x66, 0x74, 0x79, 0x70, 0x6d, 0x70, 0x34, 0x32}, "MP42"},
		{"tiff le", []byte{0x49, 0x49, 0x2a, 0x00}, "TIFF"},
		{"tiff be", []byte{0x4d, 0x4d, 0x00, 0x2a}, "TIFF"},
		{"bmp", []byte{0x42, 0x4d, 0x10, 0x00, 0x00, 0x00}, "BMP"},
		{"jxl codestream", []byte{0xff, 0x0a}, "JPEG XL"},
		{"jxl container", jxlContainer, "JPEG XL"},
		{"svg", []byte("<svg xmlns='http://www.w3.org/2000/svg'></svg>"), "SVG"},
		{"xml svg", []byte("<?xml version='1.0'?><svg></svg>"), "SVG"},
		{"ico", []byte{0x00, 0x00, 0x01, 0x00}, "ICO"},
		{"unknown", []byte("hello world"), "未知"},
		{"empty", nil, "未知"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "probe.bin")
			if err := os.WriteFile(path, tc.head, 0o644); err != nil {
				t.Fatal(err)
			}
			if got := sniffImageFormat(path); got != tc.want {
				t.Fatalf("sniffImageFormat = %q, want %q", got, tc.want)
			}
		})
	}
	if got := sniffImageFormat(filepath.Join(t.TempDir(), "missing")); got != "未知" {
		t.Fatalf("missing file format = %q", got)
	}
}
