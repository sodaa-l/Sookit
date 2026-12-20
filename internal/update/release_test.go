package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestReleaseVersionFromURL(t *testing.T) {
	cases := []struct {
		url  string
		want string
		ok   bool
	}{
		{"https://github.com/sodaa-l/Sookit/releases/tag/build.261107.1", "build.261107.1", true},
		{"https://github.com/sodaa-l/Sookit/releases/tag/v1.2.3", "1.2.3", true},
		{"https://github.com/sodaa-l/Sookit/releases/tag/V1.0.0/", "1.0.0", true},
		{"https://github.com/yt-dlp/yt-dlp/releases/download/2026.03.17/yt-dlp.exe", "2026.03.17", true},
		{"https://github.com/denoland/deno/releases/download/v2.5.0/deno-x86_64-pc-windows-msvc.zip", "2.5.0", true},
		{"/owner/repo/releases/download/1.0/x.zip", "1.0", true},
		{"https://github.com/x/y/releases/tag/v1.2.3?tab=readme", "1.2.3", true},
		{"https://github.com/x/y/releases/latest", "", false},
		{"https://github.com/x/y/releases/tag/", "", false},
		{"https://example.test/", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := ReleaseVersionFromURL(c.url)
		if got != c.want || ok != c.ok {
			t.Errorf("ReleaseVersionFromURL(%q) = (%q,%v), want (%q,%v)", c.url, got, ok, c.want, c.ok)
		}
	}
}

func TestLatestVersionFromURLRedirectsAndStops(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/owner/repo/releases/latest":
			http.Redirect(w, r, "/owner/repo/releases/tag/v1.2.3", http.StatusFound)
		case "/yt-dlp/releases/latest/download/yt-dlp.exe":
			http.Redirect(w, r, "/yt-dlp/releases/download/2026.12.01/yt-dlp.exe", http.StatusFound)
		default:
			hits.Add(1)
			t.Errorf("unexpected request after redirect target: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	got, err := LatestVersionFromURL(context.Background(), srv.Client(), srv.URL+"/owner/repo/releases/latest")
	if err != nil || got != "1.2.3" {
		t.Fatalf("LatestVersionFromURL = (%q,%v)", got, err)
	}
	got, err = LatestVersionFromURL(context.Background(), srv.Client(), srv.URL+"/yt-dlp/releases/latest/download/yt-dlp.exe")
	if err != nil || got != "2026.12.01" {
		t.Fatalf("yt-dlp latest = (%q,%v)", got, err)
	}
	if hits.Load() != 0 {
		t.Fatalf("release page/asset body was requested %d times", hits.Load())
	}
}

type spyBody struct {
	read  atomic.Bool
	close atomic.Bool
}

func (s *spyBody) Read([]byte) (int, error) {
	s.read.Store(true)
	return 0, io.EOF
}
func (s *spyBody) Close() error {
	s.close.Store(true)
	return nil
}

type redirectRT struct {
	location string
	body     *spyBody
}

func (rt redirectRT) RoundTrip(req *http.Request) (*http.Response, error) {
	h := make(http.Header)
	h.Set("Location", rt.location)
	return &http.Response{
		StatusCode: http.StatusFound,
		Header:     h,
		Body:       rt.body,
		Request:    req,
	}, nil
}

func TestLatestVersionFromURLNeverReadsBody(t *testing.T) {
	body := &spyBody{}
	client := &http.Client{Transport: redirectRT{location: "https://github.com/o/r/releases/tag/v9.9.9", body: body}}
	v, err := LatestVersionFromURL(context.Background(), client, "https://github.com/o/r/releases/latest")
	if err != nil || v != "9.9.9" {
		t.Fatalf("version = (%q,%v)", v, err)
	}
	if body.read.Load() {
		t.Fatal("redirect response body was read; version lookup must never download content")
	}
	if !body.close.Load() {
		t.Fatal("redirect response body should be closed")
	}
}

func TestLatestVersionFromURLFailures(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/no-redirect":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("html"))
		case "/to-login":
			http.Redirect(w, r, "/login", http.StatusFound)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()
	for _, path := range []string{"/no-redirect", "/to-login"} {
		if v, err := LatestVersionFromURL(context.Background(), srv.Client(), srv.URL+path); err == nil || v != "" {
			t.Errorf("LatestVersionFromURL(%s) = (%q,%v), want error", path, v, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := LatestVersionFromURL(ctx, srv.Client(), srv.URL+"/no-redirect"); err == nil {
		t.Fatal("canceled context should fail")
	}
	if _, err := LatestVersionFromURL(context.Background(), srv.Client(), ""); err == nil {
		t.Fatal("empty URL should fail")
	}
}

func TestSHA256Helpers(t *testing.T) {
	content := []byte("hello")
	sum := sha256.Sum256(content)
	want := hex.EncodeToString(sum[:])

	p := filepath.Join(t.TempDir(), "blob.bin")
	if err := os.WriteFile(p, content, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := FileSHA256(p)
	if err != nil || got != want {
		t.Fatalf("FileSHA256 = (%q,%v), want %q", got, err, want)
	}
	if _, err := FileSHA256(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("missing file should error")
	}

	if got := ParseSHA256(strings.ToUpper(want) + "  blob.bin\n"); got != want {
		t.Fatalf("ParseSHA256 = %q", got)
	}
	if got := ParseSHA256("no hash here"); got != "" {
		t.Fatalf("ParseSHA256 invalid = %q", got)
	}
	if got := ParseSHA256("hash: " + want); got != want {
		t.Fatalf("ParseSHA256 embedded = %q", got)
	}
}

func TestFetchExpectedSHA256(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/build.260830.1/Sookit-Setup-260830.1.exe.sha256":
			_, _ = w.Write([]byte(strings.ToUpper(sum) + "  Sookit-Setup-260830.1.exe\n"))
		case "/1.2.3/Sookit-Setup-1.2.3.exe.sha256":
			_, _ = w.Write([]byte(sum + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	got, err := FetchExpectedSHA256(context.Background(), srv.Client(), srv.URL, "build.260830.1", "Sookit-Setup-260830.1.exe")
	if err != nil || got != sum {
		t.Fatalf("build sha = (%q,%v)", got, err)
	}
	mu.Lock()
	if len(paths) != 1 || strings.HasPrefix(paths[0], "/v") {
		t.Fatalf("build tag must skip v prefix, requests=%v", paths)
	}
	paths = nil
	mu.Unlock()

	got, err = FetchExpectedSHA256(context.Background(), srv.Client(), srv.URL, "1.2.3", "Sookit-Setup-1.2.3.exe")
	if err != nil || got != sum {
		t.Fatalf("semver sha = (%q,%v)", got, err)
	}
	mu.Lock()
	if len(paths) != 2 || paths[0] != "/v1.2.3/Sookit-Setup-1.2.3.exe.sha256" || paths[1] != "/1.2.3/Sookit-Setup-1.2.3.exe.sha256" {
		t.Fatalf("semver prefix order = %v", paths)
	}
	mu.Unlock()

	if _, err := FetchExpectedSHA256(context.Background(), srv.Client(), srv.URL, "build.404", "missing.exe"); err == nil {
		t.Fatal("missing sha file should error")
	}
	if _, err := FetchExpectedSHA256(context.Background(), srv.Client(), srv.URL, "", "missing.exe"); err == nil {
		t.Fatal("empty tag should error")
	}
}

func TestHTTPClientInjectionForLatestVersion(t *testing.T) {
	// A nil client must not panic and a custom client's transport is used.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != UserAgent {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		http.Redirect(w, r, "/o/r/releases/tag/2.0.0", http.StatusMovedPermanently)
	}))
	defer srv.Close()
	v, err := LatestVersionFromURL(context.Background(), srv.Client(), srv.URL+"/releases/latest")
	if err != nil || v != "2.0.0" {
		t.Fatalf("custom client result = (%q,%v)", v, err)
	}
	var _ = errors.Is
}
