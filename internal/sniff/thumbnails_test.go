package sniff

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestExtractYouTubeID(t *testing.T) {
	cases := []struct {
		url, want string
	}{
		{"https://www.youtube.com/watch?v=dQw4w9WgXcQ", "dQw4w9WgXcQ"},
		{"https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=10s", "dQw4w9WgXcQ"},
		{"https://m.youtube.com/watch?app=desktop&v=dQw4w9WgXcQ", "dQw4w9WgXcQ"},
		{"https://youtube.com/watch?v=dQw4w9WgXcQ", "dQw4w9WgXcQ"},
		{"https://youtu.be/dQw4w9WgXcQ?t=1", "dQw4w9WgXcQ"},
		{"https://youtu.be/dQw4w9WgXcQ/", "dQw4w9WgXcQ"},
		{"https://www.youtube.com/live/dQw4w9WgXcQ?si=x", "dQw4w9WgXcQ"},
		{"https://www.youtube.com/embed/dQw4w9WgXcQ", "dQw4w9WgXcQ"},
		{"https://www.youtube.com/shorts/dQw4w9WgXcQ", "dQw4w9WgXcQ"},
		{"https://www.youtube.com/v/dQw4w9WgXcQ", "dQw4w9WgXcQ"},
		{"https://www.youtube.com/watch", ""},
		{"https://example.com/watch?v=dQw4w9WgXcQ", ""},
		{"not a url", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := ExtractYouTubeID(c.url); got != c.want {
			t.Errorf("ExtractYouTubeID(%q) = %q, want %q", c.url, got, c.want)
		}
	}
	list := GetThumbnailsList("https://youtu.be/dQw4w9WgXcQ")
	if len(list) != 5 {
		t.Fatalf("GetThumbnailsList len = %d, want 5", len(list))
	}
	if len(GetThumbnailsList("https://example.com/x")) != 0 {
		t.Errorf("non-YouTube URL should give no thumbnails")
	}
}

func TestBuildThumbnailsFiveTiers(t *testing.T) {
	if got := BuildThumbnails(""); len(got) != 0 {
		t.Errorf("empty id thumbnails = %+v", got)
	}
	want := []Thumbnail{
		{ID: "maxresdefault", Width: 1280, Height: 720, URL: "https://i.ytimg.com/vi/abc/maxresdefault.jpg"},
		{ID: "sddefault", Width: 640, Height: 480, URL: "https://i.ytimg.com/vi/abc/sddefault.jpg"},
		{ID: "hqdefault", Width: 480, Height: 360, URL: "https://i.ytimg.com/vi/abc/hqdefault.jpg"},
		{ID: "mqdefault", Width: 320, Height: 180, URL: "https://i.ytimg.com/vi/abc/mqdefault.jpg"},
		{ID: "default", Width: 120, Height: 90, URL: "https://i.ytimg.com/vi/abc/default.jpg"},
	}
	got := BuildThumbnails("abc")
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("thumb[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func decodeTestRaw(t *testing.T, s string) map[string]any {
	t.Helper()
	var raw map[string]any
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		t.Fatalf("bad test JSON: %v", err)
	}
	return raw
}

func TestNormalizeThumbnailsGeneric(t *testing.T) {
	raw := decodeTestRaw(t, `{
		"extractor": "generic", "thumbnail": "https://b",
		"thumbnails": [
			{"id":"t1","url":"https://a","preference":1,"width":10,"height":20},
			{"id":"t2","url":"https://b","preference":2},
			{"id":"t3","url":"https://c"},
			{"id":"t4","url":"https://a","preference":99},
			{"id":"t5","url":"https://d","preference":2,"width":50,"height":60}
		]
	}`)
	got := NormalizeThumbnails(raw)
	wantURLs := []string{"https://b", "https://d", "https://a", "https://c"}
	wantIDs := []string{"t2", "t5", "t1", "t3"}
	if len(got) != len(wantURLs) {
		t.Fatalf("got %+v", got)
	}
	for i := range wantURLs {
		if got[i].URL != wantURLs[i] || got[i].ID != wantIDs[i] {
			t.Errorf("thumb[%d] = %+v, want url=%q id=%q", i, got[i], wantURLs[i], wantIDs[i])
		}
		if got[i].Width != 0 || got[i].Height != 0 {
			t.Errorf("generic path must drop width/height: %+v", got[i])
		}
	}

	// Best URL located later in the sorted list is moved to the front.
	raw2 := decodeTestRaw(t, `{"extractor":"generic","thumbnail":"https://d","thumbnails":[{"id":"b","url":"https://b","preference":2},{"id":"d","url":"https://d","preference":1},{"id":"a","url":"https://a","preference":3}]}`)
	got2 := NormalizeThumbnails(raw2)
	if len(got2) != 3 || got2[0].URL != "https://d" || got2[1].URL != "https://a" || got2[2].URL != "https://b" {
		t.Errorf("move-to-front = %+v", got2)
	}

	// Best URL absent from the list is inserted at the front without an id.
	raw3 := decodeTestRaw(t, `{"extractor":"generic","thumbnail":"https://z","thumbnails":[{"id":"a","url":"https://a","preference":3},{"id":"b","url":"https://b","preference":1}]}`)
	got3 := NormalizeThumbnails(raw3)
	if len(got3) != 3 || got3[0].URL != "https://z" || got3[0].ID != "" || got3[1].URL != "https://a" || got3[2].URL != "https://b" {
		t.Errorf("insert-best = %+v", got3)
	}

	// No thumbnails at all -> empty, with no panic.
	if got := NormalizeThumbnails(map[string]any{}); len(got) != 0 {
		t.Errorf("empty info thumbnails = %+v", got)
	}
	if got := NormalizeThumbnails(nil); len(got) != 0 {
		t.Errorf("nil info thumbnails = %+v", got)
	}
}

func TestNormalizeThumbnailsTwitterMedium(t *testing.T) {
	raw := decodeTestRaw(t, `{
		"extractor": "Twitter", "thumbnail": "https://pbs.twimg.com/best.jpg",
		"thumbnails": [
			{"id":"large","width":3840,"height":2160,"url":"https://pbs.twimg.com/large.jpg"},
			{"id":"medium","width":1200,"height":675,"url":"https://pbs.twimg.com/medium.jpg"},
			{"id":"orig","url":"https://pbs.twimg.com/orig.jpg"}
		]
	}`)
	got := NormalizeThumbnails(raw)
	if len(got) != 1 {
		t.Fatalf("twitter medium normalize = %+v", got)
	}
	want := Thumbnail{ID: "", Width: 1200, Height: 675, URL: "https://pbs.twimg.com/medium.jpg"}
	if got[0] != want {
		t.Errorf("twitter thumbnail = %+v, want %+v", got[0], want)
	}
	// Without a medium tier the generic path applies (ids kept, sizes dropped).
	rawNoMedium := decodeTestRaw(t, `{"extractor":"twitter","thumbnail":"https://pbs.twimg.com/best.jpg","thumbnails":[{"id":"large","width":3840,"url":"https://pbs.twimg.com/large.jpg"}]}`)
	got2 := NormalizeThumbnails(rawNoMedium)
	if len(got2) != 2 || got2[0].URL != "https://pbs.twimg.com/best.jpg" || got2[0].ID != "" || got2[1].ID != "large" || got2[1].Width != 0 {
		t.Errorf("twitter no-medium generic = %+v", got2)
	}
}

func TestThumbnailsForRoutesByExtractor(t *testing.T) {
	yt := decodeTestRaw(t, `{"extractor":"youtube:tab","id":"vid123","thumbnail":"https://example/ignored.jpg","thumbnails":[{"url":"https://example/one.jpg"}]}`)
	got := ThumbnailsFor(yt)
	if len(got) != 5 || got[0].URL != "https://i.ytimg.com/vi/vid123/maxresdefault.jpg" {
		t.Errorf("youtube route = %+v", got)
	}
	generic := decodeTestRaw(t, `{"extractor":"vimeo","id":"vid","thumbnail":"https://example/best.jpg","thumbnails":[]}`)
	got2 := ThumbnailsFor(generic)
	if len(got2) != 1 || got2[0].URL != "https://example/best.jpg" {
		t.Errorf("generic route = %+v", got2)
	}
	if len(ThumbnailsFor(nil)) != 0 {
		t.Errorf("nil info should produce no thumbnails")
	}
}

func TestExtractXPosterURL(t *testing.T) {
	valid := decodeTestRaw(t, `{
		"extractor": "twitter", "thumbnail": "https://pbs.twimg.com/best.jpg",
		"thumbnails": [{"id":"medium","width":1200,"height":675,"url":"https://pbs.twimg.com/medium.jpg"}]
	}`)
	if got := ExtractXPosterURL(valid); got != "https://pbs.twimg.com/medium.jpg" {
		t.Errorf("valid medium poster = %q", got)
	}
	// Fallback via generic normalization: top-level thumbnail wins and is validated.
	fallback := decodeTestRaw(t, `{"extractor":"twitter","thumbnail":"https://pbs.twimg.com/top.jpg","thumbnails":[{"id":"small","url":"https://pbs.twimg.com/small.jpg"}]}`)
	if got := ExtractXPosterURL(fallback); got != "https://pbs.twimg.com/top.jpg" {
		t.Errorf("top-level poster = %q", got)
	}
	for name, raw := range map[string]map[string]any{
		"wrong scheme":   decodeTestRaw(t, `{"extractor":"twitter","thumbnail":"http://pbs.twimg.com/x.jpg"}`),
		"wrong host":     decodeTestRaw(t, `{"extractor":"twitter","thumbnail":"https://evil.example/x.jpg"}`),
		"non twitter":    decodeTestRaw(t, `{"extractor":"youtube","thumbnail":"https://pbs.twimg.com/x.jpg"}`),
		"no extractor":   decodeTestRaw(t, `{"thumbnail":"https://pbs.twimg.com/x.jpg"}`),
		"non-string ext": decodeTestRaw(t, `{"extractor": 5, "thumbnail":"https://pbs.twimg.com/x.jpg"}`),
		"empty":          decodeTestRaw(t, `{}`),
		"too long":       {"extractor": "twitter", "thumbnail": "https://pbs.twimg.com/" + strings.Repeat("a", 2100)},
	} {
		if got := ExtractXPosterURL(raw); got != "" {
			t.Errorf("%s: ExtractXPosterURL = %q, want empty", name, got)
		}
	}
	if got := ExtractXPosterURL(nil); got != "" {
		t.Errorf("nil info = %q", got)
	}
}

func TestNormalizeXStatusURL(t *testing.T) {
	good := []struct {
		in, want string
	}{
		{"https://x.com/user/status/123", "https://x.com/user/status/123"},
		{"https://x.com/user/status/123/video/1", "https://x.com/user/status/123"},
		{"https://twitter.com/user/status/456/photo/2", "https://x.com/user/status/456"},
		{"https://www.twitter.com/user/status/456/", "https://x.com/user/status/456"},
		{"https://www.x.com/i/web/status/789", "https://x.com/i/web/status/789"},
		{"https://x.com:443/user/status/1", "https://x.com/user/status/1"},
	}
	for _, c := range good {
		got, err := NormalizeXStatusURL(c.in)
		if err != nil || got != c.want {
			t.Errorf("NormalizeXStatusURL(%q) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
	bad := []string{
		"http://x.com/user/status/123",
		"https://x.com/user/statuses/123",
		"https://x.com/user/status/abc",
		"https://x.com/user",
		"https://evil.com/user/status/123",
		"https://x.com:8443/user/status/123",
		"https://user@x.com/user/status/123",
		"https://x.com/user/status/123/video",
		"",
		strings.Repeat("a", 5000),
	}
	for _, in := range bad {
		if got, err := NormalizeXStatusURL(in); err == nil {
			t.Errorf("NormalizeXStatusURL(%q) = %q, want error", in, got)
		}
	}
}
