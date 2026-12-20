package sniff

import (
	"strings"
	"testing"
)

func findOption(opts []ViewOption) map[string]ViewOption {
	m := map[string]ViewOption{}
	for _, o := range opts {
		m[o.ID] = o
	}
	return m
}

func videoTitles(opts []ViewOption) []string {
	out := make([]string, len(opts))
	for i, o := range opts {
		out[i] = o.Title
	}
	return out
}

func audioTitles(opts []ViewOption) []string {
	out := make([]string, len(opts))
	for i, o := range opts {
		out[i] = o.Title
	}
	return out
}

const mb = int64(1024 * 1024)

func TestBuildViewOptionsDefaultYouTubeLike(t *testing.T) {
	formats := []Format{
		{FormatID: "313", Ext: "webm", Type: TypeVideoOnly, VCodec: "vp9", Height: 2160, FPS: 60, Filesize: 1000 * mb},
		{FormatID: "271", Ext: "webm", Type: TypeVideoOnly, VCodec: "vp9", Height: 1440, FPS: 30, Filesize: 600 * mb},
		{FormatID: "248", Ext: "webm", Type: TypeVideoOnly, VCodec: "vp9", Height: 1080, FPS: 30, Filesize: 300 * mb},
		{FormatID: "247", Ext: "webm", Type: TypeVideoOnly, VCodec: "vp9", Height: 720, FPS: 30, Filesize: 200 * mb},
		{FormatID: "244", Ext: "webm", Type: TypeVideoOnly, VCodec: "vp9", Height: 480, FPS: 30, Filesize: 100 * mb},
		{FormatID: "243", Ext: "webm", Type: TypeVideoOnly, VCodec: "vp9", Height: 360, FPS: 30, Filesize: 50 * mb},
		{FormatID: "242", Ext: "webm", Type: TypeVideoOnly, VCodec: "vp9", Height: 240, FPS: 30, Filesize: 20 * mb},
		{FormatID: "251", Ext: "webm", Type: TypeAudioOnly, ACodec: "opus", Abr: 130, Filesize: 5 * mb},
		{FormatID: "140", Ext: "m4a", Type: TypeAudioOnly, ACodec: "mp4a", Abr: 129, Filesize: 4 * mb},
		{FormatID: "139", Ext: "m4a", Type: TypeAudioOnly, ACodec: "mp4a", Abr: 48, Filesize: 1 * mb},
	}
	v := BuildViewOptionsFromFormats(formats)
	wantTitles := []string{"2160p 60fps", "1440p", "1080p", "720p", "480p"}
	gotTitles := videoTitles(v.Video)
	if len(gotTitles) != len(wantTitles) {
		t.Fatalf("video titles = %v, want %v", gotTitles, wantTitles)
	}
	for i := range wantTitles {
		if gotTitles[i] != wantTitles[i] {
			t.Fatalf("video title[%d] = %q, want %q", i, gotTitles[i], wantTitles[i])
		}
	}
	top := v.Video[0]
	if top.ID != "h2160" || top.Kind != OptionKindVideo {
		t.Errorf("top id/kind = %q/%q", top.ID, top.Kind)
	}
	if top.Spec != "313+251" {
		t.Errorf("top spec = %q, want 313+251", top.Spec)
	}
	wantSub := "vp9+opus · webm · 约 1005.0MB"
	if top.Subtitle != wantSub {
		t.Errorf("top subtitle = %q, want %q", top.Subtitle, wantSub)
	}
	if top.ShortSubtitle != "webm · 约 1005.0MB" {
		t.Errorf("top short = %q", top.ShortSubtitle)
	}
	gotAudio := audioTitles(v.Audio)
	wantAudio := []string{"130kbps", "129kbps", "48kbps"}
	if len(gotAudio) != len(wantAudio) {
		t.Fatalf("audio = %v, want %v", gotAudio, wantAudio)
	}
	for i := range wantAudio {
		if gotAudio[i] != wantAudio[i] {
			t.Errorf("audio title[%d] = %q, want %q", i, gotAudio[i], wantAudio[i])
		}
	}
	a0 := v.Audio[0]
	if a0.ID != "a_251" || a0.Spec != "251" || a0.Kind != OptionKindAudio {
		t.Errorf("audio[0] = %+v", a0)
	}
	if a0.Subtitle != "opus · webm · 约 5.0MB" {
		t.Errorf("audio[0] subtitle = %q", a0.Subtitle)
	}
	if a0.ShortSubtitle != "webm · 约 5.0MB" {
		t.Errorf("audio[0] short = %q", a0.ShortSubtitle)
	}
	// The 240p tier is outside the five rows; its height must not appear.
	for _, o := range v.Video {
		if strings.HasPrefix(o.Title, "240p") {
			t.Errorf("sixth height should have been dropped: %+v", o)
		}
	}
	// Default selection: video[0], else audio[0].
	kind, idx, ok := v.DefaultSelection()
	if !ok || kind != OptionKindVideo || idx != 0 {
		t.Errorf("default selection = %q/%d/%v", kind, idx, ok)
	}
	d, ok := v.DefaultOption()
	if !ok || d.Spec != "313+251" {
		t.Errorf("default option = %+v/%v", d, ok)
	}
	// The caller-owned input slice must be untouched.
	if len(formats) != 10 || formats[0].FormatID != "313" {
		t.Errorf("input modified")
	}
}

