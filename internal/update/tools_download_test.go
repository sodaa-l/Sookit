package update

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

type zipEntry struct {
	name string
	body string
}

func makeZipBytes(t *testing.T, entries ...zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractDenoZipValidAndAtomic(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	denoExe := filepath.Join(dir, "deno.exe")
	if err := os.WriteFile(denoExe, []byte("old deno"), 0o644); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(dir, "deno.zip")
	if err := os.WriteFile(zipPath, makeZipBytes(t,
		zipEntry{"README.md", "docs"},
		zipEntry{"deno.exe", "new deno binary"},
		zipEntry{"nested/other.txt", "ignored"},
	), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ExtractDenoZip(zipPath, dir); err != nil {
		t.Fatalf("ExtractDenoZip: %v", err)
	}
	got, _ := os.ReadFile(denoExe)
	if string(got) != "new deno binary" {
		t.Fatalf("deno.exe = %q", got)
	}
	for _, p := range []string{filepath.Join(dir, "README.md"), filepath.Join(dir, "nested")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("non-deno zip entry should not be extracted: %s", p)
		}
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, "deno.exe.*.tmp")); len(matches) != 0 {
		t.Fatalf("extract temp leftover: %v", matches)
	}

	// Nested path with basename deno.exe is accepted (old basename rule).
	nestedZip := filepath.Join(t.TempDir(), "nested.zip")
	_ = os.WriteFile(nestedZip, makeZipBytes(t, zipEntry{"pkg/bin/deno.exe", "nested deno"}), 0o644)
	if err := ExtractDenoZip(nestedZip, dir); err != nil {
		t.Fatalf("nested ExtractDenoZip: %v", err)
	}
	if got, _ := os.ReadFile(denoExe); string(got) != "nested deno" {
		t.Fatalf("nested deno.exe = %q", got)
	}

	// Corrupt zip / archive without deno.exe must not clobber the existing exe.
	bad := filepath.Join(t.TempDir(), "bad.zip")
	_ = os.WriteFile(bad, []byte("not a zip at all"), 0o644)
	if err := ExtractDenoZip(bad, dir); err == nil {
		t.Fatal("corrupt zip should error")
	}
	noDeno := filepath.Join(t.TempDir(), "nodeno.zip")
	_ = os.WriteFile(noDeno, makeZipBytes(t, zipEntry{"README.md", "x"}), 0o644)
	if err := ExtractDenoZip(noDeno, dir); err == nil || !strings.Contains(err.Error(), "deno.exe") {
		t.Fatalf("missing deno.exe err = %v", err)
	}
	if got, _ := os.ReadFile(denoExe); string(got) != "nested deno" {
		t.Fatalf("failed extraction clobbered deno.exe: %q", got)
	}
}

func TestExtractDenoZipRejectsPathEscape(t *testing.T) {
	cases := []string{
		"../deno.exe",
		"..\\deno.exe",
		"pkg/../../deno.exe",
		"/deno.exe",
		"C:\\evil\\deno.exe",
		"c:/evil/deno.exe",
		"pkg/..\\..\\deno.exe",
	}
	for i, badName := range cases {
		dir := t.TempDir()
		zipPath := filepath.Join(t.TempDir(), "evil.zip")
		// Include a valid deno.exe too: the whole archive must be rejected.
		data := makeZipBytes(t, zipEntry{"deno.exe", "valid looking"}, zipEntry{badName, "evil"})
		if err := os.WriteFile(zipPath, data, 0o644); err != nil {
			t.Fatal(err)
		}
		err := ExtractDenoZip(zipPath, dir)
		if !errors.Is(err, ErrUnsafeZipPath) {
			t.Errorf("case %d (%q): err = %v, want ErrUnsafeZipPath", i, badName, err)
		}
		if _, serr := os.Stat(filepath.Join(dir, "deno.exe")); !os.IsNotExist(serr) {
			t.Errorf("case %d (%q): deno.exe must not be written when archive is rejected", i, badName)
		}
	}
}

