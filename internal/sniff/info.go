package sniff

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// FormatType mirrors the old FormatType constants. The literal Chinese values
// are kept so any UI/log text built from them stays compatible.
type FormatType string

const (
	TypeVideoAudio FormatType = "视频+音频"
	TypeAudioOnly  FormatType = "音频流"
	TypeVideoOnly  FormatType = "视频流"
	TypeOther      FormatType = "其他"
)

// Format is one normalised entry of Info.Formats (old sniff_youtube dict).
type Format struct {
	FormatID           string
	Ext                string
	Type               FormatType
	Quality            string
	Language           string
	LanguagePreference float64
	VCodec             string // display short name; empty when none/unknown
	ACodec             string
	SizeStr            string
	Filesize           int64
	Height             int
	FPS                int
	FormatNote         string
	Abr                int // audio-only only; truncated int like the old code
	Raw                map[string]any
}

// SubtitleEntry is one subtitle/caption track entry as yt-dlp reported it.
type SubtitleEntry struct {
	Ext  string
	Name string
	URL  string
	Raw  map[string]any
}

// Info is the normalised result of a sniff (the old Functions.sniff_youtube
// result). Raw keeps the complete yt-dlp JSON for fields not modelled here.
type Info struct {
	Title              string
	Duration           float64
	Channel            string // yt-dlp channel, falling back to uploader
	Uploader           string
	ID                 string
	Extractor          string
	Thumbnail          string
	WebpageURL         string
	Description        string
	Formats            []Format
	Thumbnails         []Thumbnail
	Subtitles          map[string][]SubtitleEntry
	AutomaticCaptions  map[string][]SubtitleEntry
	LiveStatus         string
	IsLive             bool
	ScheduledStartTime *float64
	Raw                map[string]any
}

// Channel is the result of SniffChannel (old Functions.sniff_channel).
type Channel struct {
	Title  string
	Videos []ChannelVideo
}

// ChannelVideo is one entry in a flat channel listing.
type ChannelVideo struct {
	URL   string
	Title string
	ID    string
}

// LiveStatus is the result of CheckLiveStatus / FetchYouTubeMetadata.
type LiveStatus struct {
	LiveStatus         string
	Title              string
	Channel            string
	IsLive             bool
	Duration           *float64
	ScheduledStartTime *float64
}

// GifItem is one entry of a tweet: an animated_gif ("gif") or a regular video.
type GifItem struct {
	Index    int    // 1-based position in the original yt-dlp entry list
	Kind     string // "gif" or "video"
	URL      string
	Title    string
	Duration float64
	CoverURL string
	VideoNo  int // 1-based among videos only; 0 for gifs
	Width    int
	Height   int
}

// GifItems is the result of FetchGifItems (old Functions.fetch_gif_items).
type GifItems struct {
	Title   string
	Channel string
	Items   []GifItem
}

func decodeRaw(data []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}
	if raw == nil {
		return nil, errors.New("yt-dlp 输出不是 JSON 对象")
	}
	// json.loads rejects trailing garbage; mirror that.
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, errors.New("yt-dlp 输出包含多余内容")
		}
		return nil, err
	}
	return raw, nil
}

func asMap(v any) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	return m, ok
}

func asSlice(v any) ([]any, bool) {
	a, ok := v.([]any)
	return a, ok
}

func asString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		if t {
			return "True"
		}
		return "False"
	}
	return ""
}

// num returns a JSON number as float64. Null/missing/non-numeric yields ok=false.
func num(v any) (float64, bool) {
	switch t := v.(type) {
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case float64:
		return t, true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	}
	return 0, false
}

func numField(m map[string]any, key string) (float64, bool) {
	if m == nil {
		return 0, false
	}
	return num(m[key])
}

func stringField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	return asString(m[key])
}

