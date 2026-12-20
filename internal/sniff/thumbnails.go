package sniff

import (
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// Thumbnail is one cover entry. Width/Height are zero when unknown (the old
// Python code used None); the generic normalize path deliberately drops them.
type Thumbnail struct {
	ID     string `json:"id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	URL    string `json:"url"`
}

var youtubeThumbnailSpecs = []struct {
	id            string
	width, height int
}{
	{"maxresdefault", 1280, 720},
	{"sddefault", 640, 480},
	{"hqdefault", 480, 360},
	{"mqdefault", 320, 180},
	{"default", 120, 90},
}

// BuildThumbnails returns the fixed five YouTube cover tiers.
func BuildThumbnails(videoID string) []Thumbnail {
	if videoID == "" {
		return []Thumbnail{}
	}
	out := make([]Thumbnail, 0, len(youtubeThumbnailSpecs))
	for _, t := range youtubeThumbnailSpecs {
		out = append(out, Thumbnail{
			ID:     t.id,
			Width:  t.width,
			Height: t.height,
			URL:    "https://i.ytimg.com/vi/" + videoID + "/" + t.id + ".jpg",
		})
	}
	return out
}

func prefValue(v any) float64 {
	switch t := v.(type) {
	case json.Number:
		if f, err := t.Float64(); err == nil {
			return f
		}
	case float64:
		return t
	case int:
		return float64(t)
	case int64:
		return float64(t)
	}
	return math.Inf(-1)
}

// NormalizeThumbnails extracts a generic cover list from yt-dlp info. Twitter
// gets a single "medium" tier (id cleared, its annotated size kept) when
// present; otherwise full URLs are de-duplicated, stably sorted by
// preference descending, and the top-level thumbnail URL is moved (or
// inserted) to the front. Width/height are discarded on the generic path.
func NormalizeThumbnails(info map[string]any) []Thumbnail {
	if info == nil {
		return []Thumbnail{}
	}
	extractor := strings.ToLower(stringField(info, "extractor"))
	rawThumbs, _ := asSlice(info["thumbnails"])
	if strings.HasPrefix(extractor, "twitter") {
		for _, v := range rawThumbs {
			tm, ok := asMap(v)
			if !ok {
				continue
			}
			if stringField(tm, "id") != "medium" {
				continue
			}
			u := stringField(tm, "url")
			if u == "" {
				continue
			}
			w, _ := numField(tm, "width")
			h, _ := numField(tm, "height")
			return []Thumbnail{{ID: "", Width: int(w), Height: int(h), URL: u}}
		}
	}
	type item struct {
		thumb Thumbnail
		pref  float64
	}
	items := make([]item, 0, len(rawThumbs))
	seen := map[string]bool{}
	for _, v := range rawThumbs {
		tm, ok := asMap(v)
		if !ok {
			continue
		}
		u := stringField(tm, "url")
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		items = append(items, item{thumb: Thumbnail{ID: stringField(tm, "id"), URL: u}, pref: prefValue(tm["preference"])})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].pref > items[j].pref })
	best := stringField(info, "thumbnail")
	if best != "" {
		idx := -1
		for i := range items {
			if items[i].thumb.URL == best {
				idx = i
				break
			}
		}
		switch {
		case idx > 0:
			chosen := items[idx]
			copy(items[1:idx+1], items[0:idx])
			items[0] = chosen
		case idx < 0:
			items = append([]item{{thumb: Thumbnail{URL: best}, pref: math.Inf(-1)}}, items...)
		}
	}
	out := make([]Thumbnail, 0, len(items))
	for _, it := range items {
		t := it.thumb
		t.Width, t.Height = 0, 0
		out = append(out, t)
	}
	return out
}

// ThumbnailsFor picks the cover list by site: YouTube (extractor starts with
// "youtube") uses the fixed five tiers from the video id, everything else
// uses NormalizeThumbnails.
func ThumbnailsFor(info map[string]any) []Thumbnail {
	if info == nil {
		return []Thumbnail{}
	}
	extractor := strings.ToLower(stringField(info, "extractor"))
	if strings.HasPrefix(extractor, "youtube") {
		return BuildThumbnails(stringField(info, "id"))
	}
	return NormalizeThumbnails(info)
}

func youtubeHost(host string) bool {
	switch host {
	case "www.youtube.com", "m.youtube.com", "youtube.com":
		return true
	}
	return false
}

// ExtractYouTubeID mirrors the old extract_youtube_id URL parsing: watch?v=,
// youtu.be links, /live/ /embed/ /shorts/ /v/ paths, and the final path segment
// on youtube.com. It returns "" when no id can be extracted.
func ExtractYouTubeID(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	path := u.Path
	if strings.Contains(path, "/watch") && youtubeHost(host) {
		if v := u.Query().Get("v"); v != "" {
			return v
		}
	}
	if strings.Contains(host, "youtu.be") {
		first := strings.Split(strings.TrimLeft(path, "/"), "/")[0]
		return first
	}
	for _, prefix := range []string{"/live/", "/embed/", "/shorts/", "/v/"} {
		if idx := strings.Index(path, prefix); idx >= 0 {
			rest := path[idx+len(prefix):]
			if j := strings.Index(rest, "/"); j >= 0 {
				rest = rest[:j]
			}
			return rest
		}
	}
	if youtubeHost(host) {
		parts := strings.Split(strings.Trim(path, "/"), "/")
		if len(parts) > 0 && parts[0] != "watch" && parts[0] != "" {
			return parts[len(parts)-1]
		}
	}
	return ""
}

// GetThumbnailsList is the old Functions.get_thumbnails_list: the fixed five
// tiers for a YouTube URL, or an empty list.
func GetThumbnailsList(raw string) []Thumbnail {
	vid := ExtractYouTubeID(raw)
	if vid == "" {
		return []Thumbnail{}
	}
	return BuildThumbnails(vid)
}

var (
	xStatusPathRe  = regexp.MustCompile(`^/(?:[^/]+/status/|i/web/status/)\d+(?:/(?:video|photo)/\d+)?/?$`)
	xMediaSuffixRe = regexp.MustCompile(`/(?:video|photo)/\d+/?$`)
)

// NormalizeXStatusURL accepts only HTTPS X/Twitter status links and strips a
// trailing media index, returning the canonical https://x.com/... form.
func NormalizeXStatusURL(value string) (string, error) {
	if len(value) > 4096 {
		return "", errors.New("状态链接无效")
	}
	u, err := url.Parse(value)
	if err != nil {
		return "", errors.New("仅支持 HTTPS X 状态链接")
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "x.com", "www.x.com", "twitter.com", "www.twitter.com":
	default:
		return "", errors.New("仅支持 HTTPS X 状态链接")
	}
	if u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return "", errors.New("仅支持 HTTPS X 状态链接")
	}
	if !xStatusPathRe.MatchString(u.Path) {
		return "", errors.New("没有找到有效的 X 状态链接")
	}
	path := xMediaSuffixRe.ReplaceAllString(u.Path, "")
	path = strings.TrimRight(path, "/")
	return "https://x.com" + path, nil
}

func validXPosterURL(raw string) bool {
	if len(raw) > 2048 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme != "https" || u.User != nil {
		return false
	}
	if strings.ToLower(u.Hostname()) != "pbs.twimg.com" {
		return false
	}
	if p := u.Port(); p != "" && p != "443" {
		return false
	}
	return strings.HasPrefix(u.Path, "/")
}

// ExtractXPosterURL returns the first validated pbs.twimg.com poster URL from
// a yt-dlp info document whose extractor starts with "twitter"; else "".
func ExtractXPosterURL(info map[string]any) string {
	if info == nil {
		return ""
	}
	extractor, ok := info["extractor"].(string)
	if !ok || !strings.HasPrefix(strings.ToLower(extractor), "twitter") {
		return ""
	}
	for _, t := range NormalizeThumbnails(info) {
		if validXPosterURL(t.URL) {
			return t.URL
		}
	}
	return ""
}
