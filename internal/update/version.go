package update

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Repo is Sookit's GitHub distribution repository (same as the Python build).
const Repo = "sodaa-l/Sookit"

const (
	// ReleasesURL is the latest release page. Its redirect names the newest tag.
	ReleasesURL = "https://github.com/" + Repo + "/releases/latest"
	// DownloadBaseURL is the base URL for Sookit release assets.
	DownloadBaseURL = "https://github.com/" + Repo + "/releases/download"
	// InstallerPrefix is the installer filename prefix (installer.iss OutputBaseFilename).
	InstallerPrefix = "Sookit-Setup-"
)

// DefaultCurrentVersion is used when a caller passes an empty Current. It
// follows the legacy build.YYMMDD.rev rule and is kept in step with main.appVersion
// and mygo.json by the root version test. Release builds should pass their real
// version (the Settings page passes App.Version). It is a var so -ldflags -X
// can override it.
var DefaultCurrentVersion = "build.261220.10"

// Status is the stringly state reported by update checks and downloads. The
// values match the old Python API (newer/latest/ignored/failed/...).
type Status string

const (
	StatusNewer       Status = "newer"
	StatusIgnored     Status = "ignored"
	StatusLatest      Status = "latest"
	StatusFailed      Status = "failed"
	StatusSkipped     Status = "skipped"
	StatusUpToDate    Status = "up_to_date"
	StatusUpdate      Status = "update"
	StatusInstall     Status = "install"
	StatusCheckFailed Status = "check_failed"
	StatusUpdated     Status = "updated"
)

var (
	dateVersionRE = regexp.MustCompile("(?i)^build\\.(\\d{6})(?:\\.(\\d+))?$")
	semverRE      = regexp.MustCompile("^\\d+(?:\\.\\d+)*$")
)

// IsSemver reports whether v is a bare dotted numeric version (no v prefix).
func IsSemver(v string) bool { return semverRE.MatchString(strings.TrimSpace(v)) }

// IsDateVersion reports whether v has the build.YYMMDD[.rev] shape (case-insensitive).
func IsDateVersion(v string) bool { return dateVersionRE.MatchString(strings.TrimSpace(v)) }

// SemverTuple converts a dotted numeric version to a numeric tuple, e.g.
// "1.2.3" -> [1 2 3]. It returns nil when any part is not an integer, mirroring
// the Python helper returning an empty tuple on ValueError.
func SemverTuple(v string) []int {
	s := strings.TrimSpace(v)
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			return nil
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}

func compareIntTuples(a, b []int) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	switch {
	case len(a) < len(b):
		return -1
	case len(a) > len(b):
		return 1
	}
	return 0
}

func compareDecimalStrings(a, b string) int {
	trim := func(s string) string {
		s = strings.TrimLeft(s, "0")
		if s == "" {
			return "0"
		}
		return s
	}
	a, b = trim(a), trim(b)
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

// IsNewer reports whether remoteVersion is newer than localVersion. This is a
// faithful port of app_update.is_newer: a semantic remote version always beats
// a non-semantic local one, date builds compare YYMMDD then rev, and anything
// unparseable yields false (conservative: no update popup).
func IsNewer(localVersion, remoteVersion string) bool {
	local := strings.TrimSpace(localVersion)
	remote := strings.TrimSpace(remoteVersion)
	if local == "" || remote == "" {
		return false
	}
	if IsSemver(remote) {
		if IsSemver(local) {
			lt, rt := SemverTuple(local), SemverTuple(remote)
			if len(lt) > 0 && len(rt) > 0 {
				return compareIntTuples(rt, lt) > 0
			}
			return false
		}
		// Semantic remote version wins over a date build or an unknown format.
		return true
	}
	if IsDateVersion(remote) {
		ml := dateVersionRE.FindStringSubmatch(local)
		mr := dateVersionRE.FindStringSubmatch(remote)
		if ml != nil && mr != nil {
			if cmp := compareDecimalStrings(mr[1], ml[1]); cmp != 0 {
				return cmp > 0
			}
			lrev, rrev := ml[2], mr[2]
			if lrev == "" {
				lrev = "0"
			}
			if rrev == "" {
				rrev = "0"
			}
			return compareDecimalStrings(rrev, lrev) > 0
		}
		return false
	}
	return false
}

// NormalizeVersion normalizes a dotted numeric version by stripping a leading
// or trailing v/V and decimal leading zeros ("2026.03.17" -> "2026.3.17"),
// matching ytdlp_utils._normalize_version.
func NormalizeVersion(v string) string {
	clean := strings.Trim(strings.TrimSpace(v), "vV")
	parts := strings.Split(clean, ".")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return clean
		}
		out = append(out, strconv.Itoa(n))
	}
	return strings.Join(out, ".")
}

