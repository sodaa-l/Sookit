package subtitle

import (
	"encoding/json"
	"reflect"
	"testing"
)

func trackByKey(t *testing.T, tracks []Track, key string) Track {
	t.Helper()
	for _, track := range tracks {
		if track.Key == key {
			return track
		}
	}
	t.Fatalf("track %q not found in %#v", key, tracks)
	return Track{}
}

func TestEmptyOrMissingBuckets(t *testing.T) {
	for _, info := range []Info{{}, {Subtitles: nil, AutomaticCaptions: map[string][]SubtitleEntry{}}} {
		if tracks := BuildTracks(info); len(tracks) != 0 {
			t.Fatalf("expected no tracks, got %#v", tracks)
		}
	}
}

func sampleDiscoveryInfo() Info {
	return Info{
		Title:    "Title",
		Language: "ja",
		Subtitles: map[string][]SubtitleEntry{
			"en": {
				{Ext: "vtt", URL: "url", Name: "English"},
				{Ext: "srt", Data: "subtitle"},
				{Ext: "vtt", URL: "url"},
				{Ext: "ttml"},
				{URL: "no extension"},
			},
			"zh-CN":     {{Ext: "srt", Data: "caption", Name: "中文（AI生成）"}},
			"zh":        {{Ext: "srt", URL: "url", Name: "中文（自动生成）"}},
			"live_chat": {{Ext: "json", URL: "chat"}},
			"danmaku":   {{Ext: "xml", URL: "comments"}},
			"empty":     {{Ext: "srt", Data: ""}},
		},
		AutomaticCaptions: map[string][]SubtitleEntry{
			"en":         {{Ext: "vtt", URL: "url?tlang=en", Name: "English"}},
			"en-ja":      {{Ext: "vtt", URL: "url?tlang=en-ja", Name: "English from Japanese"}},
			"en-zh-Hans": {{Ext: "vtt", URL: "url?tlang=en-zh-Hans", Name: "English from Chinese (Simplified)"}},
			"ja-orig":    {{Ext: "vtt", URL: "url", Name: "Japanese (Original)"}},
			"fr":         {{Ext: "vtt", URL: "url", Name: "French"}},
		},
	}
}

func TestOriginClassificationStableKeysAndAvailableFormats(t *testing.T) {
	info := sampleDiscoveryInfo()
	tracks := BuildTracks(info)
	if len(tracks) != 7 {
		t.Fatalf("expected 5 subtitles + 2 comments, got %d: %#v", len(tracks), tracks)
	}
	subtitleTracks := tracks[:5]
	commentTracks := tracks[5:]
	if !reflect.DeepEqual(tracks, BuildTracks(info)) {
		t.Fatal("BuildTracks is not deterministic")
	}

	platform := subtitleTracks[0]
	if platform.Key != "subtitles:en" || platform.Source != SourcePlatform ||
		platform.Name != "English" || !reflect.DeepEqual(platform.Formats, []string{"vtt", "srt"}) ||
		platform.Bucket != "subtitles" || platform.Title != "Title" ||
		platform.Group != GroupSubtitle || platform.Hidden || platform.AutomaticKind != "" {
		t.Fatalf("unexpected platform track: %#v", platform)
	}

	ai := trackByKey(t, subtitleTracks, "subtitles:zh-CN")
	if ai.Source != SourceAutomatic || ai.Bucket != "subtitles" || ai.AutomaticKind != KindGenerated || !ai.Hidden {
		t.Fatalf("unexpected AI track: %#v", ai)
	}
	byName := trackByKey(t, subtitleTracks, "subtitles:zh")
	if byName.Source != SourceAutomatic || byName.AutomaticKind != KindGenerated {
		t.Fatalf("unexpected automatic-name track: %#v", byName)
	}
	translated := trackByKey(t, subtitleTracks, "automatic_captions:en-ja")
	if translated.Source != SourceAutomatic || translated.Language != "en-ja" || translated.AutomaticKind != KindTranslated {
		t.Fatalf("unexpected translated track: %#v", translated)
	}
	original := trackByKey(t, subtitleTracks, "automatic_captions:ja-orig")
	if original.AutomaticKind != KindGenerated || original.Source != SourceAutomatic {
		t.Fatalf("unexpected original track: %#v", original)
	}
	for _, dropped := range []string{"automatic_captions:en", "automatic_captions:en-zh-Hans", "automatic_captions:fr", "subtitles:empty"} {
		for _, track := range tracks {
			if track.Key == dropped {
				t.Fatalf("track %q should have been filtered out", dropped)
			}
		}
	}

	if len(commentTracks) != 2 || commentTracks[0].Key != "subtitles:danmaku" || commentTracks[1].Key != "subtitles:live_chat" {
		t.Fatalf("unexpected comment tracks: %#v", commentTracks)
	}
	for _, comment := range commentTracks {
		if comment.Source != SourceComment || comment.Group != GroupComment || comment.Hidden || comment.AutomaticKind != "" {
			t.Fatalf("unexpected comment track: %#v", comment)
		}
	}
}

