package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func hexOf(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestProgressAndFormatSize(t *testing.T) {
	p := Progress{Label: "下载 yt-dlp.exe", Done: 1, Total: 4}
	if p.Percent() != 25 {
		t.Fatalf("percent = %d", p.Percent())
	}
	if got, want := p.Text(), "下载 yt-dlp.exe — 25% (1.0 B / 4.0 B)"; got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
	if got := (Progress{Done: 50, Total: 100}).Text(); got != "50% (50.0 B / 100.0 B)" {
		t.Fatalf("text without label = %q", got)
	}
	if got := (Progress{Label: "x", Done: 1536}).Text(); got != "x — 1.5 KB" {
		t.Fatalf("unknown total text = %q", got)
	}
	if got := (Progress{Label: "x"}).Percent(); got != -1 {
		t.Fatalf("unknown percent = %d", got)
	}
	if got := (Progress{Label: "x", Message: "状态"}).Text(); got != "状态" {
		t.Fatalf("message text = %q", got)
	}
	for in, want := range map[int64]string{
		0: "0.0 B", 1023: "1023.0 B", 1024: "1.0 KB", 1024 * 1024: "1.0 MB",
		1024 * 1024 * 1024: "1.0 GB", 1024 * 1024 * 1024 * 1024: "1.0 TB",
	} {
		if got := FormatSize(in); got != want {
			t.Errorf("FormatSize(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestProbeWriteDir(t *testing.T) {
	dir := t.TempDir()
	if err := ProbeWriteDir(dir); err != nil {
		t.Fatalf("temp dir should be writable: %v", err)
	}
	if !IsDirWritable(dir) {
		t.Fatal("IsDirWritable(temp) = false")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("probe left files behind: %v", entries)
	}

	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ProbeWriteDir(blocker); !errors.Is(err, ErrNeedsElevation) {
		t.Fatalf("ProbeWriteDir(file) err = %v, want ErrNeedsElevation", err)
	}
	missing := filepath.Join(dir, "missing")
	if err := ProbeWriteDir(missing); !errors.Is(err, ErrNeedsElevation) {
		t.Fatalf("ProbeWriteDir(missing) err = %v", err)
	}
	if err := EnsureWritableDir(filepath.Join(dir, "a", "b", "c")); err != nil {
		t.Fatalf("EnsureWritableDir nested: %v", err)
	}
	if st, err := os.Stat(filepath.Join(dir, "a", "b", "c")); err != nil || !st.IsDir() {
		t.Fatalf("nested dir not created: %v", err)
	}
}

func TestDownloadFileHTTPProgressAndAtomicReplace(t *testing.T) {
	payload := bytes.Repeat([]byte("abcdefgh"), 20000) // 160 KB -> several chunks
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != UserAgent {
			t.Errorf("user agent = %q", r.Header.Get("User-Agent"))
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "yt-dlp.exe")
	if err := os.WriteFile(dest, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	var events []Progress
	err := DownloadFile(context.Background(), srv.Client(), DownloadOptions{
		URL: srv.URL + "/yt-dlp.exe", Dest: dest, Label: "下载 yt-dlp.exe",
		Progress: func(p Progress) { events = append(events, p) },
	})
	if err != nil {
		t.Fatalf("DownloadFile: %v", err)
	}
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, payload) {
		t.Fatalf("dest content mismatch (%d bytes)", len(got))
	}
	if len(events) < 2 {
		t.Fatalf("expected progress events, got %d", len(events))
	}
	last := events[len(events)-1]
	if last.Done != int64(len(payload)) || last.Total != int64(len(payload)) || last.Percent() != 100 {
		t.Fatalf("final progress = %+v", last)
	}
	if !strings.Contains(last.Text(), "100%") || !strings.Contains(last.Text(), "下载 yt-dlp.exe") {
		t.Fatalf("final text = %q", last.Text())
	}
	for _, leftover := range []string{dest + ".part", dest + ".part.aria2"} {
		if _, err := os.Stat(leftover); !os.IsNotExist(err) {
			t.Errorf("leftover temp exists: %s", leftover)
		}
	}
}

func TestDownloadFileChecksumSuccessAndFailureCleansTemp(t *testing.T) {
	payload := []byte("the installer payload")
	sha := hexOf(payload)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dir := t.TempDir()
	okDest := filepath.Join(dir, "ok.exe")
	if err := DownloadFile(context.Background(), srv.Client(), DownloadOptions{
		URL: srv.URL, Dest: okDest, ExpectedSHA256: strings.ToUpper(sha),
	}); err != nil {
		t.Fatalf("checksum success: %v", err)
	}

	badDest := filepath.Join(dir, "bad.exe")
	if err := os.WriteFile(badDest, []byte("previous good bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	// stale leftovers from an interrupted attempt must also disappear
	if err := os.WriteFile(badDest+".part", []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badDest+".part.aria2", []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := DownloadFile(context.Background(), srv.Client(), DownloadOptions{
		URL: srv.URL, Dest: badDest, ExpectedSHA256: strings.Repeat("0", 64),
	})
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("checksum mismatch err = %v", err)
	}
	got, _ := os.ReadFile(badDest)
	if string(got) != "previous good bytes" {
		t.Fatalf("existing dest was clobbered on checksum failure: %q", got)
	}
	for _, leftover := range []string{badDest + ".part", badDest + ".part.aria2"} {
		if _, err := os.Stat(leftover); !os.IsNotExist(err) {
			t.Errorf("temp not cleaned: %s", leftover)
		}
	}

	if err := DownloadFile(context.Background(), srv.Client(), DownloadOptions{
		URL: srv.URL, Dest: filepath.Join(dir, "invalid-hash.exe"), ExpectedSHA256: "not-a-digest",
	}); err == nil {
		t.Fatal("invalid expected digest should error")
	}
}

func TestDownloadFileHTTPFailuresAndEmptyBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/empty" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	dir := t.TempDir()
	for _, tc := range []struct{ name, path string }{{"notfound.exe", "/404"}, {"empty.exe", "/empty"}} {
		dest := filepath.Join(dir, tc.name)
		if err := DownloadFile(context.Background(), srv.Client(), DownloadOptions{URL: srv.URL + tc.path, Dest: dest}); err == nil {
			t.Errorf("%s should fail", tc.path)
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Errorf("%s: dest should not exist", tc.path)
		}
		if _, err := os.Stat(dest + ".part"); !os.IsNotExist(err) {
			t.Errorf("%s: temp should be cleaned", tc.path)
		}
	}
	if err := DownloadFile(context.Background(), srv.Client(), DownloadOptions{URL: "", Dest: filepath.Join(dir, "x")}); err == nil {
		t.Error("empty URL should fail")
	}
	if err := DownloadFile(context.Background(), srv.Client(), DownloadOptions{URL: srv.URL, Dest: ""}); err == nil {
		t.Error("empty dest should fail")
	}
}

func TestDownloadFileCancelMidwayCleansTemp(t *testing.T) {
	var once sync.Once
	firstProgress := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(1024*1024))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(bytes.Repeat([]byte("x"), 32*1024))
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "cancelled.exe")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() {
		errCh <- DownloadFile(ctx, srv.Client(), DownloadOptions{
			URL: srv.URL + "/slow", Dest: dest,
			Progress: func(p Progress) {
				once.Do(func() {
					close(firstProgress)
					cancel()
				})
			},
		})
	}()
	select {
	case <-firstProgress:
	case <-time.After(5 * time.Second):
		t.Fatal("no progress callback before timeout")
	}
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel err = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("DownloadFile did not return after cancel")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Error("canceled download left dest behind")
	}
	for _, leftover := range []string{dest + ".part", dest + ".part.aria2"} {
		if _, err := os.Stat(leftover); !os.IsNotExist(err) {
			t.Errorf("cancel left temp behind: %s", leftover)
		}
	}
}

func TestDownloadFilePreCancelAndNeedsElevation(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dest := filepath.Join(t.TempDir(), "never", "x.exe")
	err := DownloadFile(ctx, srv.Client(), DownloadOptions{URL: srv.URL, Dest: dest})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-cancel err = %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("pre-canceled download still made %d requests", hits.Load())
	}

	base := t.TempDir()
	blocker := filepath.Join(base, "blocker")
	if err := os.WriteFile(blocker, []byte("i am a file"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest = filepath.Join(blocker, "nested", "x.exe")
	err = DownloadFile(context.Background(), srv.Client(), DownloadOptions{URL: srv.URL, Dest: dest})
	if !errors.Is(err, ErrNeedsElevation) {
		t.Fatalf("unwritable target err = %v, want ErrNeedsElevation", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("unwritable target still made %d requests", hits.Load())
	}
}

func TestDownloadFileChunkedUnknownLength(t *testing.T) {
	payload := bytes.Repeat([]byte("z"), 10000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	dest := filepath.Join(t.TempDir(), "chunked.bin")
	var last Progress
	if err := DownloadFile(context.Background(), srv.Client(), DownloadOptions{
		URL: srv.URL, Dest: dest, Progress: func(p Progress) { last = p },
	}); err != nil {
		t.Fatalf("chunked download: %v", err)
	}
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, payload) {
		t.Fatalf("chunked content mismatch")
	}
	if last.Done != int64(len(payload)) || last.Total != 0 || last.Percent() != -1 {
		t.Fatalf("chunked final progress = %+v", last)
	}
	if !strings.Contains(last.Text(), FormatSize(int64(len(payload)))) {
		t.Fatalf("chunked text = %q", last.Text())
	}
}

func TestDownloadFileAria2cFailureFallsBackToHTTP(t *testing.T) {
	payload := []byte("downloaded via pure Go fallback")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dir := t.TempDir()
	fakeAria2 := filepath.Join(dir, "aria2c.exe")
	if err := os.WriteFile(fakeAria2, []byte("this is not a real executable"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "out.bin")
	var messages []string
	err := DownloadFile(context.Background(), srv.Client(), DownloadOptions{
		URL: srv.URL + "/out.bin", Dest: dest, UseAria2c: true, Aria2cPath: fakeAria2,
		Progress: func(p Progress) {
			if p.Message != "" {
				messages = append(messages, p.Message)
			}
		},
	})
	if err != nil {
		t.Fatalf("fallback download: %v", err)
	}
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, payload) {
		t.Fatalf("fallback payload mismatch: %q", got)
	}
	if len(messages) == 0 || !strings.Contains(strings.Join(messages, "|"), "aria2c 下载失败") {
		t.Fatalf("fallback notice missing: %v", messages)
	}
	if _, err := os.Stat(dest + ".part"); !os.IsNotExist(err) {
		t.Error("aria2 fallback left .part behind")
	}
}