func boolField(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	b, _ := m[key].(bool)
	return b
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// codecPresent implements decision 57: only the literal string "none" means
// the stream is absent. Missing or null means unknown and counts as present.
func codecPresent(m map[string]any, key string) bool {
	v, ok := m[key]
	if !ok || v == nil {
		return true
	}
	if s, isStr := v.(string); isStr {
		return s != "none"
	}
	return asString(v) != "none"
}

// CodecName normalises a yt-dlp codec field to its display short name:
// "none" or missing -> "", otherwise the part before the first dot.
func CodecName(raw any) string {
	if raw == nil {
		return ""
	}
	s := asString(raw)
	if s == "" || s == "none" {
		return ""
	}
	if i := strings.IndexByte(s, '.'); i >= 0 {
		return s[:i]
	}
	return s
}

// FormatFilesize mirrors the old format_filesize: one decimal, B/KB/MB/GB/TB.
func FormatFilesize(n int64) string {
	if n == 0 {
		return ""
	}
	v := float64(n)
	for _, unit := range []string{"B", "KB", "MB", "GB"} {
		if v < 1024 {
			return fmt.Sprintf("%.1f%s", v, unit)
		}
		v /= 1024
	}
	return fmt.Sprintf("%.1fTB", v)
}

func parseFormat(m map[string]any) Format {
	fid := stringField(m, "format_id")
	vcodecRaw := m["vcodec"]
	acodecRaw := m["acodec"]
	hasVideo := codecPresent(m, "vcodec")
	hasAudio := codecPresent(m, "acodec")
	var typ FormatType
	switch {
	case hasVideo && hasAudio:
		typ = TypeVideoAudio
	case hasVideo:
		typ = TypeVideoOnly
	case hasAudio:
		typ = TypeAudioOnly
	default:
		typ = TypeOther
	}
	heightF, _ := numField(m, "height")
	height := int(heightF)
	fpsF, _ := numField(m, "fps")
	tbr, _ := numField(m, "tbr")
	note := asString(m["format_note"])
	var quality string
	switch {
	case typ == TypeVideoOnly && height != 0:
		quality = fmt.Sprintf("%dp", height)
		if fpsF != 0 {
			quality += fmt.Sprintf(" %dfps", int(fpsF))
		}
	case typ == TypeAudioOnly && tbr != 0:
		quality = fmt.Sprintf("%dkbps", int(tbr))
	case typ == TypeVideoAudio && (height != 0 || tbr != 0):
		if height != 0 {
			quality = fmt.Sprintf("%dp", height)
		} else {
			quality = fmt.Sprintf("%dkbps", int(tbr))
		}
	default:
		quality = note
	}
	var filesize int64
	if fs, ok := numField(m, "filesize"); ok && fs != 0 {
		filesize = int64(fs)
	} else if fa, ok := numField(m, "filesize_approx"); ok && fa != 0 {
		filesize = int64(fa)
	}
	var abr int
	if typ == TypeAudioOnly {
		a, ok := numField(m, "abr")
		if !ok || a == 0 {
			a = tbr
		}
		abr = int(a)
	}
	lang := asString(m["language"])
	if lang == "" {
		lang = asString(m["language_code"])
	}
	langPref, _ := numField(m, "language_preference")
	sizeStr := ""
	if filesize != 0 {
		sizeStr = FormatFilesize(filesize)
	}
	return Format{
		FormatID:           fid,
		Ext:                stringField(m, "ext"),
		Type:               typ,
		Quality:            quality,
		Language:           lang,
		LanguagePreference: langPref,
		VCodec:             CodecName(vcodecRaw),
		ACodec:             CodecName(acodecRaw),
		SizeStr:            sizeStr,
		Filesize:           filesize,
		Height:             height,
		FPS:                int(fpsF),
		FormatNote:         note,
		Abr:                abr,
		Raw:                m,
	}
}

func parseSubtitleMap(raw map[string]any, key string) map[string][]SubtitleEntry {
	out := map[string][]SubtitleEntry{}
	m, ok := asMap(raw[key])
	if !ok {
		return out
	}
	for lang, v := range m {
		entries := make([]SubtitleEntry, 0)
		if arr, ok := asSlice(v); ok {
			for _, e := range arr {
				if em, ok := asMap(e); ok {
					entries = append(entries, SubtitleEntry{
						Ext:  stringField(em, "ext"),
						Name: stringField(em, "name"),
						URL:  stringField(em, "url"),
						Raw:  em,
					})
				}
			}
		}
		out[lang] = entries
	}
	return out
}

// parseTimestamp accepts a numeric unix timestamp or an ISO-8601 string.
func parseTimestamp(v any) *float64 {
	switch t := v.(type) {
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return nil
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return &f
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05Z0700", "2006-01-02T15:04:05"} {
			if tm, err := time.Parse(layout, s); err == nil {
				f := float64(tm.Unix())
				return &f
			}
		}
		return nil
	default:
		if f, ok := num(v); ok {
			return &f
		}
	}
	return nil
}