func TestCleanupYtdlpResidueAndUpdaterResultFiles(t *testing.T) {
	root := t.TempDir()
	toolsDir := filepath.Join(root, "tools")
	ytDir := filepath.Join(toolsDir, "yt-dlp")
	if err := os.MkdirAll(ytDir, 0o755); err != nil {
		t.Fatal(err)
	}
	leftovers := []string{
		filepath.Join(ytDir, "yt-dlp.exe.part"),
		filepath.Join(ytDir, "yt-dlp.exe.part.aria2"),
		filepath.Join(ytDir, "deno.exe.part"),
		filepath.Join(ytDir, "deno.exe.part.aria2"),
		filepath.Join(ytDir, "deno.zip"),
		filepath.Join(ytDir, "deno.zip.part"),
		filepath.Join(ytDir, "deno.zip.part.aria2"),
		filepath.Join(ytDir, "deno.exe.123.tmp"),
		filepath.Join(toolsDir, ".ytdlp_updater_result_bad.json"),
		filepath.Join(toolsDir, ".ytdlp_updater_result_ok.json"),
		filepath.Join(toolsDir, ".ytdlp_updater_result.json"),
	}
	for _, p := range leftovers {
		if err := os.WriteFile(p, []byte("{not valid json"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	kept := []string{
		filepath.Join(ytDir, "yt-dlp.exe"),
		filepath.Join(ytDir, "deno.exe"),
		filepath.Join(ytDir, "keep.txt"),
		filepath.Join(toolsDir, "other.json"),
		filepath.Join(toolsDir, "aria2c"),
	}
	for _, p := range kept {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("keep"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	CleanupYtdlpResidue(ytDir)
	for _, p := range leftovers {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("residue not removed: %s", p)
		}
	}
	for _, p := range kept {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("kept file removed: %s", p)
		}
	}

	dataDir := t.TempDir()
	appResult := filepath.Join(dataDir, ".app_setup_result_123.json")
	ytResult := filepath.Join(dataDir, ".ytdlp_updater_result_x.json")
	keepFile := filepath.Join(dataDir, "config.json")
	for _, p := range []string{appResult, ytResult, keepFile} {
		_ = os.WriteFile(p, []byte("{}"), 0o644)
	}
	CleanupUpdaterResultFiles(dataDir)
	for _, p := range []string{appResult, ytResult} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("updater result not removed: %s", p)
		}
	}
	if _, err := os.Stat(keepFile); err != nil {
		t.Error("CleanupUpdaterResultFiles removed an unrelated file")
	}
}

func TestDownloadYtdlpInstallUpdateAndResidue(t *testing.T) {
	root := t.TempDir()
	payload := []byte("new yt-dlp executable bytes")
	var latestHits atomic.Int32
	var downloadHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/yt-dlp/yt-dlp/releases/latest/download/yt-dlp.exe":
			latestHits.Add(1)
			// Direct 200 (no redirect): latest lookup fails, but first install
			// still needs to download and succeeds (old logic).
			_, _ = w.Write(payload)
		case "/yt-dlp/yt-dlp/releases/download/2026.12.01/yt-dlp.exe":
			downloadHits.Add(1)
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir2 := filepath.Join(root, "second", "yt-dlp")
	if err := os.MkdirAll(dir2, 0o755); err != nil {
		t.Fatal(err)
	}
	// Simulate leftovers from an interrupted old updater: a corrupt result JSON
	// in the tools directory (parent of yt-dlp) and a .part temp.
	stale2Result := filepath.Join(root, "second", ".ytdlp_updater_result_crashed.json")
	stale2Part := filepath.Join(dir2, "yt-dlp.exe.part")
	for _, p := range []string{stale2Result, stale2Part} {
		if err := os.WriteFile(p, []byte("{bad json"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	opts := ToolsOptions{Dir: dir2, YtdlpURL: srv.URL + "/yt-dlp/yt-dlp/releases/latest/download/yt-dlp.exe"}
	status, err := DownloadYtdlp(context.Background(), srv.Client(), opts)
	if err != nil || status != StatusUpdated {
		t.Fatalf("first install = (%q,%v)", status, err)
	}
	got, _ := os.ReadFile(filepath.Join(dir2, "yt-dlp.exe"))
	if !bytes.Equal(got, payload) {
		t.Fatalf("installed yt-dlp content mismatch: %q", got)
	}
	for _, p := range []string{stale2Result, stale2Part} {
		if _, serr := os.Stat(p); !os.IsNotExist(serr) {
			t.Errorf("update residue not cleaned: %s", p)
		}
	}

	// Second directory with pre-existing fake binary: version checked path.
	dir3 := filepath.Join(root, "third", "yt-dlp")
	if err := os.MkdirAll(dir3, 0o755); err != nil {
		t.Fatal(err)
	}
	copyTestBinary(t, filepath.Join(dir3, "yt-dlp.exe"))
	t.Setenv("SOOKIT_UPDATE_TEST_VERSION_OUTPUT", "2026.10.01\ndeno 2.5.0 (stable, release)\n")
	latestHits.Store(0)
	downloadHits.Store(0)
	srvUpdate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/yt-dlp/yt-dlp/releases/latest/download/yt-dlp.exe":
			latestHits.Add(1)
			http.Redirect(w, r, "/yt-dlp/yt-dlp/releases/download/2026.12.01/yt-dlp.exe", http.StatusFound)
		case "/yt-dlp/yt-dlp/releases/download/2026.12.01/yt-dlp.exe":
			downloadHits.Add(1)
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srvUpdate.Close()
	opts.Dir = dir3
	opts.YtdlpURL = srvUpdate.URL + "/yt-dlp/yt-dlp/releases/latest/download/yt-dlp.exe"
	status, err = DownloadYtdlp(context.Background(), srvUpdate.Client(), opts)
	if err != nil || status != StatusUpdated {
		t.Fatalf("version-checked update = (%q,%v)", status, err)
	}
	if latestHits.Load() != 2 || downloadHits.Load() != 1 {
		t.Fatalf("hits latest=%d download=%d (version probe + download follow redirects)", latestHits.Load(), downloadHits.Load())
	}
	got, _ = os.ReadFile(filepath.Join(dir3, "yt-dlp.exe"))
	if !bytes.Equal(got, payload) {
		t.Fatalf("updated yt-dlp content mismatch: %q", got)
	}

	// Up to date: only the redirect lookup happens, existing binary untouched.
	dir4 := filepath.Join(root, "fourth", "yt-dlp")
	if err := os.MkdirAll(dir4, 0o755); err != nil {
		t.Fatal(err)
	}
	copyTestBinary(t, filepath.Join(dir4, "yt-dlp.exe"))
	before, _ := os.ReadFile(filepath.Join(dir4, "yt-dlp.exe"))
	t.Setenv("SOOKIT_UPDATE_TEST_VERSION_OUTPUT", "2026.12.01\ndeno 2.5.0 (stable)\n")
	var hits atomic.Int32
	srvSame := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/yt-dlp/yt-dlp/releases/latest/download/yt-dlp.exe" {
			http.Redirect(w, r, "/yt-dlp/yt-dlp/releases/tag/2026.12.01", http.StatusFound)
			return
		}
		t.Errorf("unexpected request %s", r.URL.Path)
		http.NotFound(w, r)
	}))
	defer srvSame.Close()
	opts.Dir = dir4
	opts.YtdlpURL = srvSame.URL + "/yt-dlp/yt-dlp/releases/latest/download/yt-dlp.exe"
	status, err = DownloadYtdlp(context.Background(), srvSame.Client(), opts)
	if err != nil || status != StatusUpToDate {
		t.Fatalf("up-to-date = (%q,%v)", status, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("up-to-date should only request the latest redirect, hits=%d", hits.Load())
	}
	after, _ := os.ReadFile(filepath.Join(dir4, "yt-dlp.exe"))
	if !bytes.Equal(before, after) {
		t.Fatal("up-to-date must not touch yt-dlp.exe")
	}

}

func TestDownloadYtdlpFailedLatestKeepsInstalledAndPreCancel(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	copyTestBinary(t, filepath.Join(dir, "yt-dlp.exe"))
	before, _ := os.ReadFile(filepath.Join(dir, "yt-dlp.exe"))
	t.Setenv("SOOKIT_UPDATE_TEST_VERSION_OUTPUT", "2026.10.01\ndeno 2.5.0\n")
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK) // no redirect => latest lookup fails
	}))
	defer srv.Close()
	opts := ToolsOptions{Dir: dir, YtdlpURL: srv.URL + "/yt-dlp/releases/latest/download/yt-dlp.exe"}
	status, err := DownloadYtdlp(context.Background(), srv.Client(), opts)
	if err != nil || status != StatusUpToDate {
		t.Fatalf("failed latest with installed yt-dlp = (%q,%v)", status, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits=%d, want one failed lookup and no download", hits.Load())
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "yt-dlp.exe")); !bytes.Equal(before, after) {
		t.Fatal("installed yt-dlp must be kept when latest lookup fails")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	hits.Store(0)
	opts.SkipVersionCheck = true
	if _, err := DownloadYtdlp(ctx, srv.Client(), opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled err = %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("pre-canceled download made requests: %d", hits.Load())
	}
}