func TestBuildViewOptionsEmptyAndDefaultSelection(t *testing.T) {
	empty := BuildViewOptions(nil)
	if len(empty.Video) != 0 || len(empty.Audio) != 0 {
		t.Fatalf("nil info should produce empty groups: %+v", empty)
	}
	if _, _, ok := empty.DefaultSelection(); ok {
		t.Errorf("empty view should have no default selection")
	}
	audioOnly := BuildViewOptionsFromFormats([]Format{{FormatID: "251", Ext: "webm", Type: TypeAudioOnly, ACodec: "opus", Abr: 130}})
	if len(audioOnly.Video) != 0 || len(audioOnly.Audio) != 1 {
		t.Fatalf("audio-only view = %+v", audioOnly)
	}
	kind, idx, ok := audioOnly.DefaultSelection()
	if !ok || kind != OptionKindAudio || idx != 0 {
		t.Errorf("default selection = %q/%d/%v", kind, idx, ok)
	}
	if d, ok := audioOnly.DefaultOption(); !ok || d.Spec != "251" {
		t.Errorf("default option = %+v/%v", d, ok)
	}
	// audio-only option with no codec/ext/size falls back to the fixed copy
	muxed := BuildViewOptionsFromFormats([]Format{{FormatID: "2", Type: TypeAudioOnly}})
	if len(muxed.Audio) != 1 {
		t.Fatalf("audio = %+v", muxed.Audio)
	}
	if muxed.Audio[0].Subtitle != "只保留声音，转换为音频文件" || muxed.Audio[0].ShortSubtitle != "只保留声音，转换为音频文件" {
		t.Errorf("fallback subtitle = %+v", muxed.Audio[0])
	}
	if muxed.Audio[0].Title != "音频" {
		t.Errorf("fallback title = %q", muxed.Audio[0].Title)
	}
}

func TestBuildViewOptionsMuxedOnly(t *testing.T) {
	v := BuildViewOptionsFromFormats([]Format{
		{FormatID: "2", Ext: "mp4", Type: TypeVideoAudio, VCodec: "avc1", ACodec: "mp4a", Height: 720, FPS: 30, Filesize: 10 * mb},
	})
	if len(v.Video) != 1 {
		t.Fatalf("video = %+v", v.Video)
	}
	if len(v.Audio) != 0 {
		t.Errorf("muxed-only site must not offer audio cards: %+v", v.Audio)
	}
	o := v.Video[0]
	if o.Title != "720p" || o.ID != "h720" || o.Spec != "2" {
		t.Errorf("muxed option = %+v", o)
	}
	// Muxed codec uses vcodec or acodec; no "+acodec" concatenation.
	if o.Subtitle != "avc1 · mp4 · 约 10.0MB" {
		t.Errorf("subtitle = %q", o.Subtitle)
	}
	if o.ShortSubtitle != "mp4 · 约 10.0MB" {
		t.Errorf("short = %q", o.ShortSubtitle)
	}

	// A muxed format without vcodec falls back to acodec for the codec label.
	v2 := BuildViewOptionsFromFormats([]Format{
		{FormatID: "m", Ext: "mp4", Type: TypeVideoAudio, ACodec: "mp4a", Height: 360, Filesize: mb},
	})
	if v2.Video[0].Subtitle != "mp4a · mp4 · 约 1.0MB" {
		t.Errorf("muxed acodec fallback = %q", v2.Video[0].Subtitle)
	}
}

