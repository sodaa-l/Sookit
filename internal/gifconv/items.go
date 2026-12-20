package gifconv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const ytdlpJSONTimeout = 180 * time.Second

// Entry kinds returned by EntryKind.
const (
	KindGIF   = "gif"
	KindVideo = "video"
	KindNone  = ""
)

// Item is one selectable entry from a tweet/playlist. Index is the 1-based
// original entry position (used as --playlist-items), independent of the
// gifs-first display order. VideoNo numbers videos from 1 among themselves.
type Item struct {
	Index    int     `json:"index"`
	Kind     string  `json:"kind"`
	URL      string  `json:"url"`
	Title    string  `json:"title"`
	Duration float64 `json:"duration"`
	CoverURL string  `json:"cover_url"`
	VideoNo  int     `json:"video_no,omitempty"`
}

// ItemsInfo is what FetchItems returns. Items is never nil: a link with only
// images yields an empty slice and no error.
type ItemsInfo struct {
	Title   string `json:"title"`
	Channel string `json:"channel"`
	Items   []Item `json:"items"`
}

func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case float64:
		return t != 0
	case float32:
		return t != 0
	case int:
		return t != 0
	case int8:
		return t != 0
	case int16:
		return t != 0
	case int32:
		return t != 0
	case int64:
		return t != 0
	case uint:
		return t != 0
	case uint8:
		return t != 0
	case uint16:
		return t != 0
	case uint32:
		return t != 0
	case uint64:
		return t != 0
	case json.Number:
		if f, err := t.Float64(); err == nil {
			return f != 0
		}
		return t.String() != ""
	case []any:
		return len(t) > 0
	case []map[string]any:
		return len(t) > 0
	case map[string]any:
		return len(t) > 0
	default:
		return true
	}
}

// durationIsZero mirrors Python's `duration in (None, 0)` test: missing, nil,
// zero numbers and false are zero; any non-empty string is not.
func durationIsZero(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case bool:
		return !t
	case int:
		return t == 0
	case int8:
		return t == 0
	case int16:
		return t == 0
	case int32:
		return t == 0
	case int64:
		return t == 0
	case uint:
		return t == 0
	case uint8:
		return t == 0
	case uint16:
		return t == 0
	case uint32:
		return t == 0
	case uint64:
		return t == 0
	case float32:
		return t == 0
	case float64:
		return t == 0
	case json.Number:
		if f, err := t.Float64(); err == nil {
			return f == 0
		}
		return t.String() == ""
	case string:
		return false
	default:
		return false
	}
}

// LooksLikeAnimated ports _looks_like_animated: an entry with no (or zero)
// duration and no resolution/width/height truthy value is an X animated GIF.
// Plain images also match this conservative heuristic (legacy behaviour).
func LooksLikeAnimated(entry map[string]any) bool {
	if !durationIsZero(entry["duration"]) {
		return false
	}
	if truthy(entry["resolution"]) || truthy(entry["width"]) || truthy(entry["height"]) {
		return false
	}
	return true
}

// EntryKind ports _entry_kind (decision 44): gif when LooksLikeAnimated,
// video when duration is non-nil/non-zero, otherwise KindNone (entries with
// resolution but no duration are neither listed nor downloaded).
func EntryKind(entry map[string]any) string {
	if LooksLikeAnimated(entry) {
		return KindGIF
	}
	if !durationIsZero(entry["duration"]) {
		return KindVideo
	}
	return KindNone
}

func getString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