// ParseInfo normalises one yt-dlp -J document without invoking yt-dlp.
func ParseInfo(data []byte) (*Info, error) {
	raw, err := decodeRaw(data)
	if err != nil {
		return nil, err
	}
	info := &Info{Raw: raw}
	info.Title = stringField(raw, "title")
	if d, ok := numField(raw, "duration"); ok {
		info.Duration = d
	}
	info.Channel = firstNonEmpty(stringField(raw, "channel"), stringField(raw, "uploader"))
	info.Uploader = stringField(raw, "uploader")
	info.ID = stringField(raw, "id")
	info.Extractor = stringField(raw, "extractor")
	info.Thumbnail = stringField(raw, "thumbnail")
	info.WebpageURL = stringField(raw, "webpage_url")
	info.Description = stringField(raw, "description")
	info.LiveStatus = stringField(raw, "live_status")
	info.IsLive = boolField(raw, "is_live")
	info.ScheduledStartTime = parseTimestamp(raw["scheduled_start_time"])
	info.Formats = make([]Format, 0)
	seen := map[string]bool{}
	if arr, ok := asSlice(raw["formats"]); ok {
		for _, v := range arr {
			fm, ok := asMap(v)
			if !ok {
				continue
			}
			fid := stringField(fm, "format_id")
			if seen[fid] {
				continue
			}
			seen[fid] = true
			info.Formats = append(info.Formats, parseFormat(fm))
		}
	}
	info.Thumbnails = ThumbnailsFor(raw)
	info.Subtitles = parseSubtitleMap(raw, "subtitles")
	info.AutomaticCaptions = parseSubtitleMap(raw, "automatic_captions")
	return info, nil
}

// Sniff calls yt-dlp -J --no-playlist --write-auto-subs and normalises the
// result. A missing yt-dlp returns ErrYTDLPNotFound unwrapped; other failures
// are wrapped as "嗅探失败: ...".
func Sniff(ctx context.Context, url string, opts *Options) (*Info, error) {
	if FindYTDLP(opts) == "" {
		return nil, ErrYTDLPNotFound
	}
	data, err := callJSON(ctx, opts, []string{"--no-playlist", "--write-auto-subs"}, url)
	if err != nil {
		return nil, fmt.Errorf("嗅探失败: %w", err)
	}
	info, err := ParseInfo(data)
	if err != nil {
		return nil, fmt.Errorf("嗅探失败: %w", err)
	}
	return info, nil
}

func entriesOf(raw map[string]any) []map[string]any {
	arr, ok := asSlice(raw["entries"])
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(arr))
	for _, e := range arr {
		if em, ok := asMap(e); ok && len(em) > 0 {
			out = append(out, em)
		}
	}
	return out
}

// SniffChannel lists channel entries via yt-dlp --flat-playlist.
func SniffChannel(ctx context.Context, url string, opts *Options) (*Channel, error) {
	if FindYTDLP(opts) == "" {
		return nil, ErrYTDLPNotFound
	}
	data, err := callJSON(ctx, opts, []string{"--flat-playlist"}, url)
	if err != nil {
		return nil, fmt.Errorf("频道嗅探失败: %w", err)
	}
	raw, err := decodeRaw(data)
	if err != nil {
		return nil, fmt.Errorf("频道嗅探失败: %w", err)
	}
	entries := entriesOf(raw)
	if len(entries) == 0 {
		return nil, errors.New("频道嗅探失败: 未找到频道视频列表")
	}
	ch := &Channel{Title: stringField(raw, "title"), Videos: make([]ChannelVideo, 0, len(entries))}
	for _, entry := range entries {
		id := stringField(entry, "id")
		videoURL := firstNonEmpty(stringField(entry, "url"), stringField(entry, "webpage_url"))
		if videoURL == "" {
			videoURL = "https://www.youtube.com/watch?v=" + id
		}
		title := firstNonEmpty(stringField(entry, "title"), "未命名")
		ch.Videos = append(ch.Videos, ChannelVideo{URL: videoURL, Title: title, ID: id})
	}
	return ch, nil
}