func TestBuildViewOptionsSparseAndNoAudio(t *testing.T) {
	v := BuildViewOptionsFromFormats([]Format{
		{FormatID: "v1", Ext: "mp4", Type: TypeVideoOnly, Height: 720},
		{FormatID: "a1", Type: TypeAudioOnly},
		{FormatID: "sb0", Type: TypeOther},
	})
	if len(v.Video) != 1 {
		t.Fatalf("video = %+v", v.Video)
	}
	o := v.Video[0]
	if o.Subtitle != "视频+音频" {
		t.Errorf("sparse subtitle = %q", o.Subtitle)
	}
	if o.ShortSubtitle != "" {
		t.Errorf("sparse short = %q, want empty", o.ShortSubtitle)
	}
	if o.Spec != "v1+a1" {
		t.Errorf("sparse spec = %q", o.Spec)
	}
	if len(v.Audio) != 1 {
		t.Fatalf("unknown-bitrate audio must be kept: %+v", v.Audio)
	}

	// No independent audio at all: the card says so and keeps the single id.
	v2 := BuildViewOptionsFromFormats([]Format{{FormatID: "v2", Ext: "webm", Type: TypeVideoOnly, VCodec: "vp9", Height: 480}})
	if len(v2.Video) != 1 || len(v2.Audio) != 0 {
		t.Fatalf("v2 = %+v", v2)
	}
	if v2.Video[0].Subtitle != "vp9 · webm · 无音频流" {
		t.Errorf("no-audio subtitle = %q", v2.Video[0].Subtitle)
	}
	if v2.Video[0].ShortSubtitle != "webm · 无音频流" {
		t.Errorf("no-audio short = %q", v2.Video[0].ShortSubtitle)
	}
	if v2.Video[0].Spec != "v2" {
		t.Errorf("no-audio spec = %q", v2.Video[0].Spec)
	}

	// A muxed format with a same-height video-only format is not picked for
	// video cards; the video-only stream wins at its height.
	v3 := BuildViewOptionsFromFormats([]Format{
		{FormatID: "vo", Ext: "mp4", Type: TypeVideoOnly, VCodec: "avc1", Height: 1080},
		{FormatID: "mux", Ext: "mp4", Type: TypeVideoAudio, VCodec: "avc1", ACodec: "mp4a", Height: 1080, Filesize: 99 * mb},
	})
	if v3.Video[0].Spec != "vo" {
		t.Errorf("video-only should win at 1080p, got spec %q", v3.Video[0].Spec)
	}
}

func TestVideoPickPrefersFPSThenFilesize(t *testing.T) {
	formats := []Format{
		{FormatID: "1080p30-big", Ext: "webm", Type: TypeVideoOnly, VCodec: "vp9", Height: 1080, FPS: 30, Filesize: 500 * mb},
		{FormatID: "1080p60-small", Ext: "webm", Type: TypeVideoOnly, VCodec: "vp9", Height: 1080, FPS: 60, Filesize: 300 * mb},
		{FormatID: "720p30-small", Ext: "webm", Type: TypeVideoOnly, VCodec: "vp9", Height: 720, FPS: 30, Filesize: 100 * mb},
		{FormatID: "720p30-big", Ext: "webm", Type: TypeVideoOnly, VCodec: "vp9", Height: 720, FPS: 30, Filesize: 200 * mb},
		{FormatID: "480p24-a", Ext: "webm", Type: TypeVideoOnly, VCodec: "vp9", Height: 480, FPS: 24, Filesize: 50 * mb},
		{FormatID: "480p24-b", Ext: "webm", Type: TypeVideoOnly, VCodec: "vp9", Height: 480, FPS: 24, Filesize: 50 * mb},
		{FormatID: "251", Ext: "webm", Type: TypeAudioOnly, ACodec: "opus", Abr: 130},
	}
	v := BuildViewOptionsFromFormats(formats)
	byID := findOption(v.Video)
	if byID["h1080"].Spec != "1080p60-small+251" || byID["h1080"].Title != "1080p 60fps" {
		t.Errorf("1080p = %+v", byID["h1080"])
	}
	if byID["h720"].Spec != "720p30-big+251" || byID["h720"].Title != "720p" {
		t.Errorf("720p = %+v", byID["h720"])
	}
	// Same fps and filesize: Python max keeps the first.
	if byID["h480"].Spec != "480p24-a+251" || byID["h480"].Title != "480p" {
		t.Errorf("480p = %+v", byID["h480"])
	}
}

