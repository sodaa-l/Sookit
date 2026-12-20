package browser

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

const testVideoURL = "https://www.youtube.com/watch?v=Yb9H5vhWyHg"

func TestNormalizeVideoURL(t *testing.T) {
	positives := []string{
		testVideoURL,
		testVideoURL + "&list=PLtest&t=12",
		"https://youtu.be/Yb9H5vhWyHg",
		"https://youtu.be/Yb9H5vhWyHg?t=30",
		"https://m.youtube.com/shorts/Yb9H5vhWyHg",
		"https://www.youtube.com/shorts/Yb9H5vhWyHg",
		"https://www.youtube.com/live/Yb9H5vhWyHg?si=x",
		"https://youtube.com/watch?v=Yb9H5vhWyHg",
		"https://m.youtube.com/watch?v=Yb9H5vhWyHg",
		"https://www.youtube.com:443/watch?v=Yb9H5vhWyHg",
		"https://WWW.YouTube.COM/watch?t=12&v=Yb9H5vhWyHg&list=x",
		// parse_qs drops blank values, so a blank duplicate "v" is ignored.
		testVideoURL + "&v=",
	}
	for _, input := range positives {
		got, err := NormalizeVideoURL(input)
		if err != nil || got != testVideoURL {
			t.Errorf("NormalizeVideoURL(%q) = %q, %v; want canonical URL", input, got, err)
		}
	}
	negatives := []any{
		nil, "", 123, "file:///C:/Windows",
		"http://www.youtube.com/watch?v=Yb9H5vhWyHg",
		"https://youtube.com.evil.test/watch?v=Yb9H5vhWyHg",
		"https://youtube.com@evil.test/watch?v=Yb9H5vhWyHg",
		"https://www.youtube.com:444/watch?v=Yb9H5vhWyHg",
		"https://www.youtube.com/playlist?list=PLtest",
		testVideoURL + "&v=aaaaaaaaaaa",
		"https://www.youtube.com/watch?v=--exec",
		"https://www.youtube.com/shorts/not-an-id",
		"https://www.youtube.com/watch",
		"https://www.youtube.com/watch?v=",
		"https://www.youtube.com/live/abcdefghijkl",
		"https://evil.test/redirect?u=" + testVideoURL,
		strings.Repeat("x", 4097),
	}
	for _, input := range negatives {
		if got, err := NormalizeVideoURL(input); err == nil {
			t.Errorf("NormalizeVideoURL(%#v) = %q; want error", input, got)
		}
	}
	// A valid URL that is too long is rejected by the same length guard.
	if _, err := NormalizeVideoURL(testVideoURL + "&pad=" + strings.Repeat("x", 4096)); err == nil {
		t.Error("expected length limit error")
	}
}