func TestDownloadYtdlpNeedsElevation(t *testing.T) {
	root := t.TempDir()
	blocker := filepath.Join(root, "blocker")
	if err := os.WriteFile(blocker, []byte("file"), 0o644); err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	dir := filepath.Join(blocker, "yt-dlp")
	_, err := DownloadYtdlp(context.Background(), srv.Client(), ToolsOptions{
		Dir: dir, YtdlpURL: srv.URL, SkipVersionCheck: true,
	})
	if !errors.Is(err, ErrNeedsElevation) {
		t.Fatalf("err = %v, want ErrNeedsElevation", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("unwritable target should fail before network, hits=%d", hits.Load())
	}
}

func TestDownloadDenoInstallAndZipEscape(t *testing.T) {
	zipData := makeZipBytes(t,
		zipEntry{"README.md", "docs"},
		zipEntry{"deno.exe", "deno runtime v2.5.0"},
	)
	payload := zipData
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dir := filepath.Join(t.TempDir(), "tools", "yt-dlp")
	var messages []string
	status, err := DownloadDeno(context.Background(), srv.Client(), ToolsOptions{
		Dir: dir, DenoURL: srv.URL + "/deno/releases/latest/download/deno-x86_64-pc-windows-msvc.zip",
		SkipVersionCheck: true,
		Progress: func(p Progress) {
			if p.Message != "" {
				messages = append(messages, p.Message)
			}
		},
	})
	if err != nil || status != StatusUpdated {
		t.Fatalf("force install = (%q,%v)", status, err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "deno.exe"))
	if string(got) != "deno runtime v2.5.0" {
		t.Fatalf("deno.exe = %q", got)
	}
	for _, p := range []string{filepath.Join(dir, "deno.zip"), filepath.Join(dir, "deno.zip.part"), filepath.Join(dir, "deno.exe.part")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("deno temp leftover: %s", p)
		}
	}
	joined := strings.Join(messages, "|")
	if !strings.Contains(joined, "正在下载 Deno 运行时…") || !strings.Contains(joined, "正在解压 Deno…") {
		t.Fatalf("missing deno phase messages: %v", messages)
	}

	// Zip containing a traversal entry must be rejected and leave no deno.exe.
	evilZip := makeZipBytes(t, zipEntry{"deno.exe", "should not extract"}, zipEntry{"../deno.exe", "evil"})
	evilSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(evilZip)
	}))
	defer evilSrv.Close()
	dir2 := filepath.Join(t.TempDir(), "yt-dlp")
	_, err = DownloadDeno(context.Background(), evilSrv.Client(), ToolsOptions{
		Dir: dir2, DenoURL: evilSrv.URL + "/deno.zip", SkipVersionCheck: true,
	})
	if !errors.Is(err, ErrUnsafeZipPath) {
		t.Fatalf("evil zip err = %v, want ErrUnsafeZipPath", err)
	}
	if _, serr := os.Stat(filepath.Join(dir2, "deno.exe")); !os.IsNotExist(serr) {
		t.Error("deno.exe must not be created from a rejected zip")
	}
	if _, serr := os.Stat(filepath.Join(dir2, "deno.zip")); !os.IsNotExist(serr) {
		t.Error("deno.zip should be cleaned after failed extraction")
	}
}