func TestAudioTracksMergeDRCAndUnknownBitrates(t *testing.T) {
	formats := []Format{
		{FormatID: "251", Ext: "webm", Type: TypeAudioOnly, ACodec: "opus", Abr: 130, Filesize: 5 * mb},
		{FormatID: "251-drc", Ext: "webm", Type: TypeAudioOnly, ACodec: "opus", Abr: 130, Filesize: 6 * mb},
		{FormatID: "140-drc", Ext: "m4a", Type: TypeAudioOnly, ACodec: "mp4a", Abr: 129, Filesize: 5 * mb},
		{FormatID: "140", Ext: "m4a", Type: TypeAudioOnly, ACodec: "mp4a", Abr: 129, Filesize: 4 * mb},
		{FormatID: "250", Ext: "webm", Type: TypeAudioOnly, ACodec: "opus", Abr: 67, Filesize: 2 * mb},
		{FormatID: "249", Ext: "webm", Type: TypeAudioOnly, ACodec: "opus", Abr: 50, Filesize: 2 * mb},
		{FormatID: "139", Ext: "m4a", Type: TypeAudioOnly, ACodec: "mp4a", Abr: 48, Filesize: 1 * mb},
		{FormatID: "139-drc", Ext: "m4a", Type: TypeAudioOnly, ACodec: "mp4a", Abr: 48, Filesize: 2 * mb},
		{FormatID: "233", Type: TypeAudioOnly, Quality: "Default, low", FormatNote: "Default, low"},
		{FormatID: "234", Type: TypeAudioOnly, Quality: "Default, high", FormatNote: "Default, high"},
	}
	v := BuildViewOptionsFromFormats(formats)
	want := []string{"130kbps", "129kbps", "67kbps", "50kbps", "48kbps", "Default, low", "Default, high"}
	got := audioTitles(v.Audio)
	if len(got) != len(want) {
		t.Fatalf("audio titles = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("audio[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	wantSpecs := []string{"251", "140", "250", "249", "139", "233", "234"}
	for i, w := range wantSpecs {
		if v.Audio[i].Spec != w {
			t.Errorf("audio[%d] spec = %q, want %q", i, v.Audio[i].Spec, w)
		}
	}
	if v.Audio[5].Subtitle != "只保留声音，转换为音频文件" {
		t.Errorf("unknown-bitrate fallback subtitle = %q", v.Audio[5].Subtitle)
	}
	if v.Audio[5].ID != "a_233" {
		t.Errorf("unknown-bitrate id = %q", v.Audio[5].ID)
	}
}

func TestAudioPairingPrefersSameContainerFamily(t *testing.T) {
	formats := []Format{
		{FormatID: "av01-mp4", Ext: "mp4", Type: TypeVideoOnly, VCodec: "av01", Height: 1080, FPS: 30, Filesize: 100 * mb},
		{FormatID: "opus-high", Ext: "webm", Type: TypeAudioOnly, ACodec: "opus", Abr: 160, Filesize: 6 * mb},
		{FormatID: "mp4a-low", Ext: "m4a", Type: TypeAudioOnly, ACodec: "mp4a", Abr: 128, Filesize: 4 * mb},
	}
	v := BuildViewOptionsFromFormats(formats)
	o := v.Video[0]
	if o.Spec != "av01-mp4+mp4a-low" {
		t.Errorf("spec = %q, want same-family m4a even at lower bitrate", o.Spec)
	}
	if o.Subtitle != "av01+mp4a · mp4 · 约 104.0MB" {
		t.Errorf("subtitle = %q", o.Subtitle)
	}
	if o.ShortSubtitle != "mp4 · 约 104.0MB" {
		t.Errorf("short = %q", o.ShortSubtitle)
	}
}

func TestAudioPairingFallsBackToBestOrMkv(t *testing.T) {
	// Only cross-family audio exists: still attach the best one, landing in mkv.
	formats := []Format{
		{FormatID: "avc1-v", Ext: "mp4", Type: TypeVideoOnly, VCodec: "avc1", Height: 1080, FPS: 30},
		{FormatID: "opus-a", Ext: "webm", Type: TypeAudioOnly, ACodec: "opus", Abr: 160},
		{FormatID: "opus-b", Ext: "webm", Type: TypeAudioOnly, ACodec: "opus", Abr: 64},
	}
	v := BuildViewOptionsFromFormats(formats)
	o := v.Video[0]
	if o.Spec != "avc1-v+opus-a" {
		t.Errorf("spec = %q, want highest bitrate cross-family audio", o.Spec)
	}
	if o.Subtitle != "avc1+opus · mkv" {
		t.Errorf("subtitle = %q, want mkv fallback", o.Subtitle)
	}
	if o.ShortSubtitle != "mkv" {
		t.Errorf("short = %q", o.ShortSubtitle)
	}

	// Unknown codec info: fall back to extensions; otherwise omit container.
	unknown := BuildViewOptionsFromFormats([]Format{
		{FormatID: "v", Ext: "webm", Type: TypeVideoOnly, VCodec: "vp9", Height: 720},
		{FormatID: "a", Ext: "webm", Type: TypeAudioOnly},
	})
	if unknown.Video[0].Subtitle != "vp9+音频 · webm" {
		t.Errorf("unknown acodec subtitle = %q", unknown.Video[0].Subtitle)
	}
	if unknown.Video[0].Spec != "v+a" {
		t.Errorf("unknown acodec spec = %q", unknown.Video[0].Spec)
	}
	noExt := BuildViewOptionsFromFormats([]Format{
		{FormatID: "v", Ext: "ogg", Type: TypeVideoOnly, VCodec: "vp9", Height: 720},
		{FormatID: "a", Ext: "ogg", Type: TypeAudioOnly},
	})
	if noExt.Video[0].Subtitle != "vp9+音频" || noExt.Video[0].ShortSubtitle != "" {
		t.Errorf("unknown container should be omitted: %+v", noExt.Video[0])
	}
}

func TestCodecContainerMatrix(t *testing.T) {
	cases := []struct {
		vcodec, acodec, vExt, aExt, want string
	}{
		{"vp9", "opus", "", "", "webm"},
		{"vp09", "opus", "webm", "webm", "webm"},
		{"av01", "opus", "webm", "webm", "webm"},
		{"av01", "mp4a", "mp4", "m4a", "mp4"},
		{"av1", "aac", "mp4", "mp4", "mp4"},
		{"avc1", "mp4a", "mp4", "m4a", "mp4"},
		{"h264", "aac", "", "", "mp4"},
		{"avc1", "opus", "mp4", "webm", "mkv"},
		{"vp9", "mp4a", "webm", "m4a", "mkv"},
		{" VP9 ", " OPUS ", "", "", "webm"},
		{"vp9", "unknownaudio", "", "", ""},
		{"unknownvideo", "opus", "", "", ""},
		{"", "opus", "webm", "webm", "webm"},
		{"", "", "mp4", "m4a", "mp4"},
		{"", "", "m4v", "mp4", "mp4"},
		{"", "", "mp4", "webm", ""},
		{"", "", "webm", "m4a", ""},
		{"vp9", "", "webm", "webm", "webm"},
	}
	for _, c := range cases {
		if got := MergedExt(c.vcodec, c.acodec, c.vExt, c.aExt); got != c.want {
			t.Errorf("MergedExt(%q,%q,%q,%q) = %q, want %q", c.vcodec, c.acodec, c.vExt, c.aExt, got, c.want)
		}
	}

	std := []struct {
		v, a string
		want bool
	}{
		{"vp9", "opus", true},
		{"vp09", "opus", true},
		{"av01", "opus", true},
		{"av01", "mp4a", true},
		{"av1", "aac", true},
		{"h264", "aac", true},
		{"avc1", "mp4a", true},
		{"avc1", "aac", true},
		{"h264", "opus", false},
		{"avc1", "opus", false},
		{"vp9", "mp4a", false},
		{"vp9", "aac", false},
		{"", "opus", true},
		{"vp9", "", true},
		{"", "", true},
		{"weird", "opus", true},
		{"vp9", "weird", true},
		{" VP9 ", " OPUS ", true},
	}
	for _, c := range std {
		if got := IsStandardPair(c.v, c.a); got != c.want {
			t.Errorf("IsStandardPair(%q,%q) = %v, want %v", c.v, c.a, got, c.want)
		}
	}
}

func TestBuildViewOptionsMultiLanguage(t *testing.T) {
	formats := []Format{
		{FormatID: "137", Ext: "mp4", Type: TypeVideoOnly, VCodec: "avc1", Height: 1080, FPS: 30, Filesize: 50 * mb},
		{FormatID: "136", Ext: "mp4", Type: TypeVideoOnly, VCodec: "avc1", Height: 720, FPS: 30, Filesize: 25 * mb},
		{FormatID: "140-1", Ext: "m4a", Type: TypeAudioOnly, ACodec: "mp4a", Abr: 129, Filesize: 4 * mb, Language: "ko", LanguagePreference: 10},
		{FormatID: "140-0", Ext: "m4a", Type: TypeAudioOnly, ACodec: "mp4a", Abr: 129, Filesize: 4 * mb, Language: "ja", LanguagePreference: -1},
		{FormatID: "233-1", Ext: "mp4", Type: TypeAudioOnly, Abr: 0, Quality: "한국어 - original (original)", FormatNote: "한국어 - original (original)", Language: "ko", LanguagePreference: 10},
		{FormatID: "233-0", Ext: "mp4", Type: TypeAudioOnly, Abr: 0, Quality: "日本語 - dubbed", FormatNote: "日本語 - dubbed", Language: "ja", LanguagePreference: -1},
	}
	v := BuildViewOptionsFromFormats(formats)
	wantVideo := []string{"1080p・ko", "1080p・ja", "720p・ko", "720p・ja"}
	gotVideo := videoTitles(v.Video)
	if len(gotVideo) != len(wantVideo) {
		t.Fatalf("video titles = %v, want %v", gotVideo, wantVideo)
	}
	for i := range wantVideo {
		if gotVideo[i] != wantVideo[i] {
			t.Errorf("video[%d] = %q, want %q", i, gotVideo[i], wantVideo[i])
		}
	}
	byID := findOption(v.Video)
	if byID["h1080_ko"].Spec != "137+140-1" || byID["h1080_ja"].Spec != "137+140-0" {
		t.Errorf("language specs: ko=%q ja=%q", byID["h1080_ko"].Spec, byID["h1080_ja"].Spec)
	}
	if byID["h1080_ja"].Subtitle != "avc1+mp4a · mp4 · 约 54.0MB" {
		t.Errorf("ja subtitle = %q", byID["h1080_ja"].Subtitle)
	}
	if byID["h720_ko"].Spec != "136+140-1" {
		t.Errorf("720p ko spec = %q", byID["h720_ko"].Spec)
	}
	if byID["h1080_ko"].Kind != OptionKindVideo {
		t.Errorf("language option kind = %q", byID["h1080_ko"].Kind)
	}
	wantAudio := []string{"129kbps・ko", "129kbps・ja", "한국어 - original (original)・ko", "日本語 - dubbed・ja"}
	gotAudio := audioTitles(v.Audio)
	if len(gotAudio) != len(wantAudio) {
		t.Fatalf("audio titles = %v, want %v", gotAudio, wantAudio)
	}
	for i := range wantAudio {
		if gotAudio[i] != wantAudio[i] {
			t.Errorf("audio[%d] = %q, want %q", i, gotAudio[i], wantAudio[i])
		}
	}
	// ids/specs must all be unique.
	seen := map[string]bool{}
	for _, o := range append(append([]ViewOption{}, v.Video...), v.Audio...) {
		if seen[o.ID] {
			t.Errorf("duplicate option id %q", o.ID)
		}
		seen[o.ID] = true
	}

	// Single-language regression: no suffix at all.
	single := BuildViewOptionsFromFormats(formats[:2+1]) // 137,136,140-1 (ko only)
	if strings.Contains(strings.Join(videoTitles(single.Video), ","), "・") {
		t.Errorf("single-language video titles must not have suffix: %v", videoTitles(single.Video))
	}
	if got := videoTitles(single.Video); len(got) != 2 || got[0] != "1080p" || got[1] != "720p" {
		t.Errorf("single-language titles = %v", got)
	}
	if got := audioTitles(single.Audio); len(got) != 1 || got[0] != "129kbps" {
		t.Errorf("single-language audio = %v", got)
	}
	if single.Video[0].ID != "h1080" || single.Video[0].Spec != "137+140-1" {
		t.Errorf("single-language card = %+v", single.Video[0])
	}

	// A second single-language case: ja only, no suffix either.
	jaSingle := BuildViewOptionsFromFormats([]Format{
		formats[0], formats[1], formats[3], formats[5],
	})
	if got := videoTitles(jaSingle.Video); len(got) != 2 || got[0] != "1080p" || got[1] != "720p" {
		t.Errorf("ja-only titles = %v", got)
	}
	if jaSingle.Video[0].Spec != "137+140-0" {
		t.Errorf("ja-only spec = %q", jaSingle.Video[0].Spec)
	}
}

func TestAutoDubbedFilteringDecision60(t *testing.T) {
	formats := []Format{
		{FormatID: "137", Ext: "mp4", Type: TypeVideoOnly, VCodec: "avc1", Height: 1080, FPS: 30, Filesize: 50 * mb},
		{FormatID: "233-0", Ext: "mp4", Type: TypeAudioOnly, Quality: "American English - dubbed-auto", FormatNote: "American English - dubbed-auto", Language: "en-US", LanguagePreference: -1},
		{FormatID: "233-1", Ext: "mp4", Type: TypeAudioOnly, Quality: "zh-Hant - original (original)", FormatNote: "zh-Hant - original (original)", Language: "zh-Hant", LanguagePreference: 10},
		{FormatID: "140-0", Ext: "m4a", Type: TypeAudioOnly, ACodec: "mp4a", Abr: 129, Filesize: 4 * mb, Language: "en-US", LanguagePreference: -1},
		{FormatID: "140-1", Ext: "m4a", Type: TypeAudioOnly, ACodec: "mp4a", Abr: 130, Filesize: 4 * mb, Language: "zh-Hant", LanguagePreference: 10},
		{FormatID: "251-0", Ext: "webm", Type: TypeAudioOnly, ACodec: "opus", Abr: 130, Filesize: 4 * mb, Language: "en-US", LanguagePreference: -1},
		{FormatID: "251-1", Ext: "webm", Type: TypeAudioOnly, ACodec: "opus", Abr: 130, Filesize: 4 * mb, Language: "zh-Hant", LanguagePreference: 10},
	}
	v := BuildViewOptionsFromFormats(formats)
	if got := videoTitles(v.Video); len(got) != 1 || got[0] != "1080p" {
		t.Errorf("auto-dubbed language must not split video cards: %v", got)
	}
	if got := audioTitles(v.Audio); len(got) != 2 || got[0] != "130kbps" || got[1] != "zh-Hant - original (original)" {
		t.Errorf("audio after filtering = %v, want 130kbps + zh-Hant unknown-bitrate card", got)
	}
	all := append(append([]ViewOption{}, v.Video...), v.Audio...)
	for _, o := range all {
		for _, banned := range []string{"en-us", "en-US", "dubbed-auto", "233-0", "140-0", "251-0"} {
			if strings.Contains(o.ID, banned) || strings.Contains(o.Title, banned) || strings.Contains(o.Subtitle, banned) || strings.Contains(o.Spec, banned) {
				t.Errorf("auto-dubbed entry leaked into %+v (match %q)", o, banned)
			}
		}
	}
	if v.Video[0].Spec != "137+140-1" {
		t.Errorf("video should pair with the remaining zh-Hant audio, spec=%q", v.Video[0].Spec)
	}
	// The source formats keep every row for the table view.
	if len(formats) != 7 {
		t.Errorf("filtering must not mutate input")
	}

	// Manual dubs ("- dubbed", no "-auto") stay and still count as a language.
	withHumanDub := []Format{
		{FormatID: "137", Ext: "mp4", Type: TypeVideoOnly, VCodec: "avc1", Height: 1080, Filesize: 50 * mb},
		{FormatID: "140-1", Ext: "m4a", Type: TypeAudioOnly, ACodec: "mp4a", Abr: 129, Language: "ko", LanguagePreference: 10},
		{FormatID: "140-0", Ext: "m4a", Type: TypeAudioOnly, ACodec: "mp4a", Abr: 129, Language: "ja", LanguagePreference: -1},
		{FormatID: "233-1", Ext: "mp4", Type: TypeAudioOnly, Quality: "한국어 - original (original)", FormatNote: "한국어 - original (original)", Language: "ko", LanguagePreference: 10},
		{FormatID: "233-0", Ext: "mp4", Type: TypeAudioOnly, Quality: "日本語 - dubbed", FormatNote: "日本語 - dubbed", Language: "ja", LanguagePreference: -1},
	}
	h := BuildViewOptionsFromFormats(withHumanDub)
	if got := videoTitles(h.Video); len(got) != 2 || got[0] != "1080p・ko" || got[1] != "1080p・ja" {
		t.Errorf("human dub video titles = %v", got)
	}
	if got := audioTitles(h.Audio); len(got) != 4 {
		t.Errorf("human dub audio = %v, want 4 cards", got)
	}
	foundDub := false
	for _, o := range h.Audio {
		if o.Spec == "233-0" && o.Title == "日本語 - dubbed・ja" {
			foundDub = true
		}
	}
	if !foundDub {
		t.Errorf("human dub track 233-0 should be kept with its ja suffix: %+v", h.Audio)
	}

	// A dubbed-auto track without language still drops just itself.
	noLang := BuildViewOptionsFromFormats([]Format{
		{FormatID: "251", Ext: "webm", Type: TypeAudioOnly, ACodec: "opus", Abr: 160},
		{FormatID: "x", Ext: "webm", Type: TypeAudioOnly, ACodec: "opus", Abr: 64, FormatNote: "Something DUBBED-AUTO"},
	})
	if len(noLang.Audio) != 1 || noLang.Audio[0].Spec != "251" {
		t.Errorf("language-less auto dub audio = %+v", noLang.Audio)
	}
}

func TestCodecNameAndFormatFilesize(t *testing.T) {
	names := map[any]string{
		nil:             "",
		"none":          "",
		"":              "",
		"avc1.64001F":   "avc1",
		"mp4a.40.2":     "mp4a",
		"vp9":           "vp9",
		"vp09.00.10.08": "vp09",
	}
	for in, want := range names {
		if got := CodecName(in); got != want {
			t.Errorf("CodecName(%v) = %q, want %q", in, got, want)
		}
	}
	sizes := []struct {
		n    int64
		want string
	}{
		{0, ""},
		{1, "1.0B"},
		{1023, "1023.0B"},
		{1024, "1.0KB"},
		{1024 * 1024, "1.0MB"},
		{1024 * 1024 * 1024, "1.0GB"},
		{1024 * 1024 * 1024 * 1024, "1.0TB"},
	}
	for _, c := range sizes {
		if got := FormatFilesize(c.n); got != c.want {
			t.Errorf("FormatFilesize(%d) = %q, want %q", c.n, got, c.want)
		}
	}
}