func liveStatusFromRaw(raw map[string]any) *LiveStatus {
	ls := &LiveStatus{
		LiveStatus:         firstNonEmpty(stringField(raw, "live_status"), "unknown"),
		Title:              stringField(raw, "title"),
		Channel:            firstNonEmpty(stringField(raw, "channel"), stringField(raw, "uploader")),
		IsLive:             boolField(raw, "is_live"),
		ScheduledStartTime: parseTimestamp(raw["scheduled_start_time"]),
	}
	if d, ok := numField(raw, "duration"); ok {
		ls.Duration = &d
	}
	return ls
}

// CheckLiveStatus asks yt-dlp for live metadata. When yt-dlp fails (for
// example an unstarted premiere), it falls back to YouTube HTTP metadata just
// like the old implementation.
func CheckLiveStatus(ctx context.Context, url string, opts *Options) (*LiveStatus, error) {
	if FindYTDLP(opts) == "" {
		return nil, ErrYTDLPNotFound
	}
	data, err := callJSON(ctx, opts, nil, url)
	if err == nil {
		if raw, derr := decodeRaw(data); derr == nil {
			return liveStatusFromRaw(raw), nil
		} else {
			err = derr
		}
	}
	if vid := ExtractYouTubeID(url); vid != "" {
		if meta, ferr := FetchYouTubeMetadataContext(ctx, vid); ferr == nil && meta != nil && meta.Title != "" {
			return meta, nil
		}
	}
	return nil, fmt.Errorf("检测失败: %w", err)
}

// LooksLikeAnimated mirrors _looks_like_animated: no duration and no
// resolution information is treated as an X animated_gif entry.
func LooksLikeAnimated(entry map[string]any) bool {
	if d, ok := numField(entry, "duration"); ok && d != 0 {
		return false
	}
	if d, ok := entry["duration"].(string); ok {
		if d != "" && d != "0" {
			return false
		}
	}
	if s := stringField(entry, "resolution"); s != "" {
		return false
	}
	if w, ok := numField(entry, "width"); ok && w != 0 {
		return false
	}
	if h, ok := numField(entry, "height"); ok && h != 0 {
		return false
	}
	return true
}

// EntryKind classifies a yt-dlp entry as "gif", "video", or "" (not listed),
// matching _entry_kind.
func EntryKind(entry map[string]any) string {
	if LooksLikeAnimated(entry) {
		return "gif"
	}
	if d, ok := numField(entry, "duration"); ok && d != 0 {
		return "video"
	}
	if d, ok := entry["duration"].(string); ok && d != "" && d != "0" {
		return "video"
	}
	return ""
}

// FetchGifItems lists animated gifs first, then regular videos, preserving
// the original order inside each group. Index remains the original 1-based
// position in yt-dlp's entry list; VideoNo counts videos from 1.
func FetchGifItems(ctx context.Context, url string, opts *Options) (*GifItems, error) {
	if FindYTDLP(opts) == "" {
		return nil, ErrYTDLPNotFound
	}
	data, err := callJSON(ctx, opts, nil, url)
	if err != nil {
		return nil, err
	}
	raw, err := decodeRaw(data)
	if err != nil {
		return nil, fmt.Errorf("条目解析失败: %w", err)
	}
	entries := entriesOf(raw)
	top := raw
	if len(entries) > 0 {
		top = entries[0]
	}
	items := &GifItems{
		Title:   firstNonEmpty(stringField(raw, "title"), stringField(top, "title")),
		Channel: firstNonEmpty(stringField(raw, "channel"), stringField(raw, "uploader"), stringField(top, "channel"), stringField(top, "uploader")),
		Items:   make([]GifItem, 0),
	}
	gifs := make([]GifItem, 0)
	videos := make([]GifItem, 0)
	loop := entries
	if len(loop) == 0 {
		loop = []map[string]any{raw}
	}
	for i, entry := range loop {
		kind := EntryKind(entry)
		if kind == "" {
			continue
		}
		cover := ""
		thumbs := ThumbnailsFor(entry)
		if len(thumbs) > 0 {
			cover = thumbs[0].URL
		}
		if cover == "" {
			cover = stringField(entry, "thumbnail")
		}
		duration, _ := numField(entry, "duration")
		w, _ := numField(entry, "width")
		h, _ := numField(entry, "height")
		item := GifItem{
			Index:    i + 1,
			Kind:     kind,
			URL:      firstNonEmpty(stringField(entry, "url"), stringField(entry, "webpage_url")),
			Title:    stringField(entry, "title"),
			Duration: duration,
			CoverURL: cover,
			Width:    int(w),
			Height:   int(h),
		}
		if kind == "gif" {
			gifs = append(gifs, item)
		} else {
			videos = append(videos, item)
		}
	}
	items.Items = append(gifs, videos...)
	for n := range videos {
		items.Items[len(gifs)+n].VideoNo = n + 1
	}
	return items, nil
}

