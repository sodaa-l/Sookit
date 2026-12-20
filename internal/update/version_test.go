package update

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestSemverTuple(t *testing.T) {
	cases := []struct {
		in   string
		want []int
	}{
		{"1.2.3", []int{1, 2, 3}},
		{" 01.02 ", []int{1, 2}},
		{"0", []int{0}},
		{"", nil},
		{"1.a", nil},
		{"1..2", nil},
		{"1.2.", nil},
	}
	for _, c := range cases {
		if got := SemverTuple(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("SemverTuple(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestIsNewer(t *testing.T) {
	cases := []struct {
		local, remote string
		want          bool
	}{
		{"build.260816.1", "build.260816.2", true},
		{"build.260816.2", "build.260816.1", false},
		{"build.260816", "build.260816.1", true},
		{"build.260816.1", "build.260816", false},
		{"build.260816", "build.260816", false},
		{"build.260816.9", "build.260817", true},
		{"build.260817", "build.260816.9", false},
		{"build.260816.1", "BUILD.260816.2", true},
		{" build.260816.1 ", "build.260816.2", true},
		{"build.260816.01", "build.260816.1", false},
		{"build.260816.1", "build.260816.01", false},
		{"build.260816.2", "build.260815.100", false},
		{"build.269999.1", "build.270101.1", true},
		{"build.000101.0", "build.000101.1", true},
		{"build.260816.1", "1.0.0", true},
		{"dev", "1.0.0", true},
		{"v1.0.0", "1.0.1", true},
		{"1.0.0", "0.9.9", false},
		{"0.9.9", "1.0.0", true},
		{"1.2", "1.2.0", true},
		{"1.2.0", "1.2", false},
		{"1.02.0", "1.2.0", false},
		{"1.0.0", "1.0.0.0", true},
		{"1.0.0.0", "1.0.0", false},
		{"dev", "build.260816.1", false},
		{"1.0.0", "v1.0.1", false},
		{"build.260816.1", "build.260816.1.0", false},
		{"", "1.0.0", false},
		{"1.0.0", "", false},
		{"   ", "1.0.0", false},
		{"build.260816.2", "2.0.0", true},
	}
	for _, c := range cases {
		if got := IsNewer(c.local, c.remote); got != c.want {
			t.Errorf("IsNewer(%q, %q) = %v, want %v", c.local, c.remote, got, c.want)
		}
	}
}

func TestSemverAndDateRecognition(t *testing.T) {
	for _, v := range []string{"1", "1.2", "1.2.3", "0.0.1"} {
		if !IsSemver(v) {
			t.Errorf("IsSemver(%q) = false", v)
		}
	}
	for _, v := range []string{"v1.2.3", "1.2.x", "1..2", "1.2.3-beta", ""} {
		if IsSemver(v) {
			t.Errorf("IsSemver(%q) = true", v)
		}
	}
	for _, v := range []string{"build.260816", "build.260816.1", "BUILD.260816.12"} {
		if !IsDateVersion(v) {
			t.Errorf("IsDateVersion(%q) = false", v)
		}
	}
	for _, v := range []string{"build.26081", "build.260816.1.2", "260816.1", "build.260816a"} {
		if IsDateVersion(v) {
			t.Errorf("IsDateVersion(%q) = true", v)
		}
	}
}

func TestNormalizeAndToolVersionCompare(t *testing.T) {
	if got := NormalizeVersion("2026.03.17"); got != "2026.3.17" {
		t.Fatalf("NormalizeVersion = %q", got)
	}
	if got := NormalizeVersion(" v2.05.0 "); got != "2.5.0" {
		t.Fatalf("NormalizeVersion = %q", got)
	}
	if got := NormalizeVersion("weird"); got != "weird" {
		t.Fatalf("NormalizeVersion fallback = %q", got)
	}
	if !IsToolVersionNewer("2026.03.17", "2026.10.1") {
		t.Error("numeric compare must treat October as newer than March")
	}
	if !IsToolVersionNewer("2.5.0", "2.10.0") {
		t.Error("2.10.0 should be newer than 2.5.0")
	}
	if IsToolVersionNewer("2.10.0", "2.5.0") {
		t.Error("2.5.0 is older")
	}
	if IsToolVersionNewer("2026.03.17", "2026.3.17") {
		t.Error("leading zeros must compare equal")
	}
	if CompareToolVersion("v1.2.0", "1.2") <= 0 {
		t.Error("1.2.0 should be treated as newer than 1.2 by tuple compare")
	}
	if CompareToolVersion("2.0", "2.0.0") >= 0 {
		t.Error("shorter tuple compares smaller")
	}
}

func TestAssetNamingAndURLs(t *testing.T) {
	cases := map[string]string{
		"build.260830.1":  "260830.1",
		"v1.2.3":          "1.2.3",
		"Vbuild.260830.1": "260830.1",
		"vv1.0":           "1.0",
		"260830.1":        "260830.1",
	}
	for tag, want := range cases {
		if got := AssetVersion(tag); got != want {
			t.Errorf("AssetVersion(%q) = %q, want %q", tag, got, want)
		}
	}
	if got := SetupAssetName("build.260830.1"); got != "Sookit-Setup-260830.1.exe" {
		t.Fatalf("SetupAssetName = %q", got)
	}
	urls := SetupAssetURLs("build.260830.1", "https://example.test/dl")
	if len(urls) != 1 || urls[0] != "https://example.test/dl/build.260830.1/Sookit-Setup-260830.1.exe" {
		t.Fatalf("build tag urls = %v", urls)
	}
	urls = SetupAssetURLs("1.0.0", "https://example.test/dl/")
	want := []string{
		"https://example.test/dl/v1.0.0/Sookit-Setup-1.0.0.exe",
		"https://example.test/dl/1.0.0/Sookit-Setup-1.0.0.exe",
	}
	if !reflect.DeepEqual(urls, want) {
		t.Fatalf("semver urls = %v, want %v", urls, want)
	}
	if got := SetupAssetURLs("", ""); got != nil {
		t.Fatalf("empty tag urls = %v", got)
	}
}

func newUpdateServer(t *testing.T, destination string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination, http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCheckSelfUpdateStates(t *testing.T) {
	const latestTag = "build.261200.1"
	srv := newUpdateServer(t, "/sodaa-l/Sookit/releases/tag/"+latestTag)
	base := srv.URL + "/sodaa-l/Sookit/releases/latest"

	opts := SelfCheckOptions{
		Current:         "build.261107.1",
		ReleasesURL:     base,
		DownloadBaseURL: "https://downloads.example.test/dl",
	}
	res := CheckSelfUpdate(context.Background(), srv.Client(), opts)
	if res.Status != StatusNewer || !res.HasUpdate || res.Ignored {
		t.Fatalf("newer result = %+v", res)
	}
	if res.Current != "build.261107.1" || res.Latest != latestTag {
		t.Fatalf("versions = %+v", res)
	}
	if res.AssetName != "Sookit-Setup-261200.1.exe" {
		t.Fatalf("asset = %q", res.AssetName)
	}
	wantURL := "https://downloads.example.test/dl/build.261200.1/Sookit-Setup-261200.1.exe"
	if res.DownloadURL != wantURL || len(res.DownloadURLs) != 1 || res.DownloadURLs[0] != wantURL {
		t.Fatalf("urls = %q %v", res.DownloadURL, res.DownloadURLs)
	}
	if !strings.HasSuffix(res.ReleaseURL, "/releases/tag/"+latestTag) {
		t.Fatalf("release url = %q", res.ReleaseURL)
	}
	if res.Err != nil {
		t.Fatalf("unexpected err: %v", res.Err)
	}

	opts.Ignored = latestTag
	res = CheckSelfUpdate(context.Background(), srv.Client(), opts)
	if res.Status != StatusIgnored || !res.Ignored || !res.HasUpdate {
		t.Fatalf("ignored result = %+v", res)
	}

	opts.Ignored = "build.1.0"
	res = CheckSelfUpdate(context.Background(), srv.Client(), opts)
	if res.Status != StatusNewer || res.Ignored {
		t.Fatalf("other ignored version should still be newer: %+v", res)
	}
}

func TestCheckSelfUpdateLatestAndSemver(t *testing.T) {
	srv := newUpdateServer(t, "/sodaa-l/Sookit/releases/tag/build.261107.1")
	res := CheckSelfUpdate(context.Background(), srv.Client(), SelfCheckOptions{
		Current:     "build.261107.1",
		ReleasesURL: srv.URL + "/sodaa-l/Sookit/releases/latest",
	})
	if res.Status != StatusLatest || res.HasUpdate || res.Ignored || res.Latest != "build.261107.1" {
		t.Fatalf("latest result = %+v", res)
	}

	semverSrv := newUpdateServer(t, "/sodaa-l/Sookit/releases/tag/v1.0.0")
	res = CheckSelfUpdate(context.Background(), semverSrv.Client(), SelfCheckOptions{
		Current:         "build.261107.1",
		ReleasesURL:     semverSrv.URL + "/sodaa-l/Sookit/releases/latest",
		DownloadBaseURL: "https://downloads.example.test/dl",
	})
	if res.Status != StatusNewer || res.Latest != "1.0.0" {
		t.Fatalf("semver result = %+v", res)
	}
	if len(res.DownloadURLs) != 2 ||
		res.DownloadURLs[0] != "https://downloads.example.test/dl/v1.0.0/Sookit-Setup-1.0.0.exe" ||
		res.DownloadURLs[1] != "https://downloads.example.test/dl/1.0.0/Sookit-Setup-1.0.0.exe" {
		t.Fatalf("semver download urls = %v", res.DownloadURLs)
	}
}

func TestCheckSelfUpdateFailureAndDefaultCurrent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("no redirect here"))
	}))
	defer srv.Close()
	res := CheckSelfUpdate(context.Background(), srv.Client(), SelfCheckOptions{
		ReleasesURL: srv.URL + "/releases/latest",
	})
	if res.Status != StatusFailed || res.Err == nil || res.HasUpdate || res.Latest != "" {
		t.Fatalf("failure result = %+v", res)
	}
	if res.Current != DefaultCurrentVersion {
		t.Fatalf("default current = %q, want %q", res.Current, DefaultCurrentVersion)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res = CheckSelfUpdate(ctx, srv.Client(), SelfCheckOptions{
		Current:     "build.261107.1",
		ReleasesURL: srv.URL + "/releases/latest",
	})
	if res.Status != StatusFailed || res.Err == nil || !errors.Is(res.Err, context.Canceled) {
		t.Fatalf("canceled result = %+v", res)
	}
}
