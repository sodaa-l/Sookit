package update

import (
	"bytes"
	"context"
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

func TestDownloadInstallerAutoSHAReuseAndCleanup(t *testing.T) {
	var mu sync.Mutex
	payload := []byte("installer v1 bytes")
	sha := hexOf(payload)
	var downloads atomic.Int32
	var shaFetches atomic.Int32
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		p := payload
		h := sha
		switch r.URL.Path {
		case "/build.261220.1/Sookit-Setup-261220.1.exe.sha256":
			shaFetches.Add(1)
		case "/build.261220.1/Sookit-Setup-261220.1.exe":
			downloads.Add(1)
		}
		mu.Unlock()
		switch r.URL.Path {
		case "/build.261220.1/Sookit-Setup-261220.1.exe.sha256":
			_, _ = w.Write([]byte(h + "  Sookit-Setup-261220.1.exe\n"))
		case "/build.261220.1/Sookit-Setup-261220.1.exe":
			_, _ = w.Write(p)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	oldInstaller := filepath.Join(dir, "Sookit-Setup-261107.1.exe")
	if err := os.WriteFile(oldInstaller, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(dir, "keep-me.txt")
	if err := os.WriteFile(unrelated, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	var texts []string
	opts := InstallerOptions{
		Tag: "build.261220.1", Dir: dir, BaseURL: srv.URL,
		Progress: func(p Progress) { texts = append(texts, p.Text()) },
	}
	res, err := DownloadInstaller(context.Background(), srv.Client(), opts)
	if err != nil {
		t.Fatalf("DownloadInstaller: %v", err)
	}
	if res.Reused || res.SHA256 != sha || res.Name != "Sookit-Setup-261220.1.exe" {
		t.Fatalf("result = %+v", res)
	}
	if res.Path != filepath.Join(dir, "Sookit-Setup-261220.1.exe") {
		t.Fatalf("path = %q", res.Path)
	}
	got, _ := os.ReadFile(res.Path)
	if !bytes.Equal(got, payload) {
		t.Fatalf("content mismatch")
	}
	if downloads.Load() != 1 || shaFetches.Load() != 1 {
		t.Fatalf("downloads=%d shaFetches=%d paths=%v", downloads.Load(), shaFetches.Load(), paths)
	}
	if strings.Contains(strings.Join(paths, ","), "/vbuild.") {
		t.Fatalf("build tag must not request v prefix: %v", paths)
	}
	foundProgress := false
	for _, s := range texts {
		if strings.Contains(s, "下载安装器 build.261220.1") && strings.Contains(s, "%") {
			foundProgress = true
		}
	}
	if !foundProgress {
		t.Fatalf("missing installer progress text: %v", texts)
	}
	if _, err := os.Stat(oldInstaller); !os.IsNotExist(err) {
		t.Error("old installer should have been cleaned up")
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Error("unrelated file must be kept")
	}
	if _, err := os.Stat(res.Path + ".part"); !os.IsNotExist(err) {
		t.Error("temp left after success")
	}

	// skip-if-exists: second call reuses the verified installer, no download.
	res2, err := DownloadInstaller(context.Background(), srv.Client(), opts)
	if err != nil || !res2.Reused || res2.SHA256 != sha {
		t.Fatalf("reuse result = (%+v, %v)", res2, err)
	}
	if downloads.Load() != 1 {
		t.Fatalf("reuse triggered a new download: downloads=%d", downloads.Load())
	}

	// Same tag re-published with different bytes: old file must be replaced.
	newPayload := []byte("installer v1 re-published bytes")
	newSHA := hexOf(newPayload)
	mu.Lock()
	payload = newPayload
	sha = newSHA
	mu.Unlock()
	res3, err := DownloadInstaller(context.Background(), srv.Client(), opts)
	if err != nil || res3.Reused || res3.SHA256 != newSHA {
		t.Fatalf("republished result = (%+v, %v)", res3, err)
	}
	got, _ = os.ReadFile(res3.Path)
	if !bytes.Equal(got, newPayload) {
		t.Fatalf("re-published content mismatch")
	}
	if downloads.Load() != 2 {
		t.Fatalf("re-published tag should trigger a new download, got %d", downloads.Load())
	}
}

func TestDownloadInstallerSemverPrefixFallbackWithExplicitSHA(t *testing.T) {
	payload := []byte("semver installer")
	sha := hexOf(payload)
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		if r.URL.Path == "/1.2.3/Sookit-Setup-1.2.3.exe" {
			_, _ = w.Write(payload)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	dir := t.TempDir()
	res, err := DownloadInstaller(context.Background(), srv.Client(), InstallerOptions{
		Tag: "1.2.3", Dir: dir, BaseURL: srv.URL, ExpectedSHA256: strings.ToUpper(sha),
	})
	if err != nil {
		t.Fatalf("DownloadInstaller: %v", err)
	}
	if res.SHA256 != sha || res.Name != "Sookit-Setup-1.2.3.exe" {
		t.Fatalf("result = %+v", res)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(paths) != 2 ||
		paths[0] != "/v1.2.3/Sookit-Setup-1.2.3.exe" ||
		paths[1] != "/1.2.3/Sookit-Setup-1.2.3.exe" {
		t.Fatalf("fallback order = %v", paths)
	}
	found := false
	for _, p := range paths {
		if strings.HasSuffix(p, ".sha256") {
			found = true
		}
	}
	if found {
		t.Fatalf("explicit SHA must not trigger a release .sha256 fetch: %v", paths)
	}
}

func TestDownloadInstallerChecksumMismatchCleansBadFiles(t *testing.T) {
	payload := []byte("payload")
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "setup.exe")
	// A stale mismatching file from an earlier attempt is removed, and the
	// bad new download is discarded too (old "已删除损坏文件" behaviour).
	if err := os.WriteFile(dest, []byte("stale bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := DownloadInstaller(context.Background(), srv.Client(), InstallerOptions{
		URL: srv.URL + "/setup.exe", Name: "setup.exe", Dir: dir,
		ExpectedSHA256: strings.Repeat("f", 64),
	})
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("err = %v, want ErrChecksumMismatch", err)
	}
	for _, p := range []string{dest, dest + ".part", dest + ".part.aria2"} {
		if _, serr := os.Stat(p); !os.IsNotExist(serr) {
			t.Errorf("bad file not cleaned: %s", p)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("checksum failure should stop after first candidate, hits=%d", hits.Load())
	}
}

func TestDownloadInstallerNoSHAFileDegradesAndURLDerivesName(t *testing.T) {
	payload := []byte("no checksum asset")
	var downloaded atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/build.260101.1/Sookit-Setup-260101.1.exe":
			downloaded.Add(1)
			_, _ = w.Write(payload)
		case "/custom/My Installer.exe":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	res, err := DownloadInstaller(context.Background(), srv.Client(), InstallerOptions{
		Tag: "build.260101.1", Dir: dir, BaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("DownloadInstaller without sha asset: %v", err)
	}
	if res.SHA256 != "" || res.Reused {
		t.Fatalf("expected unverified fresh result, got %+v", res)
	}
	if got, _ := os.ReadFile(res.Path); !bytes.Equal(got, payload) {
		t.Fatalf("content mismatch")
	}

	dir2 := t.TempDir()
	res, err = DownloadInstaller(context.Background(), srv.Client(), InstallerOptions{
		URL: srv.URL + "/custom/My%20Installer.exe", Dir: dir2, ExpectedSHA256: hexOf(payload),
	})
	if err != nil {
		t.Fatalf("direct URL download: %v", err)
	}
	if res.Name != "My Installer.exe" || res.Path != filepath.Join(dir2, "My Installer.exe") {
		t.Fatalf("derived name/path = %+v", res)
	}
	if got, _ := os.ReadFile(res.Path); !bytes.Equal(got, payload) {
		t.Fatalf("direct URL content mismatch")
	}

	if _, err := DownloadInstaller(context.Background(), srv.Client(), InstallerOptions{Dir: dir}); err == nil {
		t.Fatal("empty tag and URL should error")
	}
	if _, err := DownloadInstaller(context.Background(), srv.Client(), InstallerOptions{
		URL: srv.URL, Dir: dir, ExpectedSHA256: "garbage",
	}); err == nil {
		t.Fatal("invalid explicit sha should error")
	}
}

func TestDownloadInstallerPreCanceledStopsBeforeNetwork(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := DownloadInstaller(ctx, srv.Client(), InstallerOptions{Tag: "build.1.1", Dir: t.TempDir(), BaseURL: srv.URL})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("pre-canceled installer still made %d requests", hits.Load())
	}
}

func TestDownloadInstallerCancelMidwayCleansTemp(t *testing.T) {
	var once sync.Once
	progress := make(chan struct{})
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
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() {
		_, err := DownloadInstaller(ctx, srv.Client(), InstallerOptions{
			URL: srv.URL + "/slow.exe", Name: "slow.exe", Dir: dir,
			ExpectedSHA256: strings.Repeat("a", 64),
			Progress: func(p Progress) {
				once.Do(func() {
					close(progress)
					cancel()
				})
			},
		})
		errCh <- err
	}()
	select {
	case <-progress:
	case <-time.After(5 * time.Second):
		t.Fatal("no installer progress before timeout")
	}
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel err = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("DownloadInstaller did not return after cancel")
	}
	dest := filepath.Join(dir, "slow.exe")
	for _, p := range []string{dest, dest + ".part", dest + ".part.aria2"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("cancel left file behind: %s", p)
		}
	}
}