func firstNonEmptyString(vals ...any) string {
	for _, v := range vals {
		if s, ok := v.(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func numberValue(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case float32:
		return float64(t)
	case int:
		return float64(t)
	case int64:
		return float64(t)
	case json.Number:
		f, _ := t.Float64()
		return f
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(t), 64); err == nil {
			return f
		}
	}
	return 0
}

// coverURL uses the first thumbnail URL, falling back to entry.thumbnail
// (the legacy fetch used site-specific title/medium thumbnail normalisation;
// decision 30/44 only needs a list cover, so the first thumbnail is used).
func coverURL(entry map[string]any) string {
	if list, ok := entry["thumbnails"].([]any); ok && len(list) > 0 {
		if m, ok := list[0].(map[string]any); ok {
			if u := getString(m, "url"); u != "" {
				return u
			}
		}
	}
	return getString(entry, "thumbnail")
}

// truthfulEntries filters info.entries to non-empty objects, keeping order.
func truthfulEntries(info map[string]any) []map[string]any {
	raw, _ := info["entries"].([]any)
	entries := make([]map[string]any, 0, len(raw))
	for _, e := range raw {
		if m, ok := e.(map[string]any); ok && len(m) > 0 {
			entries = append(entries, m)
		}
	}
	return entries
}

// buildItems implements Functions.fetch_gif_items's parsing/sorting rules.
func buildItems(info map[string]any) ItemsInfo {
	if info == nil {
		info = map[string]any{}
	}
	filtered := truthfulEntries(info)
	top := info
	if len(filtered) > 0 {
		top = filtered[0]
	}
	title := firstNonEmptyString(info["title"], top["title"])
	channel := firstNonEmptyString(info["channel"], info["uploader"], top["channel"], top["uploader"])
	entries := filtered
	if len(entries) == 0 {
		entries = []map[string]any{info}
	}
	gifs := make([]Item, 0)
	videos := make([]Item, 0)
	for i, entry := range entries {
		kind := EntryKind(entry)
		if kind == KindNone {
			continue
		}
		item := Item{
			Index:    i + 1,
			Kind:     kind,
			URL:      firstNonEmptyString(entry["url"], entry["webpage_url"]),
			Title:    getString(entry, "title"),
			Duration: numberValue(entry["duration"]),
			CoverURL: coverURL(entry),
		}
		if kind == KindGIF {
			gifs = append(gifs, item)
		} else {
			videos = append(videos, item)
		}
	}
	for n := range videos {
		videos[n].VideoNo = n + 1
	}
	items := make([]Item, 0, len(gifs)+len(videos))
	items = append(items, gifs...)
	items = append(items, videos...)
	return ItemsInfo{Title: title, Channel: channel, Items: items}
}

// fetchInfo runs the legacy _run_ytdlp_json invocation and decodes the object.
func fetchInfo(ctx context.Context, o *Options, url string, extraArgs ...string) (map[string]any, error) {
	args := make([]string, 0, 4+len(extraArgs))
	args = append(args, "-J", "--no-warnings", "--encoding", "utf-8")
	args = append(args, extraArgs...)
	args = append(args, url)
	argv, err := BuildYTDLPCmd(o, args...)
	if err != nil {
		return nil, err
	}
	ctx = normalizeCtx(ctx)
	if cerr := ctx.Err(); cerr != nil {
		return nil, cerr
	}
	tctx, cancel := context.WithTimeout(ctx, ytdlpJSONTimeout)
	defer cancel()
	out, exit, canceled, err := captureText(tctx, argv, nil, o.OnProcess)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr
		}
		if canceled && tctx.Err() != nil {
			if errors.Is(tctx.Err(), context.DeadlineExceeded) {
				return nil, errors.New("yt-dlp 执行超时")
			}
			return nil, tctx.Err()
		}
		return nil, err
	}
	if exit.Err != nil {
		return nil, exit.Err
	}
	if exit.Code != 0 {
		msg := strings.TrimSpace(out)
		if msg == "" {
			msg = fmt.Sprintf("yt-dlp 退出码: %d", exit.Code)
		}
		return nil, errors.New(msg)
	}
	var info map[string]any
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		return nil, fmt.Errorf("解析 yt-dlp JSON 失败: %v", err)
	}
	if info == nil {
		return nil, errors.New("解析 yt-dlp JSON 失败: 结果不是 JSON 对象")
	}
	return info, nil
}

// FetchItems lists a link's animated GIF and ordinary video entries using
// yt-dlp -J (bundled tools/yt-dlp/yt-dlp.exe first, PATH fallback). Items are
// sorted gifs first, then videos, each keeping original order; Index stays the
// original 1-based entry position and VideoNo numbers videos independently.
// A link with no gif/video entries returns an empty Items slice and nil error.
func FetchItems(url string, opts Options) (ItemsInfo, error) {
	o := opts
	o.Quality = canonicalQuality(o.Quality)
	o.Context = normalizeCtx(o.Context)
	info, err := fetchInfo(o.Context, &o, url)
	if err != nil {
		return ItemsInfo{}, err
	}
	res := buildItems(info)
	nGif, nVideo := 0, 0
	for _, item := range res.Items {
		switch item.Kind {
		case KindGIF:
			nGif++
		case KindVideo:
			nVideo++
		}
	}
	o.logf("条目解析完成: %s, 共 %d 个动图、%d 个视频", res.Title, nGif, nVideo)
	return res, nil
}