func toolVersionTuple(v string) []int {
	clean := strings.Trim(strings.TrimSpace(v), "vV")
	if clean == "" {
		return nil
	}
	parts := strings.Split(clean, ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			return nil
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}

// CompareToolVersion compares two yt-dlp/Deno style dotted numeric versions
// (an optional leading v/V is ignored) and returns -1, 0 or 1. It compares
// numerically, avoiding the old lexicographic pitfall of "2026.9" > "2026.10".
// If either side is not numeric it falls back to NormalizeVersion string order.
func CompareToolVersion(a, b string) int {
	at, bt := toolVersionTuple(a), toolVersionTuple(b)
	if at != nil && bt != nil {
		return compareIntTuples(at, bt)
	}
	return strings.Compare(NormalizeVersion(a), NormalizeVersion(b))
}

// IsToolVersionNewer reports whether latest is newer than current for yt-dlp/Deno.
func IsToolVersionNewer(current, latest string) bool { return CompareToolVersion(current, latest) < 0 }

// AssetVersion is the version embedded in installer filenames: leading v/V and
// a build. prefix are stripped (build.260830.1 -> 260830.1), matching
// app_update._asset_version.
func AssetVersion(tag string) string {
	clean := strings.TrimLeft(tag, "vV")
	const prefix = "build."
	if len(clean) >= len(prefix) && strings.EqualFold(clean[:len(prefix)], prefix) {
		clean = clean[len(prefix):]
	}
	return clean
}

// SetupAssetName returns Sookit-Setup-<asset version>.exe for a release tag.
func SetupAssetName(tag string) string { return InstallerPrefix + AssetVersion(tag) + ".exe" }

// SetupAssetURLs returns the candidate installer URLs in the old probe order:
// v-prefixed tag first, then bare tag; the v prefix is skipped for build.*
// tags because "vbuild.*" never exists.
func SetupAssetURLs(tag, baseURL string) []string {
	if strings.TrimSpace(tag) == "" {
		return nil
	}
	if baseURL == "" {
		baseURL = DownloadBaseURL
	}
	baseURL = strings.TrimRight(baseURL, "/")
	name := SetupAssetName(tag)
	out := make([]string, 0, 2)
	for _, prefix := range []string{"v", ""} {
		if prefix == "v" && strings.HasPrefix(strings.ToLower(tag), "build.") {
			continue
		}
		out = append(out, fmt.Sprintf("%s/%s%s/%s", baseURL, prefix, tag, name))
	}
	return out
}

func releasePageURL(latestURL, tag string) string {
	if strings.HasSuffix(latestURL, "/releases/latest") {
		return strings.TrimSuffix(latestURL, "/releases/latest") + "/releases/tag/" + url.PathEscape(tag)
	}
	return "https://github.com/" + Repo + "/releases/tag/" + url.PathEscape(tag)
}

// SelfCheckOptions configures CheckSelfUpdate. Current defaults to
// DefaultCurrentVersion, Ignored is the persisted update.ignore_version (may be
// empty), and the two URLs exist so tests/proxies can override GitHub.
type SelfCheckOptions struct {
	Current         string
	Ignored         string
	ReleasesURL     string
	DownloadBaseURL string
}

// SelfUpdateResult is the four-state result of checking Sookit's own update:
// newer / ignored / latest / failed. ReleaseURL points at the release notes
// page; DownloadURL(s) are the installer asset addresses derived from the tag.
type SelfUpdateResult struct {
	Status       Status
	Current      string
	Latest       string
	HasUpdate    bool
	Ignored      bool
	ReleaseURL   string
	AssetName    string
	DownloadURL  string
	DownloadURLs []string
	Err          error
}

// CheckSelfUpdate checks the latest Sookit release solely via the
// releases/latest redirect (never the rate-limited GitHub API).
func CheckSelfUpdate(ctx context.Context, client *http.Client, opts SelfCheckOptions) SelfUpdateResult {
	current := strings.TrimSpace(opts.Current)
	if current == "" {
		current = DefaultCurrentVersion
	}
	latestURL := strings.TrimSpace(opts.ReleasesURL)
	if latestURL == "" {
		latestURL = ReleasesURL
	}
	baseURL := strings.TrimSpace(opts.DownloadBaseURL)
	if baseURL == "" {
		baseURL = DownloadBaseURL
	}

	res := SelfUpdateResult{Current: current}
	latest, err := LatestVersionFromURL(ctx, client, latestURL)
	if err != nil || latest == "" {
		if err == nil {
			err = errors.New("update: 未获取到最新版本号")
		}
		res.Status = StatusFailed
		res.Err = err
		return res
	}
	res.Latest = latest
	res.HasUpdate = IsNewer(current, latest)
	res.AssetName = SetupAssetName(latest)
	res.DownloadURLs = SetupAssetURLs(latest, baseURL)
	if len(res.DownloadURLs) > 0 {
		res.DownloadURL = res.DownloadURLs[0]
	}
	res.ReleaseURL = releasePageURL(latestURL, latest)
	switch {
	case !res.HasUpdate:
		res.Status = StatusLatest
	case strings.TrimSpace(opts.Ignored) == latest:
		res.Status = StatusIgnored
		res.Ignored = true
	default:
		res.Status = StatusNewer
	}
	return res
}