var playerResponseRe = regexp.MustCompile(`(?s)(?:var\s+)?ytInitialPlayerResponse\s*=\s*(\{.*?\});`)

// youtubeWatchURL is a variable so tests can point it at an httptest server.
var youtubeWatchURL = "https://www.youtube.com/watch?v="

// youtubeMetadataMaxBytes bounds the watch page read so an oversized or
// hostile response cannot exhaust memory. Watch pages are normally well
// under 2 MiB.
const youtubeMetadataMaxBytes = 4 << 20

// FetchYouTubeMetadata falls back to parsing YouTube's HTML
// ytInitialPlayerResponse when yt-dlp cannot report live metadata.
func FetchYouTubeMetadata(videoID string) (*LiveStatus, error) {
	return FetchYouTubeMetadataContext(context.Background(), videoID)
}

// FetchYouTubeMetadataContext is FetchYouTubeMetadata bound to ctx, so
// removing a monitor, StopAll or quitting cancels the HTTP request promptly.
func FetchYouTubeMetadataContext(ctx context.Context, videoID string) (*LiveStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, youtubeWatchURL+videoID, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("YouTube 返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, youtubeMetadataMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > youtubeMetadataMaxBytes {
		return nil, errors.New("YouTube 响应过大")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m := playerResponseRe.FindSubmatch(body)
	if m == nil {
		return nil, errors.New("未找到 ytInitialPlayerResponse")
	}
	var player map[string]any
	dec := json.NewDecoder(bytes.NewReader(m[1]))
	dec.UseNumber()
	if err := dec.Decode(&player); err != nil {
		return nil, err
	}
	vd, _ := asMap(player["videoDetails"])
	if vd == nil {
		vd = map[string]any{}
	}
	micro, _ := asMap(player["microformat"])
	mfr, _ := asMap(micro["playerMicroformatRenderer"])
	liveDetails, _ := asMap(mfr["liveBroadcastDetails"])
	playability, _ := asMap(player["playabilityStatus"])
	hasLiveDetails := len(liveDetails) > 0
	var status string
	switch {
	case boolField(liveDetails, "isLiveNow") || boolField(vd, "isLive"):
		status = "is_live"
	case stringField(liveDetails, "endTimestamp") != "":
		status = "was_live"
	case boolField(vd, "isUpcoming") || stringField(playability, "status") == "LIVE_STREAM_OFFLINE":
		status = "is_upcoming"
	case hasLiveDetails:
		// Start time passed without end evidence: keep waiting.
		status = "is_upcoming"
	case boolField(vd, "isLiveContent"):
		status = "unknown"
	default:
		status = "not_live"
	}
	ls := &LiveStatus{
		LiveStatus:         status,
		Title:              stringField(vd, "title"),
		Channel:            firstNonEmpty(stringField(vd, "author"), stringField(mfr, "ownerChannelName")),
		IsLive:             status == "is_live",
		ScheduledStartTime: parseTimestamp(stringField(liveDetails, "startTimestamp")),
	}
	return ls, nil
}

// FetchXPosterURL queries an X status with yt-dlp and validates its poster.
// Any failure yields "".
func FetchXPosterURL(ctx context.Context, rawURL string, opts *Options) string {
	clean, err := NormalizeXStatusURL(rawURL)
	if err != nil {
		return ""
	}
	o := normalized(opts)
	o.Timeout = 30 * time.Second
	data, err := callJSON(ctx, &o, []string{"--skip-download", "--ignore-config", "--no-playlist", "--quiet"}, clean)
	if err != nil {
		return ""
	}
	raw, err := decodeRaw(data)
	if err != nil {
		return ""
	}
	return ExtractXPosterURL(raw)
}