func TestDownloadDenoVersionCheckUpToDateAndUpdate(t *testing.T) {
	// Up to date: installed fake deno reports 2.5.0, latest tag v2.5.0.
	dir := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	copyTestBinary(t, filepath.Join(dir, "deno.exe"))
	t.Setenv("SOOKIT_UPDATE_TEST_VERSION_OUTPUT", "deno 2.5.0 (stable, release)\nv8 12.0\n")
	var hits atomic.Int32
	srvSame := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if strings.Contains(r.URL.Path, "/releases/latest/") {
			http.Redirect(w, r, "/denoland/deno/releases/tag/v2.5.0", http.StatusFound)
			return
		}
		t.Errorf("unexpected request %s", r.URL.Path)
		http.NotFound(w, r)
	}))
	defer srvSame.Close()
	status, err := DownloadDeno(context.Background(), srvSame.Client(), ToolsOptions{
		Dir: dir, DenoURL: srvSame.URL + "/denoland/deno/releases/latest/download/deno-x86_64-pc-windows-msvc.zip",
	})
	if err != nil || status != StatusUpToDate {
		t.Fatalf("deno up-to-date = (%q,%v)", status, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("up-to-date deno hits=%d, want 1", hits.Load())
	}

	// Update: current 2.4.0 < latest 2.5.0; zip download + extraction replace exe.
	dirlow := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.MkdirAll(dirlow, 0o755); err != nil {
		t.Fatal(err)
	}
	copyTestBinary(t, filepath.Join(dirlow, "deno.exe"))
	t.Setenv("SOOKIT_UPDATE_TEST_VERSION_OUTPUT", "deno 2.4.0 (stable, release)\nv8 12.0\n")
	zipData := makeZipBytes(t, zipEntry{"deno.exe", "deno runtime v2.5.0"})
	var latestHits, downloadHits atomic.Int32
	srvUpdate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/denoland/deno/releases/latest/download/deno-x86_64-pc-windows-msvc.zip":
			latestHits.Add(1)
			http.Redirect(w, r, "/denoland/deno/releases/download/v2.5.0/deno-x86_64-pc-windows-msvc.zip", http.StatusFound)
		case "/denoland/deno/releases/download/v2.5.0/deno-x86_64-pc-windows-msvc.zip":
			downloadHits.Add(1)
			_, _ = w.Write(zipData)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srvUpdate.Close()
	status, err = DownloadDeno(context.Background(), srvUpdate.Client(), ToolsOptions{
		Dir: dirlow, DenoURL: srvUpdate.URL + "/denoland/deno/releases/latest/download/deno-x86_64-pc-windows-msvc.zip",
	})
	if err != nil || status != StatusUpdated {
		t.Fatalf("deno update = (%q,%v)", status, err)
	}
	if latestHits.Load() != 2 || downloadHits.Load() != 1 {
		t.Fatalf("deno hits latest=%d download=%d (version probe + download follow redirects)", latestHits.Load(), downloadHits.Load())
	}
	got, _ := os.ReadFile(filepath.Join(dirlow, "deno.exe"))
	if string(got) != "deno runtime v2.5.0" {
		t.Fatalf("updated deno.exe = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dirlow, "deno.zip")); !os.IsNotExist(err) {
		t.Error("deno.zip left after successful update")
	}
}

func TestDownloadToolsBundleForce(t *testing.T) {
	zipData := makeZipBytes(t, zipEntry{"deno.exe", "deno bundle"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "yt-dlp.exe"):
			_, _ = w.Write([]byte("yt bundle"))
		case strings.HasSuffix(r.URL.Path, ".zip"):
			_, _ = w.Write(zipData)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := filepath.Join(t.TempDir(), "yt-dlp")
	status, err := DownloadToolsBundle(context.Background(), srv.Client(), ToolsOptions{
		Dir: dir, YtdlpURL: srv.URL + "/yt-dlp.exe", DenoURL: srv.URL + "/deno.zip",
		SkipVersionCheck: true,
	})
	if err != nil || status != StatusUpdated {
		t.Fatalf("bundle = (%q,%v)", status, err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "yt-dlp.exe")); string(got) != "yt bundle" {
		t.Fatalf("bundle yt-dlp = %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "deno.exe")); string(got) != "deno bundle" {
		t.Fatalf("bundle deno = %q", got)
	}
}