func TestDisplayTracksOrderAndCommentFiltering(t *testing.T) {
	tracks := BuildTracks(sampleDiscoveryInfo())
	display := DisplayTracks(tracks)
	got := make([]string, len(display))
	for i, track := range display {
		got[i] = track.Key
	}
	want := []string{
		"subtitles:zh",
		"subtitles:zh-CN",
		"automatic_captions:ja-orig",
		"automatic_captions:en-ja",
		"subtitles:en",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("display order = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(FilterTracks(tracks, "", false), []Track{display[len(display)-1]}) {
		t.Fatalf("hidden automatic tracks leaked into default view: %#v", FilterTracks(tracks, "", false))
	}
	if len(FilterTracks(tracks, "", true)) != len(display) {
		t.Fatal("showAutomatic should reveal every subtitle track")
	}
}

func TestDisplayTracksSortsGeneratedTranslatedUnknownPlatform(t *testing.T) {
	mk := func(language, source, kind string) Track {
		return Track{Key: source + ":" + language, Language: language, Name: language, Source: source, AutomaticKind: kind}
	}
	tracks := []Track{
		mk("de", SourcePlatform, ""),
		mk("xx", SourceAutomatic, KindUnknown),
		mk("other", SourceAutomatic, KindTranslated),
		mk("en-GB", SourceAutomatic, KindTranslated),
		mk("zh-Hant-TW", SourceAutomatic, KindTranslated),
		mk("zh-Hans", SourceAutomatic, KindTranslated),
		mk("fr", SourceAutomatic, KindGenerated),
		{Key: "subtitles:live_chat", Language: "live_chat", Source: SourceComment},
	}
	display := DisplayTracks(tracks)
	got := make([]string, len(display))
	for i, track := range display {
		got[i] = track.Language
	}
	want := []string{"fr", "zh-Hans", "zh-Hant-TW", "en-GB", "other", "xx", "de"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("display sort = %v, want %v", got, want)
	}
}

func TestFilterTracksSearchAndVisibility(t *testing.T) {
	platform := Track{Key: "subtitles:en-US", Language: "en-US", Name: "English (United States)", Source: SourcePlatform}
	chinese := Track{Key: "subtitles:zh-Hant", Language: "zh-Hant", Name: "繁體中文", Source: SourcePlatform}
	automatic := Track{Key: "automatic_captions:en-US", Language: "en-US", Name: "English 自动翻译", Source: SourceAutomatic, Hidden: true}
	comment := Track{Key: "subtitles:live_chat", Language: "live_chat", Name: "实时评论", Source: SourceComment, Group: GroupComment}
	all := []Track{platform, chinese, automatic, comment}

	visible := FilterTracks(all, "EN-us", false)
	if len(visible) != 1 || visible[0].Key != platform.Key {
		t.Fatalf("search with automatic hidden = %#v", visible)
	}
	visible = FilterTracks(all, "english", true)
	if len(visible) != 2 || visible[0].Key != automatic.Key || visible[1].Key != platform.Key {
		t.Fatalf("search with automatic shown = %#v", visible)
	}
	visible = FilterTracks(all, "繁體", false)
	if len(visible) != 1 || visible[0].Key != chinese.Key {
		t.Fatalf("Chinese search = %#v", visible)
	}
	if got := FilterTracks(all, "unmatched-language", false); len(got) != 0 {
		t.Fatalf("unmatched query returned %#v", got)
	}
}

func TestLanguageNormalization(t *testing.T) {
	cases := map[string]string{
		" ZH_hans ": "zh-hans",
		"und":       "",
		"UNKNOWN":   "",
		"none":      "",
		"":          "",
		"pt_BR":     "pt-br",
	}
	for input, want := range cases {
		if got := NormalizeLanguageTag(input); got != want {
			t.Errorf("NormalizeLanguageTag(%q) = %q, want %q", input, got, want)
		}
	}
	if got := NormalizeLanguageName("  English   (US)  "); got != "english (us)" {
		t.Fatalf("NormalizeLanguageName = %q", got)
	}
}

func TestAutomaticDetectionPrefixTlangAndBilibili(t *testing.T) {
	info := Info{
		Language: "en",
		Subtitles: map[string][]SubtitleEntry{
			"ai-en": {{Ext: "vtt", URL: "url", Name: "English"}},
		},
		AutomaticCaptions: map[string][]SubtitleEntry{
			"en": {{Ext: "vtt", URL: "u", Name: "English (auto-generated)"}},
			"fr": {{Ext: "vtt", URL: "u?tlang=fr", Name: "French"}},
		},
	}
	tracks := BuildTracks(info)
	ai := trackByKey(t, tracks, "subtitles:ai-en")
	if ai.Source != SourceAutomatic || ai.Bucket != BucketSubtitles || ai.AutomaticKind != KindUnknown || !ai.Hidden {
		t.Fatalf("ai- prefix track not classified as automatic: %#v", ai)
	}
	generated := trackByKey(t, tracks, "automatic_captions:en")
	if generated.AutomaticKind != KindGenerated {
		t.Fatalf("auto-generated name not detected: %#v", generated)
	}
	for _, track := range tracks {
		if track.Key == "automatic_captions:fr" {
			t.Fatalf("mismatched translation should be dropped: %#v", track)
		}
	}
}

func TestSourceLanguageFallbackAndOriginalNames(t *testing.T) {
	info := Info{
		AutomaticCaptions: map[string][]SubtitleEntry{
			"ja":    {{Ext: "vtt", URL: "u", Name: "Japanese (Original)"}},
			"en":    {{Ext: "vtt", URL: "u", Name: "English from Japanese"}},
			"fr-ja": {{Ext: "vtt", URL: "u", Name: "French"}},
			"de-fr": {{Ext: "vtt", URL: "u?tlang=de-fr", Name: "German"}},
		},
	}
	tracks := BuildTracks(info)
	if len(tracks) != 3 {
		t.Fatalf("expected original + two matching translations, got %#v", tracks)
	}
	if trackByKey(t, tracks, "automatic_captions:ja").AutomaticKind != KindGenerated {
		t.Fatal("(Original) track should be generated")
	}
	for _, key := range []string{"automatic_captions:en", "automatic_captions:fr-ja"} {
		if trackByKey(t, tracks, key).AutomaticKind != KindTranslated {
			t.Fatalf("%s should be translated", key)
		}
	}
	for _, track := range tracks {
		if track.Key == "automatic_captions:de-fr" {
			t.Fatal("translation from another source language should be dropped")
		}
	}
}

func TestUnconfirmedSourceLanguageKeepsTranslations(t *testing.T) {
	info := Info{
		AutomaticCaptions: map[string][]SubtitleEntry{
			"en": {{Ext: "vtt", URL: "u?tlang=en", Name: "English"}},
			"fr": {{Ext: "vtt", URL: "u", Name: "French"}},
		},
	}
	tracks := BuildTracks(info)
	if len(tracks) != 2 {
		t.Fatalf("without a source language both should stay: %#v", tracks)
	}
	if trackByKey(t, tracks, "automatic_captions:en").AutomaticKind != KindTranslated ||
		trackByKey(t, tracks, "automatic_captions:fr").AutomaticKind != KindUnknown {
		t.Fatalf("unexpected kinds: %#v", tracks)
	}
}

func TestTrackSourceLabelAndEmptyHints(t *testing.T) {
	platform := Track{Source: SourcePlatform}
	if got := TrackSourceLabel(platform); got != "平台字幕" {
		t.Fatalf("platform label = %q", got)
	}
	if got := TrackSourceLabel(Track{Source: SourceAutomatic, AutomaticKind: KindGenerated}); got != "自动生成字幕" {
		t.Fatalf("generated label = %q", got)
	}
	if got := TrackSourceLabel(Track{Source: SourceAutomatic, AutomaticKind: KindTranslated}); got != "机翻字幕" {
		t.Fatalf("translated label = %q", got)
	}
	if got := TrackSourceLabel(Track{Source: SourceAutomatic, AutomaticKind: KindUnknown}); got != "自动字幕/翻译" {
		t.Fatalf("unknown label = %q", got)
	}
	if got := TrackSourceLabel(Track{Source: SourceComment}); got != "" {
		t.Fatalf("comment label = %q", got)
	}

	automatic := Track{Key: "a", Language: "en", Name: "English", Source: SourceAutomatic, Hidden: true}
	if got := EmptyHint([]Track{automatic}, "", false); got != "发现1条自动字幕" {
		t.Fatalf("automatic-only hint = %q", got)
	}
	comment := Track{Key: "c", Language: "live_chat", Source: SourceComment, Name: "实时评论"}
	if got := EmptyHint([]Track{platform, comment}, "", false); got != "未发现字幕；可用“输出格式”右侧的“下载实时评论”按钮单独下载" {
		t.Fatalf("comment hint = %q", got)
	}
	platform.Name = "English"
	if got := EmptyHint([]Track{platform}, "unmatched", false); got != "没有匹配的字幕语言，请更换搜索词" {
		t.Fatalf("search hint = %q", got)
	}
	if got := EmptyHint(nil, "", false); got != "未发现可下载字幕" {
		t.Fatalf("empty hint = %q", got)
	}
}

func TestInfoJSONUnmarshal(t *testing.T) {
	raw := "{\"title\":\"JSON Title\",\"language\":\"ja\",\"subtitles\":{\"en\":[{\"ext\":\"vtt\",\"url\":\"u\",\"name\":\"English\"}]},\"automatic_captions\":{\"ja-orig\":[{\"ext\":\"vtt\",\"url\":\"u\",\"name\":\"Japanese (Original)\"}]}}"
	var info Info
	if err := json.Unmarshal([]byte(raw), &info); err != nil {
		t.Fatalf("unmarshal Info: %v", err)
	}
	tracks := BuildTracks(info)
	if len(tracks) != 2 {
		t.Fatalf("expected 2 tracks, got %#v", tracks)
	}
	if got := trackByKey(t, tracks, "subtitles:en"); got.Title != "JSON Title" || got.Source != SourcePlatform {
		t.Fatalf("unexpected platform track: %#v", got)
	}
	if got := trackByKey(t, tracks, "automatic_captions:ja-orig"); got.Source != SourceAutomatic || got.AutomaticKind != KindGenerated {
		t.Fatalf("unexpected automatic track: %#v", got)
	}
}

func TestTlangQueryIgnoresFragment(t *testing.T) {
	if got := tlangValues("https://x.test/ck?a=1&tlang=EN-US#frag"); !reflect.DeepEqual(got, []string{"EN-US"}) {
		t.Fatalf("tlang values = %#v", got)
	}
	if got := tlangValues("https://x.test/ck#frag?tlang=en"); len(got) != 0 {
		t.Fatalf("fragment query must be ignored, got %#v", got)
	}
	if got := tlangValues("https://x.test/ck?tlang="); len(got) != 0 {
		t.Fatalf("blank tlang must be ignored, got %#v", got)
	}
}

func TestVideoSourceLanguageFallsBackFromUndToOrig(t *testing.T) {
	info := Info{
		Language: "und",
		AutomaticCaptions: map[string][]SubtitleEntry{
			"ja-orig": {{Ext: "vtt", URL: "u", Name: "Japanese (Original)"}},
			"en-ja":   {{Ext: "vtt", URL: "u?tlang=en-ja", Name: "English"}},
			"en-fr":   {{Ext: "vtt", URL: "u?tlang=en-fr", Name: "English"}},
		},
	}
	tracks := BuildTracks(info)
	if len(tracks) != 2 {
		t.Fatalf("expected original and matching translation, got %#v", tracks)
	}
	trackByKey(t, tracks, "automatic_captions:ja-orig")
	trackByKey(t, tracks, "automatic_captions:en-ja")
}

func TestBasenameMatchesLegacySanitization(t *testing.T) {
	track := Track{
		Key:      "subtitles:zh-Hans",
		Language: "zh-Hans.extra+x",
		Source:   SourcePlatform,
		Bucket:   BucketSubtitles,
		Title:    "My Video: 日本語 & More!...(a) -- test",
	}
	want := "My_Video_日本語_More_a_--_test_platform_zh-Hans_extra_x_e1fd33d35c"
	if got := basename(track); got != want {
		t.Fatalf("basename = %q, want %q", got, want)
	}
	empty := Track{Key: "subtitles:en", Language: "en", Source: SourcePlatform, Bucket: BucketSubtitles}
	if got := basename(empty); !reflect.DeepEqual(len(got), len("subtitles_platform_en_")+10) {
		t.Fatalf("empty title basename = %q", got)
	}
}

func TestPythonRegexEscapeSpecialCharacters(t *testing.T) {
	got := pythonRegexEscape("zh-Hans.test+[original] (a) #1&~")
	want := "zh\\-Hans\\.test\\+\\[original\\]\\ \\(a\\)\\ \\#1\\&\\~"
	if got != want {
		t.Fatalf("pythonRegexEscape = %q, want %q", got, want)
	}
}

func TestTrackLookupAndJSONShape(t *testing.T) {
	track := Track{
		Key:           "subtitles:en",
		Language:      "en",
		Name:          "English",
		Source:        SourcePlatform,
		Formats:       []string{"vtt"},
		Bucket:        BucketSubtitles,
		Title:         "T",
		AutomaticKind: "",
		Group:         GroupSubtitle,
	}
	data, err := json.Marshal(track)
	if err != nil {
		t.Fatal(err)
	}
	var back Track
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(track, back) {
		t.Fatalf("track JSON round trip mismatch: %#v vs %#v", track, back)
	}
	if track.IsComment() {
		t.Fatal("platform track must not report IsComment")
	}
	if track.IsAutomatic() {
		t.Fatal("platform track must not report IsAutomatic")
	}
}