func TestNormalizeXStatusURL(t *testing.T) {
	cases := map[string]string{
		"https://x.com/user/status/123":                   "https://x.com/user/status/123",
		"https://www.x.com/user/status/123/video/1?t=1":   "https://x.com/user/status/123",
		"https://twitter.com/user/status/123/photo/2/":    "https://x.com/user/status/123",
		"https://www.twitter.com/i/web/status/456/":       "https://x.com/i/web/status/456",
		"https://x.com/i/web/status/789/video/3#fragment": "https://x.com/i/web/status/789",
	}
	for input, want := range cases {
		got, err := NormalizeXStatusURL(input)
		if err != nil || got != want {
			t.Errorf("NormalizeXStatusURL(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	negatives := []any{
		nil, "", "http://x.com/user/status/123",
		"https://x.com.evil.test/user/status/123",
		"https://x.com@evil.test/user/status/123",
		"https://x.com:444/user/status/123",
		"https://x.com/user/status/abc",
		"https://x.com/user/status/123/extra",
		"https://x.com/user/status/",
		"https://x.com/status/123",
		strings.Repeat("x", 4097),
	}
	for _, input := range negatives {
		if got, err := NormalizeXStatusURL(input); err == nil {
			t.Errorf("NormalizeXStatusURL(%#v) = %q; want error", input, got)
		}
	}
}

func TestNormalizeBrowserURLByAction(t *testing.T) {
	xURL := "https://twitter.com/user/status/123/video/1"
	for _, action := range []string{"sniff", "download_best"} {
		if got, err := NormalizeBrowserURL(xURL, action); err != nil || got != "https://x.com/user/status/123" {
			t.Errorf("%s X URL = %q, %v", action, got, err)
		}
	}
	for _, action := range []string{"download_cover", "monitor"} {
		if _, err := NormalizeBrowserURL(xURL, action); err == nil || err.Error() != "仅支持 HTTPS YouTube 视频链接" {
			t.Errorf("%s X URL error = %v", action, err)
		}
	}
	if _, err := NormalizeBrowserURL(testVideoURL, "parse_gif"); err == nil || err.Error() != "仅支持 HTTPS X 状态链接" {
		t.Errorf("parse_gif YouTube error = %v", err)
	}
	if got, err := NormalizeBrowserURL(xURL, "parse_gif"); err != nil || got != "https://x.com/user/status/123" {
		t.Errorf("parse_gif = %q, %v", got, err)
	}
	for _, action := range []string{"", "exec", "STATUS", "sniff "} {
		if _, err := NormalizeBrowserURL(testVideoURL, action); err == nil || err.Error() != "不支持的浏览器请求" {
			t.Errorf("unknown action %q error = %v", action, err)
		}
	}
	// sniff reports the YouTube error when both boundaries reject the value.
	if _, err := NormalizeBrowserURL("https://evil.test/", "sniff"); err == nil || err.Error() != "仅支持 HTTPS YouTube 视频链接" {
		t.Errorf("both-rejected error = %v", err)
	}
}

// TestURLNormalizationMatchesOldVectors cross-checks NormalizeVideoURL,
// NormalizeXStatusURL and NormalizeBrowserURL against vectors generated from
// the old PyQt6 browser_protocol.py (testdata/url_vectors.json).
func TestURLNormalizationMatchesOldVectors(t *testing.T) {
	type outcome struct {
		OK    bool   `json:"ok"`
		Value string `json:"value"`
		Error string `json:"error"`
	}
	type vector struct {
		Input   json.RawMessage    `json:"input"`
		Video   outcome            `json:"video"`
		X       outcome            `json:"x"`
		Browser map[string]outcome `json:"browser"`
	}
	data, err := os.ReadFile("testdata/url_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []vector
	if err := json.Unmarshal(data, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) < 50 {
		t.Fatalf("only %d vectors", len(vectors))
	}
	compare := func(name string, input any, want outcome, gotValue string, gotErr error) {
		t.Helper()
		got := outcome{OK: gotErr == nil, Value: gotValue}
		if gotErr != nil {
			got.Error = gotErr.Error()
		}
		if got.OK != want.OK {
			t.Errorf("%s(%#v): ok=%v want %v (got %+v want %+v)", name, input, got.OK, want.OK, got, want)
			return
		}
		if want.OK && got.Value != want.Value {
			t.Errorf("%s(%#v) = %q; want %q", name, input, got.Value, want.Value)
		}
		if !want.OK && got.Error != want.Error {
			t.Errorf("%s(%#v) error = %q; want %q", name, input, got.Error, want.Error)
		}
	}
	actions := []string{"sniff", "download_best", "download_cover", "monitor", "parse_gif", "exec"}
	for _, item := range vectors {
		decoder := json.NewDecoder(bytes.NewReader(item.Input))
		decoder.UseNumber()
		var input any
		if err := decoder.Decode(&input); err != nil {
			t.Fatal(err)
		}
		value, err := NormalizeVideoURL(input)
		compare("NormalizeVideoURL", input, item.Video, value, err)
		value, err = NormalizeXStatusURL(input)
		compare("NormalizeXStatusURL", input, item.X, value, err)
		for _, action := range actions {
			value, err = NormalizeBrowserURL(input, action)
			compare("NormalizeBrowserURL/"+action, input, item.Browser[action], value, err)
		}
	}
}

func TestValidateRequestAllowList(t *testing.T) {
	for _, action := range []string{"sniff", "download_best", "download_cover", "monitor"} {
		message := map[string]any{"action": action, "url": testVideoURL, "command": "evil"}
		got, err := ValidateRequest(message, BrowserActions)
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		want := Request{Action: action, URL: testVideoURL}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s => %#v want %#v", action, got, want)
		}
	}
	bad := []any{
		nil, []any{}, "sniff", 12, map[string]any{},
		map[string]any{"action": "exec", "url": testVideoURL},
		map[string]any{"action": []any{}, "url": testVideoURL},
		map[string]any{"action": nil, "url": testVideoURL},
	}
	for _, message := range bad {
		if _, err := ValidateRequest(message, BrowserActions); err == nil || err.Error() != "不支持的浏览器请求" {
			t.Errorf("ValidateRequest(%#v) error = %v", message, err)
		}
	}
	// Missing URL: sniff reports the YouTube error (both boundaries reject the value).
	for _, message := range []map[string]any{
		{"action": "sniff"}, {"action": "sniff", "url": nil},
	} {
		if _, err := ValidateRequest(message, BrowserActions); err == nil || err.Error() != "视频链接无效" {
			t.Errorf("ValidateRequest(%#v) error = %v", message, err)
		}
	}
}

func TestControlActionScopes(t *testing.T) {
	combined := unionActionSets(BrowserActions, ControlActions)
	for _, action := range []string{"status", "launch", "activate"} {
		got, err := ValidateRequest(map[string]any{"action": action, "url": "https://evil.test"}, combined)
		if err != nil || got != (Request{Action: action}) {
			t.Errorf("%s control = %#v, %v", action, got, err)
		}
		if _, err := ValidateRequest(map[string]any{"action": action, "url": testVideoURL}, BrowserActions); err == nil || err.Error() != "不支持的浏览器请求" {
			t.Errorf("%s must not be accepted by BrowserActions alone", action)
		}
	}
	if _, err := ValidateRequest(map[string]any{"action": "launch"}, LocalActions); err == nil || err.Error() != "不支持的浏览器请求" {
		t.Error("local channel must refuse launch")
	}
	if got, err := ValidateRequest(map[string]any{"action": "activate"}, LocalActions); err != nil || got.Action != "activate" {
		t.Error("local channel must accept activate")
	}
	if _, err := ValidateRequest(map[string]any{"action": "activate"}, HostActions); err == nil {
		t.Error("extension host must refuse activate")
	}
	if got, err := ValidateRequest(map[string]any{"action": "launch"}, HostActions); err != nil || got.Action != "launch" {
		t.Error("host must accept launch")
	}
	if got, err := ValidateRequest(map[string]any{"action": "status"}, LocalActions); err != nil || got.Action != "status" {
		t.Error("local channel must accept status")
	}
}

func TestValidateVideoMetadata(t *testing.T) {
	got, err := ValidateRequest(map[string]any{
		"action": "monitor",
		"url":    "https://youtu.be/Yb9H5vhWyHg?t=10",
		"video_metadata": map[string]any{
			"title": "  首播\n标题  ", "channel": "  频道  ",
			"live_status": "was_live", "command": "evil",
		},
	}, BrowserActions)
	if err != nil {
		t.Fatal(err)
	}
	want := Request{Action: "monitor", URL: testVideoURL, VideoMetadata: &VideoMetadata{Title: "首播 标题", Channel: "频道"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("cleaned = %#v; want %#v", got, want)
	}
	// monitor only accepts YouTube.
	for _, url := range []string{"https://x.com/user/status/123", "https://www.youtube.com/@test"} {
		if _, err := ValidateRequest(map[string]any{"action": "monitor", "url": url}, BrowserActions); err == nil {
			t.Errorf("monitor accepted %s", url)
		}
	}
	// download_cover carries metadata, sniff never does.
	got, _ = ValidateRequest(map[string]any{"action": "download_cover", "url": testVideoURL,
		"video_metadata": map[string]any{"title": "T"}}, BrowserActions)
	if got.VideoMetadata == nil || got.VideoMetadata.Title != "T" {
		t.Error("download_cover lost metadata")
	}
	got, _ = ValidateRequest(map[string]any{"action": "sniff", "url": testVideoURL,
		"video_metadata": map[string]any{"title": "T"}}, BrowserActions)
	if got.VideoMetadata != nil {
		t.Error("sniff must not carry metadata")
	}
	// Non-object or unusable metadata is dropped, not an error.
	for _, metadata := range []any{nil, "text", []any{map[string]any{"title": "T"}}, map[string]any{"title": " \n "}} {
		got, err := ValidateRequest(map[string]any{"action": "monitor", "url": testVideoURL, "video_metadata": metadata}, BrowserActions)
		if err != nil || got.VideoMetadata != nil {
			t.Errorf("metadata %#v => %#v, %v", metadata, got.VideoMetadata, err)
		}
	}
	// Duration: strict integer semantics (json.Number("5.0") is a float).
	durationCases := []struct {
		value any
		want  int
	}{
		{int(120), 120}, {int64(604800), 604800}, {json.Number("7"), 7}, {json.Number("604800"), 604800},
		{0, 0}, {-5, 0}, {604801, 0}, {json.Number("5.0"), 0}, {float64(5), 0}, {true, 0}, {"12", 0}, {nil, 0},
	}
	for _, c := range durationCases {
		meta := ValidateVideoMetadata(map[string]any{"duration": c.value})
		got := 0
		if meta != nil {
			got = meta.Duration
		}
		if got != c.want {
			t.Errorf("duration %#v = %d; want %d", c.value, got, c.want)
		}
	}
	// cover_url: only HTTPS pbs.twimg.com URLs, no credentials/custom port.
	coverPositive := "https://pbs.twimg.com/media/abc.jpg?name=orig"
	if meta := ValidateVideoMetadata(map[string]any{"cover_url": coverPositive}); meta == nil || meta.CoverURL != coverPositive {
		t.Errorf("valid cover rejected: %#v", meta)
	}
	for _, cover := range []string{
		"http://pbs.twimg.com/media/abc.jpg",
		"https://pbs.twimg.com.evil.test/abc.jpg",
		"https://user:pw@pbs.twimg.com/abc.jpg",
		"https://pbs.twimg.com:444/abc.jpg",
		"https://pbs.twimg.com",
		"https://pbs.twimg.com/" + strings.Repeat("a", 2048),
	} {
		if meta := ValidateVideoMetadata(map[string]any{"cover_url": cover}); meta != nil {
			t.Errorf("invalid cover accepted: %q", cover)
		}
	}
	// Text cleaning: control characters become spaces, whitespace collapses, limits apply.
	if got := CleanDisplayText("a\x00b\tc\x7fd", 100); got != "a b c d" {
		t.Errorf("CleanDisplayText = %q", got)
	}
	if got := CleanDisplayText("  多个   空格\n换行\u00a0不断行  ", 100); got != "多个 空格 换行 不断行" {
		t.Errorf("CleanDisplayText whitespace = %q", got)
	}
	if got := CleanDisplayText(strings.Repeat("字", 600), MaxVideoTitleLength); len([]rune(got)) != 500 {
		t.Errorf("title rune length = %d", len([]rune(got)))
	}
	if got := CleanDisplayText(strings.Repeat("频", 300), MaxVideoChannelLength); len([]rune(got)) != 200 {
		t.Errorf("channel rune length = %d", len([]rune(got)))
	}
	if CleanDisplayText(nil, 10) != "" || CleanDisplayText(12, 10) != "" || CleanDisplayText("x", 0) != "" {
		t.Error("non-string/limit cleaning failed")
	}
}

func TestFramesRoundTripAndRejectInvalidLengths(t *testing.T) {
	value := map[string]any{"ok": false, "error": "正在嗅探，请稍后"}
	frame, err := EncodeMessage(value)
	if err != nil {
		t.Fatal(err)
	}
	if got := binary.LittleEndian.Uint32(frame[:4]); got != uint32(len(frame)-4) {
		t.Errorf("header = %d, payload = %d", got, len(frame)-4)
	}
	decoded, err := DecodeMessage(frame)
	if err != nil || !reflect.DeepEqual(decoded, value) {
		t.Fatalf("decode = %#v, %v", decoded, err)
	}
	requestFrame, _ := EncodeMessage(map[string]any{"action": "sniff", "url": testVideoURL})
	invalid := [][]byte{
		{},
		{1, 2, 3},
		{0, 0, 0, 0},
		{0, 0, 0, 0x40}, // 1 GiB
		append(append([]byte{}, requestFrame...), 'x'),
		func() []byte {
			frame := make([]byte, 6)
			binary.LittleEndian.PutUint32(frame, 2)
			copy(frame[4:], "[]")
			return frame
		}(),
		func() []byte {
			// Valid header whose declared size is larger than the frame.
			header := make([]byte, 4)
			binary.LittleEndian.PutUint32(header, 50)
			return append(header, []byte("{}")...)
		}(),
	}
	for _, bad := range invalid {
		if _, err := DecodeMessage(bad); err == nil {
			t.Errorf("DecodeMessage(%v) succeeded; want error", bad)
		}
	}
	// Empty JSON payload is not a valid object even though its length is in range.
	sizeTwo := make([]byte, 6)
	binary.LittleEndian.PutUint32(sizeTwo, 2)
	copy(sizeTwo[4:], "{}")
	if decoded, err := DecodeMessage(sizeTwo); err != nil || len(decoded) != 0 {
		t.Errorf("empty object decode = %#v, %v", decoded, err)
	}
	// Oversized payloads cannot be encoded.
	tooLarge := map[string]any{"data": strings.Repeat("a", MaxMessageBytes)}
	if _, err := EncodeMessage(tooLarge); err == nil || err.Error() != "消息过长" {
		t.Errorf("oversized encode error = %v", err)
	}
	// Invalid UTF-8 payload is rejected.
	raw := make([]byte, 8)
	binary.LittleEndian.PutUint32(raw, 4)
	copy(raw[4:], []byte{'"', 0xff, 0xfe, '"'})
	if _, err := DecodeMessage(raw); err == nil {
		t.Error("invalid UTF-8 payload accepted")
	}
}

type chunkedReader struct {
	data []byte
	size int
}

func (r *chunkedReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := r.size
	if n > len(p) {
		n = len(p)
	}
	if n > len(r.data) {
		n = len(r.data)
	}
	copy(p, r.data[:n])
	r.data = r.data[n:]
	return n, nil
}

func TestReadWriteMessageStreams(t *testing.T) {
	request := map[string]any{"action": "sniff", "url": testVideoURL}
	frame, err := EncodeMessage(request)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadMessage(&chunkedReader{data: frame, size: 3})
	if err != nil || !reflect.DeepEqual(got, request) {
		t.Fatalf("fragmented ReadMessage = %#v, %v", got, err)
	}
	got, err = ReadMessage(bytes.NewReader(frame))
	if err != nil || !reflect.DeepEqual(got, request) {
		t.Fatalf("ReadMessage = %#v, %v", got, err)
	}
	total := len(frame)
	for _, truncated := range [][]byte{
		frame[:2], frame[:4], frame[:total-1],
	} {
		if _, err := ReadMessage(bytes.NewReader(truncated)); err == nil || err.Error() != "Chrome 消息不完整" {
			t.Errorf("truncated ReadMessage error = %v", err)
		}
	}
	for _, header := range [][]byte{{0, 0, 0, 0}, {0, 0, 0x40, 0}} {
		if _, err := ReadMessage(bytes.NewReader(header)); err == nil || err.Error() != "Chrome 消息长度无效" {
			t.Errorf("bad header ReadMessage error = %v", err)
		}
	}
	var buffer bytes.Buffer
	if err := WriteMessage(&buffer, request); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buffer.Bytes(), frame) {
		t.Error("WriteMessage bytes differ from EncodeMessage")
	}
}
